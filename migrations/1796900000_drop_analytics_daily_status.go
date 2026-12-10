package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// Nothing reads analytics_daily_status since the report counts its figures from
// addresses_log in Go.
func init() {
	m.Register(func(app core.App) error {
		collection, err := app.FindCollectionByNameOrId("analytics_daily_status")
		if err != nil {
			return nil
		}
		return app.Delete(collection)
	}, func(app core.App) error {
		if _, err := app.FindCollectionByNameOrId("analytics_daily_status"); err == nil {
			return nil
		}
		collection := core.NewViewCollection("analytics_daily_status", "pbc_1068045450")
		collection.ViewQuery = `SELECT
     (strftime('%Y-%m-%d', created) || '_' || COALESCE(congregation, '') || '_' || COALESCE(territory, '') || '_' || COALESCE(new_status, '')) AS id,
     strftime('%Y-%m-%d', created) AS day,
     congregation,
     territory,
     new_status,
     COUNT(*) AS change_count
   FROM addresses_log
   GROUP BY day, congregation, territory, new_status`
		return app.Save(collection)
	})
}
