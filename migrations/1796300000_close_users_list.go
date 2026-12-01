package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// Listing users handed every administrator the whole directory with full
// emails. /user/search now finds the people to add to a congregation, so only
// superusers list the collection.
const usersListRuleBefore = `@request.auth.id != "" && @request.query.filter:isset = true && (@request.query.filter ~ "email~" || @request.query.filter ~ "name~") && @request.query.fields:isset = true && verified = true`

func init() {
	m.Register(func(app core.App) error {
		return setUsersListRule(app, nil)
	}, func(app core.App) error {
		rule := usersListRuleBefore
		return setUsersListRule(app, &rule)
	})
}

func setUsersListRule(app core.App, rule *string) error {
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil || (users.ListRule == nil) == (rule == nil) {
		return nil
	}
	users.ListRule = rule
	return app.Save(users)
}
