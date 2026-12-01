//go:build testdata

package jobs

import (
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// A role for the Beta conductor in Alpha, given by Alpha's administrator.
func newRole(t testing.TB, app core.App, role string) (*core.Record, *core.Record) {
	t.Helper()
	col, err := app.FindCollectionByNameOrId("roles")
	if err != nil {
		t.Fatal(err)
	}
	rec := core.NewRecord(col)
	rec.Set("user", "testuserbeta002")
	rec.Set("congregation", "testcongalpha01")
	rec.Set("role", role)
	granter, err := app.FindRecordById("users", "testuseralpha01")
	if err != nil {
		t.Fatal(err)
	}
	return rec, granter
}

func TestRoleGrantedEmail_TellsThePersonWhereAndAsWhat(t *testing.T) {
	app := setupMessagesTestApp(t)
	t.Setenv("PB_APP_URL", "https://app.example/")
	role, granter := newRole(t, app, "publisher")

	email, ok := roleGrantedEmail(app, role, granter)
	if !ok {
		t.Fatal("no email for a new publisher")
	}
	if email.To != "xcong@beta.test" {
		t.Errorf("sent to %q, want the person given the role", email.To)
	}
	congregation, err := app.FindRecordById("congregations", "testcongalpha01")
	if err != nil {
		t.Fatal(err)
	}
	name := congregation.GetString("name")
	if email.Subject != "Ministry Mapper: You were added to "+name {
		t.Errorf("subject %q", email.Subject)
	}
	for _, want := range []string{"Hello Beta Xcong", "Alpha Admin added you to", name, "as a publisher",
		"listed under My maps", "https://app.example/"} {
		if !strings.Contains(email.HTML, want) {
			t.Errorf("email lacks %q", want)
		}
	}
}

func TestRoleGrantedEmail_SkipsWhoCannotReceiveIt(t *testing.T) {
	app := setupMessagesTestApp(t)

	role, granter := newRole(t, app, "no_such_role")
	if _, ok := roleGrantedEmail(app, role, granter); ok {
		t.Error("emailed for a role it cannot describe")
	}

	role, granter = newRole(t, app, "conductor")
	user, err := app.FindRecordById("users", "testuserbeta002")
	if err != nil {
		t.Fatal(err)
	}
	user.Set("disabled", true)
	if err := app.SaveNoValidate(user); err != nil {
		t.Fatal(err)
	}
	if _, ok := roleGrantedEmail(app, role, granter); ok {
		t.Error("emailed a disabled account")
	}
}

func TestRoleGrantedEmail_ByASuperuserNamesNoGranter(t *testing.T) {
	app := setupMessagesTestApp(t)
	role, _ := newRole(t, app, "administrator")
	superuser, err := app.FindAuthRecordByEmail(core.CollectionNameSuperusers, "testing_account@ministry-mapper.com")
	if err != nil {
		t.Fatal(err)
	}

	email, ok := roleGrantedEmail(app, role, superuser)
	if !ok {
		t.Fatal("no email")
	}
	if !strings.Contains(email.HTML, "You were added to") || !strings.Contains(email.HTML, "as an administrator") {
		t.Errorf("email does not say what happened: %s", email.Text)
	}
	if strings.Contains(email.HTML, "added you to") {
		t.Errorf("email names a granter for a superuser: %s", email.Text)
	}
}
