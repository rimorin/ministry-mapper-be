package push

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestPayloadIsDeclarative(t *testing.T) {
	t.Setenv("APP_ENV", "staging")
	raw, err := Message{
		Title: "You were given a map",
		Body:  "Blk 301",
		URL:   "https://app.example.test/map/abc",
		Tag:   "abc",
	}.payload()
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		WebPush      int               `json:"web_push"`
		Notification map[string]string `json:"notification"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.WebPush != 8030 {
		t.Errorf("web_push = %d, want 8030", got.WebPush)
	}
	want := map[string]string{
		"title":    "[STAGING] You were given a map",
		"body":     "Blk 301",
		"navigate": "https://app.example.test/map/abc",
		"tag":      "abc",
		"lang":     "en",
	}
	for key, value := range want {
		if got.Notification[key] != value {
			t.Errorf("notification.%s = %q, want %q", key, got.Notification[key], value)
		}
	}
}

func TestTTLFollowsTheLinkWithinBounds(t *testing.T) {
	if got := ttl(time.Now().Add(2 * time.Hour)); got < 7190 || got > 7200 {
		t.Errorf("ttl for two hours = %d", got)
	}
	if got := ttl(time.Now().Add(-time.Hour)); got != 60 {
		t.Errorf("ttl for a lapsed link = %d, want 60", got)
	}
	if got := ttl(time.Now().Add(90 * 24 * time.Hour)); got != maxTTL {
		t.Errorf("ttl for a long link = %d, want %d", got, maxTTL)
	}
}

func TestEndpointMustBeAKnownPushService(t *testing.T) {
	cases := map[string]bool{
		"https://fcm.googleapis.com/fcm/send/abc":                   true,
		"https://updates.push.services.mozilla.com/wpush/v2/ab":     true,
		"https://web.push.apple.com/QGx":                            true,
		"https://wns2-sg2p.notify.windows.com/w/?token=x":           true,
		"http://fcm.googleapis.com/fcm/send/abc":                    false,
		"https://fcm.googleapis.com:8443/fcm/send/abc":              false,
		"https://localhost/push":                                    false,
		"https://fcm.googleapis.com.evil.test/send":                 false,
		"https://evilpush.apple.com.test/x":                         false,
		"https://user@fcm.googleapis.com/fcm/send/abc":              false,
		"https://" + strings.Repeat("a", 1000) + ".push.apple.com/": false,
		"not a url": false,
	}
	for endpoint, want := range cases {
		if got := validEndpoint(endpoint); got != want {
			t.Errorf("validEndpoint(%q) = %v, want %v", endpoint, got, want)
		}
	}
}

func TestKeysMustDecodeToTheirSize(t *testing.T) {
	if !validKey(strings.Repeat("A", 22), 16) {
		t.Error("a 16-byte auth secret was refused")
	}
	if validKey(strings.Repeat("A", 20), 16) {
		t.Error("a short auth secret was accepted")
	}
	if validKey("not base64!", 16) {
		t.Error("an undecodable key was accepted")
	}
}
