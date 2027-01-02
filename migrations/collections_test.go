//go:build testdata

package migrations

import (
	"slices"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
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

// PocketBase answers a request only where its rule is set, so a rule opened by
// mistake shows a collection to the world. Changing one on purpose changes it here.
func TestRulesStayClosed(t *testing.T) {
	const signedIn = `@request.auth.id != ""`
	// A made-up link passes this, and the hooks then check it.
	const signedInOrLink = signedIn + ` || @request.headers.link_id != ""`
	want := map[string]string{
		"address_options list": "(" + signedInOrLink + `) && @request.query.filter:isset = true && @request.query.fields:isset = true && @request.query.filter ~ "map="`,
		"address_options view": signedInOrLink,
		"addresses list":       "(" + signedInOrLink + `) && @request.query.filter:isset = true && @request.query.fields:isset = true && @request.query.filter ~ "map="`,
		"assignments list":     signedIn + ` && @request.query.filter:isset = true && (@request.query.filter ~ "map=" || @request.query.filter ~ "user=" || @request.query.filter ~ "congregation=") && @request.query.fields:isset = true && expiry_date > @now`,
		"assignments view":     "(" + signedInOrLink + `) && expiry_date > @now`,
		"assignments create":   signedIn,
		"assignments delete":   signedIn,
		"congregations view":   signedInOrLink,
		"congregations update": signedIn,
		"groups list":          signedIn,
		"groups view":          signedIn,
		"groups create":        signedIn,
		"groups update":        signedIn,
		"groups delete":        signedIn,
		"maps list":            signedIn + ` && @request.query.filter:isset = true && (@request.query.filter ~ "territory=" || @request.query.filter ~ "congregation=") && @request.query.fields:isset = true`,
		"maps view":            signedInOrLink,
		"maps create":          signedIn,
		"maps update":          signedIn,
		"maps delete":          signedIn,
		"messages list":        "(" + signedInOrLink + `) && @request.query.filter:isset = true && @request.query.filter ~ "map=" && @request.query.fields:isset = true`,
		"messages create":      signedInOrLink,
		"messages update":      signedIn,
		"messages delete":      signedIn,
		"options list":         "(" + signedInOrLink + `) && @request.query.filter:isset = true && @request.query.filter ~ "congregation=" && @request.query.fields:isset = true`,
		"options view":         signedInOrLink,
		"roles list":           signedIn + ` && @request.query.filter:isset = true && (@request.query.filter ~ "user=" || @request.query.filter ~ "congregation=") && @request.query.fields:isset = true`,
		"roles create":         signedIn,
		"roles update":         signedIn,
		"roles delete":         signedIn,
		"territories list":     signedIn + ` && @request.query.filter:isset = true && @request.query.filter ~ "congregation=" && @request.query.fields:isset = true`,
		"territories view":     signedIn,
		"territories create":   signedIn,
		"territories update":   signedIn,
		"territories delete":   signedIn,
		"users view":           signedIn,
		"users create":         `@request.context = 'oauth2'`,
		"users update":         signedIn + ` && @request.auth.id = id`,
	}
	collections, err := newTestApp(t).FindAllCollections()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, c := range collections {
		// PocketBase sets the rules of its own collections.
		if c.System {
			continue
		}
		for action, rule := range map[string]*string{
			"list": c.ListRule, "view": c.ViewRule, "create": c.CreateRule, "update": c.UpdateRule, "delete": c.DeleteRule, "manage": c.ManageRule,
		} {
			if rule != nil {
				got[c.Name+" "+action] = *rule
			}
		}
	}
	for name, rule := range got {
		if expected, ok := want[name]; !ok || rule != expected {
			t.Errorf("%s is open to %q, want %q", name, rule, expected)
		}
	}
	for name := range want {
		if _, ok := got[name]; !ok {
			t.Errorf("%s is closed, so the app cannot use it", name)
		}
	}
}

// An older server, where passwords are on and codes may be off. Nobody who is
// signed in is signed out.
func TestSignInWithoutPasswords_OnAnOlderServer(t *testing.T) {
	app := newTestApp(t)
	items := core.AppMigrations.Items()
	at := slices.IndexFunc(items, func(m *core.Migration) bool {
		return m.File == "1798810000_sign_in_without_passwords.go"
	})
	if at < 0 {
		t.Fatal("the migration is gone")
	}
	migration := items[at]
	user, err := app.FindAuthRecordByEmail("users", "admin@alpha.test")
	if err != nil {
		t.Fatal(err)
	}
	session, err := user.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}

	if err := migration.Down(app); err != nil {
		t.Fatal(err)
	}
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	if !users.PasswordAuth.Enabled || !users.MFA.Enabled || !strings.Contains(*users.CreateRule, "password") {
		t.Error("going back does not bring passwords and sign-up back")
	}
	users.MFA.Enabled = false
	users.OTP.Enabled = false
	if err := app.Save(users); err != nil {
		t.Fatal(err)
	}

	if _, err := app.DB().NewQuery("UPDATE users SET email = 'Admin@Alpha.Test' WHERE email = 'admin@alpha.test'").Execute(); err != nil {
		t.Fatal(err)
	}

	if err := migration.Up(app); err != nil {
		t.Fatal(err)
	}
	if users, err = app.FindCollectionByNameOrId("users"); err != nil {
		t.Fatal(err)
	}
	if users.PasswordAuth.Enabled || users.MFA.Enabled || !users.OTP.Enabled || *users.CreateRule != "@request.context = 'oauth2'" {
		t.Error("passwords or sign-up are still on, or codes are off")
	}
	if _, err := app.FindAuthRecordByToken(session, core.TokenTypeAuth); err != nil {
		t.Errorf("someone signed in was signed out: %v", err)
	}
	if _, err := app.FindAuthRecordByEmail("users", "admin@alpha.test"); err != nil {
		t.Errorf("an old email still has its capitals: %v", err)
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
