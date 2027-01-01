package migrations

import (
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// Each of these sends an email or makes an account, and none falls under the
// "*:auth" label. Counted per address, which everyone on one Wi-Fi shares.
// Applies where PB_ENABLE_RATE_LIMITING is on.
var signInRateLimits = []core.RateLimitRule{
	{Label: "*:requestOTP", MaxRequests: 20, Duration: 600},
	{Label: "*:requestPasswordReset", MaxRequests: 20, Duration: 600},
	{Label: "*:requestVerification", MaxRequests: 20, Duration: 600},
	{Label: "*:requestEmailChange", MaxRequests: 20, Duration: 600},
	{Label: "users:create", MaxRequests: 10, Duration: 600},
}

func init() {
	m.Register(func(app core.App) error {
		settings := app.Settings()
		for _, rule := range signInRateLimits {
			if !slices.ContainsFunc(settings.RateLimits.Rules, func(r core.RateLimitRule) bool { return r.Label == rule.Label }) {
				settings.RateLimits.Rules = append(settings.RateLimits.Rules, rule)
			}
		}
		if err := app.Save(settings); err != nil {
			return err
		}
		return setSuperuserCodeLength(app, 8)
	}, func(app core.App) error {
		settings := app.Settings()
		settings.RateLimits.Rules = slices.DeleteFunc(settings.RateLimits.Rules, func(r core.RateLimitRule) bool {
			return slices.ContainsFunc(signInRateLimits, func(s core.RateLimitRule) bool { return s.Label == r.Label })
		})
		if err := app.Save(settings); err != nil {
			return err
		}
		return setSuperuserCodeLength(app, 4)
	})
}

func setSuperuserCodeLength(app core.App, length int) error {
	superusers, err := app.FindCollectionByNameOrId(core.CollectionNameSuperusers)
	if err != nil {
		return err
	}
	superusers.OTP.Length = length
	return app.Save(superusers)
}
