//go:build testdata

package push

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
)

const user = "testuseralpha04"

func setup(t *testing.T) *tests.TestApp {
	t.Helper()
	app, err := tests.NewTestApp("../../test_pb_data")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Cleanup)
	private, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("VAPID_PRIVATE_KEY", private)
	t.Setenv("PB_APP_URL", "https://app.example.test")
	return app
}

func phoneKeys(t *testing.T) (string, string) {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	secret := make([]byte, 16)
	if _, err := rand.Read(secret); err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		base64.RawURLEncoding.EncodeToString(secret)
}

func count(t *testing.T, app core.App, userID string) int {
	t.Helper()
	records, err := app.FindRecordsByFilter(subscriptions, "user = {:user}", "", 0, 0, map[string]any{"user": userID})
	if err != nil {
		t.Fatal(err)
	}
	return len(records)
}

func TestSaveMovesAPhoneToWhoeverSignsInOnIt(t *testing.T) {
	app := setup(t)
	p256dh, auth := phoneKeys(t)
	endpoint := "https://web.push.apple.com/phone-1"

	if err := Save(app, user, endpoint, p256dh, auth); err != nil {
		t.Fatal(err)
	}
	if err := Save(app, "testuseralpha03", endpoint, p256dh, auth); err != nil {
		t.Fatal(err)
	}

	if got := count(t, app, user); got != 0 {
		t.Errorf("the first account still has %d phones", got)
	}
	if got := count(t, app, "testuseralpha03"); got != 1 {
		t.Errorf("the second account has %d phones, want 1", got)
	}
}

func TestSaveRefusesAnAddressOutsideThePushServices(t *testing.T) {
	app := setup(t)
	p256dh, auth := phoneKeys(t)

	if err := Save(app, user, "https://localhost/push", p256dh, auth); err != ErrInvalid {
		t.Fatalf("err = %v, want ErrInvalid", err)
	}
}

func TestSaveKeepsTheNewestPhonesOnly(t *testing.T) {
	app := setup(t)
	p256dh, auth := phoneKeys(t)
	for i := range maxPerAccount + 2 {
		if err := Save(app, user, "https://web.push.apple.com/phone-"+string(rune('a'+i)), p256dh, auth); err != nil {
			t.Fatal(err)
		}
	}
	if got := count(t, app, user); got != maxPerAccount {
		t.Errorf("account has %d phones, want %d", got, maxPerAccount)
	}
}

func TestSaveStoresKeysWithoutPadding(t *testing.T) {
	app := setup(t)
	p256dh, auth := phoneKeys(t)
	endpoint := "https://web.push.apple.com/phone-1"

	if err := Save(app, user, endpoint, p256dh+"=", auth+"=="); err != nil {
		t.Fatal(err)
	}
	record, err := app.FindFirstRecordByData(subscriptions, "endpoint", endpoint)
	if err != nil {
		t.Fatal(err)
	}
	if record.GetString("p256dh") != p256dh || record.GetString("auth") != auth {
		t.Errorf("stored p256dh = %q, auth = %q", record.GetString("p256dh"), record.GetString("auth"))
	}
}

func TestSaveKeepsAPhoneMovedFromAnotherAccount(t *testing.T) {
	app := setup(t)
	p256dh, auth := phoneKeys(t)
	shared := "https://web.push.apple.com/shared"
	if err := Save(app, "testuseralpha03", shared, p256dh, auth); err != nil {
		t.Fatal(err)
	}
	for i := range maxPerAccount {
		if err := Save(app, user, "https://web.push.apple.com/phone-"+string(rune('a'+i)), p256dh, auth); err != nil {
			t.Fatal(err)
		}
	}

	if err := Save(app, user, shared, p256dh, auth); err != nil {
		t.Fatal(err)
	}
	if _, err := app.FindFirstRecordByFilter(subscriptions, "endpoint = {:e} && user = {:u}",
		map[string]any{"e": shared, "u": user}); err != nil {
		t.Errorf("the phone just moved to the account was trimmed: %v", err)
	}
}

func TestRemoveOnlyForgetsTheAccountsOwnPhone(t *testing.T) {
	app := setup(t)
	p256dh, auth := phoneKeys(t)
	endpoint := "https://web.push.apple.com/phone-1"
	if err := Save(app, user, endpoint, p256dh, auth); err != nil {
		t.Fatal(err)
	}

	if err := Remove(app, "testuseralpha03", endpoint); err != nil {
		t.Fatal(err)
	}
	if got := count(t, app, user); got != 1 {
		t.Fatalf("another account removed the phone")
	}
	if err := Remove(app, user, endpoint); err != nil {
		t.Fatal(err)
	}
	if got := count(t, app, user); got != 0 {
		t.Errorf("the phone was not removed")
	}
}

// insert stores a phone at a test address, which Save would refuse.
func insert(t *testing.T, app core.App, endpoint string) {
	t.Helper()
	collection, err := app.FindCollectionByNameOrId(subscriptions)
	if err != nil {
		t.Fatal(err)
	}
	p256dh, auth := phoneKeys(t)
	record := core.NewRecord(collection)
	record.Set("user", user)
	record.Set("endpoint", endpoint)
	record.Set("p256dh", p256dh)
	record.Set("auth", auth)
	if err := app.Save(record); err != nil {
		t.Fatal(err)
	}
}

func TestSendDeliversAndForgetsLapsedPhones(t *testing.T) {
	app := setup(t)
	var seen []http.Header
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Clone())
		if r.URL.Path == "/gone" {
			w.WriteHeader(http.StatusGone)
			return
		}
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(service.Close)
	original := client
	client = service.Client()
	t.Cleanup(func() { client = original })

	insert(t, app, service.URL+"/live")
	insert(t, app, service.URL+"/gone")

	Send(app, user, Message{
		Title:   "You were given a map",
		URL:     "https://app.example.test/map/abc123def456ghi",
		Tag:     "abc123def456ghi",
		Expires: time.Now().Add(2 * time.Hour),
	})

	if len(seen) != 2 {
		t.Fatalf("push service saw %d requests, want 2", len(seen))
	}
	for _, header := range seen {
		if header.Get("Urgency") != "high" || header.Get("Topic") != "" || header.Get("TTL") == "" {
			t.Errorf("headers = %v", header)
		}
		if !strings.HasPrefix(header.Get("Authorization"), "vapid t=") || header.Get("Content-Encoding") != "aes128gcm" {
			t.Errorf("not signed or encrypted: %v", header)
		}
	}
	if got := count(t, app, user); got != 1 {
		t.Errorf("account has %d phones after a lapsed one, want 1", got)
	}
}

func TestSendRetriesOnlyWhenTheServiceIsBusy(t *testing.T) {
	original, originalWait := client, retryWait
	t.Cleanup(func() { client, retryWait = original, originalWait })
	retryWait = time.Millisecond

	for status, want := range map[int]int{
		http.StatusServiceUnavailable: 2,
		http.StatusTooManyRequests:    2,
		http.StatusBadRequest:         1,
	} {
		app := setup(t)
		requests := 0
		service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			requests++
			w.WriteHeader(status)
		}))
		t.Cleanup(service.Close)
		client = service.Client()
		insert(t, app, service.URL+"/live")

		Send(app, user, Message{Title: "x", URL: "https://app.example.test/map/x"})

		if requests != want {
			t.Errorf("a %d got %d requests, want %d", status, requests, want)
		}
		if got := count(t, app, user); got != 1 {
			t.Errorf("a %d left %d phones, want 1", status, got)
		}
	}
}

type failingTransport struct {
	calls *int
	err   error
}

func (f failingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	*f.calls++
	return nil, f.err
}

func TestSendRetriesOnlyANetworkFailure(t *testing.T) {
	original, originalWait := client, retryWait
	t.Cleanup(func() { client, retryWait = original, originalWait })
	retryWait = time.Millisecond
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	const endpoint = "https://web.push.apple.com/secret-phone"

	for name, c := range map[string]struct {
		err     error
		badKeys bool
		want    int
	}{
		"no answer":       {err: &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}, want: 2},
		"bad certificate": {err: errors.New("x509: certificate signed by unknown authority"), want: 1},
		"broken phone":    {badKeys: true, want: 0},
	} {
		app := setup(t)
		calls := 0
		client = &http.Client{Transport: failingTransport{&calls, c.err}}
		insert(t, app, endpoint)
		if c.badKeys {
			record, err := app.FindFirstRecordByData(subscriptions, "endpoint", endpoint)
			if err != nil {
				t.Fatal(err)
			}
			record.Set("p256dh", "not-a-key")
			if err := app.Save(record); err != nil {
				t.Fatal(err)
			}
		}
		logs.Reset()

		Send(app, user, Message{Title: "x", URL: "https://app.example.test/map/x"})

		if calls != c.want {
			t.Errorf("%s: %d requests, want %d", name, calls, c.want)
		}
		if strings.Contains(logs.String(), "secret-phone") {
			t.Errorf("%s: the log names the phone: %s", name, logs.String())
		}
	}
}

func TestSendDoesNothingWhenNotSetUp(t *testing.T) {
	app := setup(t)
	t.Setenv("VAPID_PRIVATE_KEY", "")
	requests := 0
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(service.Close)
	insert(t, app, service.URL+"/live")

	Send(app, user, Message{Title: "x", URL: "https://app.example.test/map/x"})

	if requests != 0 {
		t.Errorf("sent %d requests without keys", requests)
	}
}
