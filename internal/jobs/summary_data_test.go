package jobs

import (
	"strings"
	"testing"
	"time"
)

var singapore, _ = time.LoadLocation("Asia/Singapore")

func october() ReportPeriod {
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, singapore)
	return ReportPeriod{Start: start, End: start.AddDate(0, 1, 0), Label: "October 2026"}
}

func change(address, territory, old, new, by, created string) logRow {
	return logRow{Address: address, Territory: territory, Old: old, New: new, By: by, Created: created}
}

// sampleInputs covers each counting rule once. Times are UTC, as stored;
// October in Singapore runs from 30 Sep 16:00 to 31 Oct 16:00 UTC.
func sampleInputs() reportInputs {
	rows := []logRow{
		change("a1", "T01", "not_done", "done", "u1", "2026-10-05 02:00:00.000Z"),
		change("a1", "T01", "done", "not_done", "admin", "2026-10-06 02:00:00.000Z"),
		change("a1", "T01", "not_done", "done", "u1", "2026-10-20 02:00:00.000Z"),
		change("a2", "T01", "not_done", "not_home", "u1", "2026-10-07 02:00:00.000Z"),
		change("a2", "T01", "not_home", "not_home", "u1", "2026-10-14 02:00:00.000Z"),
		change("a3", "T02", "not_done", "done", "u2", "2026-10-08 02:00:00.000Z"),
		change("a3", "T02", "done", "not_done", "u2", "2026-10-08 02:03:00.000Z"),
		change("a4", "T02", "not_done", "do_not_call", "u2", "2026-10-09 02:00:00.000Z"),
		change("a5", "T03", "not_done", "done", "u3", "2026-10-31 16:30:00.000Z"),
		change("a6", "T03", "not_done", "done", "u3", "2026-09-30 16:30:00.000Z"),
		change("a7", "T01", "not_done", "done", "u1", "2026-09-10 02:00:00.000Z"),
		change("a8", "", "not_done", "done", "u4", "2026-10-21 02:00:00.000Z"),
	}
	markUndone(rows)
	return reportInputs{
		rows:     rows,
		finished: []string{"T01"},
		visits: []lastVisit{
			{Code: "T09", Last: ""},
			{Code: "T08", Last: "2026-05-03 02:00:00.000Z"},
			{Code: "T07", Last: "2026-07-15 02:00:00.000Z"},
			{Code: "T05", Last: "2026-09-03 02:00:00.000Z"},
			{Code: "T01", Last: "2026-10-20 02:00:00.000Z"},
		},
		fatigue: []notHomeFatigue{
			{TerritoryCode: "T05", MaxedOut: 20, Retrying: 10, Stale: 12},
			{TerritoryCode: "T01", MaxedOut: 2, Retrying: 30, Stale: 15},
			{TerritoryCode: "T07", MaxedOut: 0, Retrying: 30, Stale: 30},
		},
		logStart: "2026-03-14 01:00:00.000Z",
		dnc:      []dncMap{{TerritoryCode: "T02", Description: "Blk 77 Yishun", DNC: 18}},
	}
}

func TestActivityIn_CountsHomesOnceAndSkipsMisTaps(t *testing.T) {
	a := activityIn(sampleInputs().rows, october())

	// a1 done twice (one home, two visits), a2 nobody home twice, a3's mis-tap and
	// its undo left out, a4 do not call, a5 falls on 1 Nov in Singapore, a6 on 1 Oct,
	// a8 in a deleted territory counts but names no territory.
	if a.visits != 7 || a.reached != 3 || a.notHome != 2 || a.dnc != 1 {
		t.Errorf("visits=%d reached=%d notHome=%d dnc=%d; want 7 3 2 1", a.visits, a.reached, a.notHome, a.dnc)
	}
	if len(a.worked) != 3 || a.reachedBy["T01"] != 1 || a.reachedBy["T03"] != 1 || a.reachedBy["T02"] != 0 {
		t.Errorf("worked=%v reachedBy=%v", a.worked, a.reachedBy)
	}
}

func TestMarkUndone(t *testing.T) {
	rows := []logRow{
		change("a", "T", "not_done", "done", "u1", "2026-10-08 02:00:00.000Z"),
		change("a", "T", "done", "not_done", "u1", "2026-10-08 02:10:00.000Z"),
		change("b", "T", "not_done", "done", "u1", "2026-10-08 02:00:00.000Z"),
		change("b", "T", "done", "not_done", "u2", "2026-10-08 02:01:00.000Z"),
		change("c", "T", "not_done", "done", "u1", "2026-10-08 02:00:00.000Z"),
		change("c", "T", "done", "not_done", "u1", "2026-10-08 02:10:01.000Z"),
		change("d", "T", "not_home", "not_home", "u1", "2026-10-08 02:00:00.000Z"),
		change("d", "T", "not_home", "not_home", "u1", "2026-10-08 02:01:00.000Z"),
		change("e", "T", "not_done", "done", "u1", "2026-10-08 02:00:00.000Z"),
		change("e", "T", "done", "not_done", "u1", "2026-10-08 02:01:00.000Z"),
		change("e", "T", "not_done", "done", "u1", "2026-10-08 02:02:00.000Z"),
	}
	markUndone(rows)
	want := []bool{true, true, false, false, false, false, false, false, true, true, false}
	for i, r := range rows {
		if r.undone != want[i] {
			t.Errorf("row %d (%s %s→%s by %s) undone=%v; want %v", i, r.Address, r.Old, r.New, r.By, r.undone, want[i])
		}
	}
}

func TestLogBreaks(t *testing.T) {
	rows := []logRow{
		change("a", "T", "not_done", "done", "", ""),
		change("a", "T", "done", "not_done", "", ""),
		change("b", "T", "not_done", "done", "", ""),
		change("b", "T", "not_home", "done", "", ""),
		change("c", "T", "not_done", "done", "", ""),
		change("gone", "T", "not_done", "done", "", ""),
	}
	homes, broken := logBreaks(rows, map[string]string{"a": "not_done", "b": "done", "c": "not_home"})
	if homes != 4 || broken != 2 {
		t.Errorf("homes=%d broken=%d; want 4 2 (b skipped a change, c changed without a log row)", homes, broken)
	}
}

func TestTodoItems_CapsAtFive(t *testing.T) {
	var fatigue []notHomeFatigue
	for _, code := range []string{"A", "B", "C", "D", "E", "F", "G"} {
		fatigue = append(fatigue, notHomeFatigue{TerritoryCode: code, MaxedOut: 10, Retrying: 1})
	}
	items, more := todoItems(fatigue, nil, nil, nil, "", singapore)
	if len(items) != maxTodo || more != 2 {
		t.Errorf("got %d items and %d more; want %d and 2", len(items), more, maxTodo)
	}
}

func TestReviewNeeded(t *testing.T) {
	for _, tc := range []struct {
		f    notHomeFatigue
		want bool
	}{
		{notHomeFatigue{MaxedOut: 10, Retrying: 18}, true},  // 35.7%
		{notHomeFatigue{MaxedOut: 10, Retrying: 19}, false}, // 34.5%
		{notHomeFatigue{MaxedOut: 9, Retrying: 0}, false},   // below the floor
	} {
		if got := tc.f.reviewNeeded(); got != tc.want {
			t.Errorf("%+v reviewNeeded = %v; want %v", tc.f, got, tc.want)
		}
	}
}

func TestPeriodLines_NoVisits(t *testing.T) {
	lines := summarize(reportInputs{}, october(), time.Now()).Lines
	if strings.Join(lines, "|") != "No visits recorded." {
		t.Errorf("lines = %q", lines)
	}
}

func TestPreviousCalendarMonth_InCongregationTime(t *testing.T) {
	p := PreviousCalendarMonth(singapore)
	n := time.Now().In(singapore)
	want := time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, singapore).AddDate(0, -1, 0)
	if !p.Start.Equal(want) || !p.End.Equal(want.AddDate(0, 1, 0)) || p.Label != want.Format("January 2006") || p.IsOnDemand {
		t.Errorf("period = %+v; want the month starting %s", p, want)
	}
}

func TestRollingDays_InCongregationTime(t *testing.T) {
	p := RollingDays(OnDemandReportDays, singapore)
	n := time.Now().In(singapore)
	tomorrow := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, singapore).AddDate(0, 0, 1)
	if !p.End.Equal(tomorrow) || !p.Start.Equal(tomorrow.AddDate(0, 0, -OnDemandReportDays-1)) || !p.IsOnDemand {
		t.Errorf("period = %s to %s; want %d days ending %s", p.Start, p.End, OnDemandReportDays+1, tomorrow)
	}
	if !strings.Contains(p.Label, " – ") {
		t.Errorf("label = %q", p.Label)
	}
}

func TestThousandsAndPluralize(t *testing.T) {
	for in, want := range map[int]string{0: "0", 999: "999", 1000: "1,000", 1234567: "1,234,567"} {
		if got := thousands(in); got != want {
			t.Errorf("thousands(%d) = %q; want %q", in, got, want)
		}
	}
	cases := map[string]string{"address": "2 addresses", "territory": "2 territories", "day": "2 days", "home": "2 homes"}
	for unit, want := range cases {
		if got := pluralize(2, unit); got != want {
			t.Errorf("pluralize(2, %q) = %q; want %q", unit, got, want)
		}
	}
	if got := pluralize(1, "territory"); got != "1 territory" {
		t.Errorf("pluralize(1) = %q", got)
	}
}

func TestStripTerritorySuffix(t *testing.T) {
	cases := map[[2]string]string{
		{"26, Marsiling Drive (M04)", "M04"}: "26, Marsiling Drive",
		{"26, Marsiling Drive (M04)", "M05"}: "26, Marsiling Drive (M04)",
		{"Blk 412", "M04"}:                   "Blk 412",
		{"(M04)", ""}:                        "(M04)",
	}
	for in, want := range cases {
		if got := stripTerritorySuffix(in[0], in[1]); got != want {
			t.Errorf("stripTerritorySuffix(%q, %q) = %q; want %q", in[0], in[1], got, want)
		}
	}
}
