package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// The notes digest used to send the notes of the last hour, so a run that came
// late or failed skipped some for good. Each congregation now keeps the time
// its digest has covered up to, and the next run starts there. Hidden: only the
// server writes it.
func init() {
	m.Register(func(app core.App) error {
		collection, err := app.FindCollectionByNameOrId("congregations")
		if err != nil || collection.Fields.GetByName("notes_sent_until") != nil {
			return nil
		}
		collection.Fields.Add(&core.DateField{Name: "notes_sent_until", Hidden: true})
		return app.Save(collection)
	}, func(app core.App) error {
		collection, err := app.FindCollectionByNameOrId("congregations")
		if err != nil || collection.Fields.GetByName("notes_sent_until") == nil {
			return nil
		}
		collection.Fields.RemoveByName("notes_sent_until")
		return app.Save(collection)
	})
}
