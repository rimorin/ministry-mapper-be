package migrations

import (
	"database/sql"
	"errors"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
)

// People sign in with an emailed code, Google or Apple. Accounts come from an
// administrator's invitation or a first Google or Apple sign-in, so the public
// can no longer create one.
func init() {
	save := func(app core.App, passwords bool, createRule string) error {
		users, err := app.FindCollectionByNameOrId("users")
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		// A code goes only to an email stored in lowercase. Saving the record
		// instead would sign its owner out.
		if _, err := app.DB().NewQuery("UPDATE OR IGNORE users SET email = lower(email) WHERE email <> lower(email)").Execute(); err != nil {
			return err
		}
		users.PasswordAuth.Enabled = passwords
		// A second step needs two ways to sign in, and a server without Google
		// or Apple now has one.
		users.MFA.Enabled = passwords
		users.OTP.Enabled = true
		users.CreateRule = types.Pointer(createRule)
		return app.Save(users)
	}
	m.Register(func(app core.App) error {
		return save(app, false, "@request.context = 'oauth2'")
	}, func(app core.App) error {
		return save(app, true, "@request.context = 'oauth2' || (@request.body.email:isset = true && @request.body.name:isset = true && @request.body.password:isset = true)")
	})
}
