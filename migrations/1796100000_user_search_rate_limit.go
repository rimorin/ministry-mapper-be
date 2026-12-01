package migrations

import (
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// Far above anyone typing, far below working through the directory. Applies
// where PB_ENABLE_RATE_LIMITING is on.
var userSearchRateLimit = core.RateLimitRule{Label: "/user/search", MaxRequests: 60, Duration: 60}

func init() {
	m.Register(func(app core.App) error {
		settings := app.Settings()
		if slices.ContainsFunc(settings.RateLimits.Rules, func(r core.RateLimitRule) bool { return r.Label == userSearchRateLimit.Label }) {
			return nil
		}
		settings.RateLimits.Rules = append(settings.RateLimits.Rules, userSearchRateLimit)
		return app.Save(settings)
	}, func(app core.App) error {
		settings := app.Settings()
		settings.RateLimits.Rules = slices.DeleteFunc(settings.RateLimits.Rules, func(r core.RateLimitRule) bool {
			return r.Label == userSearchRateLimit.Label
		})
		return app.Save(settings)
	})
}
