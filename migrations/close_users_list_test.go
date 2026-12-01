//go:build testdata

package migrations

import (
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/tests"
)

func TestCloseUsersList(t *testing.T) {
	app, err := tests.NewTestApp("../test_pb_data")
	if err != nil {
		t.Fatal(err)
	}
	defer app.Cleanup()

	rule := func() *string {
		t.Helper()
		users, err := app.FindCollectionByNameOrId("users")
		if err != nil {
			t.Fatal(err)
		}
		return users.ListRule
	}
	if got := rule(); got != nil {
		t.Fatalf("after migrating, the users list rule is %q, want it closed", *got)
	}

	before := usersListRuleBefore
	if err := setUsersListRule(app, &before); err != nil {
		t.Fatal(err)
	}
	if got := rule(); got == nil || *got != usersListRuleBefore {
		t.Fatalf("down did not put the old rule back, got %v", got)
	}
	for range 2 {
		if err := setUsersListRule(app, nil); err != nil {
			t.Fatal(err)
		}
	}
	if got := rule(); got != nil {
		t.Errorf("up again left the rule %q, want it closed", *got)
	}
}
