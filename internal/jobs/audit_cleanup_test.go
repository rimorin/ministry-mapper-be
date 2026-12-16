//go:build testdata

package jobs

import (
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
)

func TestCleanUpAuditLog_DeletesOnlyRowsPastAYear(t *testing.T) {
	app, err := tests.NewTestApp("../../test_pb_data")
	if err != nil {
		t.Fatal(err)
	}
	defer app.Cleanup()

	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	insert := func(id string, age time.Duration) {
		t.Helper()
		created, _ := types.ParseDateTime(now.Add(-age))
		_, err := app.DB().NewQuery(`INSERT INTO audit_log (id, action, actor_type, created)
			VALUES ({:id}, 'map.reset', 'user', {:created})`).
			Bind(dbx.Params{"id": id, "created": created.String()}).Execute()
		if err != nil {
			t.Fatal(err)
		}
	}
	insert("auditrowexpired", auditRetention+time.Hour)
	insert("auditrowkeptnow", auditRetention-time.Hour)

	if err := cleanUpAuditLog(app, now); err != nil {
		t.Fatal(err)
	}

	var ids []struct {
		ID string `db:"id"`
	}
	if err := app.DB().NewQuery("SELECT id FROM audit_log").All(&ids); err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0].ID != "auditrowkeptnow" {
		t.Errorf("rows left = %v, want only auditrowkeptnow", ids)
	}
}
