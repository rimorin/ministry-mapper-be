//go:build testdata

package setup

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
)

const (
	accountsOnlyLink = "acctonlylink001"
	openAccountLink  = "openwithacct001"
)

// A link given only to the publisher's account, and one given to it while
// also naming someone without an account.
func seedAccountLinks(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
	t.Helper()
	seedAssignment(t, app, accountsOnlyLink, time.Now().Add(6*time.Hour), publisherUserID)
	seedAssignment(t, app, openAccountLink, time.Now().Add(6*time.Hour), publisherUserID)
	link, err := app.FindRecordById("assignments", accountsOnlyLink)
	if err != nil {
		t.Fatal(err)
	}
	link.Set("accounts_only", true)
	if err := app.SaveNoValidate(link); err != nil {
		t.Fatal(err)
	}
}

func TestLink_AccountsOnly(t *testing.T) {
	tokens := map[string]string{}
	for _, email := range []string{publisherEmail, "conductor@alpha.test", "admin@beta.test"} {
		token, err := generateToken(email)
		if err != nil {
			t.Fatal(err)
		}
		tokens[email] = token
	}
	open := func(name, link, signedInAs string, status int, content string) tests.ApiScenario {
		headers := map[string]string{"link-id": link}
		if signedInAs != "" {
			headers["Authorization"] = tokens[signedInAs]
		}
		return tests.ApiScenario{
			Name:            name,
			Method:          http.MethodPost,
			URL:             "/link/map",
			Headers:         headers,
			TestAppFactory:  setupTestApp,
			BeforeTestFunc:  seedAccountLinks,
			ExpectedStatus:  status,
			ExpectedContent: []string{content},
		}
	}
	scenarios := []tests.ApiScenario{
		open("opens for the account it was given to", accountsOnlyLink, publisherEmail, 200, `"testmapalpha01a"`),
		open("opens for the congregation's staff", accountsOnlyLink, "conductor@alpha.test", 200, `"testmapalpha01a"`),
		open("asks a caller who is not signed in to sign in", accountsOnlyLink, "", 403, `"Accounts only"`),
		open("stays shut to another account", accountsOnlyLink, "admin@beta.test", 403, `"Accounts only"`),
		open("a link that also names people without an account opens for anyone", openAccountLink, "", 200, `"testmapalpha01a"`),
		{
			Name:            "its addresses stay shut to a copy passed on",
			Method:          http.MethodPost,
			URL:             "/map/addresses",
			Body:            strings.NewReader(`{"map_id":"testmapalpha01a"}`),
			Headers:         map[string]string{"Content-Type": "application/json", "link-id": accountsOnlyLink},
			TestAppFactory:  setupTestApp,
			BeforeTestFunc:  seedAccountLinks,
			ExpectedStatus:  401,
			ExpectedContent: []string{`"Unauthorized"`},
		},
		{
			Name:            "the link record stays shut to a copy passed on",
			Method:          http.MethodGet,
			URL:             "/api/collections/assignments/records/" + accountsOnlyLink,
			Headers:         map[string]string{"link-id": accountsOnlyLink},
			TestAppFactory:  setupTestApp,
			BeforeTestFunc:  seedAccountLinks,
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
		},
		{
			Name:   "a quick link given only to accounts is kept to them",
			Method: http.MethodPost,
			URL:    "/territory/link",
			Body: strings.NewReader(`{"territory":"testterralpha01","publisher":"Alpha Publisher",` +
				`"assignees":["` + publisherUserID + `"],"accounts_only":true}`),
			Headers:         map[string]string{"Content-Type": "application/json", "Authorization": tokens["conductor@alpha.test"]},
			TestAppFactory:  setupTestApp,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"linkId"`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				link, err := app.FindFirstRecordByFilter("assignments", `publisher = "Alpha Publisher" && accounts_only = true`)
				if err != nil || !slices.Contains(link.GetStringSlice("assignees"), publisherUserID) {
					t.Error("the quick link was not kept to its account")
				}
			},
		},
	}
	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}
