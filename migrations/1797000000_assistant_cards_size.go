package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// An answer that sets up a congregation from a file carries up to 40 cards of
// 60 maps each, well past the 200 KB the cards field held, and a question over
// the limit is not logged at all.
func init() {
	m.Register(func(app core.App) error {
		return setCardsMaxSize(app, 2_000_000)
	}, func(app core.App) error {
		return setCardsMaxSize(app, 200_000)
	})
}

func setCardsMaxSize(app core.App, size int64) error {
	collection, err := app.FindCollectionByNameOrId("assistant_questions")
	if err != nil {
		return nil
	}
	field, ok := collection.Fields.GetByName("cards").(*core.JSONField)
	if !ok || field.MaxSize == size {
		return nil
	}
	field.MaxSize = size
	return app.Save(collection)
}
