package setup

import (
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strings"

	"ministry-mapper/internal/audit"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/hook"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
)

// Runs after every other handler on a record write, so its transaction holds
// only the save and its row: access checks run before SQLite's write lock is
// taken, and hooks that send news after e.Next() see the change committed.
const auditLast = 1000

var auditThings = map[string]string{
	"assignments":   "link",
	"congregations": "congregation",
	"groups":        "group",
	"maps":          "map",
	"messages":      "message",
	"options":       "option",
	"roles":         "role",
	"territories":   "territory",
	"users":         "account",
	"addresses":     "address",
}

// registerAuditHooks writes audit_log for direct record writes, the
// dashboard's included, and for sign-ins. Backend routes write their own rows.
func registerAuditHooks(app core.App) {
	recordWrite := func(verb, past string) func(e *core.RecordRequestEvent) error {
		return func(e *core.RecordRequestEvent) error {
			if e.Collection.Name == "audit_log" {
				return e.Next()
			}
			app := e.App
			defer func() { e.App = app }()
			return app.RunInTransaction(func(txApp core.App) error {
				e.App = txApp
				before := e.Record.Original()
				removed := ""
				if verb == "delete" {
					removed = removedWith(txApp, e.Record)
				}
				if err := e.Next(); err != nil {
					return err
				}
				thing := auditThings[e.Collection.Name]
				if thing == "" {
					thing = e.Collection.Name
				}
				entry := audit.Entry{
					Action:       thing + "." + verb,
					Collection:   e.Collection.Name,
					Record:       e.Record.Id,
					Congregation: congregationOf(e.Record),
					Summary:      fmt.Sprintf("%s %s %s%s", past, thing, audit.Label(e.Record), removed),
				}
				if verb == "update" {
					entry.Changes = audit.Changes(before, e.Record)
					if len(entry.Changes) == 0 {
						return nil
					}
				}
				return audit.Write(txApp, e.RequestEvent, entry)
			})
		}
	}
	app.OnRecordCreateRequest().Bind(&hook.Handler[*core.RecordRequestEvent]{Func: recordWrite("create", "Created"), Priority: auditLast})
	app.OnRecordUpdateRequest().Bind(&hook.Handler[*core.RecordRequestEvent]{Func: recordWrite("update", "Updated"), Priority: auditLast})
	app.OnRecordDeleteRequest().Bind(&hook.Handler[*core.RecordRequestEvent]{Func: recordWrite("delete", "Deleted"), Priority: auditLast})

	// A token refresh triggers this too, without an auth method.
	app.OnRecordAuthRequest().Bind(&hook.Handler[*core.RecordAuthRequestEvent]{
		Priority: -100,
		Func: func(e *core.RecordAuthRequestEvent) error {
			if err := e.Next(); err != nil {
				return err
			}
			entry := audit.Entry{Collection: e.Collection.Name, Record: e.Record.Id}
			switch {
			case e.AuthMethod != "":
				entry.Action = "auth.signin"
				entry.Summary = "Signed in with " + e.AuthMethod
			case strings.Contains(e.Request.URL.Path, "/impersonate/"):
				entry.Action = "auth.impersonate"
				entry.Summary = "A superuser signed in as " + e.Record.Email()
				return audit.Write(e.App, e.RequestEvent, entry)
			default:
				return nil
			}
			return audit.WriteSignIn(e.App, e.RequestEvent, entry, e.Record, "")
		},
	})

	app.OnRecordConfirmPasswordResetRequest().BindFunc(func(e *core.RecordConfirmPasswordResetRequestEvent) error {
		if err := e.Next(); err != nil {
			return err
		}
		return audit.WriteSignIn(e.App, e.RequestEvent, audit.Entry{
			Action: "auth.password_reset", Collection: e.Collection.Name, Record: e.Record.Id,
			Summary: "Reset the password",
		}, e.Record, "")
	})

	app.OnRecordConfirmEmailChangeRequest().BindFunc(func(e *core.RecordConfirmEmailChangeRequestEvent) error {
		oldEmail := e.Record.Email()
		if err := e.Next(); err != nil {
			return err
		}
		return audit.WriteSignIn(e.App, e.RequestEvent, audit.Entry{
			Action: "auth.email_change", Collection: e.Collection.Name, Record: e.Record.Id,
			Summary: "Changed the email from " + oldEmail + " to " + e.NewEmail,
		}, e.Record, "")
	})

	// A wrong code is refused before PocketBase's OTP hook runs, so failures
	// are caught around the endpoints. Only refusals count (wrong credentials,
	// a disabled account): a rate-limited burst would otherwise fill the log.
	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		se.Router.BindFunc(func(e *core.RequestEvent) error {
			err := e.Next()
			method, ok := signInMethod(e.Request.URL.Path)
			var apiErr *router.ApiError
			if !ok || err == nil || errors.Is(err, apis.ErrMFA) ||
				!errors.As(err, &apiErr) ||
				(apiErr.Status != http.StatusBadRequest && apiErr.Status != http.StatusForbidden) {
				return err
			}
			account, email := signInAttempt(e)
			if writeErr := audit.WriteSignIn(e.App, e, audit.Entry{
				Action:  "auth.signin_failed",
				Summary: "Failed to sign in with " + method,
			}, account, email); writeErr != nil {
				e.App.Logger().Error("audit: failed sign-in not recorded", "error", writeErr)
			}
			return err
		})
		return se.Next()
	})
}

func signInMethod(path string) (string, bool) {
	if !strings.HasPrefix(path, "/api/collections/") {
		return "", false
	}
	for _, method := range []string{"password", "otp", "oauth2"} {
		if strings.HasSuffix(path, "/auth-with-"+method) {
			return method, true
		}
	}
	return "", false
}

// signInAttempt is who a failed sign-in tried to be: the account behind the
// one-time code, or the email typed. Anything else typed is dropped, as it may
// be a password put in the wrong box.
func signInAttempt(e *core.RequestEvent) (*core.Record, string) {
	info, err := e.RequestInfo()
	if err != nil {
		return nil, ""
	}
	if otpID, _ := info.Body["otpId"].(string); otpID != "" {
		if otp, err := e.App.FindOTPById(otpID); err == nil {
			if account, err := e.App.FindRecordById(otp.CollectionRef(), otp.RecordRef()); err == nil {
				return account, ""
			}
		}
	}
	identity, _ := info.Body["identity"].(string)
	if address, err := mail.ParseAddress(identity); err != nil || address.Address != identity || len(identity) > 254 {
		return nil, ""
	}
	return nil, identity
}

func congregationOf(record *core.Record) string {
	if record.Collection().Name == "congregations" {
		return record.Id
	}
	return record.GetString("congregation")
}

// What a delete takes with it through cascades, as ", with 4 maps, 312 homes".
// Counted before the delete, since nothing is left to count after it.
var removedCounts = map[string][]struct{ label, query string }{
	"congregations": {
		{"territories", "SELECT COUNT(*) FROM territories WHERE congregation = {:id}"},
		{"maps", "SELECT COUNT(*) FROM maps WHERE congregation = {:id}"},
		{"homes", "SELECT COUNT(*) FROM addresses WHERE congregation = {:id}"},
		{"roles", "SELECT COUNT(*) FROM roles WHERE congregation = {:id}"},
	},
	"territories": {
		{"maps", "SELECT COUNT(*) FROM maps WHERE territory = {:id}"},
		{"homes", "SELECT COUNT(*) FROM addresses WHERE territory = {:id}"},
		{"live links", "SELECT COUNT(*) FROM assignments WHERE map IN (SELECT id FROM maps WHERE territory = {:id})"},
	},
	"maps": {
		{"homes", "SELECT COUNT(*) FROM addresses WHERE map = {:id}"},
		{"live links", "SELECT COUNT(*) FROM assignments WHERE map = {:id}"},
		{"messages", "SELECT COUNT(*) FROM messages WHERE map = {:id}"},
	},
	"users": {
		{"roles", "SELECT COUNT(*) FROM roles WHERE user = {:id}"},
	},
}

func removedWith(app core.App, record *core.Record) string {
	var parts []string
	for _, count := range removedCounts[record.Collection().Name] {
		var n int
		if err := app.DB().NewQuery(count.query).Bind(dbx.Params{"id": record.Id}).Row(&n); err == nil && n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, count.label))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return ", with " + strings.Join(parts, ", ")
}
