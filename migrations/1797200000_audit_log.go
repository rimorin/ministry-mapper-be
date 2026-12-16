package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// Who changed what, read by superusers in the dashboard. Rules stay nil
// (superuser only). Ids are plain text, not relations, so a row keeps them
// after the account, record or congregation is deleted.
func init() {
	m.Register(func(app core.App) error {
		if _, err := app.FindCollectionByNameOrId("audit_log"); err != nil {
			collection := core.NewBaseCollection("audit_log")
			collection.Fields.Add(
				&core.TextField{Name: "action", Required: true},
				&core.TextField{Name: "actor_type", Required: true},
				&core.TextField{Name: "actor"},
				&core.TextField{Name: "actor_email"},
				&core.TextField{Name: "link"},
				&core.TextField{Name: "source"},
				&core.TextField{Name: "collection"},
				&core.TextField{Name: "record"},
				&core.TextField{Name: "congregation"},
				&core.TextField{Name: "summary"},
				&core.JSONField{Name: "changes"},
				&core.TextField{Name: "ip"},
				&core.TextField{Name: "user_agent"},
				&core.AutodateField{Name: "created", OnCreate: true},
			)
			collection.AddIndex("idx_audit_log_created", false, "`created`", "")
			collection.AddIndex("idx_audit_log_congregation_created", false, "`congregation`, `created`", "")
			if err := app.Save(collection); err != nil {
				return err
			}
		}
		// The account and link behind an address change, as the name alone
		// often belongs to no account.
		return addFieldsIfMissing(app, "addresses_log",
			&core.TextField{Name: "changed_by_user"},
			&core.TextField{Name: "link"},
		)
	}, func(app core.App) error {
		if logs, err := app.FindCollectionByNameOrId("addresses_log"); err == nil {
			logs.Fields.RemoveByName("changed_by_user")
			logs.Fields.RemoveByName("link")
			if err := app.Save(logs); err != nil {
				return err
			}
		}
		collection, err := app.FindCollectionByNameOrId("audit_log")
		if err != nil {
			return nil
		}
		return app.Delete(collection)
	})
}
