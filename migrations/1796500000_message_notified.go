package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// The message digest used to mark a message read once it had sent it, so
// "read" said nothing about whether anyone had. It now sets notified instead,
// which is hidden: only the server writes it. Until now, an unread message had
// not been emailed. Unread ones more than an hour old are counted as notified
// too: the digest picked up only recent ones, and the first digest must not
// carry months of backlog. They stay unread, so administrators still find them
// in the inbox.
func init() {
	m.Register(func(app core.App) error {
		collection, err := app.FindCollectionByNameOrId("messages")
		if err != nil || collection.Fields.GetByName("notified") != nil {
			return nil
		}
		collection.Fields.Add(&core.BoolField{Name: "notified", Hidden: true})
		if err := app.Save(collection); err != nil {
			return err
		}
		_, err = app.DB().NewQuery(`
			UPDATE messages SET notified = CASE
				WHEN created < strftime('%Y-%m-%d %H:%M:%fZ', 'now', '-1 hour') THEN TRUE
				ELSE read END
		`).Execute()
		return err
	}, func(app core.App) error {
		collection, err := app.FindCollectionByNameOrId("messages")
		if err != nil || collection.Fields.GetByName("notified") == nil {
			return nil
		}
		collection.Fields.RemoveByName("notified")
		return app.Save(collection)
	})
}
