package jobs

import (
	"log"
	"ministry-mapper/internal/middleware"
	"os"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/launchdarkly/go-sdk-common/v3/ldcontext"
	ld "github.com/launchdarkly/go-server-sdk/v7"
)

// sharedLDClient and sharedLDContext are initialised once in ConfigureScheduler
// and reused by IsAISummaryEnabled for the messages email.
var (
	ldInitOnce      sync.Once
	sharedLDClient  *ld.LDClient
	sharedLDContext ldcontext.Context
)

// IsAISummaryEnabled returns true if the enable-report-ai-summary LaunchDarkly
// flag is on. Falls back to false if the LD client was not yet initialised.
func IsAISummaryEnabled() bool {
	ldInitOnce.Do(func() {}) // synchronise with ConfigureScheduler's writes
	if sharedLDClient == nil {
		return false
	}
	enabled, _ := sharedLDClient.BoolVariation("enable-report-ai-summary", sharedLDContext, false)
	return enabled
}

// IsAssistantEnabled reports whether the enable-admin-assistant flag is on for
// a user in a congregation, evaluated as the frontend evaluates it.
func IsAssistantEnabled(app core.App, userID, congregationID string) bool {
	ldInitOnce.Do(func() {}) // synchronise with ConfigureScheduler's writes
	if sharedLDClient == nil {
		return os.Getenv("ASSISTANT_ENABLED") == "true"
	}
	enabled, _ := sharedLDClient.BoolVariation("enable-admin-assistant", flagContext(app, userID, congregationID), false)
	return enabled
}

// ConfigureScheduler initializes and starts the application's background tasks
// using a cron-based scheduler. It sets up periodic tasks for territory management
// and message processing.
func ConfigureScheduler(app core.App) {
	var ldClient *ld.LDClient
	if key := os.Getenv("LAUNCHDARKLY_SDK_KEY"); key != "" {
		var err error
		ldClient, err = ld.MakeClient(key, 5*time.Second)
		if err != nil {
			log.Printf("LaunchDarkly client initialisation error: %v", err)
		}
	}
	universalContext := ldcontext.NewWithKind("environment", os.Getenv("LAUNCHDARKLY_CONTEXT_KEY"))

	ldInitOnce.Do(func() {
		sharedLDClient = ldClient
		sharedLDContext = universalContext
	})

	if ldClient != nil {
		app.OnTerminate().BindFunc(func(e *core.TerminateEvent) error {
			ldClient.Close()
			return e.Next()
		})
	}

	scheduler := app.Cron()

	addTask := func(name, schedule, flagKey string, task func() error) {
		scheduler.MustAdd(name, schedule, func() {
			// When LD is not configured, default all feature flags to enabled.
			enabled := true
			if ldClient != nil {
				enabled, _ = ldClient.BoolVariation(flagKey, universalContext, true)
			}
			if enabled {
				middleware.WithJobRecovery(name, task)
			}
		})
	}

	// Schedules are staggered so no two jobs fire at the same minute, and
	// daily/monthly jobs run at 18:00–20:15 UTC (02:00–04:15 SGT), clear of the
	// weekend 08:00–12:00 SGT peak field-service window.

	// Every 5 min: assignments expire and maps need freeing in real time.
	addTask("cleanUpAssignments", "1,6,11,16,21,26,31,36,41,46,51,56 * * * *", "enable-assignments-cleanup", func() error {
		return assignmentsCleanup(app)
	})

	// Every 30 min: publishers receive messages while actively working.
	addTask("processMessages", "8,38 * * * *", "enable-message-processing", func() error {
		return processMessages(app)
	})

	// Hourly: notes are not time-critical but should stay reasonably fresh.
	addTask("processNotes", "28 * * * *", "enable-note-processing", func() error {
		return ProcessNotes(app, 60)
	})

	// Monthly on the 1st — at 18:00 UTC (02:00 SGT), deep off-peak.
	// Heavy job: reads all congregation data, builds Excel workbook, sends email
	// to all administrators.
	addTask("generateMonthlyReport", "0 18 1 * *", "enable-monthly-report", func() error {
		GenerateMonthlyReport(app)
		return nil
	})

	// Daily — at 18:00 UTC (02:00 SGT), deep off-peak.
	// Warns and disables users with no role assignment.
	addTask("processUnprovisionedUsers", "0 18 * * *", "enable-unprovisioned-user-processing", func() error {
		return processUnprovisionedUsers(app)
	})

	// Daily — at 18:30 UTC (02:30 SGT), 30 min after processUnprovisionedUsers.
	// Warns and disables inactive users.
	addTask("processInactiveUsers", "30 18 * * *", "enable-inactive-user-processing", func() error {
		return processInactiveUsers(app)
	})

	// Daily — at 18:45 UTC (02:45 SGT).
	// Ends invitations nobody signed in to accept.
	addTask("expireInvites", "45 18 * * *", "enable-invite-expiry", func() error {
		return expireInvites(app, time.Now())
	})

	// Daily — at 19:00 UTC (03:00 SGT).
	// Digest email per congregation listing addresses added via the app
	// (source = "app") in the past 24 hours.
	addTask("processNewAddresses", "0 19 * * *", "enable-new-addresses-notification", func() error {
		return ProcessNewAddresses(app, time.Now().UTC().Add(-24*time.Hour))
	})

	// Daily — at 19:30 UTC (03:30 SGT).
	// Deletes assistant questions past their retention period.
	addTask("cleanUpAssistantQuestions", "30 19 * * *", "enable-assistant-cleanup", func() error {
		return cleanUpAssistantQuestions(app, time.Now())
	})

	// Daily — at 19:45 UTC (03:45 SGT).
	// Deletes audit_log rows older than a year.
	addTask("cleanUpAuditLog", "45 19 * * *", "enable-audit-cleanup", func() error {
		return cleanUpAuditLog(app, time.Now())
	})

	// Daily — at 20:15 UTC (04:15 SGT), clear of PocketBase's 00:00 UTC WAL
	// checkpoint. Reads the whole database to catch damage.
	addTask("checkDatabaseIntegrity", "15 20 * * *", "enable-db-integrity-check", func() error {
		return checkDatabaseIntegrity(app)
	})

	// Every minute, the shortest cron step, so it shares a minute with every
	// other job; it only writes a few bytes to each open connection.
	addTask("pingRealtimeClients", "* * * * *", "enable-realtime-ping", func() error {
		pingRealtimeClients(app)
		return nil
	})

	scheduler.Start()
}
