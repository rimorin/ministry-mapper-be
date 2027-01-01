package middleware

import (
	"net/http/httptest"
	"testing"
)

func TestScrubURL(t *testing.T) {
	cases := map[string]string{
		"https://app.example.test/map/AbCdEfGhIjKlMnOpQrStUvWxY":                   "https://app.example.test/map/:id",
		"https://app.example.test/map/AbCdEfGhIjKlMnOpQrStUvWxY?x=1#top":           "https://app.example.test/map/:id",
		"/api/collections/assignments/records/AbCdEfGhIjKlMnOpQrStUvWxY?fields=id": "/api/collections/assignments/records/:id",
		"GET /api/collections/assignments/records/AbCdEfGhIjKlMnOpQrStUvWxY?a=1":   "GET /api/collections/assignments/records/:id",
		"/api/collections/users/records?filter=email%3D%22a%40b.test%22":           "/api/collections/users/records",
		"/auth/callback?code=secret&state=s&name=Someone":                          "/auth/callback",
		"/map/add":              "/map/add",
		"/map/territory/update": "/map/territory/update",
		"":                      "",
	}
	for in, want := range cases {
		if got := ScrubURL(in); got != want {
			t.Errorf("ScrubURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestScrubEmails(t *testing.T) {
	cases := map[string]string{
		"missing or invalid users OTP auth record with email jane.doe+mm@mail.example.com": "missing or invalid users OTP auth record with email [email]",
		`map[email:jane@example.com to:"jänner@example.sg"]`:                               `map[email:[email] to:"[email]"]`,
		"ganigeorgiev.com/pocketbase/pocketbase@v0.43.3/apis/base.go:12":                   "ganigeorgiev.com/pocketbase/pocketbase@v0.43.3/apis/base.go:12",
		"mary.o'brien@example.com":                                                         "[email]",
		"/api/health":                                                                      "/api/health",
	}
	for in, want := range cases {
		if got := ScrubEmails(in); got != want {
			t.Errorf("ScrubEmails(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestScrubbedRequestDropsLinkIDAndQuery(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/collections/assignments/records/AbCdEfGhIjKlMnOpQrStUvWxY?filter=secret", nil)
	req.Header.Set("link-id", "AbCdEfGhIjKlMnOpQrStUvWxY")
	req.Header.Set("Referer", "https://app.example.test/map/AbCdEfGhIjKlMnOpQrStUvWxY?x=1")
	req.Header.Set("User-Agent", "test")

	clean := scrubbedRequest(req)

	if got := clean.Header.Get("link-id"); got != "" {
		t.Errorf("link-id header kept: %q", got)
	}
	if got := clean.Header.Get("Referer"); got != "https://app.example.test/map/:id" {
		t.Errorf("Referer = %q", got)
	}
	if got := clean.URL.String(); got != "/api/collections/assignments/records/:id" {
		t.Errorf("URL = %q", got)
	}
	if clean.Header.Get("User-Agent") != "test" {
		t.Error("other headers should be kept")
	}
	if req.Header.Get("link-id") == "" || req.URL.RawQuery == "" {
		t.Error("the original request was changed")
	}
}
