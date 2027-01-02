package setup

import (
	"database/sql"
	"errors"
	"log"
	"strings"
	"time"

	"ministry-mapper/internal/appenv"
	"ministry-mapper/internal/handlers"
	"ministry-mapper/internal/jobs"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

func RegisterDomainHooks(app core.App) {
	registerAuditHooks(app)

	// Sign-in emails go through PocketBase's mailer, not MailerSend.
	app.OnMailerSend().BindFunc(func(e *core.MailerEvent) error {
		e.Message.Subject = appenv.MarkSubject(e.Message.Subject)
		return e.Next()
	})

	app.OnMailerRecordOTPSend("users").BindFunc(func(e *core.MailerRecordEvent) error {
		code, _ := e.Meta["password"].(string)
		subject, html, text, err := jobs.SignInCodeEmail(code, e.Record.Collection().OTP.Duration/60)
		if err != nil {
			// PocketBase's own email still carries the code.
			log.Printf("warning: sign-in code email: %v", err)
			return e.Next()
		}
		e.Message.Subject, e.Message.HTML, e.Message.Text = subject, html, text
		return e.Next()
	})

	// The app sends this back with its next sign-in code; see LimitCodeTries. A
	// Google or Apple sign-in already fills Meta, and gets it on the refresh
	// that follows.
	app.OnRecordAuthRequest("users").BindFunc(func(e *core.RecordAuthRequestEvent) error {
		if e.Meta == nil {
			token, err := handlers.NewDeviceToken(e.Record)
			if err != nil {
				return err
			}
			e.Meta = map[string]string{"device": token}
		}
		return e.Next()
	})

	// Track notes changes on address updates
	app.OnRecordUpdate("addresses").BindFunc(func(e *core.RecordEvent) error {
		originalNotes := e.Record.Original().GetString("notes")
		newNotes := e.Record.GetString("notes")
		updatedBy := e.Record.GetString("updated_by")

		if originalNotes != newNotes {
			e.Record.Set("last_notes_updated", time.Now())
			e.Record.Set("last_notes_updated_by", updatedBy)
		}

		return e.Next()
	})

	app.OnRecordAfterUpdateSuccess("addresses").BindFunc(func(e *core.RecordEvent) error {
		handlers.LogAddressStatusChange(e)
		return e.Next()
	})

	app.OnRecordAfterUpdateSuccess("addresses").BindFunc(func(e *core.RecordEvent) error {
		handlers.HandleAddressAggregateUpdate(e)
		return e.Next()
	})

	// Drop the cached quicklink settings so an admin's change takes effect immediately.
	// Bound to the after-success hook rather than the update *request* hook so it
	// also fires for superuser edits made through the PocketBase admin UI.
	app.OnRecordAfterUpdateSuccess("congregations").BindFunc(func(e *core.RecordEvent) error {
		handlers.InvalidateQuicklinkSettingsCache(e.Record.Id)
		return e.Next()
	})

	app.OnRecordAfterUpdateSuccess("congregations").BindFunc(func(e *core.RecordEvent) error {
		handlers.HandleCongregationSettingsChange(e)
		return e.Next()
	})

	app.OnRecordAfterCreateSuccess("messages").BindFunc(handlers.NudgeInbox)
	app.OnRecordAfterUpdateSuccess("messages").BindFunc(handlers.NudgeInbox)
	app.OnRecordAfterDeleteSuccess("messages").BindFunc(handlers.NudgeInbox)

	// A new territory's first round starts when it is created.
	app.OnRecordCreate("territories").BindFunc(func(e *core.RecordEvent) error {
		if e.Record.GetDateTime("round_started_at").IsZero() {
			e.Record.Set("round_started_at", time.Now())
		}
		return e.Next()
	})

	// Track last login and reset inactive warnings
	app.OnRecordAuthRequest("users").BindFunc(func(e *core.RecordAuthRequestEvent) error {
		e.Record.Set("last_login", time.Now())
		e.Record.Set("inactive_warning_sent_at", nil)
		e.Record.Set("inactive_final_warning_sent_at", nil)
		if err := e.App.SaveNoValidate(e.Record); err != nil {
			log.Printf("warning: error saving last_login for user %s: %v", e.Record.Id, err)
		}
		return e.Next()
	})

	// A disabled account cannot sign in (the users auth rule), but a token
	// issued before it was disabled would keep working until it expires.
	// Refreshing the token key cancels every such token, and PocketBase drops
	// the account from open realtime connections too.
	app.OnRecordUpdate("users").BindFunc(func(e *core.RecordEvent) error {
		if original := e.Record.Original(); original != nil &&
			!original.GetBool("disabled") && e.Record.GetBool("disabled") {
			e.Record.RefreshTokenKey()
		}
		return e.Next()
	})

	// Stray spaces in a name show wherever names are listed.
	tidyName := func(e *core.RecordEvent) error {
		e.Record.Set("name", strings.Join(strings.Fields(e.Record.GetString("name")), " "))
		return e.Next()
	}
	app.OnRecordCreate("users").BindFunc(tidyName)
	app.OnRecordUpdate("users").BindFunc(tidyName)

	// PocketBase looks an email up letter for letter, so an account saved with
	// a capital would never be sent a sign-in code.
	lowerEmail := func(e *core.RecordEvent) error {
		e.Record.SetEmail(strings.ToLower(strings.TrimSpace(e.Record.Email())))
		return e.Next()
	}
	app.OnRecordCreate("users").BindFunc(lowerEmail)
	app.OnRecordUpdate("users").BindFunc(lowerEmail)
	app.OnRecordCreate("users").BindFunc(func(e *core.RecordEvent) error {
		e.Record.SetEmailVisibility(true)
		return e.Next()
	})

	// PocketBase matches the provider's email to an account, and to the
	// account's email before marking it verified, letter for letter. Apple
	// keeps the capitals of the Apple ID, so without this an account is
	// missed: the sign-in fails as a duplicate or stays unverified. The match
	// ignores case, then hands PocketBase the email as the account stores it
	// (lowercase for a new one, as the create hook above saves it).
	app.OnRecordAuthWithOAuth2Request("users").BindFunc(func(e *core.RecordAuthWithOAuth2RequestEvent) error {
		// PocketBase would take any address the caller sends for a new account,
		// so a stranger could hold someone else's until they are invited.
		delete(e.CreateData, core.FieldNameEmail)
		email := e.OAuth2User.Email
		if e.Record == nil && email != "" {
			record := &core.Record{}
			err := e.App.RecordQuery(e.Collection).
				AndWhere(dbx.NewExp("[[email]] = {:email} COLLATE NOCASE", dbx.Params{"email": email})).
				Limit(1).
				One(record)
			switch {
			case err == nil:
				e.Record = record
				e.IsNewRecord = false
			case !errors.Is(err, sql.ErrNoRows):
				return e.InternalServerError("Failed OAuth2 auth record check.", err)
			}
		}
		switch {
		case e.Record == nil:
			e.OAuth2User.Email = strings.ToLower(email)
		case strings.EqualFold(e.Record.Email(), email):
			e.OAuth2User.Email = e.Record.Email()
		}
		return e.Next()
	})

	app.OnRecordCreateRequest("assignments").BindFunc(func(e *core.RecordRequestEvent) error {
		if err := e.Next(); err != nil {
			return err
		}
		handlers.LogAssignmentCreated(e)
		jobs.NotifyAssignees(e.App, e.Record, nil)
		return nil
	})

	app.OnRecordDeleteRequest("assignments").BindFunc(func(e *core.RecordRequestEvent) error {
		if err := e.Next(); err != nil {
			return err
		}
		handlers.LogAssignmentDeleted(e)
		return nil
	})

	app.OnRecordCreateRequest("roles").BindFunc(func(e *core.RecordRequestEvent) error {
		if err := e.Next(); err != nil {
			return err
		}
		handlers.LogRoleGranted(e)
		// ?restore=true is the assistant's Undo putting a role back: no news to send.
		if e.Request.URL.Query().Get("restore") != "true" {
			jobs.NotifyRoleGranted(e.App, e.Record, e.Auth)
		}
		return nil
	})

	app.OnRecordUpdateRequest("roles").BindFunc(func(e *core.RecordRequestEvent) error {
		oldRole := e.Record.Original().GetString("role")
		if err := e.Next(); err != nil {
			return err
		}
		handlers.LogRoleChanged(e, oldRole)
		return nil
	})

	app.OnRecordDeleteRequest("roles").BindFunc(func(e *core.RecordRequestEvent) error {
		if err := e.Next(); err != nil {
			return err
		}
		handlers.LogRoleRevoked(e)
		return nil
	})

	// Stamp unprovisioned_since when a user's last role is deleted, and take
	// them off the links and out of the groups they had in that congregation
	app.OnRecordAfterDeleteSuccess("roles").BindFunc(func(e *core.RecordEvent) error {
		handlers.HandleRoleDelete(e)
		handlers.RemoveFromHeldLinks(e)
		handlers.RemoveFromGroups(e)
		return e.Next()
	})
}
