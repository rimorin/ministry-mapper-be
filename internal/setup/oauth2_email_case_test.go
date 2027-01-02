//go:build testdata

package setup

import (
	"net/http"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/auth"
	"golang.org/x/oauth2"
)

type caseMockProvider struct {
	auth.BaseProvider
	user *auth.AuthUser
}

func (p *caseMockProvider) FetchToken(string, ...oauth2.AuthCodeOption) (*oauth2.Token, error) {
	return &oauth2.Token{AccessToken: "abc"}, nil
}

func (p *caseMockProvider) FetchAuthUser(*oauth2.Token) (*auth.AuthUser, error) {
	return p.user, nil
}

// stubProvider makes the provider "casemock" answer with this email, as
// Apple does with the capitals of the Apple ID.
func stubProvider(t testing.TB, app *tests.TestApp, providerID, email string) {
	auth.Providers["casemock"] = func() auth.Provider {
		return &caseMockProvider{user: &auth.AuthUser{Id: providerID, Email: email}}
	}
	t.Cleanup(func() { delete(auth.Providers, "casemock") })
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	users.OAuth2.Enabled = true
	users.OAuth2.Providers = []core.OAuth2ProviderConfig{{Name: "casemock", ClientId: "1", ClientSecret: "2"}}
	if err := app.Save(users); err != nil {
		t.Fatal(err)
	}
}

func oauth2Body() *strings.Reader {
	return strings.NewReader(`{"provider":"casemock","code":"c","codeVerifier":"v","redirectURL":"https://example.test"}`)
}

func TestOAuth2_EmailCaseFindsExistingAccount(t *testing.T) {
	scenario := tests.ApiScenario{
		Name:           "a capitalised provider email signs in to the lowercase account",
		Method:         http.MethodPost,
		URL:            "/api/collections/users/auth-with-oauth2",
		Body:           oauth2Body(),
		Headers:        map[string]string{"Content-Type": "application/json"},
		ExpectedStatus: 200,
		ExpectedContent: []string{
			`"id":"testuseralpha04"`,
			`"isNew":false`,
		},
		TestAppFactory: setupTestApp,
		BeforeTestFunc: func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
			stubProvider(t, app, "apple-existing", "Publisher@Alpha.TEST")
		},
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
			link, err := app.FindFirstExternalAuthByExpr(dbx.HashExp{"provider": "casemock", "providerId": "apple-existing"})
			if err != nil {
				t.Fatal(err)
			}
			if link.RecordRef() != "testuseralpha04" {
				t.Fatalf("linked to %q, want testuseralpha04", link.RecordRef())
			}
		},
	}
	scenario.Test(t)
}

func TestOAuth2_EmailCaseVerifiesNewAccount(t *testing.T) {
	scenario := tests.ApiScenario{
		Name:            "a capitalised provider email makes a verified lowercase account",
		Method:          http.MethodPost,
		URL:             "/api/collections/users/auth-with-oauth2",
		Body:            oauth2Body(),
		Headers:         map[string]string{"Content-Type": "application/json"},
		ExpectedStatus:  200,
		ExpectedContent: []string{`"email":"new.person@example.test"`, `"verified":true`, `"isNew":true`},
		TestAppFactory:  setupTestApp,
		BeforeTestFunc: func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
			stubProvider(t, app, "apple-new", "New.Person@Example.test")
		},
	}
	scenario.Test(t)
}

func TestOAuth2_EmailCaseVerifiesStuckAccount(t *testing.T) {
	scenario := tests.ApiScenario{
		Name:            "an account left unverified by an earlier sign-in is verified on the next",
		Method:          http.MethodPost,
		URL:             "/api/collections/users/auth-with-oauth2",
		Body:            oauth2Body(),
		Headers:         map[string]string{"Content-Type": "application/json"},
		ExpectedStatus:  200,
		ExpectedContent: []string{`"id":"testuseralpha03"`, `"verified":true`},
		TestAppFactory:  setupTestApp,
		BeforeTestFunc: func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
			stubProvider(t, app, "apple-stuck", "ReadOnly@Alpha.test")
			user, err := app.FindRecordById("users", "testuseralpha03")
			if err != nil {
				t.Fatal(err)
			}
			user.SetVerified(false)
			if err := app.Save(user); err != nil {
				t.Fatal(err)
			}
			link := core.NewExternalAuth(app)
			link.SetCollectionRef(user.Collection().Id)
			link.SetRecordRef(user.Id)
			link.SetProvider("casemock")
			link.SetProviderId("apple-stuck")
			if err := app.Save(link); err != nil {
				t.Fatal(err)
			}
		},
	}
	scenario.Test(t)
}

func TestOAuth2_EmailCaseFindsCapitalisedAccount(t *testing.T) {
	scenario := tests.ApiScenario{
		Name:            "an account stored with capitals is found, verified and lowercased",
		Method:          http.MethodPost,
		URL:             "/api/collections/users/auth-with-oauth2",
		Body:            oauth2Body(),
		Headers:         map[string]string{"Content-Type": "application/json"},
		ExpectedStatus:  200,
		ExpectedContent: []string{`"id":"testuseralpha03"`, `"email":"readonly@alpha.test"`, `"verified":true`},
		TestAppFactory:  setupTestApp,
		BeforeTestFunc: func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
			stubProvider(t, app, "apple-capitals", "READONLY@alpha.test")
			// Saving the record would lowercase it.
			_, err := app.DB().NewQuery("UPDATE users SET email = 'ReadOnly@Alpha.test', verified = FALSE WHERE id = 'testuseralpha03'").Execute()
			if err != nil {
				t.Fatal(err)
			}
		},
	}
	scenario.Test(t)
}

func TestOAuth2_SomeoneInvitedJoinsTheirAccount(t *testing.T) {
	(&tests.ApiScenario{
		Name:            "an invited account that never signed in is found and verified",
		Method:          http.MethodPost,
		URL:             "/api/collections/users/auth-with-oauth2",
		Body:            oauth2Body(),
		Headers:         map[string]string{"Content-Type": "application/json"},
		ExpectedStatus:  200,
		ExpectedContent: []string{`"id":"testuseralpha03"`, `"verified":true`, `"isNew":false`},
		TestAppFactory:  setupTestApp,
		BeforeTestFunc: func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
			stubProvider(t, app, "google-invited", "readonly@alpha.test")
			user, err := app.FindRecordById("users", "testuseralpha03")
			if err != nil {
				t.Fatal(err)
			}
			user.SetVerified(false)
			if err := app.Save(user); err != nil {
				t.Fatal(err)
			}
		},
	}).Test(t)
}

func TestOAuth2_ANewAccountTakesOnlyTheProvidersEmail(t *testing.T) {
	(&tests.ApiScenario{
		Name:               "an address sent along with the sign-up is ignored",
		Method:             http.MethodPost,
		URL:                "/api/collections/users/auth-with-oauth2",
		Body:               strings.NewReader(`{"provider":"casemock","code":"c","codeVerifier":"v","redirectURL":"https://example.test","createData":{"email":"someone.else@example.test","name":"Stranger"}}`),
		Headers:            map[string]string{"Content-Type": "application/json"},
		ExpectedStatus:     200,
		ExpectedContent:    []string{`"email":"stranger@example.test"`, `"name":"Stranger"`, `"verified":true`},
		NotExpectedContent: []string{"someone.else@example.test"},
		TestAppFactory:     setupTestApp,
		BeforeTestFunc: func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
			stubProvider(t, app, "google-stranger", "stranger@example.test")
		},
	}).Test(t)
}
