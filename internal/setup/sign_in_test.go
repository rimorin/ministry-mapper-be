//go:build testdata

package setup

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"ministry-mapper/internal/handlers"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
)

// serve runs a test against one server, for what takes more than one request.
func serve(t *testing.T, app *tests.TestApp, run func(http.Handler)) {
	t.Helper()
	router, err := apis.NewRouter(app)
	if err != nil {
		t.Fatal(err)
	}
	event := new(core.ServeEvent)
	event.App = app
	event.Router = router
	err = app.OnServe().Trigger(event, func(e *core.ServeEvent) error {
		mux, err := e.Router.BuildMux()
		if err != nil {
			return err
		}
		run(mux)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

type signInReply struct {
	OTPId string `json:"otpId"`
	MFAId string `json:"mfaId"`
	Token string `json:"token"`
	Meta  struct {
		Device string `json:"device"`
	} `json:"meta"`
	Record struct {
		Id       string `json:"id"`
		Verified bool   `json:"verified"`
	} `json:"record"`
	TotalItems int    `json:"totalItems"`
	Role       string `json:"role"`
}

// client sends requests as a phone at its own address would.
type client struct {
	t   *testing.T
	mux http.Handler
}

func (c client) send(phone int, method, path, token, body string, want int) signInReply {
	c.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", token)
	req.RemoteAddr = fmt.Sprintf("203.0.113.%d:4000", phone)
	rec := httptest.NewRecorder()
	c.mux.ServeHTTP(rec, req)
	if rec.Code != want {
		c.t.Fatalf("%s %s: status %d, want %d: %s", method, path, rec.Code, want, rec.Body)
	}
	var reply signInReply
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil {
			c.t.Fatal(err)
		}
	}
	return reply
}

func (c client) tryCode(phone int, otpID, code, device string, want int) signInReply {
	c.t.Helper()
	return c.send(phone, http.MethodPost, "/api/collections/users/auth-with-otp", "",
		`{"otpId":"`+otpID+`","password":"`+code+`","device":"`+device+`"}`, want)
}

// holdBackEmails counts an invitation as sent without a request leaving the
// test, as staging does for an address off its allow-list.
func holdBackEmails(t *testing.T) {
	t.Helper()
	t.Setenv("APP_ENV", "staging")
	t.Setenv("EMAIL_ALLOWLIST", "")
	t.Setenv("MAILERSEND_API_KEY", "not-a-real-key")
	t.Setenv("MAILERSEND_FROM_EMAIL", "from@one.test")
}

// waitForEmail waits for the one code email, which goes out after the answer.
func waitForEmail(t *testing.T, app *tests.TestApp) {
	t.Helper()
	for range 100 {
		if app.TestMailer.TotalSend() > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if app.TestMailer.TotalSend() != 1 {
		t.Fatalf("%d emails, want the code", app.TestMailer.TotalSend())
	}
}

var codeInSubject = regexp.MustCompile(`(\d{6}) is your`)

// From the invitation to the day the account is turned off, through the same
// requests the app makes.
func TestSignIn_FromInvitationToDisabled(t *testing.T) {
	holdBackEmails(t)
	admin, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	otherAdmin, err := generateToken("admin@beta.test")
	if err != nil {
		t.Fatal(err)
	}
	app := setupTestApp(t)
	defer app.Cleanup()
	// Email templates load from the folder the server runs in.
	t.Chdir("../..")
	const email = "new.person@example.test"

	serve(t, app, func(mux http.Handler) {
		c := client{t, mux}
		askForCode := func() (otpID, code string) {
			t.Helper()
			app.TestMailer.Reset()
			otpID = c.send(1, http.MethodPost, "/api/collections/users/request-otp", "", `{"email":"`+email+`"}`, 200).OTPId
			waitForEmail(t, app)
			message := app.TestMailer.LastMessage()
			found := codeInSubject.FindStringSubmatch(message.Subject)
			if found == nil || message.To[0].Address != email {
				t.Fatalf("subject %q to %v", message.Subject, message.To)
			}
			return otpID, found[1]
		}
		wrong := func(code string) string {
			if code == "000000" {
				return "000001"
			}
			return "000000"
		}

		c.send(1, http.MethodPost, "/user/invite", admin,
			`{"congregation":"testcongalpha01","email":"`+email+`","name":"New Person","role":"publisher"}`, 200)
		// Another congregation invites them too, before they have signed in.
		c.send(2, http.MethodPost, "/user/invite", otherAdmin,
			`{"congregation":"testcongbeta001","email":"`+email+`","name":"New Person","role":"conductor"}`, 200)

		otpID, code := askForCode()
		first := c.tryCode(1, otpID, code, "", 200)
		if !first.Record.Verified || first.Meta.Device == "" {
			t.Errorf("verified %v, device %q", first.Record.Verified, first.Meta.Device)
		}
		c.tryCode(1, otpID, code, "", 400) // A code works once.

		roles := "/api/collections/roles/records?filter=user%3D%22" + first.Record.Id + "%22&fields=id"
		if got := c.send(1, http.MethodGet, roles, first.Token, "", 200).TotalItems; got != 2 {
			t.Errorf("sees %d roles, want one from each invitation", got)
		}
		refreshed := c.send(1, http.MethodPost, "/api/collections/users/auth-refresh", first.Token, "", 200)

		// A stranger uses up the account's tries from many addresses.
		otpID, code = askForCode()
		for n := 11; n <= 15; n++ {
			c.tryCode(n, otpID, wrong(code), "", 400)
		}
		c.tryCode(2, otpID, code, "", 429)
		c.tryCode(3, otpID, code, refreshed.Meta.Device, 200)

		disable(t, app, email)
		c.send(1, http.MethodPost, "/api/collections/users/auth-refresh", refreshed.Token, "", 401)
		withCode(t, app, email)
		c.tryCode(4, "testotpsignin01", "123456", "", 429)
		// Turning the account off ended its sessions, so its device is unknown too.
		c.tryCode(5, "testotpsignin01", "123456", refreshed.Meta.Device, 429)
	})
}

// Someone who signed in before anyone invited them, and then joins, leaves and
// rejoins congregations without signing in again.
func TestSignIn_AnAccountMovesBetweenCongregations(t *testing.T) {
	holdBackEmails(t)
	alphaAdmin, err := generateToken("admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	betaAdmin, err := generateToken("admin@beta.test")
	if err != nil {
		t.Fatal(err)
	}
	app := setupTestApp(t)
	defer app.Cleanup()
	stubProvider(t, app, "google-wanderer", "wanderer@example.test")
	t.Chdir("../..")

	serve(t, app, func(mux http.Handler) {
		c := client{t, mux}
		signIn := func() signInReply {
			t.Helper()
			return c.send(1, http.MethodPost, "/api/collections/users/auth-with-oauth2", "",
				`{"provider":"casemock","code":"c","codeVerifier":"v","redirectURL":"https://example.test"}`, 200)
		}
		invite := func(admin, congregation, role string) string {
			t.Helper()
			return c.send(2, http.MethodPost, "/user/invite", admin,
				`{"congregation":"`+congregation+`","email":"wanderer@example.test","name":"Wanderer","role":"`+role+`"}`, 200).Role
		}
		remove := func(admin, role string) {
			t.Helper()
			c.send(2, http.MethodDelete, "/api/collections/roles/records/"+role, admin, "", 204)
		}
		account := signIn()
		sees := func(step string, roles, alpha, beta int) {
			t.Helper()
			t.Log(step)
			if got := c.send(1, http.MethodGet, "/api/collections/roles/records?fields=id&filter=user%3D%22"+account.Record.Id+"%22",
				account.Token, "", 200).TotalItems; got != roles {
				t.Errorf("%d roles, want %d", got, roles)
			}
			for congregation, want := range map[string]int{"testcongalpha01": alpha, "testcongbeta001": beta} {
				c.send(1, http.MethodGet, "/api/collections/territories/records?fields=id&filter=congregation%3D%22"+congregation+"%22",
					account.Token, "", want)
			}
		}

		sees("signed in with no congregation", 0, 403, 403)
		inAlpha := invite(alphaAdmin, "testcongalpha01", "conductor")
		sees("conductor in Alpha", 1, 200, 403)
		inBeta := invite(betaAdmin, "testcongbeta001", "publisher")
		sees("also a publisher in Beta, which opens only their links", 2, 200, 403)
		remove(alphaAdmin, inAlpha)
		sees("removed from Alpha", 1, 403, 403)
		inAlpha = invite(alphaAdmin, "testcongalpha01", "read_only")
		sees("back in Alpha", 2, 200, 403)
		remove(alphaAdmin, inAlpha)
		remove(betaAdmin, inBeta)
		sees("in no congregation again", 0, 403, 403)

		again := signIn()
		if again.Record.Id != account.Record.Id {
			t.Error("a second account was made")
		}
	})
}

func TestSignIn_AnEmailEditedWithCapitalsStillGetsACode(t *testing.T) {
	app := setupTestApp(t)
	defer app.Cleanup()
	user, err := app.FindAuthRecordByEmail("users", "readonly@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	user.SetEmail("New.Address@Alpha.Test")
	if err := app.Save(user); err != nil {
		t.Fatal(err)
	}
	t.Chdir("../..")
	serve(t, app, func(mux http.Handler) {
		client{t, mux}.send(1, http.MethodPost, "/api/collections/users/request-otp", "", `{"email":"new.address@alpha.test"}`, 200)
		waitForEmail(t, app)
	})
}

// A known device has five tries as well, apart from everyone else's.
func TestSignIn_AKnownDeviceHasItsOwnFiveTries(t *testing.T) {
	app := setupTestApp(t)
	defer app.Cleanup()
	withCode(t, app, "readonly@alpha.test")
	user, err := app.FindAuthRecordByEmail("users", "readonly@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	device, err := handlers.NewDeviceToken(user)
	if err != nil {
		t.Fatal(err)
	}
	serve(t, app, func(mux http.Handler) {
		c := client{t, mux}
		for n := 1; n <= 5; n++ {
			c.tryCode(n, "testotpsignin01", "000000", device, 400)
		}
		c.tryCode(6, "testotpsignin01", "123456", device, 429)
		// Made-up tokens share the account's count, not a new one each.
		for n := 11; n <= 15; n++ {
			c.tryCode(n, "testotpsignin01", "000000", fmt.Sprintf("made.up.%d", n), 400)
		}
		c.tryCode(16, "testotpsignin01", "123456", "made.up.16", 429)
	})
}

func TestSignIn_AnUnknownAddressGetsNoEmail(t *testing.T) {
	app := setupTestApp(t)
	defer app.Cleanup()
	serve(t, app, func(mux http.Handler) {
		// The same answer as for an account, so it does not say who has one.
		reply := client{t, mux}.send(1, http.MethodPost, "/api/collections/users/request-otp", "", `{"email":"stranger@example.test"}`, 200)
		if reply.OTPId == "" || app.TestMailer.TotalSend() != 0 {
			t.Errorf("otpId %q, %d emails", reply.OTPId, app.TestMailer.TotalSend())
		}
	})
}

// Superusers keep their password, with a code as the second step.
func TestSignIn_ASuperuserGivesAPasswordThenACode(t *testing.T) {
	app := setupTestApp(t)
	defer app.Cleanup()
	superuser, err := app.FindAuthRecordByEmail(core.CollectionNameSuperusers, "testing_account@ministry-mapper.com")
	if err != nil {
		t.Fatal(err)
	}
	otp := core.NewOTP(app)
	otp.Id = "testotpsuper001"
	otp.SetCollectionRef(superuser.Collection().Id)
	otp.SetRecordRef(superuser.Id)
	otp.SetPassword("12345678")
	if err := app.Save(otp); err != nil {
		t.Fatal(err)
	}
	serve(t, app, func(mux http.Handler) {
		c := client{t, mux}
		const path = "/api/collections/_superusers/"
		step := c.send(1, http.MethodPost, path+"auth-with-password", "",
			`{"identity":"testing_account@ministry-mapper.com","password":"Test1234!"}`, 401)
		reply := c.send(1, http.MethodPost, path+"auth-with-otp", "",
			`{"otpId":"`+otp.Id+`","password":"12345678","mfaId":"`+step.MFAId+`"}`, 200)
		if reply.Token == "" || reply.Meta.Device != "" {
			t.Errorf("token %q, device %q", reply.Token, reply.Meta.Device)
		}
	})
}

// The link page signs the browser out because of this.
func TestSignIn_AnEmailLinkVerifiesAndEndsTheSession(t *testing.T) {
	app := setupTestApp(t)
	defer app.Cleanup()
	user, err := app.FindAuthRecordByEmail("users", "readonly@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	user.SetVerified(false)
	if err := app.Save(user); err != nil {
		t.Fatal(err)
	}
	session, err := user.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	link, err := user.NewVerificationToken()
	if err != nil {
		t.Fatal(err)
	}
	serve(t, app, func(mux http.Handler) {
		c := client{t, mux}
		c.send(1, http.MethodPost, "/api/collections/users/auth-refresh", session, "", 200)
		c.send(1, http.MethodPost, "/api/collections/users/confirm-verification", "", `{"token":"`+link+`"}`, 204)
		c.send(1, http.MethodPost, "/api/collections/users/auth-refresh", session, "", 401)
		c.send(1, http.MethodPost, "/api/collections/users/confirm-verification", "", `{"token":"`+link+`"}`, 400)
	})
	if user, err = app.FindRecordById("users", user.Id); err != nil || !user.Verified() {
		t.Errorf("the address is not verified: %v", err)
	}
}

func TestSignIn_NoWayInByPasswordOrSignUp(t *testing.T) {
	app := setupTestApp(t)
	defer app.Cleanup()
	admin, err := app.FindAuthRecordByEmail("users", "admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	session, err := admin.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	reset, err := admin.NewPasswordResetToken()
	if err != nil {
		t.Fatal(err)
	}
	const newUser = `{"email":"new@example.test","name":"New","password":"Test1234!","passwordConfirm":"Test1234!"}`
	serve(t, app, func(mux http.Handler) {
		c := client{t, mux}
		for _, s := range []struct {
			name, path, token, body string
			want                    int
		}{
			{"the right password", "auth-with-password", "", `{"identity":"admin@alpha.test","password":"Test1234!"}`, 403},
			{"asking for a reset", "request-password-reset", "", `{"email":"admin@alpha.test"}`, 400},
			{"signing up", "records", "", newUser, 400},
			{"an administrator making an account directly", "records", session, newUser, 400},
			// PocketBase still takes a reset link sent before the change, but the
			// password it sets opens nothing.
			{"a reset link sent before", "confirm-password-reset", "", `{"token":"` + reset + `","password":"Test1234!x","passwordConfirm":"Test1234!x"}`, 204},
			{"the password it set", "auth-with-password", "", `{"identity":"admin@alpha.test","password":"Test1234!x"}`, 403},
		} {
			t.Log(s.name)
			c.send(1, http.MethodPost, "/api/collections/users/"+s.path, s.token, s.body, s.want)
		}
	})
	if _, err := app.FindAuthRecordByEmail("users", "new@example.test"); err == nil {
		t.Error("an account was made")
	}
	if app.TestMailer.TotalSend() != 0 {
		t.Error("an email was sent")
	}
}

func TestSignIn_ACodeProvesTheAddress(t *testing.T) {
	(&tests.ApiScenario{
		Name:           "a code signs in an account that never did, and proves its address",
		Method:         http.MethodPost,
		URL:            "/api/collections/users/auth-with-otp",
		Body:           strings.NewReader(`{"otpId":"testotpinvited1","password":"123456"}`),
		Headers:        map[string]string{"Content-Type": "application/json"},
		TestAppFactory: setupTestApp,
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
}
