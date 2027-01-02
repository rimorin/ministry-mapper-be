package handlers

import (
	"database/sql"
	"errors"
	"net/http"
	"net/mail"
	"slices"
	"strings"
	"time"

	"ministry-mapper/internal/audit"
	"ministry-mapper/internal/authz"

	"ganigeorgiev.com/pocketbase/dbx"
	validation "ganigeorgiev.com/pocketbase/ozzo-validation/v4"
	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
)

const invitesAnHour = 20

// InvitationSenderFn emails the invitation and reports whether it went out.
// Injected from the jobs package at registration time to avoid import cycles.
type InvitationSenderFn func(app core.App, role, granter *core.Record) bool

// HandleUserInvite makes someone a member by their email address, creating
// the account when there is none: they then sign in with Google, Apple or an
// emailed code, with nothing to sign up for. Sent with no role, for someone
// invited who has not signed in yet, it emails them again and restarts their
// 14 days. The invitation stands when its email fails, and the answer says so.
func HandleUserInvite(c *core.RequestEvent, app core.App, send InvitationSenderFn) error {
	var body struct {
		Congregation string   `json:"congregation"`
		Email        string   `json:"email"`
		Name         string   `json:"name"`
		Role         string   `json:"role"`
		Groups       []string `json:"groups"`
	}
	if err := c.BindBody(&body); err != nil {
		return apis.NewBadRequestError("Invalid request body.", err)
	}
	email := strings.ToLower(strings.TrimSpace(body.Email))
	name := strings.Join(strings.Fields(body.Name), " ")
	if address, err := mail.ParseAddress(email); err != nil || address.Address != email {
		return apis.NewBadRequestError("A valid email is required.", nil)
	}
	// Asked for even when the account exists, so the answer never says which.
	if name == "" {
		return apis.NewBadRequestError("A name is required.", nil)
	}
	if body.Congregation == "" || (body.Role != "" && body.Role != "publisher" && !slices.Contains(authz.StaffRoles, body.Role)) {
		return apis.NewBadRequestError("A congregation and a role are required.", nil)
	}
	if !AuthorizeByRole(app, c.Auth.Id, body.Congregation, "administrator") {
		return apis.NewForbiddenError("Administrator access required.", nil)
	}

	var user, role *core.Record
	resend := body.Role == ""
	// Read inside the transaction: a first sign-in or another invitation
	// landing in between must not be written over.
	err := app.RunInTransaction(func(txApp core.App) error {
		// Every invitation sends an email, so an account may send only so many.
		var sent int
		err := txApp.DB().NewQuery(`
			SELECT COUNT(*) FROM audit_log
			WHERE action = 'member.invite' AND actor = {:actor} AND created > {:since}
		`).Bind(dbx.Params{
			"actor": c.Auth.Id,
			"since": time.Now().Add(-time.Hour).UTC().Format(types.DefaultDateLayout),
		}).Row(&sent)
		if err != nil {
			return err
		}
		if sent >= invitesAnHour {
			return apis.NewTooManyRequestsError("Too many invitations. Please try again in an hour.", nil)
		}
		users, err := txApp.FindCollectionByNameOrId("users")
		if err != nil {
			return err
		}
		user = &core.Record{}
		err = txApp.RecordQuery(users).
			AndWhere(dbx.NewExp("[[email]] = {:email} COLLATE NOCASE", dbx.Params{"email": email})).
			Limit(1).One(user)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			user = core.NewRecord(users)
			user.SetEmail(email)
			user.Set("name", name)
		case err != nil:
			return err
		case user.GetBool("disabled"):
			return apis.NewBadRequestError("This account is disabled.", nil)
		default:
			role, err = txApp.FindFirstRecordByFilter("roles", "user = {:user} && congregation = {:congregation}",
				dbx.Params{"user": user.Id, "congregation": body.Congregation})
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if role != nil && (user.Verified() || !resend) {
				return apis.NewBadRequestError("They are already a member of this congregation.", nil)
			}
		}
		if role == nil && resend {
			return apis.NewBadRequestError("A congregation and a role are required.", nil)
		}

		if !user.Verified() {
			// Whoever made an account with this address and never proved it
			// is theirs must not keep a way into it.
			user.SetRandomPassword()
			if err := txApp.Save(user); err != nil {
				return err
			}
			if err := txApp.DeleteAllExternalAuthsByRecord(user); err != nil {
				return err
			}
		}
		if role == nil {
			roles, err := txApp.FindCollectionByNameOrId("roles")
			if err != nil {
				return err
			}
			role = core.NewRecord(roles)
			role.Set("user", user.Id)
			role.Set("congregation", body.Congregation)
			role.Set("role", body.Role)
		}
		if !user.Verified() {
			role.Set("invited", time.Now().UTC())
		}
		if err := txApp.Save(role); err != nil {
			return err
		}
		for _, id := range body.Groups {
			group, err := txApp.FindRecordById("groups", id)
			if err != nil || group.GetString("congregation") != body.Congregation {
				return apis.NewBadRequestError("A group is not in this congregation.", nil)
			}
			group.Set("members+", user.Id)
			if err := txApp.Save(group); err != nil {
				return err
			}
		}
		summary := "Invited " + email + " as " + body.Role
		if resend {
			summary = "Sent the invitation to " + email + " again"
		} else {
			writeRoleLog(txApp, role, c.Auth, "granted", "", body.Role)
		}
		return audit.Write(txApp, c, audit.Entry{
			Action:       "member.invite",
			Collection:   "roles",
			Record:       role.Id,
			Congregation: body.Congregation,
			Summary:      summary,
		})
	})
	var invalid validation.Errors
	if errors.As(err, &invalid) {
		// The account's own rules for a name and an address.
		return apis.NewBadRequestError("The name or email is not valid.", invalid)
	}
	if err != nil {
		return wrapTransactionError(err)
	}

	return c.JSON(http.StatusOK, map[string]any{
		"user":    user.Id,
		"role":    role.Id,
		"emailed": send(app, role, c.Auth),
	})
}
