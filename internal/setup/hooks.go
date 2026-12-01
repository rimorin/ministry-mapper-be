package setup

import (
	"log"
	"strings"
	"time"

	"ministry-mapper/internal/appenv"
	"ministry-mapper/internal/handlers"
	"ministry-mapper/internal/jobs"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

func RegisterDomainHooks(app core.App) {
	// Sign-in emails go through PocketBase's mailer, not MailerSend.
	app.OnMailerSend().BindFunc(func(e *core.MailerEvent) error {
		e.Message.Subject = appenv.MarkSubject(e.Message.Subject)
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

	// A name saved as "Fernando " reads "Fernando , Hazel" wherever names are
	// listed, so stray spaces go on every save.
	tidyName := func(e *core.RecordEvent) error {
		e.Record.Set("name", strings.Join(strings.Fields(e.Record.GetString("name")), " "))
		return e.Next()
	}
	app.OnRecordCreate("users").BindFunc(tidyName)
	app.OnRecordUpdate("users").BindFunc(tidyName)

	// Normalize email on user creation
	app.OnRecordCreate("users").BindFunc(func(e *core.RecordEvent) error {
		email := e.Record.GetString("email")
		e.Record.Set("email", strings.ToLower(strings.TrimSpace(email)))
		e.Record.SetEmailVisibility(true)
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
		// ?restore=true puts back a role just taken away (the assistant's
		// Undo): the person never left, so there is no news to send.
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
