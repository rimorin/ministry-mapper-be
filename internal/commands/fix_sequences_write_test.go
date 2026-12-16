//go:build testdata

package commands

import (
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/tests"
)

func TestWritePlanRecordsTheRenumbering(t *testing.T) {
	app, err := tests.NewTestApp("../../test_pb_data")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Cleanup)

	plan, err := buildPlan(app, "testmapalpha01a")
	if err != nil {
		t.Fatal(err)
	}
	for i, code := range plan.Order {
		plan.NewSeq[code] = len(plan.Order) - 1 - i
	}
	if err := writePlan(app, plan); err != nil {
		t.Fatal(err)
	}

	rows, err := app.FindRecordsByFilter("audit_log", "action = 'map.codes_renumber'", "", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].GetString("record") != "testmapalpha01a" ||
		rows[0].GetString("congregation") != "testcongalpha01" || rows[0].GetString("actor_type") != "system" {
		t.Fatalf("want one system row for testmapalpha01a, got %d", len(rows))
	}
}
