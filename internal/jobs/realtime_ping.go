package jobs

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/subscriptions"
)

// pingRealtimeClients keeps open realtime connections from going quiet.
// PocketBase sends nothing between record events, and Cloudflare closes a
// stream that stays silent for 125 s, so each connection would drop and its
// page reload its data every two minutes. With the ping a connection lasts to
// PocketBase's 30-minute limit. Browsers ignore the event: nothing listens
// for "ping".
func pingRealtimeClients(app core.App) {
	ping := subscriptions.Message{Name: "ping"}
	for _, client := range app.SubscriptionsBroker().Clients() {
		// Send waits for the session to read it; the job should not.
		go client.Send(ping)
	}
}
