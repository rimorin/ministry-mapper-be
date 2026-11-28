//go:build testdata

package setup

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ministry-mapper/internal/handlers"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
)

func TestHandleOptionUpdate(t *testing.T) {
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

	validPayload := `{
		"congregation":"testcongalpha01",
		"options":[
			{"id":"testoptialpha01","code":"NH","description":"Not Home","sequence":1,"is_default":false,"is_countable":true},
			{"id":"testoptialpha02","code":"DNC","description":"Do Not Call","sequence":2,"is_default":false,"is_countable":false},
			{"id":"testoptialpha03","code":"LN","description":"Language Note Updated","sequence":3,"is_default":true,"is_countable":true}
		]
	}`

	noDefaultPayload := `{
		"congregation":"testcongalpha01",
		"options":[
			{"id":"testoptialpha01","code":"NH","description":"Not Home","sequence":1,"is_default":false,"is_countable":true},
			{"id":"testoptialpha02","code":"DNC","description":"Do Not Call","sequence":2,"is_default":false,"is_countable":false},
			{"id":"testoptialpha03","code":"LN","description":"Language Note","sequence":3,"is_default":false,"is_countable":true}
		]
	}`

	scenarios := []tests.ApiScenario{
		{
			Name:   "no auth is rejected with 401",
			Method: http.MethodPost,
			URL:    "/options/update",
			Body:   strings.NewReader(validPayload),
			Headers: map[string]string{
				"Content-Type": "application/json",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  401,
			ExpectedContent: []string{`"status":401`},
		},
		{
			Name:   "conductor cannot update options (403)",
			Method: http.MethodPost,
			URL:    "/options/update",
			Body:   strings.NewReader(validPayload),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "admin from different congregation cannot update options (403)",
			Method: http.MethodPost,
			URL:    "/options/update",
			Body:   strings.NewReader(validPayload),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": betaAdminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:   "no default option returns 400",
			Method: http.MethodPost,
			URL:    "/options/update",
			Body:   strings.NewReader(noDefaultPayload),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"Exactly one option must be marked as default."`},
		},
		{
			// Caught inside the transaction rather than by the up-front payload
			// validation: "NH" collides with an existing option that is not part of
			// this batch. It is the admin's mistake, so it must be a 400 — it used
			// to surface as a 500, which also meant Sentry logged every occurrence.
			Name:   "code colliding with an existing option returns 400",
			Method: http.MethodPost,
			URL:    "/options/update",
			Body: strings.NewReader(`{
				"congregation":"testcongalpha01",
				"options":[
					{"code":"NH","description":"Duplicate of seeded NH","sequence":9,"is_default":true,"is_countable":true}
				]
			}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`already exists for another option`},
		},
		{
			Name:   "valid options update returns 200",
			Method: http.MethodPost,
			URL:    "/options/update",
			Body:   strings.NewReader(validPayload),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"Options processed successfully"`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestHandleGenerateReport(t *testing.T) {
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
			Name:   "no auth is rejected with 401",
			Method: http.MethodPost,
			URL:    "/report/generate",
			Body:   strings.NewReader(`{"congregation":"testcongalpha01"}`),
			Headers: map[string]string{
				"Content-Type": "application/json",
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  401,
			ExpectedContent: []string{`"status":401`},
		},
		{
			Name:   "conductor is not admin so report returns 403",
			Method: http.MethodPost,
			URL:    "/report/generate",
			Body:   strings.NewReader(`{"congregation":"testcongalpha01"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": conductorToken,
			},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Not an administrator for this congregation."`},
		},
		{
			Name:   "admin can trigger report generation (202)",
			Method: http.MethodPost,
			URL:    "/report/generate",
			Body:   strings.NewReader(`{"congregation":"testcongalpha01"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory: setupTestApp,
			BeforeTestFunc: func(t testing.TB, app *tests.TestApp, e *core.ServeEvent) {
				// The real generator runs in the background; without a mail key it
				// fails fast at the send step instead of retrying for 14s.
				t.Setenv("MAILERSEND_API_KEY", "")
			},
			ExpectedStatus:  202,
			ExpectedContent: []string{`"Report generation started. You will receive an email shortly."`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				// The in-flight marker must be released once the background job ends.
				key := handlers.ReportInflightKey("testcongalpha01")
				deadline := time.Now().Add(5 * time.Second)
				for app.Store().Has(key) && time.Now().Before(deadline) {
					time.Sleep(50 * time.Millisecond)
				}
				if app.Store().Has(key) {
					t.Errorf("in-flight marker %q still set 5s after the report job started", key)
				}
			},
		},
		{
			Name:   "second report for a congregation already in flight returns 409",
			Method: http.MethodPost,
			URL:    "/report/generate",
			Body:   strings.NewReader(`{"congregation":"testcongalpha01"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory: setupTestApp,
			BeforeTestFunc: func(t testing.TB, app *tests.TestApp, e *core.ServeEvent) {
				app.Store().Set(handlers.ReportInflightKey("testcongalpha01"), "other-request")
			},
			ExpectedStatus:  409,
			ExpectedContent: []string{`"A report for this congregation is already being generated."`},
		},
		{
			Name:   "in-flight marker for another congregation does not block",
			Method: http.MethodPost,
			URL:    "/report/generate",
			Body:   strings.NewReader(`{"congregation":"testcongalpha01"}`),
			Headers: map[string]string{
				"Content-Type":  "application/json",
				"Authorization": adminToken,
			},
			TestAppFactory: setupTestApp,
			BeforeTestFunc: func(t testing.TB, app *tests.TestApp, e *core.ServeEvent) {
				t.Setenv("MAILERSEND_API_KEY", "")
				app.Store().Set(handlers.ReportInflightKey("testcongbeta001"), "other-request")
			},
			ExpectedStatus:  202,
			ExpectedContent: []string{`"Report generation started. You will receive an email shortly."`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestHandleDBHealth(t *testing.T) {
	scenarios := []tests.ApiScenario{
		{
			Name:            "health check returns 200 without auth",
			Method:          http.MethodGet,
			URL:             "/api/db-health",
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"code":200`, `"Database is healthy."`, `"data":{}`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

// PocketBase's daily WAL checkpoint and startup migrations hold its one write
// connection; the health check must not queue behind them.
func TestHandleDBHealthDoesNotWaitForTheWriteConnection(t *testing.T) {
	app := setupTestApp(t)
	defer app.Cleanup()

	held, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- app.RunInTransaction(func(core.App) error {
			close(held)
			<-release
			return nil
		})
	}()
	<-held
	defer func() {
		close(release)
		<-done
	}()

	rec := httptest.NewRecorder()
	e := &core.RequestEvent{App: app}
	e.Request = httptest.NewRequest(http.MethodGet, "/api/db-health", nil)
	e.Response = rec

	finished := make(chan error, 1)
	go func() { finished <- handlers.HandleDBHealth(e, app) }()
	select {
	case err := <-finished:
		if err != nil || rec.Code != http.StatusOK {
			t.Fatalf("health check: status %d, error %v; want 200", rec.Code, err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("health check waited for the write connection")
	}
}
