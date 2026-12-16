package jobs

import (
	"log"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
)

// auditRetention is how long audit_log keeps a row: a year covers any
// question about who changed what that comes up in practice.
const auditRetention = 365 * 24 * time.Hour

// cleanUpAuditLog deletes audit rows past their retention. A raw DELETE is
// enough: the collection is superuser-only, so nothing subscribes to it.
func cleanUpAuditLog(app core.App, now time.Time) error {
	cutoff, _ := types.ParseDateTime(now.Add(-auditRetention))
	result, err := app.DB().NewQuery(`DELETE FROM audit_log WHERE created < {:cutoff}`).
		Bind(dbx.Params{"cutoff": cutoff.String()}).Execute()
	if err != nil {
		return err
	}
	if rows, _ := result.RowsAffected(); rows > 0 {
		log.Printf("cleanUpAuditLog: deleted %d rows older than %s", rows, cutoff)
	}
	return nil
}
