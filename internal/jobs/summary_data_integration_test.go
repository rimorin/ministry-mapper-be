//go:build testdata

package jobs

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"ministry-mapper/internal/handlers"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
)

// seedStatusChange inserts an addresses_log row for the given address, dated
// daysAgo days before now. The seed has no log rows, so the activity figures
// below are entirely under this test's control.
func seedStatusChange(t testing.TB, app core.App, addressID, newStatus string, daysAgo int) {
	t.Helper()

	addr, err := app.FindRecordById("addresses", addressID)
	if err != nil {
		t.Fatal(err)
	}
	col, err := app.FindCollectionByNameOrId("addresses_log")
	if err != nil {
		t.Fatal(err)
	}

	logRecord := core.NewRecord(col)
	logRecord.Set("address", addr.Id)
	logRecord.Set("congregation", addr.Get("congregation"))
	logRecord.Set("territory", addr.Get("territory"))
	logRecord.Set("map", addr.Get("map"))
	logRecord.Set("old_status", "not_done")
	logRecord.Set("new_status", newStatus)
	if err := app.SaveNoValidate(logRecord); err != nil {
		t.Fatal(err)
	}

	if daysAgo > 0 {
		created := time.Now().UTC().AddDate(0, 0, -daysAgo).Format("2006-01-02 15:04:05.000Z")
		_, err := app.DB().NewQuery("UPDATE addresses_log SET created = {:created} WHERE id = {:id}").
			Bind(dbx.Params{"created": created, "id": logRecord.Id}).Execute()
		if err != nil {
			t.Fatal(err)
		}
	}
}

func alphaCongregation(t testing.TB, app core.App) *core.Record {
	t.Helper()
	congregation, err := app.FindRecordById("congregations", "testcongalpha01")
	if err != nil {
		t.Fatal(err)
	}
	return congregation
}

// TestBuildSummaryData_SeedData pins the figures BuildSummaryData counts for the
// alpha congregation from log rows this test controls.
func TestBuildSummaryData_SeedData(t *testing.T) {
	app, err := tests.NewTestApp("../../test_pb_data")
	if err != nil {
		t.Fatal(err)
	}
	defer app.Cleanup()

	// In the 30-day window: T01 gets two done and one not_home, T02 one do_not_call.
	seedStatusChange(t, app, "testalpha01a001", "done", 0)
	seedStatusChange(t, app, "testalpha01a002", "done", 3)
	seedStatusChange(t, app, "testalpha01a003", "not_home", 10)
	seedStatusChange(t, app, "testalpha02a001", "do_not_call", 29)
	// The previous window, and another congregation that must be ignored.
	seedStatusChange(t, app, "testalpha01a004", "done", 45)
	seedStatusChange(t, app, "testbeta001a001", "done", 1)

	period := RollingDays(OnDemandReportDays, singapore)
	d, err := BuildSummaryData(app, alphaCongregation(t, app), period)
	if err != nil {
		t.Fatal(err)
	}

	if d.Visits != 4 || d.Reached != 2 {
		t.Errorf("visits=%d reached=%d; want 4 2", d.Visits, d.Reached)
	}
	want := fmt.Sprintf("2 homes reached in 2 territories (%s: 1 in 1).", period.previous().Label)
	if len(d.Lines) == 0 || d.Lines[0] != want {
		t.Errorf("Lines = %q; want first %q", d.Lines, want)
	}
	if d.Waiting != "" {
		t.Errorf("Waiting = %q; both territories were visited this period", d.Waiting)
	}
	// T02's single maxed-out address is below the 10-address review floor, and the
	// seed has no stale or DNC-heavy data.
	if len(d.Todo) != 0 {
		t.Errorf("Todo = %+v; want none for the seed data", d.Todo)
	}
}

// A log that lost changes holds the report instead of sending wrong figures.
func TestBuildSummaryData_HoldsOnLogGap(t *testing.T) {
	app, err := tests.NewTestApp("../../test_pb_data")
	if err != nil {
		t.Fatal(err)
	}
	defer app.Cleanup()

	// Each row says the home became invalid, but none of them is.
	var ids []string
	if err := app.DB().NewQuery("SELECT id FROM addresses WHERE congregation = 'testcongalpha01' AND status != 'invalid' ORDER BY id LIMIT {:n}").
		Bind(dbx.Params{"n": logGapMin + 1}).Column(&ids); err != nil || len(ids) != logGapMin+1 {
		t.Fatalf("need %d alpha addresses, got %d: %v", logGapMin+1, len(ids), err)
	}
	for _, id := range ids {
		seedStatusChange(t, app, id, "invalid", 1)
	}
	_, err = BuildSummaryData(app, alphaCongregation(t, app), RollingDays(OnDemandReportDays, singapore))
	if !errors.Is(err, errLogGap) {
		t.Errorf("err = %v; want errLogGap", err)
	}
}

// The report recounts maps first, so a stored progress that drifted is corrected
// and counted.
func TestRecountCongregation_FixesDrift(t *testing.T) {
	app, err := tests.NewTestApp("../../test_pb_data")
	if err != nil {
		t.Fatal(err)
	}
	defer app.Cleanup()

	if _, err := handlers.RecountCongregation(app, "testcongalpha01"); err != nil {
		t.Fatal(err)
	}
	var id string
	var progress int
	row := app.DB().NewQuery("SELECT id, progress FROM maps WHERE congregation = 'testcongalpha01' AND progress > 0 LIMIT 1").Row(&id, &progress)
	if row != nil {
		t.Fatal(row)
	}
	if _, err := app.DB().NewQuery("UPDATE maps SET progress = {:p} WHERE id = {:id}").Bind(dbx.Params{"p": progress + 7, "id": id}).Execute(); err != nil {
		t.Fatal(err)
	}

	drifted, err := handlers.RecountCongregation(app, "testcongalpha01")
	if err != nil {
		t.Fatal(err)
	}
	m, err := app.FindRecordById("maps", id)
	if err != nil {
		t.Fatal(err)
	}
	if drifted != 1 || m.GetInt("progress") != progress {
		t.Errorf("drifted=%d progress=%d; want 1 and %d", drifted, m.GetInt("progress"), progress)
	}
}
