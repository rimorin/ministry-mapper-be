//go:build testdata

package commands

import (
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
)

func TestClearCopiedPins(t *testing.T) {
	app, err := tests.NewTestApp("../../test_pb_data")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Cleanup)

	set := func(table, id, coordinates string) {
		t.Helper()
		if _, err := app.DB().NewQuery(`UPDATE ` + table + ` SET coordinates = {:c}, updated = '2026-01-01 00:00:00.000Z' WHERE id = {:id}`).
			Bind(dbx.Params{"c": coordinates, "id": id}).Execute(); err != nil {
			t.Fatal(err)
		}
	}
	get := func(id string) (coordinates, updated string) {
		t.Helper()
		var row struct {
			Coordinates string `db:"coordinates"`
			Updated     string `db:"updated"`
		}
		if err := app.DB().NewQuery(`SELECT COALESCE(coordinates, 'NULL') AS coordinates, updated FROM addresses WHERE id = {:id}`).
			Bind(dbx.Params{"id": id}).One(&row); err != nil {
			t.Fatal(err)
		}
		return row.Coordinates, row.Updated
	}

	set("maps", "testmapalpha01a", `{"lat":1.3497,"lng":103.8472}`)
	set("maps", "testmapalpha01b", `{"lat":1.36,"lng":103.85}`)
	// Number formatting differs but the point is the same: still a copy.
	set("addresses", "testalpha01a001", `{"lng":103.84720,"lat":1.3497}`)
	set("addresses", "testalpha01a002", `{"lat":1.3498,"lng":103.8472}`)
	// The point of another map, not its own: a real pin.
	set("addresses", "testalpha01b001", `{"lat":1.3497,"lng":103.8472}`)

	dry, err := runClearCopiedPins(app, false)
	if err != nil {
		t.Fatal(err)
	}
	if dry != 1 {
		t.Fatalf("dry run counted %d, want 1", dry)
	}
	if c, _ := get("testalpha01a001"); c == "NULL" {
		t.Fatal("dry run cleared a pin")
	}

	cleared, err := runClearCopiedPins(app, true)
	if err != nil {
		t.Fatal(err)
	}
	if cleared != 1 {
		t.Fatalf("cleared %d, want 1", cleared)
	}

	rows, err := app.FindRecordsByFilter("audit_log", "action = 'address.pins_clear'", "", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].GetString("congregation") != "testcongalpha01" || rows[0].GetString("actor_type") != "system" {
		t.Errorf("want one system row for testcongalpha01, got %d", len(rows))
	}

	if c, updated := get("testalpha01a001"); c != "NULL" || updated != "2026-01-01 00:00:00.000Z" {
		t.Errorf("copy: coordinates %s, updated %s; want NULL and updated unchanged", c, updated)
	}
	for _, id := range []string{"testalpha01a002", "testalpha01b001"} {
		if c, _ := get(id); c == "NULL" {
			t.Errorf("%s: a real pin was cleared", id)
		}
	}

	again, err := runClearCopiedPins(app, true)
	if err != nil {
		t.Fatal(err)
	}
	if again != 0 {
		t.Errorf("second run cleared %d, want 0", again)
	}
}
