//go:build testdata

package migrations

import (
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/tests"
)

func TestHideUserLifecycleFields(t *testing.T) {
	app, err := tests.NewTestApp("../test_pb_data")
	if err != nil {
		t.Fatal(err)
	}
	defer app.Cleanup()

	hidden := func(want bool) {
		t.Helper()
		users, err := app.FindCollectionByNameOrId("users")
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range userLifecycleFields {
			field := users.Fields.GetByName(name)
			if field == nil {
				t.Fatalf("users has no %s field", name)
			}
			if field.GetHidden() != want {
				t.Errorf("%s hidden = %v, want %v", name, field.GetHidden(), want)
			}
		}
	}
	hidden(true)

	if err := setUserLifecycleFieldsHidden(app, false); err != nil {
		t.Fatal(err)
	}
	hidden(false)
	for range 2 {
		if err := setUserLifecycleFieldsHidden(app, true); err != nil {
			t.Fatal(err)
		}
	}
	hidden(true)
}
