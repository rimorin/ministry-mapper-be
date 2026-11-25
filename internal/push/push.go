// Package push sends web push notifications to the phones an account turned
// them on for, and keeps the list of those phones.
package push

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

const (
	Collection = "push_subscriptions"
	// Keeps a stale list of phones from fanning one notice out without bound.
	maxPerAccount = 10
	maxTTL        = 28 * 24 * 60 * 60
)

// The push services of the browsers in use. A subscription is an address the
// server will post to, so it is only accepted on one of these hosts.
var services = []string{
	"fcm.googleapis.com",
	"android.googleapis.com",
	"push.services.mozilla.com",
	"push.apple.com",
	"notify.windows.com",
}

var ErrInvalid = errors.New("invalid push subscription")

var client = &http.Client{Timeout: 15 * time.Second}

// Message is a notification in the declarative format: Safari and Firefox show
// it themselves, and Chrome hands it to the service worker.
type Message struct {
	Title string
	Body  string
	URL   string
	// One per link, so a later notice replaces an earlier one.
	Tag     string
	Expires time.Time
}

// appURL is the app's address, sent as the VAPID contact. Apple refuses a
// token whose contact is not an https: or mailto: URL.
func appURL() string { return strings.TrimRight(os.Getenv("PB_APP_URL"), "/") }

func (m Message) payload() ([]byte, error) {
	notification := map[string]any{"title": m.Title, "navigate": m.URL, "lang": "en"}
	if m.Body != "" {
		notification["body"] = m.Body
	}
	if m.Tag != "" {
		notification["tag"] = m.Tag
	}
	return json.Marshal(map[string]any{"web_push": 8030, "notification": notification})
}

func ttl(expires time.Time) int {
	seconds := int(time.Until(expires).Seconds())
	return max(60, min(seconds, maxTTL))
}

// Send delivers m to each phone the account subscribed. A phone its push
// service no longer knows is removed.
func Send(app core.App, userID string, m Message) {
	key, err := signingKey()
	if err != nil {
		return
	}
	records, err := app.FindRecordsByFilter(Collection, "user = {:user}", "", 0, 0, dbx.Params{"user": userID})
	if err != nil || len(records) == 0 {
		return
	}
	payload, err := m.payload()
	if err != nil {
		log.Printf("push: %v", err)
		return
	}
	for _, record := range records {
		resp, err := post(delivery{
			endpoint: record.GetString("endpoint"),
			p256dh:   record.GetString("p256dh"),
			auth:     record.GetString("auth"),
			topic:    m.Tag,
			ttl:      ttl(m.Expires),
		}, payload, key)
		if err != nil {
			log.Printf("push: send to %s failed: %v", userID, err)
			continue
		}
		resp.Body.Close()
		switch {
		case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
			if err := app.Delete(record); err != nil {
				log.Printf("push: cannot remove a lapsed phone: %v", err)
			}
		case resp.StatusCode >= 400:
			log.Printf("push: send to %s refused with %d", userID, resp.StatusCode)
		}
	}
}

// Save records a phone for the account. A phone already known moves to it,
// which is what happens when someone else signs in on a shared phone. The
// lookup and the write share a transaction, so two saves of a new phone
// cannot both insert it.
func Save(app core.App, userID, endpoint, p256dh, auth string) error {
	p256dh, auth = strings.TrimRight(p256dh, "="), strings.TrimRight(auth, "=")
	if !validEndpoint(endpoint) || !validKey(p256dh, 65) || !validKey(auth, 16) {
		return ErrInvalid
	}
	return app.RunInTransaction(func(txApp core.App) error {
		record, err := txApp.FindFirstRecordByData(Collection, "endpoint", endpoint)
		if err != nil {
			collection, err := txApp.FindCollectionByNameOrId(Collection)
			if err != nil {
				return err
			}
			record = core.NewRecord(collection)
			record.Set("endpoint", endpoint)
		}
		record.Set("user", userID)
		record.Set("p256dh", p256dh)
		record.Set("auth", auth)
		if err := txApp.Save(record); err != nil {
			return err
		}
		return trim(txApp, userID)
	})
}

// Remove forgets a phone, if it belongs to the account.
func Remove(app core.App, userID, endpoint string) error {
	record, err := app.FindFirstRecordByFilter(Collection, "endpoint = {:endpoint} && user = {:user}",
		dbx.Params{"endpoint": endpoint, "user": userID})
	if err != nil {
		return nil
	}
	return app.Delete(record)
}

func trim(app core.App, userID string) error {
	records, err := app.FindRecordsByFilter(Collection, "user = {:user}", "-updated", 0, 0, dbx.Params{"user": userID})
	if err != nil {
		return err
	}
	for _, record := range records[min(len(records), maxPerAccount):] {
		if err := app.Delete(record); err != nil {
			return err
		}
	}
	return nil
}

func validEndpoint(endpoint string) bool {
	if len(endpoint) > 1000 {
		return false
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, service := range services {
		if host == service || strings.HasSuffix(host, "."+service) {
			return true
		}
	}
	return false
}

func validKey(key string, size int) bool {
	decoded, err := base64.RawURLEncoding.DecodeString(key)
	return err == nil && len(decoded) == size
}
