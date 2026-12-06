//go:build testdata

package setup

import (
	"net/http"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/tests"
)

func TestPreflightIsCached(t *testing.T) {
	scenario := tests.ApiScenario{
		Name:   "a preflight answer can be kept for two hours",
		Method: http.MethodOptions,
		URL:    "/link/map",
		Headers: map[string]string{
			"Origin":                         "https://ministry-mapper.com",
			"Access-Control-Request-Method":  "POST",
			"Access-Control-Request-Headers": "content-type,link-id",
		},
		TestAppFactory: setupTestApp,
		ExpectedStatus: http.StatusNoContent,
		AfterTestFunc: func(t testing.TB, _ *tests.TestApp, res *http.Response) {
			if got := res.Header.Get("Access-Control-Max-Age"); got != "7200" {
				t.Errorf("Access-Control-Max-Age = %q, want 7200", got)
			}
		},
	}
	scenario.Test(t)
}
