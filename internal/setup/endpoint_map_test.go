//go:build testdata

package setup

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
)

func TestHandleResetMap(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaAdminToken, err := generateToken("admin@beta.test")
	if err != nil {
		t.Fatal(err)
	}

	scenarios := []tests.ApiScenario{
		{
			Name:   "guest (no auth) is rejected",
			Method: http.MethodPost,
			URL:    "/map/reset",
			Body:   strings.NewReader(`{"map":"testmapalpha01a"}`),
			Headers: map[string]string{
				"Content-Type": "application/json",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  401,
			ExpectedContent: []string{`"status":401`},
		},
		{
			Name:   "conductor cannot reset map (403)",
			Method: http.MethodPost,
			URL:    "/map/reset",
			Body:   strings.NewReader(`{"map":"testmapalpha01a"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "admin from different congregation cannot reset map (403)",
			Method: http.MethodPost,
			URL:    "/map/reset",
			Body:   strings.NewReader(`{"map":"testmapalpha01a"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": betaAdminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "non-existent map returns 404",
			Method: http.MethodPost,
			URL:    "/map/reset",
			Body:   strings.NewReader(`{"map":"doesnotexist01"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  404,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:   "admin resets seeded single map successfully",
			Method: http.MethodPost,
			URL:    "/map/reset",
			Body:   strings.NewReader(`{"map":"testmapalpha01a"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  http.StatusOK,
			ExpectedContent: []string{`"Map reset successfully"`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				records, err := app.FindRecordsByFilter(
					"addresses",
					"map = 'testmapalpha01a' && (status = 'not_home' || status = 'done')",
					"", 0, 0,
				)
				if err != nil {
					t.Fatalf("query failed: %v", err)
				}
				if len(records) != 0 {
					t.Errorf("expected 0 residual not_home/done records, got %d", len(records))
				}

				for _, addressID := range []string{"testalpha01a003", "testalpha01a004", "testalpha01a005"} {
					addr, err := app.FindRecordById("addresses", addressID)
					if err != nil {
						t.Fatalf("failed to fetch %s: %v", addressID, err)
					}
					if got := addr.GetString("status"); got != "not_done" {
						t.Errorf("%s status: want not_done, got %q", addressID, got)
					}
				}

				mapRecord, err := app.FindRecordById("maps", "testmapalpha01a")
				if err != nil {
					t.Fatalf("failed to fetch map: %v", err)
				}
				if got := mapRecord.GetInt("progress"); got != 0 {
					t.Errorf("expected map progress 0 after reset, got %d", got)
				}
				var aggs map[string]interface{}
				if err := json.Unmarshal([]byte(mapRecord.GetString("aggregates")), &aggs); err != nil {
					t.Fatalf("failed to parse map aggregates: %v", err)
				}
				for field, want := range map[string]int{"notDone": 2, "done": 0, "notHome": 0, "invalid": 0, "dnc": 0} {
					if got := int(aggs[field].(float64)); got != want {
						t.Errorf("map aggregates.%s: want %d, got %d", field, want, got)
					}
				}

				territory, err := app.FindRecordById("territories", "testterralpha01")
				if err != nil {
					t.Fatalf("failed to fetch territory: %v", err)
				}
				if got := territory.GetInt("progress"); got != 0 {
					t.Errorf("expected territory progress 0 after map reset, got %d", got)
				}
			},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestHandleNewMap(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaAdminToken, err := generateToken("admin@beta.test")
	if err != nil {
		t.Fatal(err)
	}

	scenarios := []tests.ApiScenario{
		{
			Name:   "conductor cannot create map (403)",
			Method: http.MethodPost,
			URL:    "/map/add",
			Body: strings.NewReader(`{
				"territory":    "testterralpha01",
				"congregation": "testcongalpha01",
				"type":         "single",
				"floors":       1,
				"name":         "Blk 888 Test",
				"coordinates":  "1.3714,103.8494",
				"sequence":     "01,02,03"
			}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "admin from different congregation cannot create map (403)",
			Method: http.MethodPost,
			URL:    "/map/add",
			Body: strings.NewReader(`{
				"territory":    "testterralpha01",
				"congregation": "testcongalpha01",
				"type":         "single",
				"floors":       1,
				"name":         "Blk 888 Test",
				"coordinates":  "1.3714,103.8494",
				"sequence":     "01,02,03"
			}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": betaAdminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "admin creates a valid single-floor map",
			Method: http.MethodPost,
			URL:    "/map/add",
			Body: strings.NewReader(`{
				"territory":    "testterralpha01",
				"congregation": "testcongalpha01",
				"type":         "single",
				"floors":       1,
				"name":         "Blk 999 Test",
				"coordinates":  "1.3714,103.8494",
				"sequence":     "01,02,03"
			}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  http.StatusOK,
			ExpectedContent: []string{`"type":"single"`},
		},
		{
			Name:   "single map with floors > 1 is rejected",
			Method: http.MethodPost,
			URL:    "/map/add",
			Body: strings.NewReader(`{
				"territory":    "testterralpha01",
				"congregation": "testcongalpha01",
				"type":         "single",
				"floors":       3,
				"name":         "Bad Map",
				"coordinates":  "1.3714,103.8494",
				"sequence":     "01,02,03"
			}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  http.StatusBadRequest,
			ExpectedContent: []string{`"status":400`},
		},
		{
			Name:   "invalid sequence format is rejected",
			Method: http.MethodPost,
			URL:    "/map/add",
			Body: strings.NewReader(`{
				"territory":    "testterralpha01",
				"congregation": "testcongalpha01",
				"type":         "single",
				"floors":       1,
				"name":         "Bad Sequence Map",
				"coordinates":  "1.3714,103.8494",
				"sequence":     "01, 02, 03"
			}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  http.StatusBadRequest,
			ExpectedContent: []string{`"status":400`},
		},
		{
			Name:   "a building can start on the 2nd floor",
			Method: http.MethodPost,
			URL:    "/map/add",
			Body: strings.NewReader(`{
				"territory":    "testterralpha01",
				"congregation": "testcongalpha01",
				"type":         "multi",
				"floors":       3,
				"start_floor":  2,
				"name":         "Blk 777 Test",
				"coordinates":  "1.3714,103.8494",
				"sequence":     "101,103,105"
			}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  http.StatusOK,
			ExpectedContent: []string{`"type":"multi"`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				var floors []int
				err := app.DB().NewQuery(`SELECT DISTINCT a.floor FROM addresses a JOIN maps m ON m.id = a.map
					WHERE m.description = 'Blk 777 Test' ORDER BY a.floor`).Column(&floors)
				if err != nil {
					t.Fatal(err)
				}
				if fmt.Sprint(floors) != "[2 3 4]" {
					t.Fatalf("floors = %v, want [2 3 4]", floors)
				}
				// The new map's counts are ready at once, not after the first visit.
				var total int
				err = app.DB().NewQuery(`SELECT COALESCE(json_extract(aggregates, '$.total'), -1) FROM maps
					WHERE description = 'Blk 777 Test'`).Row(&total)
				if err != nil || total != 9 {
					t.Fatalf("aggregates total = %d (%v), want 9 homes", total, err)
				}
			},
		},
		{
			Name:   "a building can leave out floors it does not have",
			Method: http.MethodPost,
			URL:    "/map/add",
			Body: strings.NewReader(`{
				"territory":    "testterralpha01",
				"congregation": "testcongalpha01",
				"type":         "multi",
				"floors":       6,
				"skip_floors":  [4, 5],
				"name":         "Tower 888 Test",
				"coordinates":  "1.3714,103.8494",
				"sequence":     "1,2"
			}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  http.StatusOK,
			ExpectedContent: []string{`"type":"multi"`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				var floors []int
				err := app.DB().NewQuery(`SELECT DISTINCT a.floor FROM addresses a JOIN maps m ON m.id = a.map
					WHERE m.description = 'Tower 888 Test' ORDER BY a.floor`).Column(&floors)
				if err != nil {
					t.Fatal(err)
				}
				if fmt.Sprint(floors) != "[1 2 3 6]" {
					t.Fatalf("floors = %v, want [1 2 3 6]", floors)
				}
			},
		},
		{
			Name:   "a skipped floor must be one of the map's floors",
			Method: http.MethodPost,
			URL:    "/map/add",
			Body: strings.NewReader(`{
				"territory":    "testterralpha01",
				"congregation": "testcongalpha01",
				"type":         "multi",
				"floors":       3,
				"skip_floors":  [7],
				"name":         "Tower 889 Test",
				"coordinates":  "1.3714,103.8494",
				"sequence":     "1,2"
			}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  http.StatusBadRequest,
			ExpectedContent: []string{"must list floors of the map"},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestHandleGetMapAddresses_WithAuth(t *testing.T) {
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}

	scenarios := []tests.ApiScenario{
		{
			Name:   "conductor fetches addresses for seeded map",
			Method: http.MethodPost,
			URL:    "/map/addresses",
			Body:   strings.NewReader(`{"map_id":"testmapalpha01a"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  http.StatusOK,
			ExpectedContent: []string{`"status":"not_done"`},
		},
		{
			Name:   "guest with no auth or link-id is rejected",
			Method: http.MethodPost,
			URL:    "/map/addresses",
			Body:   strings.NewReader(`{"map_id":"testmapalpha01a"}`),
			Headers: map[string]string{
				"Content-Type": "application/json",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  http.StatusUnauthorized,
			ExpectedContent: []string{`"Unauthorized"`},
		},
		{
			Name:   "non-existent map returns 404",
			Method: http.MethodPost,
			URL:    "/map/addresses",
			Body:   strings.NewReader(`{"map_id":"doesnotexist01a"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  http.StatusNotFound,
			ExpectedContent: []string{`"Map not found"`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestHandleGetMapCodes(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaAdminToken, err := generateToken("admin@beta.test")
	if err != nil {
		t.Fatal(err)
	}

	scenarios := []tests.ApiScenario{
		{
			Name:   "no auth is rejected with 401",
			Method: http.MethodPost,
			URL:    "/map/codes",
			Body:   strings.NewReader(`{"map_id":"testmapalpha01a"}`),
			Headers: map[string]string{
				"Content-Type": "application/json",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  401,
			ExpectedContent: []string{`"status":401`},
		},
		{
			Name:   "link-id without JWT is rejected with 401",
			Method: http.MethodPost,
			URL:    "/map/codes",
			Body:   strings.NewReader(`{"map_id":"testmapalpha01a"}`),
			Headers: map[string]string{
				"Content-Type": "application/json",
				"link-id":      "testassignalpha01",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  401,
			ExpectedContent: []string{`"status":401`},
		},
		{
			Name:   "missing map_id returns 400",
			Method: http.MethodPost,
			URL:    "/map/codes",
			Body:   strings.NewReader(`{}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"map_id is required"`},
		},
		{
			Name:   "conductor cannot get map codes (403)",
			Method: http.MethodPost,
			URL:    "/map/codes",
			Body:   strings.NewReader(`{"map_id":"testmapalpha01a"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "admin from different congregation is rejected with 403",
			Method: http.MethodPost,
			URL:    "/map/codes",
			Body:   strings.NewReader(`{"map_id":"testmapalpha01a"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": betaAdminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "valid request returns codes and type",
			Method: http.MethodPost,
			URL:    "/map/codes",
			Body:   strings.NewReader(`{"map_id":"testmapalpha01a"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"codes"`, `"type"`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestHandleMapAdd_Integration(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaAdminToken, err := generateToken("admin@beta.test")
	if err != nil {
		t.Fatal(err)
	}

	tooMany := make([]string, 5001)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf(`"C%d"`, i)
	}

	scenarios := []tests.ApiScenario{
		{
			Name:   "admin cannot add a code longer than the limit",
			Method: http.MethodPost,
			URL:    "/map/code/add",
			Body:   strings.NewReader(`{"map":"testmapalpha01b","codes":["` + strings.Repeat("A", 31) + `"]}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`at most 30 characters`},
		},
		{
			Name:   "admin cannot add more homes than a map may hold",
			Method: http.MethodPost,
			URL:    "/map/code/add",
			Body:   strings.NewReader(`{"map":"testmapalpha01b","codes":[` + strings.Join(tooMany, ",") + `]}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  422,
			ExpectedContent: []string{`at most 5000 homes`},
		},
		{
			Name:   "admin cannot add codes that take a full map past its homes",
			Method: http.MethodPost,
			URL:    "/map/code/add",
			Body:   strings.NewReader(`{"map":"testmapalpha01b","codes":["NEW1"]}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory: setupTestApp,
			BeforeTestFunc: func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
				if _, err := app.DB().NewQuery(`
					WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 5000)
					INSERT INTO addresses (id, map, code, floor)
					SELECT printf('caphome%08d', i), 'testmapalpha01b', 'H' || i, 1 FROM n
				`).Execute(); err != nil {
					t.Fatal(err)
				}
			},
			ExpectedStatus:  422,
			ExpectedContent: []string{`at most 5000 homes`},
		},
		{
			Name:   "conductor cannot add address code (403)",
			Method: http.MethodPost,
			URL:    "/map/code/add",
			Body:   strings.NewReader(`{"map":"testmapalpha01b","codes":["NN"]}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "admin from different congregation cannot add address code (403)",
			Method: http.MethodPost,
			URL:    "/map/code/add",
			Body:   strings.NewReader(`{"map":"testmapalpha01b","codes":["NN"]}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": betaAdminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "no auth is rejected with 401",
			Method: http.MethodPost,
			URL:    "/map/code/add",
			Body:   strings.NewReader(`{"map":"testmapalpha01b","codes":["NN"]}`),
			Headers: map[string]string{
				"Content-Type": "application/json",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  401,
			ExpectedContent: []string{`"status":401`},
		},
		{
			Name:   "empty codes array returns 400",
			Method: http.MethodPost,
			URL:    "/map/code/add",
			Body:   strings.NewReader(`{"map":"testmapalpha01b","codes":[]}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"Codes array is required and cannot be empty."`},
		},
		{
			Name:   "invalid code format returns 400",
			Method: http.MethodPost,
			URL:    "/map/code/add",
			Body:   strings.NewReader(`{"map":"testmapalpha01b","codes":["A_B"]}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`alphanumeric characters and hyphens.`},
		},
		{
			Name:   "valid new code NN inserted into testmapalpha01b",
			Method: http.MethodPost,
			URL:    "/map/code/add",
			Body:   strings.NewReader(`{"map":"testmapalpha01b","codes":["NN"]}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"codes_inserted":1`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				records, err := app.FindRecordsByFilter(
					"addresses",
					"map = 'testmapalpha01b' && code = 'NN'",
					"", 0, 0,
				)
				if err != nil {
					t.Fatalf("query failed: %v", err)
				}
				if len(records) == 0 {
					t.Error("expected new address with code NN in testmapalpha01b, found none")
				}
			},
		},
		{
			Name:   "all codes exist returns 200 with codes_inserted 0",
			Method: http.MethodPost,
			URL:    "/map/code/add",
			Body:   strings.NewReader(`{"map":"testmapalpha01a","codes":["10"]}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"codes_inserted":0`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestHandleMapUpdateSequence(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaAdminToken, err := generateToken("admin@beta.test")
	if err != nil {
		t.Fatal(err)
	}

	scenarios := []tests.ApiScenario{
		{
			Name:   "conductor cannot update sequence (403)",
			Method: http.MethodPost,
			URL:    "/map/codes/update",
			Body:   strings.NewReader(`{"map":"testmapalpha01a","codes":[{"code":"10","sequence":1}]}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "admin from different congregation cannot update sequence (403)",
			Method: http.MethodPost,
			URL:    "/map/codes/update",
			Body:   strings.NewReader(`{"map":"testmapalpha01a","codes":[{"code":"10","sequence":1}]}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": betaAdminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "no auth is rejected with 401",
			Method: http.MethodPost,
			URL:    "/map/codes/update",
			Body:   strings.NewReader(`{"map":"testmapalpha01a","codes":[{"code":"10","sequence":1}]}`),
			Headers: map[string]string{
				"Content-Type": "application/json",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  401,
			ExpectedContent: []string{`"status":401`},
		},
		{
			Name:   "missing map field returns 400",
			Method: http.MethodPost,
			URL:    "/map/codes/update",
			Body:   strings.NewReader(`{"codes":[{"code":"10","sequence":1}]}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"Map is required."`},
		},
		{
			Name:   "valid sequence update returns 200",
			Method: http.MethodPost,
			URL:    "/map/codes/update",
			Body:   strings.NewReader(`{"map":"testmapalpha01a","codes":[{"code":"10","sequence":5},{"code":"11","sequence":4},{"code":"12","sequence":3},{"code":"13","sequence":2},{"code":"14","sequence":1}]}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`Address sequences updated successfully`},
		},
		{
			// Two codes on one sequence is the defect behind both the
			// mislabelled columns and the column dropped from the Excel export.
			Name:   "two codes claiming one sequence returns 400",
			Method: http.MethodPost,
			URL:    "/map/codes/update",
			Body:   strings.NewReader(`{"map":"testmapalpha01a","codes":[{"code":"10","sequence":0},{"code":"11","sequence":1},{"code":"12","sequence":1},{"code":"13","sequence":3},{"code":"14","sequence":4}]}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`both claim sequence 1`},
		},
		{
			Name:   "repeated code returns 400",
			Method: http.MethodPost,
			URL:    "/map/codes/update",
			Body:   strings.NewReader(`{"map":"testmapalpha01a","codes":[{"code":"10","sequence":0},{"code":"10","sequence":1},{"code":"12","sequence":2},{"code":"13","sequence":3},{"code":"14","sequence":4}]}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`Duplicate code in request`},
		},
		{
			// Codes left out keep their old sequences, which are then free to
			// collide with the ones being rewritten.
			Name:   "partial reorder returns 400",
			Method: http.MethodPost,
			URL:    "/map/codes/update",
			Body:   strings.NewReader(`{"map":"testmapalpha01a","codes":[{"code":"10","sequence":0},{"code":"11","sequence":1}]}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`must cover all 5 codes in the map, got 2`},
		},
		{
			Name:   "right count but an unknown code returns 400",
			Method: http.MethodPost,
			URL:    "/map/codes/update",
			Body:   strings.NewReader(`{"map":"testmapalpha01a","codes":[{"code":"10","sequence":0},{"code":"11","sequence":1},{"code":"12","sequence":2},{"code":"13","sequence":3},{"code":"99","sequence":4}]}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`is missing from the request`},
		},
		{
			// Codes stored before the pattern was enforced must still be reorderable.
			Name:   "reorder succeeds when a stored code fails the field pattern",
			Method: http.MethodPost,
			URL:    "/map/codes/update",
			Body:   strings.NewReader(`{"map":"testmapalpha01a","codes":[{"code":"#10","sequence":5},{"code":"11","sequence":4},{"code":"12","sequence":3},{"code":"13","sequence":2},{"code":"14","sequence":1}]}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			BeforeTestFunc: func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
				if _, err := app.DB().NewQuery(`UPDATE addresses SET code = '#10' WHERE map = 'testmapalpha01a' AND code = '10'`).Execute(); err != nil {
					t.Fatal(err)
				}
			},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				rows := []struct {
					Sequence int `db:"sequence"`
				}{}
				if err := app.DB().NewQuery(`SELECT sequence FROM addresses WHERE map = 'testmapalpha01a' AND code = '#10'`).All(&rows); err != nil {
					t.Fatal(err)
				}
				if len(rows) == 0 {
					t.Fatal("expected addresses with code #10")
				}
				for _, r := range rows {
					if r.Sequence != 5 {
						t.Errorf("expected sequence 5 for code #10, got %d", r.Sequence)
					}
				}
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`Address sequences updated successfully`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestHandleMapDelete(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaAdminToken, err := generateToken("admin@beta.test")
	if err != nil {
		t.Fatal(err)
	}

	scenarios := []tests.ApiScenario{
		{
			Name:   "conductor cannot delete address code (403)",
			Method: http.MethodPost,
			URL:    "/map/code/delete",
			Body:   strings.NewReader(`{"code":"10","map":"testmapalpha01a"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "admin from different congregation cannot delete address code (403)",
			Method: http.MethodPost,
			URL:    "/map/code/delete",
			Body:   strings.NewReader(`{"code":"10","map":"testmapalpha01a"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": betaAdminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "no auth is rejected with 401",
			Method: http.MethodPost,
			URL:    "/map/code/delete",
			Body:   strings.NewReader(`{"code":"10","map":"testmapalpha01a"}`),
			Headers: map[string]string{
				"Content-Type": "application/json",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  401,
			ExpectedContent: []string{`"status":401`},
		},
		{
			Name:   "delete last code from single-code map returns 400",
			Method: http.MethodPost,
			URL:    "/map/code/delete",
			Body:   strings.NewReader(`{"code":"99","map":"testmapalphsc01"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"Cannot delete the last address code."`},
		},
		{
			Name:   "delete code 10 from testmapalpha01a succeeds",
			Method: http.MethodPost,
			URL:    "/map/code/delete",
			Body:   strings.NewReader(`{"code":"10","map":"testmapalpha01a"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`Addresses code deleted successfully`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				records, err := app.FindRecordsByFilter(
					"addresses",
					"map = 'testmapalpha01a' && code = '10'",
					"", 0, 0,
				)
				if err != nil {
					t.Fatalf("query failed: %v", err)
				}
				if len(records) != 0 {
					t.Errorf("expected address with code '10' to be deleted, but found %d records", len(records))
				}
			},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestHandleMapFloorAdd(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaAdminToken, err := generateToken("admin@beta.test")
	if err != nil {
		t.Fatal(err)
	}

	scenarios := []tests.ApiScenario{
		{
			Name:   "admin cannot add a floor past the limit",
			Method: http.MethodPost,
			URL:    "/map/floor/add",
			Body:   strings.NewReader(`{"map":"testmapalpha01b","add_higher":true}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory: setupTestApp,
			BeforeTestFunc: func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
				for floor := 2; floor <= 101; floor++ {
					if _, err := app.DB().NewQuery(`INSERT INTO addresses (id, map, code, floor) VALUES ({:id}, 'testmapalpha01b', 'CAP', {:floor})`).
						Bind(dbx.Params{"id": fmt.Sprintf("capfloor%07d", floor), "floor": floor}).Execute(); err != nil {
						t.Fatal(err)
					}
				}
			},
			ExpectedStatus:  422,
			ExpectedContent: []string{`at most 100 floors`},
		},
		{
			Name:   "conductor cannot add floor (403)",
			Method: http.MethodPost,
			URL:    "/map/floor/add",
			Body:   strings.NewReader(`{"map":"testmapalpha01b","add_higher":true}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "admin from different congregation cannot add floor (403)",
			Method: http.MethodPost,
			URL:    "/map/floor/add",
			Body:   strings.NewReader(`{"map":"testmapalpha01b","add_higher":true}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": betaAdminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "no auth is rejected with 401",
			Method: http.MethodPost,
			URL:    "/map/floor/add",
			Body:   strings.NewReader(`{"map":"testmapalpha01b","add_higher":true}`),
			Headers: map[string]string{
				"Content-Type": "application/json",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  401,
			ExpectedContent: []string{`"status":401`},
		},
		{
			Name:   "add higher floor to testmapalpha01b creates floor 2 with 5 addresses",
			Method: http.MethodPost,
			URL:    "/map/floor/add",
			Body:   strings.NewReader(`{"map":"testmapalpha01b","add_higher":true}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`Map floor updated successfully`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				records, err := app.FindRecordsByFilter(
					"addresses",
					"map = 'testmapalpha01b' && floor = 2",
					"", 0, 0,
				)
				if err != nil {
					t.Fatalf("query failed: %v", err)
				}
				if len(records) != 5 {
					t.Errorf("expected 5 addresses on floor 2, got %d", len(records))
				}
			},
		},
		{
			Name:   "add lower floor to testmapalpha02a creates floor 0 with 5 addresses",
			Method: http.MethodPost,
			URL:    "/map/floor/add",
			Body:   strings.NewReader(`{"map":"testmapalpha02a","add_higher":false}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`Map floor updated successfully`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				// floor below 1 is 0, but handler skips 0 and uses -1
				records, err := app.FindRecordsByFilter(
					"addresses",
					"map = 'testmapalpha02a' && floor = -1",
					"", 0, 0,
				)
				if err != nil {
					t.Fatalf("query failed: %v", err)
				}
				if len(records) != 5 {
					t.Errorf("expected 5 addresses on floor -1, got %d", len(records))
				}
			},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestHandleMapFloorRemove(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaAdminToken, err := generateToken("admin@beta.test")
	if err != nil {
		t.Fatal(err)
	}

	scenarios := []tests.ApiScenario{
		{
			Name:   "conductor cannot remove floor (403)",
			Method: http.MethodPost,
			URL:    "/map/floor/remove",
			Body:   strings.NewReader(`{"map":"testmapalphcf01","floor":2}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "admin from different congregation cannot remove floor (403)",
			Method: http.MethodPost,
			URL:    "/map/floor/remove",
			Body:   strings.NewReader(`{"map":"testmapalphcf01","floor":2}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": betaAdminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "no auth is rejected with 401",
			Method: http.MethodPost,
			URL:    "/map/floor/remove",
			Body:   strings.NewReader(`{"map":"testmapalpha01a","floor":1}`),
			Headers: map[string]string{
				"Content-Type": "application/json",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  401,
			ExpectedContent: []string{`"status":401`},
		},
		{
			Name:   "remove only floor from single-floor map returns 400",
			Method: http.MethodPost,
			URL:    "/map/floor/remove",
			Body:   strings.NewReader(`{"map":"testmapalpha01a","floor":1}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"Cannot delete the last floor."`},
		},
		{
			Name:   "remove floor 2 from testmapalphcf01 succeeds",
			Method: http.MethodPost,
			URL:    "/map/floor/remove",
			Body:   strings.NewReader(`{"map":"testmapalphcf01","floor":2}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`Map floor deleted successfully`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				records, err := app.FindRecordsByFilter(
					"addresses",
					"map = 'testmapalphcf01' && floor = 2",
					"", 0, 0,
				)
				if err != nil {
					t.Fatalf("query failed: %v", err)
				}
				if len(records) != 0 {
					t.Errorf("expected 0 addresses on floor 2 after removal, got %d", len(records))
				}
			},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestHandleMapTerritoryUpdate(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaAdminToken, err := generateToken("admin@beta.test")
	if err != nil {
		t.Fatal(err)
	}

	scenarios := []tests.ApiScenario{
		{
			Name:   "conductor cannot update map territory (403)",
			Method: http.MethodPost,
			URL:    "/map/territory/update",
			Body:   strings.NewReader(`{"map":"testmapalpha01a","old_territory":"testterralpha01","new_territory":"testterralpha02"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "admin from different congregation cannot update map territory (403)",
			Method: http.MethodPost,
			URL:    "/map/territory/update",
			Body:   strings.NewReader(`{"map":"testmapalpha01a","old_territory":"testterralpha01","new_territory":"testterralpha02"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": betaAdminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "no auth is rejected with 401",
			Method: http.MethodPost,
			URL:    "/map/territory/update",
			Body:   strings.NewReader(`{"map":"testmapalpha01a","old_territory":"testterralpha01","new_territory":"testterralpha02"}`),
			Headers: map[string]string{
				"Content-Type": "application/json",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  401,
			ExpectedContent: []string{`"status":401`},
		},
		{
			Name:   "valid territory update moves map to new territory",
			Method: http.MethodPost,
			URL:    "/map/territory/update",
			Body:   strings.NewReader(`{"map":"testmapalpha01a","old_territory":"testterralpha01","new_territory":"testterralpha02"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`Map territory updated successfully`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				mapRecord, err := app.FindRecordById("maps", "testmapalpha01a")
				if err != nil {
					t.Fatalf("failed to fetch map: %v", err)
				}
				if mapRecord.GetString("territory") != "testterralpha02" {
					t.Errorf("expected map territory to be testterralpha02, got %s", mapRecord.GetString("territory"))
				}
			},
		},
		{
			Name:   "move map back from testterralpha02 to testterralpha01 succeeds",
			Method: http.MethodPost,
			URL:    "/map/territory/update",
			Body:   strings.NewReader(`{"map":"testmapalpha01b","old_territory":"testterralpha01","new_territory":"testterralpha02"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`Map territory updated successfully`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				mapRecord, err := app.FindRecordById("maps", "testmapalpha01b")
				if err != nil {
					t.Fatalf("failed to fetch map: %v", err)
				}
				if mapRecord.GetString("territory") != "testterralpha02" {
					t.Errorf("expected map territory to be testterralpha02, got %s", mapRecord.GetString("territory"))
				}
			},
		},
		{
			// The map's congregation stays Alpha while its territory would become
			// Beta's, so ProcessTerritoryAggregates would fold Alpha's addresses
			// into Beta's territory progress.
			Name:   "admin cannot move own map into another congregation's territory (400)",
			Method: http.MethodPost,
			URL:    "/map/territory/update",
			Body:   strings.NewReader(`{"map":"testmapalpha01a","old_territory":"testterralpha01","new_territory":"testterrbeta001"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"Invalid destination territory."`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				mapRecord, err := app.FindRecordById("maps", "testmapalpha01a")
				if err != nil {
					t.Fatalf("failed to fetch map: %v", err)
				}
				if mapRecord.GetString("territory") != "testterralpha01" {
					t.Errorf("map territory should be unchanged, got %s", mapRecord.GetString("territory"))
				}
				addresses, err := app.FindRecordsByFilter("addresses", "map = 'testmapalpha01a'", "", 0, 0, nil)
				if err != nil {
					t.Fatal(err)
				}
				for _, a := range addresses {
					if a.GetString("territory") != "testterralpha01" {
						t.Errorf("address %s territory should be unchanged, got %s", a.Id, a.GetString("territory"))
					}
				}
			},
		},
		{
			Name:   "beta admin cannot pull an alpha map into their territory (403)",
			Method: http.MethodPost,
			URL:    "/map/territory/update",
			Body:   strings.NewReader(`{"map":"testmapalpha01a","new_territory":"testterrbeta001"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": betaAdminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "unknown destination territory is rejected (400)",
			Method: http.MethodPost,
			URL:    "/map/territory/update",
			Body:   strings.NewReader(`{"map":"testmapalpha01a","new_territory":"doesnotexist001"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"Invalid destination territory."`},
		},
		{
			Name:   "missing new_territory is rejected (400)",
			Method: http.MethodPost,
			URL:    "/map/territory/update",
			Body:   strings.NewReader(`{"map":"testmapalpha01a"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"New_territory is required."`},
		},
		{
			Name:   "missing map is rejected (400)",
			Method: http.MethodPost,
			URL:    "/map/territory/update",
			Body:   strings.NewReader(`{"new_territory":"testterralpha02"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"Map is required."`},
		},
		{
			// old_territory in the body is ignored: the recalculated source
			// territory comes from the map record, not the caller.
			Name:   "bogus old_territory does not affect a valid move",
			Method: http.MethodPost,
			URL:    "/map/territory/update",
			Body:   strings.NewReader(`{"map":"testmapalpha01a","old_territory":"testterrbeta001","new_territory":"testterralpha02"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`Map territory updated successfully`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				mapRecord, err := app.FindRecordById("maps", "testmapalpha01a")
				if err != nil {
					t.Fatalf("failed to fetch map: %v", err)
				}
				if mapRecord.GetString("territory") != "testterralpha02" {
					t.Errorf("expected map territory testterralpha02, got %s", mapRecord.GetString("territory"))
				}
			},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}
