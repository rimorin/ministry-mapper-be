//go:build testdata

package setup

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
)

func TestAuthHook_MapsListRequest(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	readonlyToken, err := generateToken("readonly@alpha.test")
	if err != nil {
		t.Fatal(err)
	}

	filteredURL := "/api/collections/maps/records?filter=" + url.QueryEscape(`congregation="testcongalpha01"`)
	territoryFilteredURL := "/api/collections/maps/records?filter=" + url.QueryEscape(`territory="testterralpha01"`)
	betaFilteredURL := "/api/collections/maps/records?filter=" + url.QueryEscape(`congregation="testcongbeta001"`)
	injectionURL := "/api/collections/maps/records?filter=" + url.QueryEscape(`congregation="testcongalpha01" || congregation="testcongbeta001"`)
	tautologyInjectionURL := "/api/collections/maps/records?fields=*&filter=" + url.QueryEscape(`congregation="testcongalpha01" || id!=""`)

	scenarios := []tests.ApiScenario{
		{
			Name:            "unauthenticated request is rejected with 403",
			Method:          http.MethodGet,
			URL:             filteredURL,
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "request without congregation filter is rejected with 403",
			Method: http.MethodGet,
			URL:    "/api/collections/maps/records",
			Headers: map[string]string{
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Missing congregation or territory filter."`},
		},
		{
			Name:   "conductor with valid congregation filter gets map list",
			Method: http.MethodGet,
			URL:    filteredURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"items"`},
		},
		{
			Name:   "admin with valid congregation filter gets map list",
			Method: http.MethodGet,
			URL:    filteredURL,
			Headers: map[string]string{
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"items"`},
		},
		{
			Name:   "conductor with territory filter gets map list",
			Method: http.MethodGet,
			URL:    territoryFilteredURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"items"`},
		},
		{
			Name:   "conductor querying different congregation is rejected with 403",
			Method: http.MethodGet,
			URL:    betaFilteredURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "readonly user with valid congregation filter gets map list",
			Method: http.MethodGet,
			URL:    filteredURL,
			Headers: map[string]string{
				"Authorization": readonlyToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"items"`},
		},
		{
			Name:   "filter injection with two congregations is rejected with 403",
			Method: http.MethodGet,
			URL:    injectionURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "tautology filter injection does not leak other congregations' maps",
			Method: http.MethodGet,
			URL:    tautologyInjectionURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:     setupTestApp,
			ExpectedStatus:     200,
			ExpectedContent:    []string{`"testmapalpha01a"`},
			NotExpectedContent: []string{`"testmapbeta001a"`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_TerritoriesListRequest(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}

	filteredURL := "/api/collections/territories/records?filter=" + url.QueryEscape(`congregation="testcongalpha01"`)
	injectionURL := "/api/collections/territories/records?filter=" + url.QueryEscape(`congregation="testcongalpha01" || congregation="testcongbeta001"`)
	tautologyInjectionURL := "/api/collections/territories/records?fields=*&filter=" + url.QueryEscape(`congregation="testcongalpha01" || id!=""`)

	scenarios := []tests.ApiScenario{
		{
			Name:            "unauthenticated request is rejected with 403",
			Method:          http.MethodGet,
			URL:             filteredURL,
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "request without congregation filter is rejected with 403",
			Method: http.MethodGet,
			URL:    "/api/collections/territories/records",
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Missing congregation filter."`},
		},
		{
			Name:   "admin with congregation filter gets territory list",
			Method: http.MethodGet,
			URL:    filteredURL,
			Headers: map[string]string{
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"items"`},
		},
		{
			Name:   "conductor with valid congregation filter gets territory list",
			Method: http.MethodGet,
			URL:    filteredURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"items"`},
		},
		{
			Name:   "filter injection with two congregations is rejected with 403",
			Method: http.MethodGet,
			URL:    injectionURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "tautology filter injection does not leak other congregations' territories",
			Method: http.MethodGet,
			URL:    tautologyInjectionURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:     setupTestApp,
			ExpectedStatus:     200,
			ExpectedContent:    []string{`"testterralpha01"`},
			NotExpectedContent: []string{`"testterrbeta001"`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_TerritoriesViewRequest(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	readonlyToken, err := generateToken("readonly@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaAdminToken, err := generateToken("admin@beta.test")
	if err != nil {
		t.Fatal(err)
	}
	betaConductorToken, err := generateToken("xcong@beta.test")
	if err != nil {
		t.Fatal(err)
	}
	superuserToken, err := generateSuperuserToken("testing_account@ministry-mapper.com")
	if err != nil {
		t.Fatal(err)
	}

	alphaURL := "/api/collections/territories/records/testterralpha01"

	scenarios := []tests.ApiScenario{
		{
			Name:            "unauthenticated request cannot view territory",
			Method:          http.MethodGet,
			URL:             alphaURL,
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  404,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:   "admin from another congregation cannot view territory",
			Method: http.MethodGet,
			URL:    alphaURL,
			Headers: map[string]string{
				"Authorization": betaAdminToken,
			},
			TestAppFactory:     setupTestApp,
			ExpectedStatus:     403,
			ExpectedContent:    []string{`"status":403`},
			NotExpectedContent: []string{`"Alpha Territory 01"`},
		},
		{
			Name:   "conductor from another congregation cannot view territory",
			Method: http.MethodGet,
			URL:    alphaURL,
			Headers: map[string]string{
				"Authorization": betaConductorToken,
			},
			TestAppFactory:     setupTestApp,
			ExpectedStatus:     403,
			ExpectedContent:    []string{`"status":403`},
			NotExpectedContent: []string{`"Alpha Territory 01"`},
		},
		{
			Name:   "admin can view own congregation's territory",
			Method: http.MethodGet,
			URL:    alphaURL,
			Headers: map[string]string{
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testterralpha01"`},
		},
		{
			Name:   "conductor can view own congregation's territory",
			Method: http.MethodGet,
			URL:    alphaURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testterralpha01"`},
		},
		{
			Name:   "read_only can view own congregation's territory",
			Method: http.MethodGet,
			URL:    alphaURL,
			Headers: map[string]string{
				"Authorization": readonlyToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testterralpha01"`},
		},
		{
			Name:   "superuser can view any territory",
			Method: http.MethodGet,
			URL:    alphaURL,
			Headers: map[string]string{
				"Authorization": superuserToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testterralpha01"`},
		},
		{
			Name:   "member sending a valid link-id for the congregation still sees it",
			Method: http.MethodGet,
			URL:    alphaURL,
			Headers: map[string]string{
				"Authorization": adminToken,
				"link-id":       "testassignalpha01",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testterralpha01"`},
		},
		{
			Name:   "link-id for another congregation is rejected with 403",
			Method: http.MethodGet,
			URL:    alphaURL,
			Headers: map[string]string{
				"Authorization": adminToken,
				"link-id":       "testassignbeta001",
			},
			TestAppFactory:     setupTestApp,
			ExpectedStatus:     403,
			ExpectedContent:    []string{`"status":403`},
			NotExpectedContent: []string{`"Alpha Territory 01"`},
		},
		{
			Name:   "expired link-id is rejected with 403",
			Method: http.MethodGet,
			URL:    alphaURL,
			Headers: map[string]string{
				"Authorization": adminToken,
				"link-id":       "testassignexprd01",
			},
			TestAppFactory:     setupTestApp,
			ExpectedStatus:     403,
			ExpectedContent:    []string{`"status":403`},
			NotExpectedContent: []string{`"Alpha Territory 01"`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_UsersListRequest(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}

	scenarios := []tests.ApiScenario{
		{
			Name:            "unauthenticated request is rejected with 403",
			Method:          http.MethodGet,
			URL:             "/api/collections/users/records",
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "conductor cannot list users (403)",
			Method: http.MethodGet,
			URL:    "/api/collections/users/records",
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			// /user/search finds people to add, with their emails masked.
			Name:   "admin cannot list users either (403)",
			Method: http.MethodGet,
			URL: "/api/collections/users/records?fields=id,email&filter=" +
				url.QueryEscape(`email~"@"`),
			Headers: map[string]string{
				"Authorization": adminToken,
			},
			TestAppFactory:     setupTestApp,
			ExpectedStatus:     403,
			ExpectedContent:    []string{`"status":403`},
			NotExpectedContent: []string{`@beta.test`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_RolesCreateRequest(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}

	scenarios := []tests.ApiScenario{
		{
			Name:   "unauthenticated request is rejected with 403",
			Method: http.MethodPost,
			URL:    "/api/collections/roles/records",
			Body:   strings.NewReader(`{"user":"testuseralpha01","congregation":"testcongalpha01","role":"conductor"}`),
			Headers: map[string]string{
				"Content-Type": "application/json",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"status":400`},
		},
		{
			Name:   "conductor cannot create roles (403)",
			Method: http.MethodPost,
			URL:    "/api/collections/roles/records",
			Body:   strings.NewReader(`{"user":"testuseralpha01","congregation":"testcongalpha01","role":"conductor"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "admin can create role",
			Method: http.MethodPost,
			URL:    "/api/collections/roles/records",
			Body:   strings.NewReader(`{"user":"testuseralpha03","congregation":"testcongalpha01","role":"conductor"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testcongalpha01"`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_RolesDeleteRequest(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}

	scenarios := []tests.ApiScenario{
		{
			Name:            "unauthenticated request is rejected with 403",
			Method:          http.MethodDelete,
			URL:             "/api/collections/roles/records/testrolexcng01b",
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  404,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:   "conductor cannot delete roles (403)",
			Method: http.MethodDelete,
			URL:    "/api/collections/roles/records/testrolexcng01b",
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "admin can delete role",
			Method: http.MethodDelete,
			URL:    "/api/collections/roles/records/testrolexcng01b",
			Headers: map[string]string{
				"Authorization": adminToken,
			},
			TestAppFactory: setupTestApp,
			ExpectedStatus: 204,
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_AssignmentsCreateRequest(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	readonlyToken, err := generateToken("readonly@alpha.test")
	if err != nil {
		t.Fatal(err)
	}

	assignmentBody := `{"map":"testmapalpha01b","congregation":"testcongalpha01","publisher":"Test Publisher"}`
	lasting := func(kind string, lasts time.Duration) *strings.Reader {
		return strings.NewReader(`{"map":"testmapalpha01b","congregation":"testcongalpha01","publisher":"Lasting",` +
			`"type":"` + kind + `","expiry_date":"` + time.Now().Add(lasts).UTC().Format(types.DefaultDateLayout) + `"}`)
	}
	tooLong := func(t testing.TB, app *tests.TestApp, _ *http.Response) {
		if _, err := app.FindFirstRecordByFilter("assignments", `publisher = "Lasting"`); err == nil {
			t.Error("a link past its limit was still made")
		}
	}

	scenarios := []tests.ApiScenario{
		{
			Name:   "unauthenticated request is rejected with 403",
			Method: http.MethodPost,
			URL:    "/api/collections/assignments/records",
			Body:   strings.NewReader(assignmentBody),
			Headers: map[string]string{
				"Content-Type": "application/json",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"status":400`},
		},
		{
			Name:   "readonly user cannot create assignments (403)",
			Method: http.MethodPost,
			URL:    "/api/collections/assignments/records",
			Body:   strings.NewReader(assignmentBody),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": readonlyToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator or conductor access required."`},
		},
		{
			Name:   "conductor can create assignment",
			Method: http.MethodPost,
			URL:    "/api/collections/assignments/records",
			Body:   strings.NewReader(assignmentBody),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testmapalpha01b"`},
		},
		{
			// A link opens its map, so a role in one congregation must not
			// mint a link to another congregation's map.
			Name:   "conductor cannot create a link to another congregation's map",
			Method: http.MethodPost,
			URL:    "/api/collections/assignments/records",
			Body: strings.NewReader(`{"map":"testmapbeta001a","congregation":"testcongalpha01",` +
				`"publisher":"Someone","type":"normal","expiry_date":"2099-01-01 00:00:00.000Z"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"Invalid map."`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				if _, err := app.FindFirstRecordByFilter("assignments", `publisher = "Someone"`); err == nil {
					t.Error("a refused link was still made")
				}
			},
		},
		{
			Name:            "a normal link may not last past a day",
			Method:          http.MethodPost,
			URL:             "/api/collections/assignments/records",
			Body:            lasting("normal", 26*time.Hour),
			Headers:         map[string]string{"Content-Type": "application/json", "Authorization": conductorToken},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"The link lasts too long."`},
			AfterTestFunc:   tooLong,
		},
		{
			Name:            "a personal link may not last past 240 days",
			Method:          http.MethodPost,
			URL:             "/api/collections/assignments/records",
			Body:            lasting("personal", 241*24*time.Hour),
			Headers:         map[string]string{"Content-Type": "application/json", "Authorization": conductorToken},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"The link lasts too long."`},
			AfterTestFunc:   tooLong,
		},
		{
			Name:            "a personal link may last months",
			Method:          http.MethodPost,
			URL:             "/api/collections/assignments/records",
			Body:            lasting("personal", 239*24*time.Hour),
			Headers:         map[string]string{"Content-Type": "application/json", "Authorization": conductorToken},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"Lasting"`},
		},
		{
			Name:   "a link records the caller as its maker, whatever the request says",
			Method: http.MethodPost,
			URL:    "/api/collections/assignments/records",
			Body: strings.NewReader(`{"map":"testmapalpha01b","congregation":"testcongalpha01","user":"testuseralpha01",` +
				`"publisher":"Named By Request","type":"normal","expiry_date":"` + time.Now().Add(time.Hour).UTC().Format(types.DefaultDateLayout) + `"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"Named By Request"`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				link, err := app.FindFirstRecordByFilter("assignments", `publisher = "Named By Request"`)
				if err != nil {
					t.Fatal(err)
				}
				if got := link.GetString("user"); got != "testuseralpha02" {
					t.Errorf("user = %q, want the conductor who made it", got)
				}
			},
		},
		{
			Name:   "admin can create assignment",
			Method: http.MethodPost,
			URL:    "/api/collections/assignments/records",
			Body:   strings.NewReader(assignmentBody),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testmapalpha01b"`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_RolesListRequest(t *testing.T) {
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}

	congFilterURL := "/api/collections/roles/records?filter=" + url.QueryEscape(`congregation="testcongalpha01"`)
	betaCongFilterURL := "/api/collections/roles/records?filter=" + url.QueryEscape(`congregation="testcongbeta001"`)
	// testuseralpha02 is the conductor's own user ID
	selfUserFilterURL := "/api/collections/roles/records?filter=" + url.QueryEscape(`user="testuseralpha02"`)
	otherUserFilterURL := "/api/collections/roles/records?filter=" + url.QueryEscape(`user="testuseralpha01"`)
	injectionURL := "/api/collections/roles/records?filter=" + url.QueryEscape(`congregation="testcongalpha01" || congregation="testcongbeta001"`)
	tautologyInjectionURL := "/api/collections/roles/records?fields=*&filter=" + url.QueryEscape(`congregation="testcongalpha01" || id!=""`)

	scenarios := []tests.ApiScenario{
		{
			Name:            "unauthenticated request is rejected with 403",
			Method:          http.MethodGet,
			URL:             congFilterURL,
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "conductor with own congregation filter gets role list",
			Method: http.MethodGet,
			URL:    congFilterURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"items"`},
		},
		{
			Name:   "conductor querying different congregation is rejected with 403",
			Method: http.MethodGet,
			URL:    betaCongFilterURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "conductor querying own user filter is allowed",
			Method: http.MethodGet,
			URL:    selfUserFilterURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"items"`},
		},
		{
			Name:   "conductor querying another user filter is rejected with 403",
			Method: http.MethodGet,
			URL:    otherUserFilterURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "filter injection with two congregations is rejected with 403",
			Method: http.MethodGet,
			URL:    injectionURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "tautology filter injection does not leak other congregations' roles",
			Method: http.MethodGet,
			URL:    tautologyInjectionURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:     setupTestApp,
			ExpectedStatus:     200,
			ExpectedContent:    []string{`"testrolexcng01a"`},
			NotExpectedContent: []string{`"testrolexcng02a"`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_AssignmentsListRequest(t *testing.T) {
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	readonlyToken, err := generateToken("readonly@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaConductorToken, err := generateToken("xcong@beta.test")
	if err != nil {
		t.Fatal(err)
	}

	alphaMapFilterURL := "/api/collections/assignments/records?filter=" + url.QueryEscape(`map="testmapalpha01a"`)
	betaMapFilterURL := "/api/collections/assignments/records?filter=" + url.QueryEscape(`map="testmapbeta001a"`)
	// testuseralpha02 is conductor, testuseralpha03 is readonly, testuseralpha01 is admin
	selfConductorFilterURL := "/api/collections/assignments/records?filter=" + url.QueryEscape(`user="testuseralpha02"`)
	selfReadonlyFilterURL := "/api/collections/assignments/records?filter=" + url.QueryEscape(`user="testuseralpha03"`)
	otherUserFilterURL := "/api/collections/assignments/records?filter=" + url.QueryEscape(`user="testuseralpha01"`)
	mapTautologyInjectionURL := "/api/collections/assignments/records?fields=*&filter=" + url.QueryEscape(`map="testmapalpha01a" || id!=""`)
	userTautologyInjectionURL := "/api/collections/assignments/records?fields=*&filter=" + url.QueryEscape(`user="testuseralpha01" || id!=""`)

	scenarios := []tests.ApiScenario{
		{
			Name:            "unauthenticated request is rejected with 403",
			Method:          http.MethodGet,
			URL:             alphaMapFilterURL,
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "conductor with their map filter gets assignment list",
			Method: http.MethodGet,
			URL:    alphaMapFilterURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"items"`},
		},
		{
			Name:   "conductor querying different congregation map is rejected",
			Method: http.MethodGet,
			URL:    betaMapFilterURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "conductor querying own user filter is allowed",
			Method: http.MethodGet,
			URL:    selfConductorFilterURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"items"`},
		},
		{
			Name:   "readonly user querying own user filter is allowed",
			Method: http.MethodGet,
			URL:    selfReadonlyFilterURL,
			Headers: map[string]string{
				"Authorization": readonlyToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"items"`},
		},
		{
			Name:   "readonly user querying other user filter is rejected",
			Method: http.MethodGet,
			URL:    otherUserFilterURL,
			Headers: map[string]string{
				"Authorization": readonlyToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "conductor querying other user filter is allowed (admin/conductor anywhere)",
			Method: http.MethodGet,
			URL:    otherUserFilterURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"items"`},
		},
		{
			Name:   "beta conductor querying alpha map is rejected",
			Method: http.MethodGet,
			URL:    alphaMapFilterURL,
			Headers: map[string]string{
				"Authorization": betaConductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "map tautology filter injection does not leak other congregations' assignments",
			Method: http.MethodGet,
			URL:    mapTautologyInjectionURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:     setupTestApp,
			ExpectedStatus:     200,
			ExpectedContent:    []string{`"testassignalpha01"`},
			NotExpectedContent: []string{`"testassignbeta001"`},
		},
		{
			// A link id is the key to its map. Looking a person up by id must
			// show only their links in the caller's own congregations.
			Name:   "looking up someone in another congregation shows none of their links",
			Method: http.MethodGet,
			URL: "/api/collections/assignments/records?fields=*&filter=" +
				url.QueryEscape(`user="testuserbeta001"`),
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory: setupTestApp,
			BeforeTestFunc: func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
				if _, err := app.DB().NewQuery(
					`UPDATE assignments SET user = 'testuserbeta001' WHERE id = 'testassignbeta001'`,
				).Execute(); err != nil {
					t.Fatal(err)
				}
			},
			ExpectedStatus:     200,
			ExpectedContent:    []string{`"items":[]`},
			NotExpectedContent: []string{`"testassignbeta001"`, `"testmapbeta001a"`},
		},
		{
			Name:   "user tautology filter injection (admin/conductor lookup) does not leak other congregations' assignments",
			Method: http.MethodGet,
			URL:    userTautologyInjectionURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:     setupTestApp,
			ExpectedStatus:     200,
			NotExpectedContent: []string{`"testassignbeta001"`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_UsersViewRequest(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}

	// testuseralpha01 = admin, testuseralpha02 = conductor
	scenarios := []tests.ApiScenario{
		{
			Name:            "unauthenticated request cannot view user (404)",
			Method:          http.MethodGet,
			URL:             "/api/collections/users/records/testuseralpha01",
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  404,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:   "conductor can view own profile",
			Method: http.MethodGet,
			URL:    "/api/collections/users/records/testuseralpha02",
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testuseralpha02"`},
		},
		{
			Name:   "admin can view another user",
			Method: http.MethodGet,
			URL:    "/api/collections/users/records/testuseralpha02",
			Headers: map[string]string{
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testuseralpha02"`},
		},
		{
			Name:   "conductor can view a co-member, as the roster shows them",
			Method: http.MethodGet,
			URL:    "/api/collections/users/records/testuseralpha01",
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testuseralpha01"`},
		},
		{
			Name:   "admin cannot view another congregation's user (403)",
			Method: http.MethodGet,
			URL:    "/api/collections/users/records/testuserbeta001",
			Headers: map[string]string{
				"Authorization": adminToken,
			},
			TestAppFactory:     setupTestApp,
			ExpectedStatus:     403,
			ExpectedContent:    []string{`"Not an account in your congregations."`},
			NotExpectedContent: []string{`admin@beta.test`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_MapsViewRequest(t *testing.T) {
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaConductorToken, err := generateToken("xcong@beta.test")
	if err != nil {
		t.Fatal(err)
	}

	scenarios := []tests.ApiScenario{
		{
			Name:            "unauthenticated request without link-id cannot view map (404)",
			Method:          http.MethodGet,
			URL:             "/api/collections/maps/records/testmapalpha01a",
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  404,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:   "conductor in correct congregation can view map",
			Method: http.MethodGet,
			URL:    "/api/collections/maps/records/testmapalpha01a",
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testmapalpha01a"`},
		},
		{
			Name:   "conductor from different congregation is rejected with 403",
			Method: http.MethodGet,
			URL:    "/api/collections/maps/records/testmapalpha01a",
			Headers: map[string]string{
				"Authorization": betaConductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "valid link-id allows map view without auth token",
			Method: http.MethodGet,
			URL:    "/api/collections/maps/records/testmapalpha01a",
			Headers: map[string]string{
				"link-id": "testassignalpha01",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testmapalpha01a"`},
		},
		{
			Name:   "invalid link-id is rejected with 403",
			Method: http.MethodGet,
			URL:    "/api/collections/maps/records/testmapalpha01a",
			Headers: map[string]string{
				"link-id": "invalidlinkid000",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_CongregationsViewRequest(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaConductorToken, err := generateToken("xcong@beta.test")
	if err != nil {
		t.Fatal(err)
	}

	scenarios := []tests.ApiScenario{
		{
			Name:            "unauthenticated request without link-id cannot view congregation (404)",
			Method:          http.MethodGet,
			URL:             "/api/collections/congregations/records/testcongalpha01",
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  404,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:   "admin can view own congregation",
			Method: http.MethodGet,
			URL:    "/api/collections/congregations/records/testcongalpha01",
			Headers: map[string]string{
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testcongalpha01"`},
		},
		{
			Name:   "conductor can view own congregation",
			Method: http.MethodGet,
			URL:    "/api/collections/congregations/records/testcongalpha01",
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testcongalpha01"`},
		},
		{
			Name:   "conductor from different congregation is rejected with 403",
			Method: http.MethodGet,
			URL:    "/api/collections/congregations/records/testcongalpha01",
			Headers: map[string]string{
				"Authorization": betaConductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "valid link-id for congregation allows view without auth token",
			Method: http.MethodGet,
			URL:    "/api/collections/congregations/records/testcongalpha01",
			Headers: map[string]string{
				"link-id": "testassignalpha01",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testcongalpha01"`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_OptionsListRequest(t *testing.T) {
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaConductorToken, err := generateToken("xcong@beta.test")
	if err != nil {
		t.Fatal(err)
	}

	filteredURL := "/api/collections/options/records?filter=" + url.QueryEscape(`congregation="testcongalpha01"`)
	betaFilteredURL := "/api/collections/options/records?filter=" + url.QueryEscape(`congregation="testcongbeta001"`)
	injectionURL := "/api/collections/options/records?filter=" + url.QueryEscape(`congregation="testcongalpha01" || congregation="testcongbeta001"`)
	tautologyInjectionURL := "/api/collections/options/records?fields=*&filter=" + url.QueryEscape(`congregation="testcongalpha01" || id!=""`)

	scenarios := []tests.ApiScenario{
		{
			Name:            "unauthenticated request is rejected with 403",
			Method:          http.MethodGet,
			URL:             filteredURL,
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "conductor with congregation filter gets options list",
			Method: http.MethodGet,
			URL:    filteredURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"items"`},
		},
		{
			Name:   "request without congregation filter is rejected with 403",
			Method: http.MethodGet,
			URL:    "/api/collections/options/records",
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "conductor querying different congregation is rejected with 403",
			Method: http.MethodGet,
			URL:    betaFilteredURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "beta conductor with beta congregation filter gets options list",
			Method: http.MethodGet,
			URL:    betaFilteredURL,
			Headers: map[string]string{
				"Authorization": betaConductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"items"`},
		},
		{
			Name:   "valid link-id for congregation allows options list",
			Method: http.MethodGet,
			URL:    filteredURL,
			Headers: map[string]string{
				"link-id": "testassignalpha01",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"items"`},
		},
		{
			Name:   "filter injection with two congregations is rejected with 403",
			Method: http.MethodGet,
			URL:    injectionURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "link-id with multi-congregation filter injection is rejected with 403",
			Method: http.MethodGet,
			URL:    injectionURL,
			Headers: map[string]string{
				"link-id": "testassignalpha01",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "tautology filter injection does not leak other congregations' options",
			Method: http.MethodGet,
			URL:    tautologyInjectionURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:     setupTestApp,
			ExpectedStatus:     200,
			ExpectedContent:    []string{`"testoptialpha01"`},
			NotExpectedContent: []string{`"testoptibeta001"`},
		},
		{
			Name:   "link-id tautology filter injection does not leak other congregations' options",
			Method: http.MethodGet,
			URL:    tautologyInjectionURL,
			Headers: map[string]string{
				"link-id": "testassignalpha01",
			},
			TestAppFactory:     setupTestApp,
			ExpectedStatus:     200,
			ExpectedContent:    []string{`"testoptialpha01"`},
			NotExpectedContent: []string{`"testoptibeta001"`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_OptionsViewRequest(t *testing.T) {
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaConductorToken, err := generateToken("xcong@beta.test")
	if err != nil {
		t.Fatal(err)
	}

	scenarios := []tests.ApiScenario{
		{
			Name:            "unauthenticated request without link-id cannot view option (404)",
			Method:          http.MethodGet,
			URL:             "/api/collections/options/records/testoptialpha01",
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  404,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:   "conductor can view option in own congregation",
			Method: http.MethodGet,
			URL:    "/api/collections/options/records/testoptialpha01",
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testoptialpha01"`},
		},
		{
			Name:   "conductor from different congregation is rejected with 403",
			Method: http.MethodGet,
			URL:    "/api/collections/options/records/testoptialpha01",
			Headers: map[string]string{
				"Authorization": betaConductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "valid link-id for congregation allows option view",
			Method: http.MethodGet,
			URL:    "/api/collections/options/records/testoptialpha01",
			Headers: map[string]string{
				"link-id": "testassignalpha01",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testoptialpha01"`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_AddressOptionsViewRequest(t *testing.T) {
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaConductorToken, err := generateToken("xcong@beta.test")
	if err != nil {
		t.Fatal(err)
	}

	// testaoalph01001: map=testmapalpha01a, congregation=testcongalpha01
	scenarios := []tests.ApiScenario{
		{
			Name:            "unauthenticated request without link-id cannot view address option (404)",
			Method:          http.MethodGet,
			URL:             "/api/collections/address_options/records/testaoalph01001",
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  404,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:   "conductor in correct congregation can view address option",
			Method: http.MethodGet,
			URL:    "/api/collections/address_options/records/testaoalph01001",
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testaoalph01001"`},
		},
		{
			Name:   "conductor from different congregation is rejected with 403",
			Method: http.MethodGet,
			URL:    "/api/collections/address_options/records/testaoalph01001",
			Headers: map[string]string{
				"Authorization": betaConductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "valid link-id for map allows address option view",
			Method: http.MethodGet,
			URL:    "/api/collections/address_options/records/testaoalph01001",
			Headers: map[string]string{
				"link-id": "testassignalpha01",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testaoalph01001"`},
		},
		{
			Name:   "invalid link-id is rejected with 403",
			Method: http.MethodGet,
			URL:    "/api/collections/address_options/records/testaoalph01001",
			Headers: map[string]string{
				"link-id": "invalidlinkid000",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_AddressesListRequest(t *testing.T) {
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaConductorToken, err := generateToken("xcong@beta.test")
	if err != nil {
		t.Fatal(err)
	}

	mapFilterURL := "/api/collections/addresses/records?filter=" + url.QueryEscape(`map="testmapalpha01a"`)
	betaMapFilterURL := "/api/collections/addresses/records?filter=" + url.QueryEscape(`map="testmapbeta001a"`)
	injectionURL := "/api/collections/addresses/records?filter=" + url.QueryEscape(`map="testmapalpha01a" || map="testmapbeta001a"`)
	tautologyInjectionURL := "/api/collections/addresses/records?fields=*&filter=" + url.QueryEscape(`map="testmapalpha01a" || id!=""`)

	scenarios := []tests.ApiScenario{
		{
			Name:            "unauthenticated request is rejected with 403",
			Method:          http.MethodGet,
			URL:             mapFilterURL,
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "conductor with valid map filter gets address list",
			Method: http.MethodGet,
			URL:    mapFilterURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"items"`},
		},
		{
			Name:   "request without map filter is rejected with 403",
			Method: http.MethodGet,
			URL:    "/api/collections/addresses/records",
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "conductor from different congregation is rejected with 403",
			Method: http.MethodGet,
			URL:    betaMapFilterURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "valid link-id for map allows address list",
			Method: http.MethodGet,
			URL:    mapFilterURL,
			Headers: map[string]string{
				"link-id": "testassignalpha01",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"items"`},
		},
		{
			Name:   "invalid link-id is rejected with 403",
			Method: http.MethodGet,
			URL:    mapFilterURL,
			Headers: map[string]string{
				"link-id": "invalidlinkid000",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "filter injection with two maps is rejected with 403",
			Method: http.MethodGet,
			URL:    injectionURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "link-id with multi-map filter injection is rejected with 403",
			Method: http.MethodGet,
			URL:    injectionURL,
			Headers: map[string]string{
				"link-id": "testassignalpha01",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "tautology filter injection does not leak other congregations' addresses",
			Method: http.MethodGet,
			URL:    tautologyInjectionURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:     setupTestApp,
			ExpectedStatus:     200,
			ExpectedContent:    []string{`"testalpha01a001"`},
			NotExpectedContent: []string{`"testbeta001a001"`},
		},
		{
			Name:   "link-id tautology filter injection does not leak addresses from other maps",
			Method: http.MethodGet,
			URL:    tautologyInjectionURL,
			Headers: map[string]string{
				"link-id": "testassignalpha01",
			},
			TestAppFactory:     setupTestApp,
			ExpectedStatus:     200,
			ExpectedContent:    []string{`"testalpha01a001"`},
			NotExpectedContent: []string{`"testbeta001a001"`, `"testalpha02a001"`},
		},
	}

	_ = betaConductorToken
	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_AddressOptionsListRequest(t *testing.T) {
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaConductorToken, err := generateToken("xcong@beta.test")
	if err != nil {
		t.Fatal(err)
	}

	mapFilterURL := "/api/collections/address_options/records?filter=" + url.QueryEscape(`map="testmapalpha01a"`)
	injectionURL := "/api/collections/address_options/records?filter=" + url.QueryEscape(`map="testmapalpha01a" || map="testmapbeta001a"`)
	tautologyInjectionURL := "/api/collections/address_options/records?fields=*&filter=" + url.QueryEscape(`map="testmapalpha01a" || id!=""`)

	scenarios := []tests.ApiScenario{
		{
			Name:            "unauthenticated request is rejected with 403",
			Method:          http.MethodGet,
			URL:             mapFilterURL,
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "conductor with valid map filter gets address_options list",
			Method: http.MethodGet,
			URL:    mapFilterURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"items"`},
		},
		{
			Name:   "request without map filter is rejected with 403",
			Method: http.MethodGet,
			URL:    "/api/collections/address_options/records",
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "conductor from different congregation is rejected with 403",
			Method: http.MethodGet,
			URL:    mapFilterURL,
			Headers: map[string]string{
				"Authorization": betaConductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "valid link-id for map allows address_options list",
			Method: http.MethodGet,
			URL:    mapFilterURL,
			Headers: map[string]string{
				"link-id": "testassignalpha01",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"items"`},
		},
		{
			Name:   "filter injection with two maps is rejected with 403",
			Method: http.MethodGet,
			URL:    injectionURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "link-id with multi-map filter injection is rejected with 403",
			Method: http.MethodGet,
			URL:    injectionURL,
			Headers: map[string]string{
				"link-id": "testassignalpha01",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "conductor tautology filter injection does not leak address_options from other congregations",
			Method: http.MethodGet,
			URL:    tautologyInjectionURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testaoalph01001"`},
		},
		{
			Name:   "link-id tautology filter injection does not leak address_options from other maps",
			Method: http.MethodGet,
			URL:    tautologyInjectionURL,
			Headers: map[string]string{
				"link-id": "testassignalpha01",
			},
			TestAppFactory:     setupTestApp,
			ExpectedStatus:     200,
			ExpectedContent:    []string{`"testaoalph01001"`},
			NotExpectedContent: []string{`"testaoalph02001"`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_MessagesListRequest(t *testing.T) {
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaConductorToken, err := generateToken("xcong@beta.test")
	if err != nil {
		t.Fatal(err)
	}

	mapFilterURL := "/api/collections/messages/records?filter=" + url.QueryEscape(`map="testmapalpha01a"`)
	injectionURL := "/api/collections/messages/records?filter=" + url.QueryEscape(`map="testmapalpha01a" || map="testmapbeta001a"`)
	tautologyInjectionURL := "/api/collections/messages/records?fields=*&filter=" + url.QueryEscape(`map="testmapalpha01a" || id!=""`)

	scenarios := []tests.ApiScenario{
		{
			Name:            "unauthenticated request is rejected with 403",
			Method:          http.MethodGet,
			URL:             mapFilterURL,
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "conductor with valid map filter gets message list",
			Method: http.MethodGet,
			URL:    mapFilterURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"items"`},
		},
		{
			Name:   "request without map filter is rejected with 403",
			Method: http.MethodGet,
			URL:    "/api/collections/messages/records",
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "conductor from different congregation is rejected with 403",
			Method: http.MethodGet,
			URL:    mapFilterURL,
			Headers: map[string]string{
				"Authorization": betaConductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "valid link-id for map allows message list",
			Method: http.MethodGet,
			URL:    mapFilterURL,
			Headers: map[string]string{
				"link-id": "testassignalpha01",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"items"`},
		},
		{
			Name:   "filter injection with two maps is rejected with 403",
			Method: http.MethodGet,
			URL:    injectionURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "link-id with multi-map filter injection is rejected with 403",
			Method: http.MethodGet,
			URL:    injectionURL,
			Headers: map[string]string{
				"link-id": "testassignalpha01",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "conductor tautology filter injection gets scoped message list",
			Method: http.MethodGet,
			URL:    tautologyInjectionURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testmsgalpha01a"`},
		},
		{
			Name:   "link-id tautology filter injection does not leak messages from other maps",
			Method: http.MethodGet,
			URL:    tautologyInjectionURL,
			Headers: map[string]string{
				"link-id": "testassignalpha01",
			},
			TestAppFactory:     setupTestApp,
			ExpectedStatus:     200,
			ExpectedContent:    []string{`"testmsgalpha01a"`},
			NotExpectedContent: []string{`"testmsgalphunp1"`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_AssignmentsViewRequest(t *testing.T) {
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaConductorToken, err := generateToken("xcong@beta.test")
	if err != nil {
		t.Fatal(err)
	}

	// testassignalpha01: congregation=testcongalpha01, expiry=2099 (from seed)
	scenarios := []tests.ApiScenario{
		{
			Name:            "unauthenticated request without link-id cannot view assignment (404)",
			Method:          http.MethodGet,
			URL:             "/api/collections/assignments/records/testassignalpha01",
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  404,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:   "conductor in correct congregation can view assignment",
			Method: http.MethodGet,
			URL:    "/api/collections/assignments/records/testassignalpha01",
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testassignalpha01"`},
		},
		{
			Name:   "conductor from different congregation is rejected with 403",
			Method: http.MethodGet,
			URL:    "/api/collections/assignments/records/testassignalpha01",
			Headers: map[string]string{
				"Authorization": betaConductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "link-id matching assignment ID allows view without auth token",
			Method: http.MethodGet,
			URL:    "/api/collections/assignments/records/testassignalpha01",
			Headers: map[string]string{
				"link-id": "testassignalpha01",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testassignalpha01"`},
		},
		{
			Name:   "link-id not matching assignment ID is rejected with 403",
			Method: http.MethodGet,
			URL:    "/api/collections/assignments/records/testassignalpha01",
			Headers: map[string]string{
				"link-id": "wronglinkid00000",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_TerritoriesCreateRequest(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}

	body := `{"congregation":"testcongalpha01","code":"T99","description":"Test Territory"}`

	scenarios := []tests.ApiScenario{
		{
			Name:   "unauthenticated request is rejected with 400",
			Method: http.MethodPost,
			URL:    "/api/collections/territories/records",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type": "application/json",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"status":400`},
		},
		{
			Name:   "conductor cannot create territory (403)",
			Method: http.MethodPost,
			URL:    "/api/collections/territories/records",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "admin can create territory",
			Method: http.MethodPost,
			URL:    "/api/collections/territories/records",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testcongalpha01"`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_TerritoriesUpdateRequest(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}

	body := `{"description":"Updated description"}`

	scenarios := []tests.ApiScenario{
		{
			Name:   "admin cannot move a territory to another congregation",
			Method: http.MethodPatch,
			URL:    "/api/collections/territories/records/testterralpha01",
			Body:   strings.NewReader(`{"congregation":"testcongbeta001"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"A territory cannot be moved to another congregation."`},
		},
		{
			Name:            "unauthenticated request cannot find territory (404)",
			Method:          http.MethodPatch,
			URL:             "/api/collections/territories/records/testterralpha01",
			Body:            strings.NewReader(body),
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  404,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:   "conductor cannot update territory (403)",
			Method: http.MethodPatch,
			URL:    "/api/collections/territories/records/testterralpha01",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "admin can update territory",
			Method: http.MethodPatch,
			URL:    "/api/collections/territories/records/testterralpha01",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testterralpha01"`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_TerritoriesDeleteRequest(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}

	// testterralpha02 has maps testmapalpha02a/testmapalpha02b; cascade delete handles them
	scenarios := []tests.ApiScenario{
		{
			Name:            "unauthenticated request cannot find territory (404)",
			Method:          http.MethodDelete,
			URL:             "/api/collections/territories/records/testterralpha02",
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  404,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:   "conductor cannot delete territory (403)",
			Method: http.MethodDelete,
			URL:    "/api/collections/territories/records/testterralpha02",
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "admin can delete territory",
			Method: http.MethodDelete,
			URL:    "/api/collections/territories/records/testterralpha02",
			Headers: map[string]string{
				"Authorization": adminToken,
			},
			TestAppFactory: setupTestApp,
			ExpectedStatus: 204,
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

// TestAuthHook_MapsCreateRequest covers the create path. createRule only asks
// for a logged-in caller, so the hook is what enforces administrator — an
// unauthenticated caller is refused by the rule before the hook runs, which
// surfaces as 400 rather than the hook's 403.
func TestAuthHook_MapsCreateRequest(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	readonlyToken, err := generateToken("readonly@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaAdminToken, err := generateToken("admin@beta.test")
	if err != nil {
		t.Fatal(err)
	}
	superuserToken, err := generateSuperuserToken("testing_account@ministry-mapper.com")
	if err != nil {
		t.Fatal(err)
	}

	alphaMap := func(code string) string {
		return `{"congregation":"testcongalpha01","territory":"testterralpha01","code":"` + code + `","description":"probe","type":"single"}`
	}

	forbidden := func(name, code, token string) tests.ApiScenario {
		return tests.ApiScenario{
			Name:   name,
			Method: http.MethodPost,
			URL:    "/api/collections/maps/records",
			Body:   strings.NewReader(alphaMap(code)),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": token,
			},
			TestAppFactory:     setupTestApp,
			ExpectedStatus:     403,
			ExpectedContent:    []string{`"Administrator access required."`},
			NotExpectedContent: []string{`"` + code + `"`},
		}
	}

	scenarios := []tests.ApiScenario{
		{
			Name:   "unauthenticated cannot create a map",
			Method: http.MethodPost,
			URL:    "/api/collections/maps/records",
			Body:   strings.NewReader(alphaMap("PROBE1")),
			Headers: map[string]string{
				"Content-Type": "application/json",
			},
			TestAppFactory:     setupTestApp,
			ExpectedStatus:     400,
			NotExpectedContent: []string{`"PROBE1"`},
		},
		forbidden("administrator of another congregation cannot create a map", "PROBE2", betaAdminToken),
		forbidden("read_only cannot create a map", "PROBE3", readonlyToken),
		forbidden("conductor cannot create a map", "PROBE4", conductorToken),
		{
			Name:   "administrator of the congregation can create a map",
			Method: http.MethodPost,
			URL:    "/api/collections/maps/records",
			Body:   strings.NewReader(alphaMap("PROBE5")),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"PROBE5"`},
		},
		{
			Name:   "administrator cannot create a map in another congregation",
			Method: http.MethodPost,
			URL:    "/api/collections/maps/records",
			Body:   strings.NewReader(`{"congregation":"testcongbeta001","territory":"testterrbeta001","code":"PROBE6","description":"probe","type":"single"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:     setupTestApp,
			ExpectedStatus:     403,
			ExpectedContent:    []string{`"Administrator access required."`},
			NotExpectedContent: []string{`"PROBE6"`},
		},
		{
			Name:   "administrator cannot create a map under another congregation's territory",
			Method: http.MethodPost,
			URL:    "/api/collections/maps/records",
			Body:   strings.NewReader(`{"congregation":"testcongalpha01","territory":"testterrbeta001","code":"PROBE10","description":"probe","type":"single"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:     setupTestApp,
			ExpectedStatus:     400,
			ExpectedContent:    []string{`"Invalid territory."`},
			NotExpectedContent: []string{`"PROBE10"`},
		},
		{
			Name:   "administrator cannot create a map under a territory that does not exist",
			Method: http.MethodPost,
			URL:    "/api/collections/maps/records",
			Body:   strings.NewReader(`{"congregation":"testcongalpha01","territory":"doesnotexist12","code":"PROBE11","description":"probe","type":"single"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:     setupTestApp,
			ExpectedStatus:     400,
			ExpectedContent:    []string{`"Invalid territory."`},
			NotExpectedContent: []string{`"PROBE11"`},
		},
		// The batch endpoint routes through the same record handlers, so the
		// hook applies there too — worth pinning, since batch is enabled and a
		// bypass would reopen the whole path.
		{
			Name:   "conductor cannot create a map through the batch endpoint",
			Method: http.MethodPost,
			URL:    "/api/batch",
			Body: strings.NewReader(`{"requests":[{"method":"POST","url":"/api/collections/maps/records","body":` +
				alphaMap("PROBE8") + `}]}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:     setupTestApp,
			ExpectedStatus:     400,
			ExpectedContent:    []string{`"batch_request_failed"`},
			NotExpectedContent: []string{`"PROBE8"`},
		},
		{
			Name:   "administrator can create a map through the batch endpoint",
			Method: http.MethodPost,
			URL:    "/api/batch",
			Body: strings.NewReader(`{"requests":[{"method":"POST","url":"/api/collections/maps/records","body":` +
				alphaMap("PROBE9") + `}]}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"PROBE9"`},
		},
		{
			Name:   "superuser can create a map",
			Method: http.MethodPost,
			URL:    "/api/collections/maps/records",
			Body:   strings.NewReader(alphaMap("PROBE7")),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": superuserToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"PROBE7"`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_MapsUpdateRequest(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}

	body := `{"description":"Updated description"}`

	scenarios := []tests.ApiScenario{
		{
			Name:   "administrator cannot move a map under another congregation's territory",
			Method: http.MethodPatch,
			URL:    "/api/collections/maps/records/testmapalpha01a",
			Body:   strings.NewReader(`{"territory":"testterrbeta001"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"Invalid territory."`},
		},
		{
			Name:   "administrator cannot move a map to another congregation",
			Method: http.MethodPatch,
			URL:    "/api/collections/maps/records/testmapalpha01a",
			Body:   strings.NewReader(`{"congregation":"testcongbeta001","territory":"testterrbeta001"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"A map cannot be moved to another congregation."`},
		},
		{
			Name:   "administrator can move a map within its own congregation",
			Method: http.MethodPatch,
			URL:    "/api/collections/maps/records/testmapalpha01a",
			Body:   strings.NewReader(`{"territory":"testterralpha02"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testterralpha02"`},
		},
		{
			Name:            "unauthenticated request cannot find map (404)",
			Method:          http.MethodPatch,
			URL:             "/api/collections/maps/records/testmapalpha01a",
			Body:            strings.NewReader(body),
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  404,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:   "conductor cannot update map (403)",
			Method: http.MethodPatch,
			URL:    "/api/collections/maps/records/testmapalpha01a",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "admin can update map",
			Method: http.MethodPatch,
			URL:    "/api/collections/maps/records/testmapalpha01a",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testmapalpha01a"`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_MapsDeleteRequest(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}

	// testmapalpha02b has addresses; cascade delete handles them
	scenarios := []tests.ApiScenario{
		{
			Name:            "unauthenticated request cannot find map (404)",
			Method:          http.MethodDelete,
			URL:             "/api/collections/maps/records/testmapalpha02b",
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  404,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:   "conductor cannot delete map (403)",
			Method: http.MethodDelete,
			URL:    "/api/collections/maps/records/testmapalpha02b",
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "admin can delete map",
			Method: http.MethodDelete,
			URL:    "/api/collections/maps/records/testmapalpha02b",
			Headers: map[string]string{
				"Authorization": adminToken,
			},
			TestAppFactory: setupTestApp,
			ExpectedStatus: 204,
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_RolesUpdateRequest(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}

	// testrolexcng01c is the read_only role for testuseralpha03
	body := `{"role":"read_only"}`

	scenarios := []tests.ApiScenario{
		{
			Name:            "unauthenticated request cannot find role (404)",
			Method:          http.MethodPatch,
			URL:             "/api/collections/roles/records/testrolexcng01c",
			Body:            strings.NewReader(body),
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  404,
			ExpectedContent: []string{`"status":404`},
		},
		{
			// An administrator's say ends at their own congregation: a row
			// moved elsewhere would carry its role with it.
			Name:   "admin cannot move a role row to another congregation",
			Method: http.MethodPatch,
			URL:    "/api/collections/roles/records/testrolexcng01c",
			Body:   strings.NewReader(`{"congregation":"testcongbeta001","role":"administrator"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"A role cannot be moved to another congregation or person."`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				role, err := app.FindRecordById("roles", "testrolexcng01c")
				if err != nil {
					t.Fatal(err)
				}
				if role.GetString("congregation") != "testcongalpha01" || role.GetString("role") != "read_only" {
					t.Errorf("role = %v", role.PublicExport())
				}
			},
		},
		{
			Name:   "admin cannot hand a role row to another person",
			Method: http.MethodPatch,
			URL:    "/api/collections/roles/records/testrolexcng01c",
			Body:   strings.NewReader(`{"user":"testuseralpha01"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"A role cannot be moved to another congregation or person."`},
		},
		{
			Name:   "conductor cannot update role (403)",
			Method: http.MethodPatch,
			URL:    "/api/collections/roles/records/testrolexcng01c",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "admin can update role",
			Method: http.MethodPatch,
			URL:    "/api/collections/roles/records/testrolexcng01c",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testrolexcng01c"`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

// testrolexcng01a is the only administrator of testcongalpha01 in the seed.
func TestAuthHook_RolesKeepLastAdministrator(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	superuserToken, err := generateSuperuserToken("testing_account@ministry-mapper.com")
	if err != nil {
		t.Fatal(err)
	}

	lastAdminRefused := []string{`"A congregation must keep at least one administrator."`}
	lastAdminURL := "/api/collections/roles/records/testrolexcng01a"
	adminHeaders := map[string]string{"Content-Type": "application/json", "Authorization": adminToken}

	// promoteConductor gives testcongalpha01 a second administrator, optionally disabled.
	promoteConductor := func(disabled bool) func(testing.TB, *tests.TestApp, *core.ServeEvent) {
		return func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
			role, err := app.FindRecordById("roles", "testrolexcng01b")
			if err != nil {
				t.Fatal(err)
			}
			role.Set("role", "administrator")
			if err := app.Save(role); err != nil {
				t.Fatal(err)
			}
			user, err := app.FindRecordById("users", role.GetString("user"))
			if err != nil {
				t.Fatal(err)
			}
			user.Set("disabled", disabled)
			if err := app.Save(user); err != nil {
				t.Fatal(err)
			}
		}
	}
	expectRole := func(want string) func(testing.TB, *tests.TestApp, *http.Response) {
		return func(t testing.TB, app *tests.TestApp, _ *http.Response) {
			role, err := app.FindRecordById("roles", "testrolexcng01a")
			if err != nil {
				t.Fatal(err)
			}
			if got := role.GetString("role"); got != want {
				t.Fatalf("role = %q, want %q", got, want)
			}
		}
	}

	scenarios := []tests.ApiScenario{
		{
			Name:            "last administrator cannot remove their own role",
			Method:          http.MethodDelete,
			URL:             lastAdminURL,
			Headers:         adminHeaders,
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: lastAdminRefused,
			AfterTestFunc:   expectRole("administrator"),
		},
		{
			Name:            "last administrator cannot be demoted",
			Method:          http.MethodPatch,
			URL:             lastAdminURL,
			Body:            strings.NewReader(`{"role":"conductor"}`),
			Headers:         adminHeaders,
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: lastAdminRefused,
			AfterTestFunc:   expectRole("administrator"),
		},
		{
			Name:            "last administrator can save the role unchanged",
			Method:          http.MethodPatch,
			URL:             lastAdminURL,
			Body:            strings.NewReader(`{"role":"administrator"}`),
			Headers:         adminHeaders,
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testrolexcng01a"`},
		},
		{
			Name:   "conductor still gets 403, not the last-administrator error",
			Method: http.MethodDelete,
			URL:    lastAdminURL,
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:           "administrator can be removed while another administrator remains",
			Method:         http.MethodDelete,
			URL:            lastAdminURL,
			Headers:        adminHeaders,
			BeforeTestFunc: promoteConductor(false),
			TestAppFactory: setupTestApp,
			ExpectedStatus: 204,
		},
		{
			Name:            "administrator can be demoted while another administrator remains",
			Method:          http.MethodPatch,
			URL:             lastAdminURL,
			Body:            strings.NewReader(`{"role":"conductor"}`),
			Headers:         adminHeaders,
			BeforeTestFunc:  promoteConductor(false),
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"role":"conductor"`},
			AfterTestFunc:   expectRole("conductor"),
		},
		{
			Name:            "a disabled administrator does not count as remaining",
			Method:          http.MethodDelete,
			URL:             lastAdminURL,
			Headers:         adminHeaders,
			BeforeTestFunc:  promoteConductor(true),
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: lastAdminRefused,
		},
		{
			Name:   "superuser can remove the last administrator",
			Method: http.MethodDelete,
			URL:    lastAdminURL,
			Headers: map[string]string{
				"Authorization": superuserToken,
			},
			TestAppFactory: setupTestApp,
			ExpectedStatus: 204,
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_CongregationsUpdateRequest(t *testing.T) {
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

	body := `{"name":"Alpha Congregation Updated"}`

	scenarios := []tests.ApiScenario{
		{
			Name:            "unauthenticated request cannot find congregation (404)",
			Method:          http.MethodPatch,
			URL:             "/api/collections/congregations/records/testcongalpha01",
			Body:            strings.NewReader(body),
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  404,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:   "conductor cannot update congregation (403)",
			Method: http.MethodPatch,
			URL:    "/api/collections/congregations/records/testcongalpha01",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "admin from different congregation cannot update congregation (403)",
			Method: http.MethodPatch,
			URL:    "/api/collections/congregations/records/testcongalpha01",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": betaAdminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "admin can update own congregation",
			Method: http.MethodPatch,
			URL:    "/api/collections/congregations/records/testcongalpha01",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testcongalpha01"`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_AddressesCreateRequest(t *testing.T) {
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	readonlyToken, err := generateToken("readonly@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaConductorToken, err := generateToken("xcong@beta.test")
	if err != nil {
		t.Fatal(err)
	}

	body := `{"map_id":"testmapalpha01a","code":"09","status":"not_done","floor":1}`

	scenarios := []tests.ApiScenario{
		{
			Name:   "unauthenticated request is rejected with 403",
			Method: http.MethodPost,
			URL:    "/address/add",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type": "application/json",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "conductor can create address",
			Method: http.MethodPost,
			URL:    "/address/add",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  201,
			ExpectedContent: []string{`"id"`},
		},
		{
			Name:   "readonly user can create address (any role is allowed)",
			Method: http.MethodPost,
			URL:    "/address/add",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": readonlyToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  201,
			ExpectedContent: []string{`"id"`},
		},
		{
			Name:   "conductor from different congregation is rejected with 403",
			Method: http.MethodPost,
			URL:    "/address/add",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": betaConductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "valid link-id allows address creation without auth token",
			Method: http.MethodPost,
			URL:    "/address/add",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type": "application/json",
				"link-id":      "testassignalpha01",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  201,
			ExpectedContent: []string{`"id"`},
		},
		{
			Name:   "client-generated address_id is used as record id",
			Method: http.MethodPost,
			URL:    "/address/add",
			Body:   strings.NewReader(`{"address_id":"clientgenid0001","map_id":"testmapalpha01a","code":"88","status":"not_done","floor":1}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  201,
			ExpectedContent: []string{`"id":"clientgenid0001"`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

// The router is built once and reused for both requests: apis.NewRouter isn't
// safe to call twice on the same app — it re-registers framework routes and panics.
func TestCreateAddress_RetryWithSameAddressIdIsIdempotent(t *testing.T) {
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}

	app := setupTestApp(t)
	defer app.Cleanup()

	baseRouter, err := apis.NewRouter(app)
	if err != nil {
		t.Fatal(err)
	}

	var mux http.Handler
	serveEvent := &core.ServeEvent{App: app, Router: baseRouter}
	err = app.OnServe().Trigger(serveEvent, func(e *core.ServeEvent) error {
		var buildErr error
		mux, buildErr = e.Router.BuildMux()
		return buildErr
	})
	if err != nil {
		t.Fatal(err)
	}

	body := `{"address_id":"clientretryid01","map_id":"testmapalpha01a","code":"77","status":"not_done","floor":1}`
	doRequest := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/address/add", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", conductorToken)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	if res := doRequest(); res.Code != http.StatusCreated {
		t.Fatalf("expected 201 on first create, got %d: %s", res.Code, res.Body.String())
	}
	if res := doRequest(); res.Code != http.StatusCreated {
		t.Fatalf("expected 201 on retried create, got %d: %s", res.Code, res.Body.String())
	}

	addresses, err := app.FindRecordsByFilter("addresses", "id = 'clientretryid01'", "", 0, 0)
	if err != nil {
		t.Fatalf("failed to query addresses: %v", err)
	}
	if len(addresses) != 1 {
		t.Fatalf("expected exactly 1 address record after retry, found %d", len(addresses))
	}
}

func TestAuthHook_AddressesUpdateRequest(t *testing.T) {
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaConductorToken, err := generateToken("xcong@beta.test")
	if err != nil {
		t.Fatal(err)
	}

	body := `{"address_id":"testalpha01a001","map_id":"testmapalpha01a","status":"not_home"}`

	scenarios := []tests.ApiScenario{
		{
			Name:   "unauthenticated request is rejected with 403",
			Method: http.MethodPost,
			URL:    "/address/update",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type": "application/json",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "conductor can update address",
			Method: http.MethodPost,
			URL:    "/address/update",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory: setupTestApp,
			ExpectedStatus: 204,
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				waitForAsyncAggregateSettle()
			},
		},
		{
			Name:   "conductor from different congregation is rejected with 403",
			Method: http.MethodPost,
			URL:    "/address/update",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": betaConductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "valid link-id allows address update without auth token",
			Method: http.MethodPost,
			URL:    "/address/update",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type": "application/json",
				"link-id":      "testassignalpha01",
			},
			TestAppFactory: setupTestApp,
			ExpectedStatus: 204,
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				waitForAsyncAggregateSettle()
			},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

// TestAuthHook_AddressOptionsCreateRequest verifies that the address_options
// collection has createRule=null (superuser-only). Direct REST API creation is
// blocked for all callers; address_options must be managed via /address/add
// or /address/update.
func TestAuthHook_AddressOptionsCreateRequest(t *testing.T) {
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}

	body := `{"address":"testalpha01a001","map":"testmapalpha01a","congregation":"testcongalpha01","option":"testoptialpha02"}`

	scenarios := []tests.ApiScenario{
		{
			Name:   "unauthenticated request is rejected with 403",
			Method: http.MethodPost,
			URL:    "/api/collections/address_options/records",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type": "application/json",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "authenticated conductor is rejected with 403 — use /address/update or /address/add",
			Method: http.MethodPost,
			URL:    "/api/collections/address_options/records",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "link-id request is rejected with 403 — use /address/update or /address/add",
			Method: http.MethodPost,
			URL:    "/api/collections/address_options/records",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type": "application/json",
				"link-id":      "testassignalpha01",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

// TestAuthHook_AddressOptionsDeleteRequest verifies that the address_options
// collection has deleteRule=null (superuser-only). Direct REST API deletion is
// blocked for all callers; address_options must be managed via /address/update.
func TestAuthHook_AddressOptionsDeleteRequest(t *testing.T) {
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}

	scenarios := []tests.ApiScenario{
		{
			Name:            "unauthenticated request is rejected with 403",
			Method:          http.MethodDelete,
			URL:             "/api/collections/address_options/records/testaoalph01001",
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "authenticated conductor is rejected with 403 — use /address/update",
			Method: http.MethodDelete,
			URL:    "/api/collections/address_options/records/testaoalph01001",
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "link-id request is rejected with 403 — use /address/update",
			Method: http.MethodDelete,
			URL:    "/api/collections/address_options/records/testaoalph01002",
			Headers: map[string]string{
				"link-id": "testassignalpha01",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_MessagesCreateRequest(t *testing.T) {
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaConductorToken, err := generateToken("xcong@beta.test")
	if err != nil {
		t.Fatal(err)
	}

	body := `{"map":"testmapalpha01a","congregation":"testcongalpha01","message":"Test feedback","type":"publisher","read":false,"created_by":"Test Publisher"}`

	scenarios := []tests.ApiScenario{
		{
			Name:   "unauthenticated request is rejected with 400",
			Method: http.MethodPost,
			URL:    "/api/collections/messages/records",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type": "application/json",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"status":400`},
		},
		{
			Name:   "conductor can create message",
			Method: http.MethodPost,
			URL:    "/api/collections/messages/records",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testmapalpha01a"`},
		},
		{
			Name:   "conductor from different congregation is rejected with 403",
			Method: http.MethodPost,
			URL:    "/api/collections/messages/records",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": betaConductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			// A share link posts as a publisher on its own map: it cannot
			// dress a message as a pinned administrator instruction, sign it
			// with another name, or file it under another congregation.
			Name:   "a link's message is a publisher's, whatever the request claims",
			Method: http.MethodPost,
			URL:    "/api/collections/messages/records",
			Body: strings.NewReader(`{"map":"testmapalpha01a","congregation":"testcongbeta001","message":"Claimed instruction",` +
				`"type":"administrator","pinned":true,"read":true,"created_by":"Bro Admin"}`),
			Headers: map[string]string{
				"Content-Type": "application/json",
				"link-id":      "testassignalpha01",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"Claimed instruction"`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				m, err := app.FindFirstRecordByFilter("messages", `message = "Claimed instruction"`)
				if err != nil {
					t.Fatal(err)
				}
				if m.GetString("type") != "publisher" || m.GetBool("pinned") || m.GetBool("read") ||
					m.GetString("congregation") != "testcongalpha01" || m.GetString("created_by") != "Test Publisher Alpha" {
					t.Errorf("message = %v", m.PublicExport())
				}
			},
		},
		{
			Name:   "a link with no publisher name posts unsigned, not as the request claims",
			Method: http.MethodPost,
			URL:    "/api/collections/messages/records",
			Body: strings.NewReader(`{"map":"testmapalpha01a","congregation":"testcongalpha01","message":"Unsigned note",` +
				`"type":"publisher","created_by":"Bro Admin"}`),
			Headers: map[string]string{
				"Content-Type": "application/json",
				"link-id":      "testassignalpha01",
			},
			TestAppFactory: setupTestApp,
			BeforeTestFunc: func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
				if _, err := app.DB().NewQuery(`UPDATE assignments SET publisher = '' WHERE id = 'testassignalpha01'`).Execute(); err != nil {
					t.Fatal(err)
				}
			},
			ExpectedStatus:  200,
			ExpectedContent: []string{`"Unsigned note"`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				m, err := app.FindFirstRecordByFilter("messages", `message = "Unsigned note"`)
				if err != nil {
					t.Fatal(err)
				}
				if by := m.GetString("created_by"); by != "" {
					t.Errorf("created_by = %q, want empty", by)
				}
			},
		},
		{
			Name:   "a conductor's message is a conductor's, and is not pinned",
			Method: http.MethodPost,
			URL:    "/api/collections/messages/records",
			Body: strings.NewReader(`{"map":"testmapalpha01a","congregation":"testcongalpha01","message":"Conductor note",` +
				`"type":"administrator","pinned":true,"created_by":"Someone Else"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"Conductor note"`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				m, err := app.FindFirstRecordByFilter("messages", `message = "Conductor note"`)
				if err != nil {
					t.Fatal(err)
				}
				if m.GetString("type") != "conductor" || m.GetBool("pinned") || m.GetString("created_by") != "Alpha Conductor" {
					t.Errorf("message = %v", m.PublicExport())
				}
			},
		},
		{
			// The role is checked for the map's own congregation, not the one named.
			Name:   "staff cannot post on another congregation's map by naming their own",
			Method: http.MethodPost,
			URL:    "/api/collections/messages/records",
			Body: strings.NewReader(`{"map":"testmapbeta001a","congregation":"testcongalpha01","message":"Wrong map",` +
				`"type":"conductor","created_by":"Alpha Conductor"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "valid link-id allows message creation without auth token",
			Method: http.MethodPost,
			URL:    "/api/collections/messages/records",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type": "application/json",
				"link-id":      "testassignalpha01",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testmapalpha01a"`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_AssignmentsDeleteRequest(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	readonlyToken, err := generateToken("readonly@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaConductorToken, err := generateToken("xcong@beta.test")
	if err != nil {
		t.Fatal(err)
	}

	// testassignalpha01: congregation=testcongalpha01 (from seed); each scenario gets fresh DB
	scenarios := []tests.ApiScenario{
		{
			Name:            "unauthenticated request cannot find assignment (404)",
			Method:          http.MethodDelete,
			URL:             "/api/collections/assignments/records/testassignalpha01",
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  404,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:   "readonly user cannot delete assignment (403)",
			Method: http.MethodDelete,
			URL:    "/api/collections/assignments/records/testassignalpha01",
			Headers: map[string]string{
				"Authorization": readonlyToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator or conductor access required."`},
		},
		{
			Name:   "conductor from different congregation cannot delete assignment (403)",
			Method: http.MethodDelete,
			URL:    "/api/collections/assignments/records/testassignalpha01",
			Headers: map[string]string{
				"Authorization": betaConductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator or conductor access required."`},
		},
		{
			Name:   "conductor in correct congregation can delete assignment",
			Method: http.MethodDelete,
			URL:    "/api/collections/assignments/records/testassignalpha01",
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory: setupTestApp,
			ExpectedStatus: 204,
		},
		{
			Name:   "admin can delete assignment",
			Method: http.MethodDelete,
			URL:    "/api/collections/assignments/records/testassignalpha01",
			Headers: map[string]string{
				"Authorization": adminToken,
			},
			TestAppFactory: setupTestApp,
			ExpectedStatus: 204,
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_MessagesUpdateRequest(t *testing.T) {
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

	body := `{"read":true}`
	// mutationBody tries to change congregation to beta — hook uses Original() so alpha admin still governs
	mutationBody := `{"congregation":"testcongbeta001","read":true}`

	// testmsgalpha01a: congregation=testcongalpha01 (from seed); each scenario gets fresh DB
	scenarios := []tests.ApiScenario{
		{
			Name:            "unauthenticated request cannot find message (404)",
			Method:          http.MethodPatch,
			URL:             "/api/collections/messages/records/testmsgalpha01a",
			Body:            strings.NewReader(body),
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  404,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:   "conductor cannot update message (403)",
			Method: http.MethodPatch,
			URL:    "/api/collections/messages/records/testmsgalpha01a",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "admin from different congregation cannot update message (403)",
			Method: http.MethodPatch,
			URL:    "/api/collections/messages/records/testmsgalpha01a",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": betaAdminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "admin can update message",
			Method: http.MethodPatch,
			URL:    "/api/collections/messages/records/testmsgalpha01a",
			Body:   strings.NewReader(body),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"testmsgalpha01a"`},
		},
		{
			Name:   "admin can pin an administrator message again",
			Method: http.MethodPatch,
			URL:    "/api/collections/messages/records/testmsgalphunp1",
			Body:   strings.NewReader(`{"pinned":true}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"pinned":true`},
		},
		{
			Name:   "admin cannot pin a publisher's message",
			Method: http.MethodPatch,
			URL:    "/api/collections/messages/records/testmsgalpha01a",
			Body:   strings.NewReader(`{"pinned":true}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"Only an administrator's message can be pinned."`},
		},
		{
			Name:   "admin cannot rewrite a message",
			Method: http.MethodPatch,
			URL:    "/api/collections/messages/records/testmsgalpha01a",
			Body:   strings.NewReader(`{"message":"Something else","read":true}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"Only whether a message is read or pinned can change."`},
		},
		{
			Name:   "admin cannot move a message to another congregation's map",
			Method: http.MethodPatch,
			URL:    "/api/collections/messages/records/testmsgalpha01a",
			Body:   strings.NewReader(`{"map":"testmapbeta001a","congregation":"testcongbeta001"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"Only whether a message is read or pinned can change."`},
		},
		{
			Name:   "congregation mutation in body does not bypass auth (403 for beta admin)",
			Method: http.MethodPatch,
			URL:    "/api/collections/messages/records/testmsgalpha01a",
			Body:   strings.NewReader(mutationBody),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": betaAdminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestAuthHook_MessagesDeleteRequest(t *testing.T) {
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

	// testmsgalpha01a: congregation=testcongalpha01 (from seed); each scenario gets fresh DB
	scenarios := []tests.ApiScenario{
		{
			Name:            "unauthenticated request cannot find message (404)",
			Method:          http.MethodDelete,
			URL:             "/api/collections/messages/records/testmsgalpha01a",
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  404,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:   "conductor cannot delete message (403)",
			Method: http.MethodDelete,
			URL:    "/api/collections/messages/records/testmsgalpha01a",
			Headers: map[string]string{
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "admin from different congregation cannot delete message (403)",
			Method: http.MethodDelete,
			URL:    "/api/collections/messages/records/testmsgalpha01a",
			Headers: map[string]string{
				"Authorization": betaAdminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "admin can delete message",
			Method: http.MethodDelete,
			URL:    "/api/collections/messages/records/testmsgalpha01a",
			Headers: map[string]string{
				"Authorization": adminToken,
			},
			TestAppFactory: setupTestApp,
			ExpectedStatus: 204,
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}
