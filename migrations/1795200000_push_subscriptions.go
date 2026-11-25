package migrations

import (
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

var pushRateLimit = core.RateLimitRule{Label: "/push/", MaxRequests: 20, Duration: 60}

// The phones each account turned notifications on for. Rules stay nil
// (superuser only): the /push/ routes read and write them.
func init() {
	m.Register(func(app core.App) error {
		if _, err := app.FindCollectionByNameOrId("push_subscriptions"); err != nil {
			users, err := app.FindCollectionByNameOrId("users")
			if err != nil {
				return err
			}
			collection := core.NewBaseCollection("push_subscriptions")
			collection.Fields.Add(
				&core.RelationField{Name: "user", CollectionId: users.Id, MaxSelect: 1, Required: true, CascadeDelete: true},
				&core.TextField{Name: "endpoint", Required: true, Max: 1000},
				&core.TextField{Name: "p256dh", Required: true, Max: 200},
				&core.TextField{Name: "auth", Required: true, Max: 100},
				&core.AutodateField{Name: "created", OnCreate: true},
				&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
			)
			collection.AddIndex("idx_push_subscriptions_endpoint", true, "`endpoint`", "")
			collection.AddIndex("idx_push_subscriptions_user", false, "`user`", "")
			if err := app.Save(collection); err != nil {
				return err
			}
		}
		settings := app.Settings()
		if !slices.ContainsFunc(settings.RateLimits.Rules, func(r core.RateLimitRule) bool { return r.Label == pushRateLimit.Label }) {
			settings.RateLimits.Rules = append(settings.RateLimits.Rules, pushRateLimit)
			return app.Save(settings)
		}
		return nil
	}, func(app core.App) error {
		settings := app.Settings()
		settings.RateLimits.Rules = slices.DeleteFunc(settings.RateLimits.Rules, func(r core.RateLimitRule) bool {
			return r.Label == pushRateLimit.Label
		})
		if err := app.Save(settings); err != nil {
			return err
		}
		collection, err := app.FindCollectionByNameOrId("push_subscriptions")
		if err != nil {
			return nil
		}
		return app.Delete(collection)
	})
}
