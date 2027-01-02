package migrations

import (
	"os"
	"strconv"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		settings := app.Settings()

		// Get app name and URL from environment variables
		appName := os.Getenv("PB_APP_NAME")
		if appName == "" {
			appName = "Ministry Mapper" // fallback value
		}

		appURL := os.Getenv("PB_APP_URL")
		if appURL == "" {
			appURL = "https://frontend-ministry-mapper-page.com" // fallback value
		}

		// Get SMTP settings from environment variables
		smtpHost := os.Getenv("PB_SMTP_HOST")
		if smtpHost == "" {
			smtpHost = "smtp.gmail.com" // fallback value
		}

		smtpPortStr := os.Getenv("PB_SMTP_PORT")
		smtpPort, err := strconv.Atoi(smtpPortStr)
		if err != nil {
			smtpPort = 587 // fallback value
		}

		smtpUsername := os.Getenv("PB_SMTP_USERNAME")
		if smtpUsername == "" {
			smtpUsername = "smtp_account@mailprovider.com" // fallback value
		}

		smtpPassword := os.Getenv("PB_SMTP_PASSWORD")
		if smtpPassword == "" {
			smtpPassword = "defaultpassword" // fallback value
		}

		smtpSenderAddress := os.Getenv("PB_SMTP_SENDER_ADDRESS")
		if smtpSenderAddress == "" {
			smtpSenderAddress = "support@ministry-mapper.com"
		}

		smtpSenderName := os.Getenv("PB_SMTP_SENDER_NAME")
		if smtpSenderName == "" {
			smtpSenderName = "MM Support"
		}

		hideControls := os.Getenv("PB_HIDE_CONTROLS")
		hideControlsBool := false
		if hideControls != "" {
			hideControlsBool, _ = strconv.ParseBool(hideControls)
		}

		rateLimitingEnabled := os.Getenv("PB_ENABLE_RATE_LIMITING")
		rateLimitingEnabledBool := false
		if rateLimitingEnabled != "" {
			rateLimitingEnabledBool, _ = strconv.ParseBool(rateLimitingEnabled)
		}

		settings.Meta.AppName = appName
		settings.Meta.AppURL = appURL
		settings.Meta.SenderAddress = smtpSenderAddress
		settings.Meta.SenderName = smtpSenderName
		settings.SMTP.Enabled = true
		settings.SMTP.Host = smtpHost
		settings.SMTP.Port = smtpPort
		settings.SMTP.Username = smtpUsername
		settings.SMTP.Password = smtpPassword
		settings.Meta.HideControls = hideControlsBool
		settings.Batch.Enabled = true
		settings.Batch.MaxRequests = 10
		settings.Batch.Timeout = 3
		settings.Batch.MaxBodySize = 1048576
		settings.RateLimits.Enabled = rateLimitingEnabledBool
		// Define default rate limit rules
		settings.RateLimits.Rules = []core.RateLimitRule{
			{
				Label:       "*:create",
				MaxRequests: 20,
				Duration:    5,
			},
			{
				Label:       "*:auth",
				MaxRequests: 3,
				Duration:    5,
			},
			{
				Label:       "/territory/",
				MaxRequests: 20,
				Duration:    5,
			},
			{
				Label:       "/options/",
				MaxRequests: 10,
				Duration:    5,
			},
			{
				Label:       "/api/",
				MaxRequests: 100,
				Duration:    5,
			},
			{
				Label:       "/map/",
				MaxRequests: 20,
				Duration:    5,
			},
			// Each question costs model calls. Ratings and history get their own
			// allowance, as an exact label wins over the prefix.
			{Label: "/assistant/", MaxRequests: 10, Duration: 60},
			{Label: "/assistant/feedback", MaxRequests: 60, Duration: 60},
			{Label: "/assistant/history", MaxRequests: 60, Duration: 60},
			// Each of these sends an email or makes an account, and none falls
			// under "*:auth". Counted per address, which everyone on one Wi-Fi
			// shares.
			{Label: "*:requestOTP", MaxRequests: 20, Duration: 600},
			{Label: "*:requestPasswordReset", MaxRequests: 20, Duration: 600},
			{Label: "*:requestVerification", MaxRequests: 20, Duration: 600},
			{Label: "*:requestEmailChange", MaxRequests: 20, Duration: 600},
			{Label: "users:create", MaxRequests: 10, Duration: 600},
			{Label: "/push/", MaxRequests: 20, Duration: 60},
			// Far above anyone typing, far below working through the directory.
			{Label: "/user/search", MaxRequests: 60, Duration: 60},
			// Far above an administrator inviting by hand.
			{Label: "/user/invite", MaxRequests: 20, Duration: 3600},
		}

		return app.Save(settings)
	}, nil)
}
