package migrations

import (
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// An administrator sending invitations by hand stays far below this; a script
// mailing strangers does not. Applies where PB_ENABLE_RATE_LIMITING is on.
var userInviteRateLimit = core.RateLimitRule{Label: "/user/invite", MaxRequests: 20, Duration: 3600}

func init() {
	m.Register(func(app core.App) error {
		// When the role was given by invitation: it lapses if the account has
		// still never signed in 14 days later.
		if err := addFieldsIfMissing(app, "roles", &core.DateField{Name: "invited"}); err != nil {
			return err
		}
		users, err := app.FindCollectionByNameOrId("users")
		if err != nil {
			return nil
		}
		// An invited account has no password its owner knows, so the emailed
		// code has to sign it in alone: only a password now asks for the code
		// as a second step. The code is then the whole proof, so it grows from
		// 4 digits to 6, and lasts long enough to fetch from a mail app.
		users.MFA.Rule = "@request.context = 'password'"
		users.OTP.Length = 6
		users.OTP.Duration = 600
		if err := app.Save(users); err != nil {
			return err
		}
		settings := app.Settings()
		if slices.ContainsFunc(settings.RateLimits.Rules, func(r core.RateLimitRule) bool { return r.Label == userInviteRateLimit.Label }) {
			return nil
		}
		settings.RateLimits.Rules = append(settings.RateLimits.Rules, userInviteRateLimit)
		return app.Save(settings)
	}, func(app core.App) error {
		settings := app.Settings()
		settings.RateLimits.Rules = slices.DeleteFunc(settings.RateLimits.Rules, func(r core.RateLimitRule) bool {
			return r.Label == userInviteRateLimit.Label
		})
		if err := app.Save(settings); err != nil {
			return err
		}
		if users, err := app.FindCollectionByNameOrId("users"); err == nil {
			users.MFA.Rule = "@request.context != 'oauth2'"
			users.OTP.Length = 4
			users.OTP.Duration = 180
			if err := app.Save(users); err != nil {
				return err
			}
		}
		roles, err := app.FindCollectionByNameOrId("roles")
		if err != nil {
			return nil
		}
		roles.Fields.RemoveByName("invited")
		return app.Save(roles)
	})
}
