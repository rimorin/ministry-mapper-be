//go:build testdata

package setup

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
	"github.com/SherClockHolmes/webpush-go"
)

func TestPushRoutes(t *testing.T) {
	publisherToken, err := generateToken("publisher@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	readonlyToken, err := generateToken("readonly@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	private, public, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("VAPID_PUBLIC_KEY", public)
	t.Setenv("VAPID_PRIVATE_KEY", private)

	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	secret := make([]byte, 16)
	if _, err := rand.Read(secret); err != nil {
		t.Fatal(err)
	}
	subscription := func(endpoint string) *strings.Reader {
		raw, _ := json.Marshal(map[string]any{
			"endpoint": endpoint,
			"keys": map[string]string{
				"p256dh": base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
				"auth":   base64.RawURLEncoding.EncodeToString(secret),
			},
		})
		return strings.NewReader(string(raw))
	}
	headers := func(token string) map[string]string {
		return map[string]string{"Authorization": token, "Content-Type": "application/json"}
	}
	phone := "https://web.push.apple.com/phone-1"
	phonesOf := func(t testing.TB, app *tests.TestApp, userID string) int {
		t.Helper()
		records, err := app.FindRecordsByFilter("push_subscriptions", "user = {:user}", "", 0, 0, map[string]any{"user": userID})
		if err != nil {
			t.Fatal(err)
		}
		return len(records)
	}
	subscribed := func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
		collection, err := app.FindCollectionByNameOrId("push_subscriptions")
		if err != nil {
			t.Fatal(err)
		}
		record := core.NewRecord(collection)
		record.Set("user", "testuseralpha04")
		record.Set("endpoint", phone)
		record.Set("p256dh", base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()))
		record.Set("auth", base64.RawURLEncoding.EncodeToString(secret))
		if err := app.Save(record); err != nil {
			t.Fatal(err)
		}
	}

	scenarios := []tests.ApiScenario{
		{
			Name:            "the key is given to a signed-in account",
			Method:          http.MethodPost,
			URL:             "/push/key",
			Headers:         headers(publisherToken),
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"key":"` + public + `"`},
		},
		{
			Name:            "subscribing needs an account",
			Method:          http.MethodPost,
			URL:             "/push/subscribe",
			Body:            subscription(phone),
			Headers:         map[string]string{"Content-Type": "application/json"},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  401,
			ExpectedContent: []string{`"status":401`},
		},
		{
			Name:           "a phone is saved for the account",
			Method:         http.MethodPost,
			URL:            "/push/subscribe",
			Body:           subscription(phone),
			Headers:        headers(publisherToken),
			TestAppFactory: setupTestApp,
			ExpectedStatus: http.StatusNoContent,
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				if got := phonesOf(t, app, "testuseralpha04"); got != 1 {
					t.Errorf("account has %d phones, want 1", got)
				}
			},
		},
		{
			Name:            "an address outside the push services is refused",
			Method:          http.MethodPost,
			URL:             "/push/subscribe",
			Body:            subscription("https://localhost/push"),
			Headers:         headers(publisherToken),
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{"not supported"},
		},
		{
			Name:           "another account signing in on the phone takes it over",
			Method:         http.MethodPost,
			URL:            "/push/subscribe",
			Body:           subscription(phone),
			Headers:        headers(readonlyToken),
			TestAppFactory: setupTestApp,
			BeforeTestFunc: subscribed,
			ExpectedStatus: http.StatusNoContent,
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				if phonesOf(t, app, "testuseralpha04") != 0 || phonesOf(t, app, "testuseralpha03") != 1 {
					t.Error("the phone did not move to the account now signed in")
				}
			},
		},
		{
			Name:           "another account cannot remove someone's phone",
			Method:         http.MethodPost,
			URL:            "/push/unsubscribe",
			Body:           subscription(phone),
			Headers:        headers(readonlyToken),
			TestAppFactory: setupTestApp,
			BeforeTestFunc: subscribed,
			ExpectedStatus: http.StatusNoContent,
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				if got := phonesOf(t, app, "testuseralpha04"); got != 1 {
					t.Error("the phone was removed by another account")
				}
			},
		},
		{
			Name:           "the account removes its own phone",
			Method:         http.MethodPost,
			URL:            "/push/unsubscribe",
			Body:           subscription(phone),
			Headers:        headers(publisherToken),
			TestAppFactory: setupTestApp,
			BeforeTestFunc: subscribed,
			ExpectedStatus: http.StatusNoContent,
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				if got := phonesOf(t, app, "testuseralpha04"); got != 0 {
					t.Error("the phone was not removed")
				}
			},
		},
	}
	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestPushSubscribeRefusedWhenNotSetUp(t *testing.T) {
	token, err := generateToken("publisher@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("VAPID_PUBLIC_KEY", "")
	t.Setenv("VAPID_PRIVATE_KEY", "")
	(&tests.ApiScenario{
		Name:            "subscribing is refused where notifications are not set up",
		Method:          http.MethodPost,
		URL:             "/push/subscribe",
		Body:            strings.NewReader(`{"endpoint":"https://web.push.apple.com/x"}`),
		Headers:         map[string]string{"Authorization": token, "Content-Type": "application/json"},
		TestAppFactory:  setupTestApp,
		ExpectedStatus:  503,
		ExpectedContent: []string{"not set up"},
	}).Test(t)
}
