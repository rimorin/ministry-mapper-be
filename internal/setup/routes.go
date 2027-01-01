package setup

import (
	"os"
	"strings"

	"ministry-mapper/internal/handlers"
	"ministry-mapper/internal/jobs"
	"ministry-mapper/internal/middleware"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

func RegisterRoutes(app core.App) {
	app.OnServe().BindFunc(func(e *core.ServeEvent) error {
		allowOrigins := os.Getenv("PB_ALLOW_ORIGINS")
		if allowOrigins == "" {
			allowOrigins = "*"
		}
		// Without MaxAge browsers keep a preflight answer for 5 s, so a repeated
		// call pays an extra round trip. Browsers cap it at 10 min to 24 h.
		e.Router.Bind(apis.CORS(apis.CORSConfig{
			AllowOrigins: strings.Split(allowOrigins, ","),
			MaxAge:       7200,
		}))

		e.Router.BindFunc(handlers.ScopeListQuery(app))
		e.Router.BindFunc(handlers.LimitCodeTries())

		authRoute := func(path string, handler func(*core.RequestEvent) error) {
			e.Router.POST(path, middleware.WrapHandler(handler)).Bind(apis.RequireAuth())
		}

		// Custom endpoints: handle their own auth (support link-id for publishers)
		e.Router.POST("/link/map", middleware.WrapHandler(func(c *core.RequestEvent) error {
			return handlers.HandleGetLinkMap(c, app)
		}))
		e.Router.POST("/map/addresses", middleware.WrapHandler(func(c *core.RequestEvent) error {
			return handlers.HandleGetMapAddresses(c, app)
		}))
		e.Router.POST("/address/update", middleware.WrapHandler(func(c *core.RequestEvent) error {
			return handlers.HandleUpdateAddress(c, app)
		}))
		e.Router.POST("/address/add", middleware.WrapHandler(func(c *core.RequestEvent) error {
			return handlers.HandleCreateAddress(c, app)
		}))

		// Map operations
		authRoute("/map/codes", func(c *core.RequestEvent) error {
			return handlers.HandleGetMapCodes(c, app)
		})
		authRoute("/map/code/add", func(c *core.RequestEvent) error {
			return handlers.HandleMapAdd(c, app)
		})
		authRoute("/map/codes/update", func(c *core.RequestEvent) error {
			return handlers.HandleMapUpdateSequence(c, app)
		})
		authRoute("/map/code/delete", func(c *core.RequestEvent) error {
			return handlers.HandleMapDelete(c, app)
		})
		authRoute("/map/code/rename", func(c *core.RequestEvent) error {
			return handlers.HandleMapCodeRename(c, app)
		})
		authRoute("/map/floor/add", func(c *core.RequestEvent) error {
			return handlers.HandleMapFloor(c, app)
		})
		authRoute("/map/floor/remove", func(c *core.RequestEvent) error {
			return handlers.HandleRemoveMapFloor(c, app)
		})
		authRoute("/map/reset", func(c *core.RequestEvent) error {
			return handlers.HandleResetMap(c, app)
		})
		authRoute("/map/add", func(c *core.RequestEvent) error {
			return handlers.HandleNewMap(c, app)
		})
		authRoute("/map/territory/update", func(c *core.RequestEvent) error {
			return handlers.HandleMapTerritoryUpdate(c, app)
		})
		authRoute("/maps/sequence", func(c *core.RequestEvent) error {
			return handlers.HandleUpdateTerritoryMapSequence(c, app)
		})

		// Territory operations
		authRoute("/territory/reset", func(c *core.RequestEvent) error {
			return handlers.HandleResetTerritory(c, app)
		})
		authRoute("/territory/delete", func(c *core.RequestEvent) error {
			return handlers.HandleDeleteTerritory(c, app)
		})
		authRoute("/territory/link", func(c *core.RequestEvent) error {
			return handlers.HandleTerritoryQuicklink(c, app, jobs.NotifyAssignees)
		})

		// Links given to the caller's account
		authRoute("/assignments/mine", func(c *core.RequestEvent) error {
			return handlers.HandleGetMyAssignments(c, app)
		})

		// A congregation's maps by their latest message, for its administrators
		authRoute("/messages/inbox", func(c *core.RequestEvent) error {
			return handlers.HandleGetMessageInbox(c, app)
		})

		// Accounts an administrator may add to their congregation
		authRoute("/user/search", func(c *core.RequestEvent) error {
			return handlers.HandleUserSearch(c, app)
		})

		// Someone made a member by their email address, with or without an account
		authRoute("/user/invite", func(c *core.RequestEvent) error {
			return handlers.HandleUserInvite(c, app, jobs.SendInvitation)
		})

		authRoute("/push/key", handlers.HandlePushKey)
		authRoute("/push/subscribe", func(c *core.RequestEvent) error {
			return handlers.HandlePushSubscribe(c, app)
		})
		authRoute("/push/unsubscribe", func(c *core.RequestEvent) error {
			return handlers.HandlePushUnsubscribe(c, app)
		})

		// The accounts an open link is given to
		authRoute("/assignment/assignees", func(c *core.RequestEvent) error {
			return handlers.HandleUpdateAssignees(c, app, jobs.NotifyAssignees)
		})

		// Options
		authRoute("/options/update", func(c *core.RequestEvent) error {
			return handlers.HandleOptionUpdate(c, app)
		})

		// Reports
		authRoute("/report/generate", func(c *core.RequestEvent) error {
			return handlers.HandleGenerateReport(c, app, jobs.GenerateAndSendCongregationReportToUser)
		})

		// Admin assistant
		authRoute("/assistant/ask", func(c *core.RequestEvent) error {
			return handlers.HandleAssistantAsk(c, app, func(userID, congregationID string) bool {
				return jobs.IsAssistantEnabled(app, userID, congregationID)
			})
		})
		authRoute("/assistant/feedback", func(c *core.RequestEvent) error {
			return handlers.HandleAssistantFeedback(c, app)
		})
		authRoute("/assistant/history", func(c *core.RequestEvent) error {
			return handlers.HandleAssistantHistory(c, app)
		})

		// Apple's reply to a sign-in, posted by the person's browser: no session yet.
		e.Router.POST("/auth/apple/callback", middleware.WrapHandler(handlers.HandleAppleCallback))

		return e.Next()
	})
}
