//go:build testdata

package setup

import (
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
)

// Routes that change nothing worth an audit row, and why.
var notAudited = map[string]string{
	"/link/map":            "reads the map a link opens",
	"/map/addresses":       "reads",
	"/map/codes":           "reads",
	"/assignments/mine":    "reads",
	"/messages/inbox":      "reads",
	"/user/search":         "reads",
	"/push/key":            "reads",
	"/push/subscribe":      "a phone's push address, not congregation data",
	"/push/unsubscribe":    "a phone's push address, not congregation data",
	"/assistant/ask":       "reads; the browser saves what a card proposes, which the record hooks record",
	"/assistant/feedback":  "which account a typed name meant, for the assistant's next guess",
	"/assistant/history":   "the asker's own assistant conversations",
	"/auth/apple/callback": "hands the sign-in on to PocketBase, whose sign-in is recorded",
}

type auditedRoute struct {
	email  string
	body   string
	action string
	status int
}

var auditedRoutes = map[string]auditedRoute{
	"/address/update":       {"admin@alpha.test", `{"address_id":"testalpha01a001","map_id":"testmapalpha01a","status":"not_done","notes":"gate code 1234"}`, "address.notes", 204},
	"/address/add":          {"admin@alpha.test", `{"map_id":"testmapalpha01a","code":"09","status":"not_done","floor":1}`, "address.add", 201},
	"/map/code/add":         {"admin@alpha.test", `{"map":"testmapalpha01b","codes":["77"]}`, "map.codes_add", 200},
	"/map/codes/update":     {"admin@alpha.test", `{"map":"testmapalpha01a","codes":[{"code":"10","sequence":5},{"code":"11","sequence":4},{"code":"12","sequence":3},{"code":"13","sequence":2},{"code":"14","sequence":1}]}`, "map.codes_reorder", 200},
	"/map/code/delete":      {"admin@alpha.test", `{"code":"10","map":"testmapalpha01a"}`, "map.code_delete", 200},
	"/map/code/rename":      {"admin@alpha.test", `{"map":"testmapalpha01a","from":"10","to":"10A"}`, "map.code_rename", 200},
	"/map/floor/add":        {"admin@alpha.test", `{"map":"testmapalpha01b","add_higher":true}`, "map.floor_add", 200},
	"/map/floor/remove":     {"admin@alpha.test", `{"map":"testmapalphcf01","floor":2}`, "map.floor_remove", 200},
	"/map/reset":            {"admin@alpha.test", `{"map":"testmapalpha01a"}`, "map.reset", 200},
	"/map/add":              {"admin@alpha.test", `{"territory":"testterralpha01","congregation":"testcongalpha01","type":"single","floors":1,"name":"Blk 888 Test","coordinates":"1.3714,103.8494","sequence":"01,02,03"}`, "map.create", 200},
	"/map/territory/update": {"admin@alpha.test", `{"map":"testmapalpha01a","new_territory":"testterralpha02"}`, "map.move", 200},
	"/maps/sequence":        {"admin@alpha.test", `{"territory_id":"testterralpha01","map_ids":["testmapalpha01a","testmapalpha01b","testmapalphsc01","testmapalphcf01"]}`, "territory.maps_reorder", 200},
	"/territory/reset":      {"admin@alpha.test", `{"territory":"testterralpha01"}`, "territory.reset", 200},
	"/territory/delete":     {"admin@alpha.test", `{"territory":"testterralpha02"}`, "territory.delete", 200},
	"/territory/link":       {"conductor@alpha.test", `{"territory":"testterralpha01","coordinates":{"lat":1.3521,"lng":103.8198},"publisher":"Test Publisher"}`, "link.create", 200},
	"/assignment/assignees": {"admin@alpha.test", `{"assignment":"` + publisherLinkID + `","assignees":["` + publisherUserID + `","` + readOnlyUserID + `"]}`, "link.members", 200},
	"/user/invite":          {"admin@alpha.test", `{"congregation":"testcongalpha01","email":"new@example.test","name":"New Person","role":"publisher"}`, "member.invite", 200},
	"/options/update":       {"admin@alpha.test", `{"congregation":"testcongalpha01","options":[{"id":"testoptialpha01","code":"NH","description":"Not Home","sequence":1,"is_default":false,"is_countable":true},{"id":"testoptialpha02","code":"DNC","description":"Do Not Call","sequence":2,"is_default":false,"is_countable":false},{"id":"testoptialpha03","code":"LN","description":"Language Note Updated","sequence":3,"is_default":true,"is_countable":true}]}`, "options.update", 200},
	"/report/generate":      {"admin@alpha.test", `{"congregation":"testcongalpha01"}`, "report.request", 202},
}

func auditRows(t testing.TB, app core.App, action string) []*core.Record {
	t.Helper()
	rows, err := app.FindRecordsByFilter("audit_log", "action = {:action}", "-created", 0, 0, dbx.Params{"action": action})
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// A write route added later must either write its row or say here why not.
func TestAudit_EveryPostRouteIsAccountedFor(t *testing.T) {
	source, err := os.ReadFile("routes.go")
	if err != nil {
		t.Fatal(err)
	}
	paths := regexp.MustCompile(`(?:authRoute|e\.Router\.POST)\("(/[^"]+)"`).FindAllStringSubmatch(string(source), -1)
	if len(paths) < 20 {
		t.Fatalf("found only %d routes in routes.go; has the registration changed?", len(paths))
	}
	for _, match := range paths {
		path := match[1]
		_, audited := auditedRoutes[path]
		_, exempt := notAudited[path]
		if !audited && !exempt {
			t.Errorf("%s writes no audit row and is not listed in notAudited", path)
		}
	}
}

func TestAudit_WriteRoutesRecordTheirCaller(t *testing.T) {
	for path, route := range auditedRoutes {
		token, err := generateToken(route.email)
		if err != nil {
			t.Fatal(err)
		}
		scenario := tests.ApiScenario{
			Name:    path + " writes " + route.action,
			Method:  http.MethodPost,
			URL:     path,
			Body:    strings.NewReader(route.body),
			Headers: map[string]string{"Content-Type": "application/json", "Authorization": token},
			TestAppFactory: func(t testing.TB) *tests.TestApp {
				app := setupTestApp(t)
				seedAssignment(t, app, publisherLinkID, time.Now().Add(6*time.Hour), publisherUserID)
				return app
			},
			ExpectedStatus:     route.status,
			NotExpectedContent: []string{`"status":4`, `"status":5`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				rows := auditRows(t, app, route.action)
				if len(rows) != 1 {
					t.Fatalf("%d %s rows, want 1", len(rows), route.action)
				}
				row := rows[0]
				if row.GetString("actor_type") != "user" || row.GetString("actor_email") != route.email || row.GetString("actor") == "" {
					t.Errorf("actor = %s %q %q", row.GetString("actor_type"), row.GetString("actor"), row.GetString("actor_email"))
				}
				if row.GetString("congregation") != "testcongalpha01" || row.GetString("summary") == "" {
					t.Errorf("congregation %q, summary %q", row.GetString("congregation"), row.GetString("summary"))
				}
				if strings.Contains(row.GetString("summary")+row.GetString("changes"), "gate code") {
					t.Errorf("the notes text was kept: %s %s", row.GetString("summary"), row.GetString("changes"))
				}
			},
		}
		scenario.Test(t)
	}
}

func TestAudit_ARouteChangeRollsBackWithoutItsRow(t *testing.T) {
	token, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	(&tests.ApiScenario{
		Name:   "no audit_log, no rename",
		Method: http.MethodPost,
		URL:    "/map/code/rename",
		Body:   strings.NewReader(auditedRoutes["/map/code/rename"].body),
		Headers: map[string]string{
			"Content-Type": "application/json", "Authorization": token,
		},
		TestAppFactory: setupTestApp,
		BeforeTestFunc: func(t testing.TB, app *tests.TestApp, e *core.ServeEvent) {
			collection, err := app.FindCollectionByNameOrId("audit_log")
			if err != nil {
				t.Fatal(err)
			}
			if err := app.Delete(collection); err != nil {
				t.Fatal(err)
			}
		},
		ExpectedStatus:  500,
		ExpectedContent: []string{`"status":500`},
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
			renamed, _ := app.FindRecordsByFilter("addresses", "map = 'testmapalpha01a' && code = '10A'", "", 0, 0)
			if len(renamed) != 0 {
				t.Errorf("%d homes renamed although their audit row failed", len(renamed))
			}
		},
	}).Test(t)
}

func TestAudit_RecordWrites(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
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
	jsonHeaders := func(token string) map[string]string {
		return map[string]string{"Content-Type": "application/json", "Authorization": token}
	}

	scenarios := []tests.ApiScenario{
		{
			Name:            "a settings change keeps the old and new value",
			Method:          http.MethodPatch,
			URL:             "/api/collections/congregations/records/testcongalpha01",
			Body:            strings.NewReader(`{"max_tries":4}`),
			Headers:         jsonHeaders(adminToken),
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"max_tries":4`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				rows := auditRows(t, app, "congregation.update")
				if len(rows) != 1 {
					t.Fatalf("%d rows, want 1", len(rows))
				}
				if got := rows[0].GetString("changes"); !strings.Contains(got, `"max_tries":[`) || !strings.HasSuffix(strings.TrimSpace(got), `,4]}`) {
					t.Errorf("changes = %s", got)
				}
				if rows[0].GetString("source") != "app" {
					t.Errorf("source = %q", rows[0].GetString("source"))
				}
			},
		},
		{
			Name:            "the assistant's writes are marked",
			Method:          http.MethodPatch,
			URL:             "/api/collections/congregations/records/testcongalpha01",
			Body:            strings.NewReader(`{"max_tries":4}`),
			Headers:         map[string]string{"Content-Type": "application/json", "Authorization": adminToken, "X-Source": "assistant"},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"max_tries":4`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				if rows := auditRows(t, app, "congregation.update"); len(rows) != 1 || rows[0].GetString("source") != "assistant" {
					t.Fatalf("want one row from the assistant, got %d", len(rows))
				}
			},
		},
		{
			Name:            "a refused write leaves no row",
			Method:          http.MethodPatch,
			URL:             "/api/collections/congregations/records/testcongalpha01",
			Body:            strings.NewReader(`{"max_tries":4}`),
			Headers:         jsonHeaders(betaAdminToken),
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				if rows := auditRows(t, app, "congregation.update"); len(rows) != 0 {
					t.Fatalf("%d rows for a refused write", len(rows))
				}
			},
		},
		{
			Name:           "a map deleted in the dashboard names what went with it",
			Method:         http.MethodDelete,
			URL:            "/api/collections/maps/records/testmapalpha01a",
			Headers:        map[string]string{"Authorization": superuserToken},
			TestAppFactory: setupTestApp,
			ExpectedStatus: 204,
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				rows := auditRows(t, app, "map.delete")
				if len(rows) != 1 {
					t.Fatalf("%d rows, want 1", len(rows))
				}
				row := rows[0]
				if row.GetString("actor_type") != "superuser" || row.GetString("actor_email") != "testing_account@ministry-mapper.com" {
					t.Errorf("actor = %s %s", row.GetString("actor_type"), row.GetString("actor_email"))
				}
				if !strings.Contains(row.GetString("summary"), " homes") {
					t.Errorf("summary = %q", row.GetString("summary"))
				}
			},
		},
		{
			Name:            "a role grant is recorded",
			Method:          http.MethodPost,
			URL:             "/api/collections/roles/records",
			Body:            strings.NewReader(`{"user":"testuserbeta001","congregation":"testcongalpha01","role":"read_only"}`),
			Headers:         jsonHeaders(adminToken),
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"role":"read_only"`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				if rows := auditRows(t, app, "role.create"); len(rows) != 1 {
					t.Fatalf("%d rows, want 1", len(rows))
				}
			},
		},
	}
	for _, s := range scenarios {
		s.Test(t)
	}
}

func TestAudit_SignIns(t *testing.T) {
	scenarios := []tests.ApiScenario{
		{
			Name:            "a sign-in is recorded with where it came from",
			Method:          http.MethodPost,
			URL:             "/api/collections/users/auth-with-otp",
			Body:            strings.NewReader(signInBody),
			Headers:         map[string]string{"Content-Type": "application/json", "User-Agent": "audit-test"},
			TestAppFactory:  codeForReadOnly,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"token":`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				rows := auditRows(t, app, "auth.signin")
				if len(rows) != 1 {
					t.Fatalf("%d rows, want 1", len(rows))
				}
				row := rows[0]
				if row.GetString("actor") != readOnlyUserID || row.GetString("user_agent") != "audit-test" || row.GetString("ip") == "" {
					t.Errorf("actor %q, user agent %q, ip %q", row.GetString("actor"), row.GetString("user_agent"), row.GetString("ip"))
				}
			},
		},
		{
			Name:            "a wrong password is recorded with the email tried",
			Method:          http.MethodPost,
			URL:             "/api/collections/_superusers/auth-with-password",
			Body:            strings.NewReader(`{"identity":"nobody@alpha.test","password":"wrong"}`),
			Headers:         map[string]string{"Content-Type": "application/json"},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"status":400`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				rows := auditRows(t, app, "auth.signin_failed")
				if len(rows) != 1 || rows[0].GetString("actor_email") != "nobody@alpha.test" || rows[0].GetString("actor_type") != "anonymous" {
					t.Fatalf("want one anonymous failure for nobody@alpha.test, got %d", len(rows))
				}
			},
		},
		{
			Name:            "a password typed as the email and a forged user agent are not kept",
			Method:          http.MethodPost,
			URL:             "/api/collections/_superusers/auth-with-password",
			Body:            strings.NewReader(`{"identity":"Hunter2!","password":"wrong"}`),
			Headers:         map[string]string{"Content-Type": "application/json", "User-Agent": strings.Repeat("x", 5000)},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"status":400`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				rows := auditRows(t, app, "auth.signin_failed")
				if len(rows) != 1 || rows[0].GetString("actor_email") != "" {
					t.Fatalf("want one row with no email, got %d", len(rows))
				}
				if got := len(rows[0].GetString("user_agent")); got != 300 {
					t.Errorf("user agent kept %d characters, want 300", got)
				}
			},
		},
		{
			Name:    "a disabled account's attempt is recorded",
			Method:  http.MethodPost,
			URL:     "/api/collections/users/auth-with-otp",
			Body:    strings.NewReader(signInBody),
			Headers: map[string]string{"Content-Type": "application/json"},
			TestAppFactory: func(t testing.TB) *tests.TestApp {
				app := setupTestApp(t)
				disable(t, app, "readonly@alpha.test")
				withCode(t, app, "readonly@alpha.test")
				return app
			},
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				if rows := auditRows(t, app, "auth.signin_failed"); len(rows) != 1 {
					t.Fatalf("%d rows, want 1", len(rows))
				}
			},
		},
	}
	for _, s := range scenarios {
		s.Test(t)
	}

	token, err := generateToken("readonly@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	(&tests.ApiScenario{
		Name:            "a token refresh is not a sign-in",
		Method:          http.MethodPost,
		URL:             "/api/collections/users/auth-refresh",
		Headers:         map[string]string{"Authorization": token},
		TestAppFactory:  setupTestApp,
		ExpectedStatus:  200,
		ExpectedContent: []string{`"token":`},
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
			if rows := auditRows(t, app, "auth.signin"); len(rows) != 0 {
				t.Fatalf("%d sign-in rows for a refresh", len(rows))
			}
		},
	}).Test(t)
}

func TestAudit_AddressLogKeepsTheAccountAndLink(t *testing.T) {
	adminToken, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	latest := func(t testing.TB, app *tests.TestApp) *core.Record {
		t.Helper()
		rows, err := app.FindRecordsByFilter("addresses_log", "address = 'testalpha01a001'", "-created", 1, 0)
		if err != nil || len(rows) != 1 {
			t.Fatalf("no addresses_log row: %v", err)
		}
		return rows[0]
	}
	body := strings.NewReader(`{"address_id":"testalpha01a001","map_id":"testmapalpha01a","status":"done"}`)
	scenarios := []tests.ApiScenario{
		{
			Name:           "an assistant change keeps the account and its source",
			Method:         http.MethodPost,
			URL:            "/address/update",
			Body:           body,
			Headers:        map[string]string{"Content-Type": "application/json", "Authorization": adminToken, "X-Source": "assistant"},
			TestAppFactory: setupTestApp,
			ExpectedStatus: 204,
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				row := latest(t, app)
				if row.GetString("changed_by_user") != "testuseralpha01" || row.GetString("link") != "" || row.GetString("source") != "assistant" {
					t.Errorf("changed_by_user %q, link %q, source %q", row.GetString("changed_by_user"), row.GetString("link"), row.GetString("source"))
				}
				if rows := auditRows(t, app, "address.notes"); len(rows) != 0 {
					t.Errorf("a status tap wrote %d audit rows", len(rows))
				}
			},
		},
		{
			Name:           "a link change keeps the link",
			Method:         http.MethodPost,
			URL:            "/address/update",
			Body:           strings.NewReader(`{"address_id":"testalpha01a001","map_id":"testmapalpha01a","status":"done"}`),
			Headers:        map[string]string{"Content-Type": "application/json", "link-id": "testassignalpha01"},
			TestAppFactory: setupTestApp,
			ExpectedStatus: 204,
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				row := latest(t, app)
				if row.GetString("link") != "testassignalpha01" || row.GetString("changed_by_user") != "" || row.GetString("source") != "app" {
					t.Errorf("changed_by_user %q, link %q, source %q", row.GetString("changed_by_user"), row.GetString("link"), row.GetString("source"))
				}
			},
		},
	}
	for _, s := range scenarios {
		s.Test(t)
	}
}
