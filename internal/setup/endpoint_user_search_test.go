//go:build testdata

package setup

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
)

func TestUserSearch(t *testing.T) {
	token := func(email string) string {
		t.Helper()
		token, err := generateToken(email)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	admin := token("admin@alpha.test")
	as := func(token string) map[string]string {
		return map[string]string{"Authorization": token, "Content-Type": "application/json"}
	}
	search := func(query string) *strings.Reader {
		return strings.NewReader(`{"congregation":"testcongalpha01","query":"` + query + `"}`)
	}
	// Changes one seeded account before the request.
	setUser := func(id, field string, value any) func(testing.TB, *tests.TestApp, *core.ServeEvent) {
		return func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
			record, err := app.FindRecordById("users", id)
			if err != nil {
				t.Fatal(err)
			}
			record.Set(field, value)
			if err := app.SaveNoValidate(record); err != nil {
				t.Fatal(err)
			}
		}
	}

	scenarios := []tests.ApiScenario{
		{
			Name:           "someone outside the congregation is found with their email masked",
			Body:           search("Beta"),
			Headers:        as(admin),
			ExpectedStatus: 200,
			ExpectedContent: []string{
				`"name":"Beta Admin"`, `"email":"ad•••@beta.test"`, `"member":false`,
				`"name":"Beta Xcong"`, `"email":"xc•••@beta.test"`,
			},
			NotExpectedContent: []string{`admin@beta.test`, `xcong@beta.test`},
		},
		{
			Name:            "a member's email is shown, as the members list shows it",
			Body:            search("Alpha Pub"),
			Headers:         as(admin),
			ExpectedStatus:  200,
			ExpectedContent: []string{`"email":"publisher@alpha.test"`, `"member":true`},
		},
		{
			Name:            "the exact address typed is shown",
			Body:            search("ADMIN@beta.test"),
			Headers:         as(admin),
			ExpectedStatus:  200,
			ExpectedContent: []string{`"email":"admin@beta.test"`},
		},
		{
			Name:               "a word inside a name is found",
			Body:               search("Xcong"),
			Headers:            as(admin),
			ExpectedStatus:     200,
			ExpectedContent:    []string{`"name":"Beta Xcong"`},
			NotExpectedContent: []string{`"Beta Admin"`},
		},
		{
			Name:               "an unverified account is left out",
			Body:               search("Beta"),
			Headers:            as(admin),
			BeforeTestFunc:     setUser("testuserbeta002", "verified", false),
			ExpectedStatus:     200,
			ExpectedContent:    []string{`"Beta Admin"`},
			NotExpectedContent: []string{`"Beta Xcong"`},
		},
		{
			Name:            "someone invited here who has not signed in yet is shown as a member",
			Body:            search("publisher@alpha.test"),
			Headers:         as(admin),
			BeforeTestFunc:  setUser("testuseralpha04", "verified", false),
			ExpectedStatus:  200,
			ExpectedContent: []string{`"email":"publisher@alpha.test"`, `"member":true`},
		},
		{
			Name:               "a disabled account is left out",
			Body:               search("Beta"),
			Headers:            as(admin),
			BeforeTestFunc:     setUser("testuserbeta002", "disabled", true),
			ExpectedStatus:     200,
			ExpectedContent:    []string{`"Beta Admin"`},
			NotExpectedContent: []string{`"Beta Xcong"`},
		},
		{
			// Each letter it confirmed would undo the masking.
			Name:               "the start of an email finds nobody",
			Body:               search("admin@be"),
			Headers:            as(admin),
			ExpectedStatus:     200,
			ExpectedContent:    []string{`"users":[]`},
			NotExpectedContent: []string{`"Beta Admin"`},
		},
		{
			Name:            "many words are searched without failing",
			Body:            search(strings.Repeat("ab ", 30) + "Xcong"),
			Headers:         as(admin),
			ExpectedStatus:  200,
			ExpectedContent: []string{`"users":`},
		},
		{
			Name:    "disabled accounts do not crowd out an active one",
			Body:    search("Beta"),
			Headers: as(admin),
			BeforeTestFunc: func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
				// More disabled accounts than a search returns, each sorting
				// before the active Beta accounts by name.
				users, err := app.FindCollectionByNameOrId("users")
				if err != nil {
					t.Fatal(err)
				}
				for i := range 10 {
					record := core.NewRecord(users)
					record.Set("email", fmt.Sprintf("gone%d@beta.test", i))
					record.Set("name", fmt.Sprintf("Beta Aardvark %d", i))
					record.Set("verified", true)
					record.Set("disabled", true)
					record.SetPassword("Test1234!")
					if err := app.SaveNoValidate(record); err != nil {
						t.Fatal(err)
					}
				}
			},
			ExpectedStatus:     200,
			ExpectedContent:    []string{`"name":"Beta Admin"`, `"name":"Beta Xcong"`},
			NotExpectedContent: []string{`Aardvark`},
		},
		{
			Name:    "the one matching every word typed comes first",
			Body:    search("Wei Mi"),
			Headers: as(admin),
			BeforeTestFunc: func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
				// More people sharing one word than a search returns, each
				// sorting before Wei Ming by name.
				users, err := app.FindCollectionByNameOrId("users")
				if err != nil {
					t.Fatal(err)
				}
				for i, name := range []string{"Ah Ming", "Boon Ming", "Chee Ming", "Choo Ming", "Ding Ming",
					"Eng Ming", "Fook Ming", "Guan Ming", "Hock Ming", "Wei Ming"} {
					record := core.NewRecord(users)
					record.Set("email", fmt.Sprintf("ming%d@beta.test", i))
					record.Set("name", name)
					record.Set("verified", true)
					record.SetPassword("Test1234!")
					if err := app.SaveNoValidate(record); err != nil {
						t.Fatal(err)
					}
				}
			},
			ExpectedStatus: 200,
			// By name alone it would be tenth, past the limit.
			ExpectedContent: []string{`"name":"Wei Ming"`},
		},
		{
			Name:            "LIKE wildcards are matched as typed",
			Body:            search("%%%"),
			Headers:         as(admin),
			ExpectedStatus:  200,
			ExpectedContent: []string{`"users":[]`},
		},
		{
			Name:            "fewer than three characters is refused",
			Body:            search("Be"),
			Headers:         as(admin),
			ExpectedStatus:  400,
			ExpectedContent: []string{`at least 3 characters`},
		},
		{
			Name:            "a conductor cannot search",
			Body:            search("Beta"),
			Headers:         as(token("conductor@alpha.test")),
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:            "another congregation's administrator cannot search for this one",
			Body:            search("Beta"),
			Headers:         as(token("admin@beta.test")),
			ExpectedStatus:  403,
			ExpectedContent: []string{`"Administrator access required."`},
		},
		{
			Name:            "signing in is required",
			Body:            search("Beta"),
			Headers:         map[string]string{"Content-Type": "application/json"},
			ExpectedStatus:  401,
			ExpectedContent: []string{`"status":401`},
		},
	}

	for _, scenario := range scenarios {
		scenario.Method = http.MethodPost
		scenario.URL = "/user/search"
		scenario.TestAppFactory = setupTestApp
		scenario.Test(t)
	}
}
