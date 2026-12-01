//go:build testdata

package setup

import (
	"net/http"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/tests"
)

func TestHandleMapCodeRename(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	body := func(from, to string) *strings.Reader {
		return strings.NewReader(`{"map": "testmapalpha01a", "from": "` + from + `", "to": "` + to + `"}`)
	}
	scenarios := []tests.ApiScenario{
		{
			Name:            "an administrator renames a unit, keeping its homes",
			Method:          http.MethodPost,
			URL:             "/map/code/rename",
			Body:            body("10", "10A"),
			Headers:         map[string]string{"Authorization": adminToken},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"renamed":1`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				home, err := app.FindRecordById("addresses", "testalpha01a001")
				if err != nil {
					t.Fatal(err)
				}
				if home.GetString("code") != "10A" || home.GetString("status") != "not_done" {
					t.Errorf("home after rename: code %q status %q", home.GetString("code"), home.GetString("status"))
				}
			},
		},
		{
			Name:            "a number already in use is refused",
			Method:          http.MethodPost,
			URL:             "/map/code/rename",
			Body:            body("10", "11"),
			Headers:         map[string]string{"Authorization": adminToken},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{"already has that unit number"},
		},
		{
			Name:            "a number with other characters is refused, as /map/code/add does",
			Method:          http.MethodPost,
			URL:             "/map/code/rename",
			Body:            body("10", "10 A"),
			Headers:         map[string]string{"Authorization": adminToken},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{"letters, digits and hyphens"},
		},
		{
			Name:            "an unknown unit is not found",
			Method:          http.MethodPost,
			URL:             "/map/code/rename",
			Body:            body("99", "99A"),
			Headers:         map[string]string{"Authorization": adminToken},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  404,
			ExpectedContent: []string{"Unit not found"},
		},
		{
			Name:            "a conductor may not rename units",
			Method:          http.MethodPost,
			URL:             "/map/code/rename",
			Body:            body("10", "10A"),
			Headers:         map[string]string{"Authorization": conductorToken},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{"Administrator access required"},
		},
	}
	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}
