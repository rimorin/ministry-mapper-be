package main

import (
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"ministry-mapper/internal/appenv"
	"ministry-mapper/internal/commands"
	"ministry-mapper/internal/handlers"
	"ministry-mapper/internal/jobs"
	"ministry-mapper/internal/middleware"
	"ministry-mapper/internal/setup"
	_ "ministry-mapper/migrations"

	"ganigeorgiev.com/pocketbase/pocketbase"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/plugins/migratecmd"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/osutils"
	"github.com/getsentry/sentry-go"
)

func main() {
	buildVersion := os.Getenv("SOURCE_COMMIT")
	if buildVersion == "" {
		buildVersion = "development-build"
	}
	log.Printf("Starting Ministry Mapper build %s\n", buildVersion)
	if os.Getenv("APP_ENV") == "" {
		log.Printf("APP_ENV is not set: running as %s", appenv.Name())
	} else {
		log.Printf("Environment: %s", appenv.Name())
	}

	initSentry(buildVersion)
	defer sentry.Flush(2 * time.Second)

	app := pocketbase.NewWithConfig(pocketbase.Config{
		// What pocketbase.New() sets.
		DefaultDev: osutils.IsProbablyGoRun(),
		DBConnect:  setup.DBConnect,
	})

	handlers.RegisterAuthHooks(app)
	setup.RegisterRoutes(app)
	setup.RegisterDomainHooks(app)
	jobs.ConfigureScheduler(app)
	registerSentryLogForwarding(app)

	app.RootCmd.AddCommand(commands.NewFixSequences(app))
	app.RootCmd.AddCommand(commands.NewVAPIDKeys())

	isGoRun := strings.HasPrefix(os.Args[0], os.TempDir())
	migratecmd.MustRegister(app, app.RootCmd, migratecmd.Config{
		Automigrate: isGoRun,
	})

	if err := app.Start(); err != nil {
		log.Fatal(err)
	}
}

func initSentry(buildVersion string) {
	sentryEnv := appenv.Name()

	opts := sentry.ClientOptions{
		Dsn:              os.Getenv("SENTRY_DSN"),
		Environment:      sentryEnv,
		Release:          buildVersion,
		AttachStacktrace: true,
		SampleRate:       1.0,
	}

	switch sentryEnv {
	case "production":
		opts.TracesSampleRate = 0.2
	case "staging":
		opts.TracesSampleRate = 0.5
	default:
		opts.Debug = true
	}

	if err := sentry.Init(opts); err != nil {
		log.Fatalf("sentry.Init: %s", err)
	}
}

func registerSentryLogForwarding(app core.App) {
	app.OnModelCreate(core.LogsTableName).BindFunc(func(e *core.ModelEvent) error {
		l := e.Model.(*core.Log)

		var entry sentry.LogEntry
		switch l.Level {
		case -4:
			entry = sentry.NewLogger(e.App.Context()).Error()
		case -3:
			entry = sentry.NewLogger(e.App.Context()).Warn()
		case -1:
			entry = sentry.NewLogger(e.App.Context()).Debug()
		default:
			entry = sentry.NewLogger(e.App.Context()).Info()
		}

		entry = entry.WithCtx(e.App.Context()).
			String("id", l.Id).
			Int("level", l.Level).
			String("created", l.Created.Time().Format(time.RFC3339))

		for key, value := range l.Data {
			text := fmt.Sprint(value)
			switch key {
			case "url", "referer":
				text = middleware.ScrubURL(text)
			case "userIP", "remoteIP":
				continue
			}
			entry = entry.String("data_"+key, middleware.ScrubEmails(text))
		}

		message := l.Message
		if l.Data["type"] == "request" {
			message = middleware.ScrubURL(message)
		}
		entry.Emit(middleware.ScrubEmails(message))
		return e.Next()
	})
}
