package jobs

import (
	"context"
	"fmt"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// checkDatabaseIntegrity reads every page of data.db. Litestream copies damaged
// pages into the backups like any other change, and the backups reach back only
// 7 days, so damage must surface while a clean backup is still there.
//
// It reads through ConcurrentDB: app.DB() sends anything that isn't a SELECT to
// the single write connection, where the scan would hold up writes. The timeout
// stops a scan stuck on a damaged page from pinning a read snapshot, which
// would keep the WAL from being checkpointed.
func checkDatabaseIntegrity(app core.App) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	var problems []string
	if err := app.ConcurrentDB().NewQuery("PRAGMA quick_check").WithContext(ctx).Column(&problems); err != nil {
		return fmt.Errorf("database integrity check failed: %w", err)
	}
	if len(problems) != 1 || problems[0] != "ok" {
		return fmt.Errorf("database integrity check found %d problems: %s", len(problems), strings.Join(problems, "; "))
	}
	return nil
}
