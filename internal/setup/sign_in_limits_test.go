//go:build testdata

package setup

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

func TestSignInLimits_OneAddressCannotFloodEmailsOrAccounts(t *testing.T) {
	app := setupTestApp(t)
	defer app.Cleanup()
	app.Settings().RateLimits.Enabled = true
	if err := app.Save(app.Settings()); err != nil {
		t.Fatal(err)
	}

	router, err := apis.NewRouter(app)
	if err != nil {
		t.Fatal(err)
	}
	mux, err := router.BuildMux()
	if err != nil {
		t.Fatal(err)
	}
	send := func(address, path, body string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/collections/"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = address + ":4000"
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}

	for path, limit := range map[string]int{
		"users/request-otp":            20,
		"users/request-password-reset": 20,
		"users/request-verification":   20,
		"users/request-email-change":   20,
		"_superusers/request-otp":      20,
		"users/records":                10,
	} {
		for n := 1; n <= limit; n++ {
			if got := send("203.0.113.1", path, fmt.Sprintf(`{"email":"nobody%d@limits.test"}`, n)); got == http.StatusTooManyRequests {
				t.Fatalf("%s: request %d refused, want %d allowed", path, n, limit)
			}
		}
		if got := send("203.0.113.1", path, `{"email":"nobody@limits.test"}`); got != http.StatusTooManyRequests {
			t.Errorf("%s: request %d got %d, want 429", path, limit+1, got)
		}
		if got := send("203.0.113.2", path, `{"email":"nobody@limits.test"}`); got == http.StatusTooManyRequests {
			t.Errorf("%s: another address was refused too", path)
		}
	}
}

func TestRateLimits_ANewServerKeepsEveryMigrationsRules(t *testing.T) {
	app := setupTestApp(t)
	defer app.Cleanup()
	for _, label := range []string{"/assistant/", "/assistant/feedback", "/assistant/history", "/push/", "/user/search", "/user/invite", "*:requestEmailChange"} {
		if _, ok := app.Settings().RateLimits.FindRateLimitRule([]string{label}); !ok {
			t.Errorf("no rate limit for %s", label)
		}
	}
}

func TestSignInLimits_SuperuserCodesHaveEightDigits(t *testing.T) {
	app := setupTestApp(t)
	defer app.Cleanup()
	superusers, err := app.FindCollectionByNameOrId(core.CollectionNameSuperusers)
	if err != nil {
		t.Fatal(err)
	}
	if superusers.OTP.Length != 8 {
		t.Errorf("superuser codes have %d digits, want 8", superusers.OTP.Length)
	}
}
