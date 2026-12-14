package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// A link given only to accounts, with nobody named who has none, opens only
// for those accounts: a copy forwarded on opens nothing. Links made before
// stay open to whoever holds them.
func init() {
	m.Register(func(app core.App) error {
		return addFieldsIfMissing(app, "assignments", &core.BoolField{Name: "accounts_only"})
	}, func(app core.App) error {
		collection, err := app.FindCollectionByNameOrId("assignments")
		if err != nil {
			return nil
		}
		collection.Fields.RemoveByName("accounts_only")
		return app.Save(collection)
	})
}
