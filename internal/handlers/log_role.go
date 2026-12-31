package handlers

import (
	"log"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/getsentry/sentry-go"
)

func LogRoleGranted(e *core.RecordRequestEvent) {
	writeRoleLog(e.App, e.Record, e.Auth, "granted", "", e.Record.GetString("role"))
}

// LogRoleChanged logs a role level change. oldRole must be captured before
// calling e.Next() while Original() still holds the pre-update value.
func LogRoleChanged(e *core.RecordRequestEvent, oldRole string) {
	newRole := e.Record.GetString("role")
	if oldRole == newRole {
		return
	}
	writeRoleLog(e.App, e.Record, e.Auth, "changed", oldRole, newRole)
}

func LogRoleRevoked(e *core.RecordRequestEvent) {
	writeRoleLog(e.App, e.Record, e.Auth, "revoked", e.Record.GetString("role"), "")
}

func writeRoleLog(app core.App, role, auth *core.Record, action, oldRole, newRole string) {
	collection, err := app.FindCollectionByNameOrId("roles_log")
	if err != nil {
		sentry.CaptureException(err)
		log.Printf("Error finding roles_log collection: %v", err)
		return
	}

	logRecord := core.NewRecord(collection)
	logRecord.Set("congregation", role.Get("congregation"))
	logRecord.Set("user", role.Get("user"))
	logRecord.Set("user_email", userEmail(app, role.GetString("user")))
	logRecord.Set("old_role", oldRole)
	logRecord.Set("new_role", newRole)
	logRecord.Set("action", action)
	logRecord.Set("changed_by", authID(auth))
	logRecord.Set("changed_by_email", authEmail(auth))

	if err := app.Save(logRecord); err != nil {
		sentry.CaptureException(err)
		log.Printf("Error saving role log: %v", err)
	}
}
