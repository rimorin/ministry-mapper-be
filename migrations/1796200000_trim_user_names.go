package migrations

import (
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// Names saved before the users hooks tidied them, tidied the same way: stray
// spaces off the ends and runs of them inside. There is nothing to put back.
func init() {
	m.Register(func(app core.App) error {
		var users []struct {
			Id   string `db:"id"`
			Name string `db:"name"`
		}
		if err := app.DB().NewQuery(`SELECT id, COALESCE(name, '') AS name FROM users`).All(&users); err != nil {
			return err
		}
		for _, u := range users {
			if tidy := strings.Join(strings.Fields(u.Name), " "); tidy != u.Name {
				if _, err := app.DB().NewQuery(`UPDATE users SET name = {:name} WHERE id = {:id}`).
					Bind(dbx.Params{"name": tidy, "id": u.Id}).Execute(); err != nil {
					return err
				}
			}
		}
		return nil
	}, func(core.App) error {
		return nil
	})
}
