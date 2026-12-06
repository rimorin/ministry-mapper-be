//go:build testdata

package jobs

import (
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/tests"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/subscriptions"
)

func TestPingRealtimeClients_ReachesEveryClient(t *testing.T) {
	app, err := tests.NewTestApp("../../test_pb_data")
	if err != nil {
		t.Fatal(err)
	}
	defer app.Cleanup()

	clients := []*subscriptions.DefaultClient{subscriptions.NewDefaultClient(), subscriptions.NewDefaultClient()}
	for _, client := range clients {
		app.SubscriptionsBroker().Register(client)
	}

	pingRealtimeClients(app)

	for i, client := range clients {
		select {
		case msg := <-client.Channel():
			if msg.Name != "ping" {
				t.Fatalf("client %d got %q, want ping", i, msg.Name)
			}
		case <-time.After(time.Second):
			t.Fatalf("client %d got no ping", i)
		}
	}
}
