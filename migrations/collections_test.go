//go:build testdata

package migrations

import (
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/tests"
)

func newTestApp(t *testing.T) *tests.TestApp {
	t.Helper()
	app, err := tests.NewTestApp("../test_pb_data")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Cleanup)
	return app
}

// A new snapshot must not quietly undo these.
func TestUsersStayLockedDown(t *testing.T) {
	users, err := newTestApp(t).FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	if users.ListRule != nil {
		t.Errorf("the users list is open: %q", *users.ListRule)
	}
	if users.AuthRule == nil || *users.AuthRule != "disabled = false" {
		t.Error("a disabled account can sign in")
	}
	if users.PasswordAuth.Enabled || users.MFA.Enabled || !users.OTP.Enabled {
		t.Error("people must sign in with a code, Google or Apple only")
	}
	if users.CreateRule == nil || *users.CreateRule != "@request.context = 'oauth2'" {
		t.Error("anyone can create an account")
	}
	if users.OTP.Length != 6 || users.OTP.Duration != 600 {
		t.Errorf("codes have %d digits and last %d s, want 6 and 600", users.OTP.Length, users.OTP.Duration)
	}
	// The users update rule lets an account edit its own record.
	for _, name := range []string{
		"last_login",
		"inactive_warning_sent_at",
		"inactive_final_warning_sent_at",
		"unprovisioned_since",
		"unprovisioned_warning_sent_at",
		"unprovisioned_final_warning_sent_at",
		"admin_alerted_at",
	} {
		if field := users.Fields.GetByName(name); field == nil || !field.GetHidden() {
			t.Errorf("%s is missing or not hidden", name)
		}
	}
}

// PocketBase looks up the relations pointing at a deleted record one at a time
// inside the write transaction, so each lookup needs an index.
func TestCascadeLookupsUseIndexes(t *testing.T) {
	app := newTestApp(t)
	for name, query := range map[string]string{
		"idx_addresses_log_address":  "SELECT addresses_log.id FROM addresses_log WHERE addresses_log.address = 'x' LIMIT 8000",
		"idx_address_options_option": "SELECT address_options.id FROM address_options WHERE address_options.option = 'x' LIMIT 8000",
	} {
		var plan []struct {
			Detail string `db:"detail"`
		}
		if err := app.DB().NewQuery("EXPLAIN QUERY PLAN " + query).All(&plan); err != nil {
			t.Fatal(err)
		}
		if len(plan) != 1 || !strings.Contains(plan[0].Detail, "INDEX "+name) {
			t.Errorf("%s: plan %+v, want a search on %s", query, plan, name)
		}
	}
}
