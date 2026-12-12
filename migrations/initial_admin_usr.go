package migrations

import (
	"os"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		email := os.Getenv("PB_ADMIN_EMAIL")
		password := os.Getenv("PB_ADMIN_PASSWORD")
		// Without both, PocketBase prints its own installer link for the first superuser.
		if email == "" || password == "" {
			return nil
		}

		if _, err := app.FindAuthRecordByEmail(core.CollectionNameSuperusers, email); err == nil {
			return nil
		}

		superusers, err := app.FindCollectionByNameOrId(core.CollectionNameSuperusers)
		if err != nil {
			return err
		}
		record := core.NewRecord(superusers)
		record.Set("email", email)
		record.SetPassword(password)
		return app.Save(record)
	}, nil)
}
