package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// The account, link and source behind an address change, as the name alone
// often belongs to no account. All three in one save: saving addresses_log
// rebuilds its indexes.
func init() {
	m.Register(func(app core.App) error {
		return addFieldsIfMissing(app, "addresses_log",
			&core.TextField{Name: "changed_by_user"},
			&core.TextField{Name: "link"},
			&core.TextField{Name: "source"},
		)
	}, func(app core.App) error {
		logs, err := app.FindCollectionByNameOrId("addresses_log")
		if err != nil {
			return nil
		}
		logs.Fields.RemoveByName("changed_by_user")
		logs.Fields.RemoveByName("link")
		logs.Fields.RemoveByName("source")
		return app.Save(logs)
	})
}
