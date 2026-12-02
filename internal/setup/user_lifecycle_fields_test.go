//go:build testdata

package setup

import (
	"net/http"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/tests"
)

func TestUser_CannotMoveOwnCleanupDates(t *testing.T) {
	token, err := generateToken("publisher@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	fields := []string{
		"last_login", "inactive_warning_sent_at", "inactive_final_warning_sent_at",
		"unprovisioned_since", "unprovisioned_warning_sent_at", "unprovisioned_final_warning_sent_at", "admin_alerted_at",
	}
	body := make([]string, len(fields))
	for i, field := range fields {
		body[i] = `"` + field + `":"2099-01-01 00:00:00.000Z"`
	}
	scenario := tests.ApiScenario{
		Name:               "an account's own update leaves the dates the account jobs go by",
		Method:             http.MethodPatch,
		URL:                "/api/collections/users/records/testuseralpha04",
		Body:               strings.NewReader("{" + strings.Join(body, ",") + "}"),
		Headers:            map[string]string{"Authorization": token, "Content-Type": "application/json"},
		ExpectedStatus:     200,
		ExpectedContent:    []string{`"id":"testuseralpha04"`},
		NotExpectedContent: []string{"2099"},
		TestAppFactory:     setupTestApp,
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
			user, err := app.FindRecordById("users", "testuseralpha04")
			if err != nil {
				t.Fatal(err)
			}
			for _, field := range fields {
				if got := user.GetString(field); strings.HasPrefix(got, "2099") {
					t.Errorf("%s = %s, want it unchanged", field, got)
				}
			}
		},
	}
	scenario.Test(t)
}
