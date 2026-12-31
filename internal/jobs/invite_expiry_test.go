//go:build testdata

package jobs

import (
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
)

func TestExpireInvites_EndsOnlyUnacceptedInvitationsPast14Days(t *testing.T) {
	app, err := tests.NewTestApp("../../test_pb_data")
	if err != nil {
		t.Fatal(err)
	}
	defer app.Cleanup()

	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	users, _ := app.FindCollectionByNameOrId("users")
	roles, _ := app.FindCollectionByNameOrId("roles")
	invite := func(id string, verified bool, age time.Duration) {
		t.Helper()
		user := core.NewRecord(users)
		user.Id = "testuser" + id
		user.SetEmail(id + "@example.test")
		user.Set("name", id)
		user.SetVerified(verified)
		user.SetRandomPassword()
		if err := app.Save(user); err != nil {
			t.Fatal(err)
		}
		role := core.NewRecord(roles)
		role.Id = "testrole" + id
		role.Set("user", user.Id)
		role.Set("congregation", "testcongalpha01")
		role.Set("role", "publisher")
		role.Set("invited", now.Add(-age))
		if err := app.Save(role); err != nil {
			t.Fatal(err)
		}
	}
	day := 24 * time.Hour
	invite("expired", false, InviteDays*day+time.Hour)
	invite("waiting", false, InviteDays*day-time.Hour)
	invite("signedx", true, 30*day)

	if err := expireInvites(app, now); err != nil {
		t.Fatal(err)
	}

	for id, kept := range map[string]bool{"expired": false, "waiting": true, "signedx": true} {
		if _, err := app.FindRecordById("roles", "testrole"+id); (err == nil) != kept {
			t.Errorf("role of %s kept = %v, want %v", id, err == nil, kept)
		}
	}
	if _, err := app.FindFirstRecordByFilter("audit_log", "action = 'member.invite.expire' && record = 'testroleexpired'"); err != nil {
		t.Error("no audit row for the ended invitation")
	}
}

// An invited account whose last role was taken back goes at the next run,
// unwarned; one that signed in, or signed up by itself, keeps its 7 days.
func TestProcessUnprovisionedUsers_RemovesAnInvitedAccountLeftWithNoRole(t *testing.T) {
	app, err := tests.NewTestApp("../../test_pb_data")
	if err != nil {
		t.Fatal(err)
	}
	defer app.Cleanup()

	users, _ := app.FindCollectionByNameOrId("users")
	add := func(id string, set func(*core.Record)) {
		t.Helper()
		user := core.NewRecord(users)
		user.Id = "testuser" + id
		user.SetEmail(id + "@example.test")
		user.Set("name", id)
		user.SetRandomPassword()
		set(user)
		if err := app.Save(user); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	add("invited", func(u *core.Record) { u.Set("unprovisioned_since", now) })
	add("signedx", func(u *core.Record) {
		u.Set("unprovisioned_since", now)
		u.Set("last_login", now)
	})
	add("newcomr", func(*core.Record) {})

	if err := processUnprovisionedUsers(app); err != nil {
		t.Fatal(err)
	}

	for id, kept := range map[string]bool{"invited": false, "signedx": true, "newcomr": true} {
		if _, err := app.FindRecordById("users", "testuser"+id); (err == nil) != kept {
			t.Errorf("account %s kept = %v, want %v", id, err == nil, kept)
		}
	}
}
