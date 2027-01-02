//go:build testdata

package setup

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
)

func TestUserInvite(t *testing.T) {
	// Outside production an address off the allow-list is held back and
	// counts as sent, so no request leaves the test.
	t.Setenv("APP_ENV", "staging")
	t.Setenv("EMAIL_ALLOWLIST", "")
	t.Setenv("MAILERSEND_API_KEY", "not-a-real-key")
	t.Setenv("MAILERSEND_FROM_EMAIL", "from@one.test")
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
	invite := func(email, role string) *strings.Reader {
		return strings.NewReader(`{"congregation":"testcongalpha01","email":"` + email + `","name":"New  Person","role":"` + role + `","groups":["testgroupalpha1"]}`)
	}
	account := func(t testing.TB, app *tests.TestApp, email string) *core.Record {
		t.Helper()
		record, err := app.FindAuthRecordByEmail("users", email)
		if err != nil {
			t.Fatal(err)
		}
		return record
	}
	// The account's role in Alpha, or nil.
	roleOf := func(app *tests.TestApp, user string) *core.Record {
		role, _ := app.FindFirstRecordByFilter("roles", "user = {:user} && congregation = 'testcongalpha01'", dbx.Params{"user": user})
		return role
	}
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
	// Email templates load from the folder the server runs in.
	withTemplates := func(t testing.TB, _ *tests.TestApp, _ *core.ServeEvent) { t.Chdir("../..") }
	// An earlier invitation to Alpha as a publisher, not accepted.
	invitedBefore := func(t testing.TB, app *tests.TestApp, e *core.ServeEvent) {
		setUser("testuserbeta002", "verified", false)(t, app, e)
		roles, _ := app.FindCollectionByNameOrId("roles")
		role := core.NewRecord(roles)
		role.Set("user", "testuserbeta002")
		role.Set("congregation", "testcongalpha01")
		role.Set("role", "publisher")
		role.Set("invited", "2026-01-01 00:00:00.000Z")
		if err := app.Save(role); err != nil {
			t.Fatal(err)
		}
	}

	scenarios := []tests.ApiScenario{
		{
			Name:    "an account that sent 20 invitations in the hour must wait",
			Method:  http.MethodPost,
			URL:     "/user/invite",
			Body:    invite("new@example.test", "publisher"),
			Headers: as(admin),
			BeforeTestFunc: func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
				log, err := app.FindCollectionByNameOrId("audit_log")
				if err != nil {
					t.Fatal(err)
				}
				for range 20 {
					row := core.NewRecord(log)
					row.Set("action", "member.invite")
					row.Set("actor_type", "user")
					row.Set("actor", "testuseralpha01")
					if err := app.SaveNoValidate(row); err != nil {
						t.Fatal(err)
					}
				}
			},
			ExpectedStatus:  429,
			ExpectedContent: []string{"Too many invitations"},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				if _, err := app.FindAuthRecordByEmail("users", "new@example.test"); err == nil {
					t.Error("an account was made past the limit")
				}
			},
		},
		{
			Name:            "an address with no account gets one, with the role and the group",
			Body:            invite("New@Example.test", "publisher"),
			Headers:         as(admin),
			BeforeTestFunc:  withTemplates,
			ExpectedStatus:  200,
			ExpectedContent: []string{`"role":`, `"emailed":true`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				user := account(t, app, "new@example.test")
				if user.Verified() || user.GetString("name") != "New Person" {
					t.Errorf("verified = %v, name = %q", user.Verified(), user.GetString("name"))
				}
				role := roleOf(app, user.Id)
				if role == nil || role.GetString("role") != "publisher" || role.GetDateTime("invited").IsZero() {
					t.Fatalf("role = %v, want an invited publisher", role)
				}
				group, _ := app.FindRecordById("groups", "testgroupalpha1")
				if !slices.Contains(group.GetStringSlice("members"), user.Id) {
					t.Error("not added to the group")
				}
				if _, err := app.FindFirstRecordByFilter("audit_log", "action = 'member.invite' && record = {:role}", dbx.Params{"role": role.Id}); err != nil {
					t.Error("no audit row")
				}
				if _, err := app.FindFirstRecordByFilter("roles_log", "user = {:user} && action = 'granted'", dbx.Params{"user": user.Id}); err != nil {
					t.Error("no roles_log row")
				}
			},
		},
		{
			Name:            "an account that signed in elsewhere only gains the role",
			Body:            invite("admin@beta.test", "conductor"),
			Headers:         as(admin),
			ExpectedStatus:  200,
			ExpectedContent: []string{`"role":`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				user := account(t, app, "admin@beta.test")
				role := roleOf(app, user.Id)
				if role == nil || role.GetString("role") != "conductor" || !role.GetDateTime("invited").IsZero() {
					t.Errorf("role = %v, want a conductor that does not lapse", role)
				}
				if !user.ValidatePassword("Test1234!") || user.GetString("name") != "Beta Admin" {
					t.Error("the account was changed")
				}
			},
		},
		{
			Name:    "an unproven account loses the password and the Google sign-in it was made with",
			Body:    invite("xcong@beta.test", "publisher"),
			Headers: as(admin),
			BeforeTestFunc: func(t testing.TB, app *tests.TestApp, e *core.ServeEvent) {
				setUser("testuserbeta002", "verified", false)(t, app, e)
				link := core.NewExternalAuth(app)
				link.SetCollectionRef(account(t, app, "xcong@beta.test").Collection().Id)
				link.SetRecordRef("testuserbeta002")
				link.SetProvider("google")
				link.SetProviderId("stranger")
				if err := app.Save(link); err != nil {
					t.Fatal(err)
				}
			},
			ExpectedStatus:  200,
			ExpectedContent: []string{`"role":`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				user := account(t, app, "xcong@beta.test")
				if user.ValidatePassword("Test1234!") {
					t.Error("the old password still signs in")
				}
				if links, err := app.FindAllExternalAuthsByRecord(user); err != nil || len(links) != 0 {
					t.Errorf("links = %v, err = %v, want none", links, err)
				}
				if role := roleOf(app, user.Id); role == nil || role.GetDateTime("invited").IsZero() {
					t.Errorf("role = %v, want an invited one", role)
				}
			},
		},
		{
			Name:            "someone already invited is not invited again with another role",
			Body:            invite("xcong@beta.test", "administrator"),
			BeforeTestFunc:  invitedBefore,
			Headers:         as(admin),
			ExpectedStatus:  400,
			ExpectedContent: []string{"already a member"},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				if role := roleOf(app, "testuserbeta002"); role.GetString("role") != "publisher" {
					t.Errorf("role = %v, want it left a publisher", role)
				}
			},
		},
		{
			Name:            "sent again with no role before the first sign-in, it restarts the wait and leaves the role",
			Body:            invite("xcong@beta.test", ""),
			BeforeTestFunc:  invitedBefore,
			Headers:         as(admin),
			ExpectedStatus:  200,
			ExpectedContent: []string{`"role":`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				roles, _ := app.FindAllRecords("roles", dbx.HashExp{"user": "testuserbeta002", "congregation": "testcongalpha01"})
				if len(roles) != 1 || roles[0].GetString("role") != "publisher" ||
					time.Since(roles[0].GetDateTime("invited").Time()) > time.Hour {
					t.Errorf("roles = %v, want the one publisher role with a new date", roles)
				}
			},
		},
		{
			Name:            "a first invitation needs a role",
			Body:            invite("new@example.test", ""),
			Headers:         as(admin),
			ExpectedStatus:  400,
			ExpectedContent: []string{"role are required"},
		},
		{
			Name: "an invitation whose email fails still stands, and the answer says so",
			Body: invite("new@example.test", "publisher"),
			BeforeTestFunc: func(t testing.TB, app *tests.TestApp, e *core.ServeEvent) {
				withTemplates(t, app, e)
				t.Setenv("MAILERSEND_API_KEY", "")
			},
			Headers:         as(admin),
			ExpectedStatus:  200,
			ExpectedContent: []string{`"emailed":false`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				if roleOf(app, account(t, app, "new@example.test").Id) == nil {
					t.Error("the invitation was lost")
				}
			},
		},
		{
			Name:            "a member who has signed in is refused",
			Body:            invite("conductor@alpha.test", "publisher"),
			Headers:         as(admin),
			ExpectedStatus:  400,
			ExpectedContent: []string{"already a member"},
		},
		{
			Name:            "a disabled account is refused",
			Body:            invite("xcong@beta.test", "publisher"),
			Headers:         as(admin),
			BeforeTestFunc:  setUser("testuserbeta002", "disabled", true),
			ExpectedStatus:  400,
			ExpectedContent: []string{"disabled"},
		},
		{
			Name:            "a group of another congregation is refused",
			Body:            strings.NewReader(`{"congregation":"testcongbeta001","email":"new@example.test","name":"New","role":"publisher","groups":["testgroupalpha1"]}`),
			Headers:         as(token("admin@beta.test")),
			ExpectedStatus:  400,
			ExpectedContent: []string{"group"},
		},
		{
			Name:            "something that is not an address is refused",
			Body:            invite("New Person <new@example.test>", "publisher"),
			Headers:         as(admin),
			ExpectedStatus:  400,
			ExpectedContent: []string{"valid email"},
		},
		{
			Name:            "a name the account would not take is refused, not an error",
			Body:            strings.NewReader(`{"congregation":"testcongalpha01","email":"new@example.test","name":"7","role":"publisher"}`),
			Headers:         as(admin),
			ExpectedStatus:  400,
			ExpectedContent: []string{`"name":{"code":"validation_`},
		},
		{
			Name:            "an unknown role is refused",
			Body:            invite("new@example.test", "owner"),
			Headers:         as(admin),
			ExpectedStatus:  400,
			ExpectedContent: []string{"role"},
		},
		{
			Name:            "a conductor may not invite",
			Body:            invite("new@example.test", "publisher"),
			Headers:         as(token("conductor@alpha.test")),
			ExpectedStatus:  403,
			ExpectedContent: []string{"Administrator access required"},
		},
		{
			Name:            "another congregation's administrator may not invite",
			Body:            invite("new@example.test", "publisher"),
			Headers:         as(token("admin@beta.test")),
			ExpectedStatus:  403,
			ExpectedContent: []string{"Administrator access required"},
		},
	}

	for _, scenario := range scenarios {
		scenario.Method = http.MethodPost
		scenario.URL = "/user/invite"
		scenario.TestAppFactory = setupTestApp
		scenario.Test(t)
	}
}

// With the second step switched on, as in production: an invited account has
// no password its owner knows, so the emailed code must sign it in alone,
// while a password still needs the code after it.
func TestSignIn_ACodeAloneSignsInButAPasswordNeedsTheCodeToo(t *testing.T) {
	withSecondStep := func(t testing.TB) *tests.TestApp {
		app := setupTestApp(t)
		users, err := app.FindCollectionByNameOrId("users")
		if err != nil {
			t.Fatal(err)
		}
		users.MFA.Enabled = true
		users.OTP.Enabled = true
		if err := app.Save(users); err != nil {
			t.Fatal(err)
		}
		return app
	}

	(&tests.ApiScenario{
		Name:           "a code signs in an account that never did, and proves its address",
		Method:         http.MethodPost,
		URL:            "/api/collections/users/auth-with-otp",
		Body:           strings.NewReader(`{"otpId":"testotpinvited1","password":"123456"}`),
		Headers:        map[string]string{"Content-Type": "application/json"},
		TestAppFactory: withSecondStep,
		BeforeTestFunc: func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
			users, _ := app.FindCollectionByNameOrId("users")
			user := core.NewRecord(users)
			user.Id = "testuserinvited"
			user.SetEmail("invited@example.test")
			user.Set("name", "Invited")
			user.SetRandomPassword()
			if err := app.Save(user); err != nil {
				t.Fatal(err)
			}
			otp := core.NewOTP(app)
			otp.Id = "testotpinvited1"
			otp.SetCollectionRef(users.Id)
			otp.SetRecordRef(user.Id)
			otp.SetSentTo(user.Email())
			otp.SetPassword("123456")
			if err := app.Save(otp); err != nil {
				t.Fatal(err)
			}
		},
		ExpectedStatus:     200,
		ExpectedContent:    []string{`"token":`, `"verified":true`},
		NotExpectedContent: []string{`"mfaId"`},
	}).Test(t)

	(&tests.ApiScenario{
		Name:            "a password alone does not sign in",
		Method:          http.MethodPost,
		URL:             "/api/collections/users/auth-with-password",
		Body:            strings.NewReader(`{"identity":"admin@alpha.test","password":"Test1234!"}`),
		Headers:         map[string]string{"Content-Type": "application/json"},
		TestAppFactory:  withSecondStep,
		ExpectedStatus:  401,
		ExpectedContent: []string{`"mfaId"`},
	}).Test(t)
}
