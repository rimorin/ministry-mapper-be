//go:build testdata

package setup

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/search"
)

// A filter widened with `|| id != ""` must not get a total that counts rows
// the caller may not see: a count spells out a hidden value one question at
// a time.
func TestListTotalsCountOnlyVisibleRows(t *testing.T) {
	conductorToken, err := generateToken("conductor@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	publisherToken, err := generateToken(publisherEmail)
	if err != nil {
		t.Fatal(err)
	}
	betaToken, err := generateToken("admin@beta.test")
	if err != nil {
		t.Fatal(err)
	}

	totalIs := func(countSQL string) func(testing.TB, *tests.TestApp, *http.Response) {
		return func(t testing.TB, app *tests.TestApp, res *http.Response) {
			body, err := io.ReadAll(res.Body)
			if err != nil {
				t.Fatal(err)
			}
			var page struct {
				TotalItems int `json:"totalItems"`
			}
			if err := json.Unmarshal(body, &page); err != nil {
				t.Fatalf("%v: %s", err, body)
			}
			var want int
			if err := app.DB().NewQuery(countSQL).Row(&want); err != nil {
				t.Fatal(err)
			}
			if page.TotalItems != want {
				t.Errorf("totalItems = %d, want %d: the total counts rows the caller may not see", page.TotalItems, want)
			}
		}
	}
	// A page far past the end, where no row is returned and only the total speaks.
	list := func(collection, filter string) string {
		return "/api/collections/" + collection + "/records?fields=id&perPage=1&page=500&filter=" + url.QueryEscape(filter)
	}
	collectionID := func(t testing.TB, name string) string {
		app := setupTestApp(t)
		defer app.Cleanup()
		collection, err := app.FindCollectionByNameOrId(name)
		if err != nil {
			t.Fatal(err)
		}
		return collection.Id
	}

	scenarios := []tests.ApiScenario{
		{
			Name:            "a conductor's widened assignments filter counts their congregation's links only",
			Method:          http.MethodGet,
			URL:             list("assignments", `user="testuseralpha02" || id != ""`),
			Headers:         map[string]string{"Authorization": conductorToken},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"totalItems"`},
			AfterTestFunc: totalIs(`SELECT COUNT(*) FROM assignments
				WHERE congregation = 'testcongalpha01' AND expiry_date > datetime('now')`),
		},
		{
			Name:            "a link-id header beside an account changes nothing",
			Method:          http.MethodGet,
			URL:             list("assignments", `user="testuseralpha02" || id != ""`),
			Headers:         map[string]string{"Authorization": conductorToken, "link-id": "notarealinkid00"},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"totalItems"`},
			AfterTestFunc: totalIs(`SELECT COUNT(*) FROM assignments
				WHERE congregation = 'testcongalpha01' AND expiry_date > datetime('now')`),
		},
		{
			Name:            "naming the collection by its id changes nothing",
			Method:          http.MethodGet,
			URL:             list(collectionID(t, "assignments"), `user="testuseralpha02" || id != ""`),
			Headers:         map[string]string{"Authorization": conductorToken},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"totalItems"`},
			AfterTestFunc: totalIs(`SELECT COUNT(*) FROM assignments
				WHERE congregation = 'testcongalpha01' AND expiry_date > datetime('now')`),
		},
		{
			Name:            "a filter that closes its parenthesis early is refused",
			Method:          http.MethodGet,
			URL:             list("assignments", `id != "") || (user="`+publisherUserID+`"`),
			Headers:         map[string]string{"Authorization": publisherToken},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  400,
			ExpectedContent: []string{`"status":400`},
		},
		{
			Name:            "a trailing comment does not swallow the scope",
			Method:          http.MethodGet,
			URL:             list("assignments", `user="testuseralpha02" || id != "" // note`),
			Headers:         map[string]string{"Authorization": conductorToken},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"totalItems"`},
			AfterTestFunc: totalIs(`SELECT COUNT(*) FROM assignments
				WHERE congregation = 'testcongalpha01' AND expiry_date > datetime('now')`),
		},
		{
			// An account with no staff role, as anyone gets by signing up.
			Name:            "an account with no staff role counts nothing but its own",
			Method:          http.MethodGet,
			URL:             list("assignments", `user="`+publisherUserID+`" || id != ""`),
			Headers:         map[string]string{"Authorization": publisherToken},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"totalItems":0`},
		},
		{
			Name:            "a widened roles filter counts the caller's congregations only",
			Method:          http.MethodGet,
			URL:             list("roles", `user="testuseralpha02" || id != ""`),
			Headers:         map[string]string{"Authorization": conductorToken},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"totalItems"`},
			AfterTestFunc: totalIs(`SELECT COUNT(*) FROM roles
				WHERE congregation = 'testcongalpha01' OR user = 'testuseralpha02'`),
		},
		{
			Name:            "a widened maps filter counts the caller's congregations only",
			Method:          http.MethodGet,
			URL:             list("maps", `congregation="testcongalpha01" || id != ""`),
			Headers:         map[string]string{"Authorization": conductorToken},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"totalItems"`},
			AfterTestFunc:   totalIs(`SELECT COUNT(*) FROM maps WHERE congregation = 'testcongalpha01'`),
		},
		{
			Name:            "a widened groups filter counts the caller's congregations only",
			Method:          http.MethodGet,
			URL:             list("groups", `congregation="testcongbeta001" || id != ""`),
			Headers:         map[string]string{"Authorization": betaToken},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"totalItems":0`},
		},
		{
			Name:            "a share link's widened addresses filter counts its one map only",
			Method:          http.MethodGet,
			URL:             list("addresses", `map="testmapalpha01a" || id != ""`),
			Headers:         map[string]string{"link-id": "testassignalpha01"},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"totalItems"`},
			AfterTestFunc:   totalIs(`SELECT COUNT(*) FROM addresses WHERE map = 'testmapalpha01a'`),
		},
		{
			Name:            "a share link's widened messages filter counts its one map only",
			Method:          http.MethodGet,
			URL:             list("messages", `map="testmapalpha01a" || id != ""`),
			Headers:         map[string]string{"link-id": "testassignalpha01"},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"totalItems"`},
			AfterTestFunc:   totalIs(`SELECT COUNT(*) FROM messages WHERE map = 'testmapalpha01a'`),
		},
	}
	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

// runListHook runs a collection's list hooks over records as if the query had
// returned them, and gives back the records the hooks kept.
func runListHook(t *testing.T, app core.App, collection string, auth *core.Record, filter string, records []*core.Record) []*core.Record {
	t.Helper()
	col, err := app.FindCollectionByNameOrId(collection)
	if err != nil {
		t.Fatal(err)
	}
	event := &core.RecordsListRequestEvent{
		RequestEvent: &core.RequestEvent{},
		Records:      records,
		Result:       &search.Result{Items: &records, TotalItems: len(records), PerPage: 30},
	}
	event.App = app
	event.Auth = auth
	event.Collection = col
	event.Request = httptest.NewRequest(http.MethodGet,
		"/api/collections/"+collection+"/records?filter="+url.QueryEscape(filter), nil)

	err = app.OnRecordsListRequest(collection).Trigger(event, func(*core.RecordsListRequestEvent) error {
		return nil
	})
	if err != nil {
		t.Fatalf("list hook returned error: %v", err)
	}
	return event.Records
}

// The list hooks prune what the scoped query returned, in case a row got past
// it: another congregation's rows stay hidden from staff of this one.
func TestListHooksDropAnotherCongregationsRows(t *testing.T) {
	app := setupTestApp(t)
	defer app.Cleanup()

	admin, err := app.FindAuthRecordByEmail("users", "admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}

	// messages and address_options run addresses' hook.
	for _, collection := range []string{"addresses", "assignments"} {
		t.Run(collection, func(t *testing.T) {
			records, err := app.FindRecordsByFilter(collection,
				"map = 'testmapalpha01a' || map = 'testmapbeta001a'", "", 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			var alpha, beta int
			for _, r := range records {
				if r.GetString("map") == "testmapbeta001a" {
					beta++
				} else {
					alpha++
				}
			}
			if alpha == 0 || beta == 0 {
				t.Fatalf("seed has %d rows on testmapalpha01a and %d on testmapbeta001a; want both", alpha, beta)
			}

			kept := runListHook(t, app, collection, admin, `map="testmapalpha01a"`, records)
			for _, r := range kept {
				if r.GetString("map") == "testmapbeta001a" {
					t.Errorf("kept %s on another congregation's map", r.Id)
				}
			}
			if len(kept) != alpha {
				t.Errorf("kept %d rows, want the %d on testmapalpha01a", len(kept), alpha)
			}
		})
	}
}
