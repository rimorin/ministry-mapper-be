//go:build testdata

package setup

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ministry-mapper/internal/handlers"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/mails"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
)

// Guesses from many addresses are still one account's tries: the sixth is
// refused, even with the right code.
func TestSignInCode_AnAccountGetsFiveTriesWhicheverAddressTheyComeFrom(t *testing.T) {
	app := setupTestApp(t)
	defer app.Cleanup()
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	user, err := app.FindAuthRecordByEmail("users", "admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	newCode := func(id string) {
		t.Helper()
		otp := core.NewOTP(app)
		otp.Id = id
		otp.SetCollectionRef(users.Id)
		otp.SetRecordRef(user.Id)
		otp.SetPassword("123456")
		if err := app.Save(otp); err != nil {
			t.Fatal(err)
		}
	}
	newCode("testotptries001")

	serve(t, app, func(mux http.Handler) {
		send := func(n int, contentType, body string) int {
			req := httptest.NewRequest(http.MethodPost, "/api/collections/users/auth-with-otp", strings.NewReader(body))
			req.Header.Set("Content-Type", contentType)
			req.RemoteAddr = fmt.Sprintf("203.0.113.%d:4000", n)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			return rec.Code
		}
		try := func(n int, code string) int {
			return send(n, "application/json", `{"otpId":"testotptries001","password":"`+code+`"}`)
		}
		// Bodies PocketBase would read past the part this limit saw.
		padding := strings.Repeat(" ", 2048)
		right := `{"otpId":"testotptries001","password":"123456"}`
		if got := send(7, "application/json", "x"+padding+right); got != http.StatusBadRequest {
			t.Errorf("padded JSON: status %d, want 400", got)
		}
		if got := send(8, "application/xml", "<a></a>"+padding+"<a><OTPId>testotptries001</OTPId><Password>123456</Password></a>"); got != http.StatusBadRequest {
			t.Errorf("XML: status %d, want 400", got)
		}
		for n := 1; n <= 5; n++ {
			if got := try(n, "000000"); got != http.StatusBadRequest {
				t.Errorf("wrong try %d: status %d, want 400", n, got)
			}
		}
		if got := try(6, "123456"); got != http.StatusTooManyRequests {
			t.Errorf("sixth try: status %d, want 429", got)
		}
		// A device that signed in before is not held up by them, and another
		// account's device is.
		other, err := app.FindAuthRecordByEmail("users", "readonly@alpha.test")
		if err != nil {
			t.Fatal(err)
		}
		tryOnDevice := func(account *core.Record) int {
			token, err := handlers.NewDeviceToken(account)
			if err != nil {
				t.Fatal(err)
			}
			return send(9, "application/json", `{"otpId":"testotptries001","password":"123456","device":"`+token+`"}`)
		}
		if got := tryOnDevice(other); got != http.StatusTooManyRequests {
			t.Errorf("another account's device: status %d, want 429", got)
		}
		if got := tryOnDevice(user); got != http.StatusOK {
			t.Errorf("a known device: status %d, want 200", got)
		}
		newCode("testotptries001")
		// Nor is someone who gave a password first, as superusers do.
		var mfaID string
		newPasswordStep := func(id string) {
			t.Helper()
			mfa := core.NewMFA(app)
			mfa.Id = id
			mfa.SetCollectionRef(users.Id)
			mfa.SetRecordRef(user.Id)
			mfa.SetMethod(core.MFAMethodPassword)
			if err := app.Save(mfa); err != nil {
				t.Fatal(err)
			}
			mfaID = id
		}
		newPasswordStep("testmfatries001")
		tryAfterPassword := func(n int, otpID, code string) int {
			return send(n, "application/json", `{"otpId":"`+otpID+`","password":"`+code+`","mfaId":"`+mfaID+`"}`)
		}
		for n := 11; n <= 14; n++ {
			if got := tryAfterPassword(n, "testotptries001", "000000"); got != http.StatusBadRequest {
				t.Errorf("wrong try %d after the password: status %d, want 400", n-10, got)
			}
		}
		if got := tryAfterPassword(15, "testotptries001", "123456"); got != http.StatusOK {
			t.Errorf("fifth try after the password: status %d, want 200", got)
		}
		// Signing in cleared that count, and the sign-in used up the mfa.
		newCode("testotptries002")
		newPasswordStep("testmfatries002")
		for n := 21; n <= 25; n++ {
			if got := tryAfterPassword(n, "testotptries002", "000000"); got != http.StatusBadRequest {
				t.Errorf("wrong try %d after signing in: status %d, want 400", n-20, got)
			}
		}
		if got := tryAfterPassword(26, "testotptries002", "123456"); got != http.StatusTooManyRequests {
			t.Errorf("sixth try after the password: status %d, want 429", got)
		}
	})
}

func TestSignInCode_TheEmailLeadsWithTheCode(t *testing.T) {
	app := setupTestApp(t)
	defer app.Cleanup()
	// Email templates load from the folder the server runs in.
	t.Chdir("../..")
	user, err := app.FindAuthRecordByEmail("users", "admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	if err := mails.SendRecordOTP(app, user, "testotpemail001", "123456"); err != nil {
		t.Fatal(err)
	}
	message := app.TestMailer.LastMessage()
	if !strings.HasSuffix(message.Subject, "123456 is your Ministry Mapper sign-in code") {
		t.Errorf("subject %q", message.Subject)
	}
	for _, want := range []string{"123456", "Never share this code", "minutes"} {
		if !strings.Contains(message.HTML, want) || !strings.Contains(message.Text, want) {
			t.Errorf("email misses %q", want)
		}
	}
	if strings.Contains(message.HTML, "<a ") {
		t.Error("the code email carries a link")
	}
}

// People already signed in get the token too, as the app refreshes on opening.
func TestSignInCode_TheAppGetsADeviceToken(t *testing.T) {
	(&tests.ApiScenario{
		Name:            "signing in",
		Method:          http.MethodPost,
		URL:             "/api/collections/users/auth-with-otp",
		Body:            strings.NewReader(signInBody),
		Headers:         map[string]string{"Content-Type": "application/json"},
		TestAppFactory:  codeForReadOnly,
		ExpectedStatus:  200,
		ExpectedContent: []string{`"device":"`},
	}).Test(t)

	token, err := generateToken("readonly@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	(&tests.ApiScenario{
		Name:            "refreshing",
		Method:          http.MethodPost,
		URL:             "/api/collections/users/auth-refresh",
		Headers:         map[string]string{"Authorization": token},
		TestAppFactory:  setupTestApp,
		ExpectedStatus:  200,
		ExpectedContent: []string{`"device":"`},
	}).Test(t)
}

// The app reads the provider's details from a Google or Apple sign-in, and gets
// the token on the refresh that follows.
func TestSignInCode_AGoogleSignInKeepsItsDetails(t *testing.T) {
	(&tests.ApiScenario{
		Name:               "the details are there and the token is not",
		Method:             http.MethodPost,
		URL:                "/api/collections/users/auth-with-oauth2",
		Body:               oauth2Body(),
		Headers:            map[string]string{"Content-Type": "application/json"},
		TestAppFactory:     setupTestApp,
		ExpectedStatus:     200,
		ExpectedContent:    []string{`"meta":{`, `"isNew":false`},
		NotExpectedContent: []string{`"device"`},
		BeforeTestFunc: func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
			stubProvider(t, app, "google-1", "readonly@alpha.test")
		},
	}).Test(t)
}
