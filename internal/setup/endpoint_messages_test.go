//go:build testdata

package setup

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/subscriptions"
)

func TestMessageInbox(t *testing.T) {
	as := func(email string) map[string]string {
		token, err := generateToken(email)
		if err != nil {
			t.Fatal(err)
		}
		return map[string]string{"Authorization": token, "Content-Type": "application/json"}
	}
	body := func(congregation string) *strings.Reader {
		return strings.NewReader(`{"congregation":"` + congregation + `"}`)
	}
	scenarios := []tests.ApiScenario{
		{
			Name:           "an administrator gets the maps with unread messages from publishers and conductors",
			Method:         http.MethodPost,
			URL:            "/messages/inbox",
			Body:           body("testcongalpha01"),
			Headers:        as("admin@alpha.test"),
			TestAppFactory: setupTestApp,
			ExpectedStatus: 200,
			ExpectedContent: []string{
				`"map":"testmapalpha01a"`,
				`"map_name":"Blk 100A"`,
				`"unread":1,"message":"Seed test message","created_by":"Test Publisher"`,
			},
			NotExpectedContent: []string{"admin notice", "testmapalphempt1"},
		},
		{
			Name:           "a read message leaves the inbox",
			Method:         http.MethodPost,
			URL:            "/messages/inbox",
			Body:           body("testcongalpha01"),
			Headers:        as("admin@alpha.test"),
			TestAppFactory: setupTestApp,
			BeforeTestFunc: func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
				if _, err := app.DB().NewQuery("UPDATE messages SET read = TRUE").Execute(); err != nil {
					t.Fatal(err)
				}
			},
			ExpectedStatus:  200,
			ExpectedContent: []string{`"threads":[]`},
		},
		{
			Name:            "a conductor is refused",
			Method:          http.MethodPost,
			URL:             "/messages/inbox",
			Body:            body("testcongalpha01"),
			Headers:         as("conductor@alpha.test"),
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"`},
		},
		{
			Name:            "another congregation's administrator is refused",
			Method:          http.MethodPost,
			URL:             "/messages/inbox",
			Body:            body("testcongalpha01"),
			Headers:         as("admin@beta.test"),
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"`},
		},
		{
			Name:            "a congregation is required",
			Method:          http.MethodPost,
			URL:             "/messages/inbox",
			Body:            strings.NewReader(`{}`),
			Headers:         as("admin@alpha.test"),
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"`},
		},
	}
	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestMessageInboxNudge(t *testing.T) {
	token, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	// What each administrator's open inbox is told.
	var alpha, beta atomic.Int32
	listen := func(t testing.TB, app *tests.TestApp, email string, told *atomic.Int32) {
		t.Helper()
		auth, err := app.FindAuthRecordByEmail("users", email)
		if err != nil {
			t.Fatal(err)
		}
		client := subscriptions.NewDefaultClient()
		client.Set(apis.RealtimeClientAuthKey, auth)
		client.Subscribe("message-inbox/*")
		app.SubscriptionsBroker().Register(client)
		go func() {
			for range client.Channel() {
				told.Add(1)
			}
		}()
	}
	scenario := tests.ApiScenario{
		Name:   "reading a publisher's message tells only its congregation's administrators",
		Method: http.MethodPatch,
		URL:    "/api/collections/messages/records/testmsgalpha01a",
		Body:   strings.NewReader(`{"read":true}`),
		Headers: map[string]string{
			"Content-Type":  "application/json",
			"Authorization": token,
		},
		TestAppFactory: setupTestApp,
		BeforeTestFunc: func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
			listen(t, app, "admin@alpha.test", &alpha)
			listen(t, app, "admin@beta.test", &beta)
		},
		ExpectedStatus:  200,
		ExpectedContent: []string{`"read":true`},
		AfterTestFunc: func(t testing.TB, _ *tests.TestApp, _ *http.Response) {
			for wait := 0; alpha.Load() == 0 && wait < 100; wait++ {
				time.Sleep(10 * time.Millisecond)
			}
			// Each send runs on its own, so give a wrong one time to land.
			time.Sleep(50 * time.Millisecond)
			if alpha.Load() != 1 || beta.Load() != 0 {
				t.Errorf("told alpha %d times and beta %d, want 1 and 0", alpha.Load(), beta.Load())
			}
		},
	}
	scenario.Test(t)
}
