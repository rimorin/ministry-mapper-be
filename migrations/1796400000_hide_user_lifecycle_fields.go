package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// The account jobs warn, disable and delete by these dates. The users update
// rule lets an account edit its own record, so they are hidden: then only
// superusers and the server can set them.
var userLifecycleFields = []string{
	"last_login", "inactive_warning_sent_at", "inactive_final_warning_sent_at",
	"unprovisioned_since", "unprovisioned_warning_sent_at", "unprovisioned_final_warning_sent_at", "admin_alerted_at",
}

func init() {
	m.Register(func(app core.App) error {
		return setUserLifecycleFieldsHidden(app, true)
	}, func(app core.App) error {
		return setUserLifecycleFieldsHidden(app, false)
	})
}

func setUserLifecycleFieldsHidden(app core.App, hidden bool) error {
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return nil
	}
	for _, name := range userLifecycleFields {
		if field := users.Fields.GetByName(name); field != nil {
			field.SetHidden(hidden)
		}
	}
	return app.Save(users)
}
