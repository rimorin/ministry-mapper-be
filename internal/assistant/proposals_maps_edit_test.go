//go:build testdata

package assistant

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func targetsOf(t *testing.T, p Proposal) map[string]map[string]any {
	t.Helper()
	rows, ok := p.Data["targets"].([]map[string]any)
	if !ok {
		t.Fatalf("data = %v", p.Data)
	}
	out := map[string]map[string]any{}
	for _, r := range rows {
		out[r["name"].(string)] = r
	}
	return out
}

func TestProposeMapsEdit_AddsFloorsToEachBuilding(t *testing.T) {
	s := adminScope(t, alphaCong, adminID)
	sqlExec(t, s, `UPDATE maps SET type = 'multi' WHERE id = 'testmapalphcf01'`, nil)

	p := propose(t, s, proposeMapsEdit, `{"change": "floor_add", "where": "top", "floors": 2, "to_territory": null,
		"maps": [{"map": "Multi Floor Blk", "territory": null, "units": null, "new_name": null, "address": null, "lat": null, "lng": null}]}`)
	row := targetsOf(t, p)["Multi Floor Blk"]
	if p.Kind != "maps_edit" || p.Data["change"] != "floor_add" || p.Data["where"] != "top" ||
		fmt.Sprint(row["new_floors"]) != "[3 4]" || fmt.Sprint(row["units"]) != "[01 02]" || row["edge"] != 2 {
		t.Fatalf("proposal = %+v, row = %v", p, row)
	}
	p = propose(t, s, proposeMapsEdit, `{"change": "floor_add", "where": "bottom", "floors": 2, "to_territory": null,
		"maps": [{"map": "Multi Floor Blk", "territory": null, "units": null, "new_name": null, "address": null, "lat": null, "lng": null}]}`)
	// Below floor 1 come -1 and -2: there is no floor 0.
	if row := targetsOf(t, p)["Multi Floor Blk"]; fmt.Sprint(row["new_floors"]) != "[-1 -2]" {
		t.Fatalf("row = %v", row)
	}

	argErr(t, s, proposeMapsEdit, `{"change": "floor_add", "where": "top", "floors": null, "to_territory": null,
		"maps": [{"map": "Blk 100A", "territory": null, "units": null, "new_name": null, "address": null, "lat": null, "lng": null}]}`, "map of houses")
}

func TestProposeMapsEdit_AddsOnlyNewUnits(t *testing.T) {
	s := adminScope(t, alphaCong, adminID)
	spec := func(name, units string) string {
		return `{"map": "` + name + `", "territory": null, "units": ` + units + `, "new_name": null, "address": null, "lat": null, "lng": null}`
	}
	p := propose(t, s, proposeMapsEdit, `{"change": "unit_add", "where": null, "floors": null, "to_territory": null, "maps": [`+
		spec("Blk 100A", `["15", "#16", "14"]`)+`, `+spec("Blk 100B", `["14"]`)+`]}`)
	targets := targetsOf(t, p)
	// Blk 100A has 10 to 14, so 14 is left out; Blk 100B gets 14.
	if fmt.Sprint(targets["Blk 100A"]["units"]) != "[15 16]" || len(targets) != 2 {
		t.Fatalf("targets = %v", targets)
	}

	p = propose(t, s, proposeMapsEdit, `{"change": "unit_add", "where": null, "floors": null, "to_territory": null, "maps": [`+
		spec("Blk 100A", `["14"]`)+`, `+spec("Blk 100B", `["99"]`)+`]}`)
	if len(targetsOf(t, p)) != 1 || !slices.Contains(p.Warnings, "some_unchanged") ||
		fmt.Sprint(p.Data["unchanged"]) != "[Blk 100A]" {
		t.Fatalf("proposal = %+v", p)
	}
	argErr(t, s, proposeMapsEdit, `{"change": "unit_add", "where": null, "floors": null, "to_territory": null, "maps": [`+
		spec("Blk 100A", `["14"]`)+`]}`, "nothing to change")
}

func TestProposeMapsEdit_MovesRenamesAndPlaces(t *testing.T) {
	s := adminScope(t, alphaCong, adminID)
	spec := func(name, rest string) string {
		return `{"map": "` + name + `", "territory": null, "units": null, ` + rest + `}`
	}
	none := `"new_name": null, "address": null, "lat": null, "lng": null`

	p := propose(t, s, proposeMapsEdit, `{"change": "move", "where": null, "floors": null, "to_territory": "t02", "maps": [`+
		spec("Blk 100A", none)+`, `+spec("Blk 100B", none)+`]}`)
	if p.Data["to_territory"] != "T02" || p.Data["to_territory_id"] != "testterralpha02" ||
		targetsOf(t, p)["Blk 100A"]["from"] != "T01" {
		t.Fatalf("proposal = %+v", p)
	}
	argErr(t, s, proposeMapsEdit, `{"change": "move", "where": null, "floors": null, "to_territory": "T02", "maps": [`+
		spec("Blk 200A", none)+`]}`, "nothing to change")

	rename := func(a, b string) string {
		return `{"change": "rename", "where": null, "floors": null, "to_territory": null, "maps": [` +
			spec("Blk 100A", `"new_name": "`+a+`", "address": null, "lat": null, "lng": null`) + `, ` +
			spec("Blk 100B", `"new_name": "`+b+`", "address": null, "lat": null, "lng": null`) + `]}`
	}
	p = propose(t, s, proposeMapsEdit, rename("Block 100A", "Block 100B"))
	if row := targetsOf(t, p)["Blk 100A"]; row["to"] != "Block 100A" || row["previous"] != "Blk 100A" {
		t.Fatalf("row = %v", row)
	}
	// Renamed one at a time, so a swap would clash midway.
	argErr(t, s, proposeMapsEdit, rename("Blk 100B", "Blk 100A"), "already has a map named")
	argErr(t, s, proposeMapsEdit, rename("Block 1", "block 1"), "given to two maps")

	p = propose(t, s, proposeMapsEdit, `{"change": "location", "where": null, "floors": null, "to_territory": null, "maps": [`+
		spec("Blk 100A", `"new_name": null, "address": "100A Bedok Rd", "lat": 1.33, "lng": 103.93`)+`, `+
		spec("Rich Map", none)+`]}`)
	targets := targetsOf(t, p)
	if targets["Blk 100A"]["lat"] != 1.33 || targets["Blk 100A"]["address"] != "100A Bedok Rd" ||
		targets["Rich Map"]["address"] != "Rich Map" || targets["Rich Map"]["previous"] == "" ||
		!slices.Contains(p.Warnings, "replaces_location") {
		t.Fatalf("proposal = %+v", p)
	}
	argErr(t, s, proposeMapsEdit, `{"change": "location", "where": null, "floors": null, "to_territory": null, "maps": [`+
		spec("Blk 100A", `"new_name": null, "address": null, "lat": 1.33, "lng": null`)+`]}`, "lat and lng go together")
}

func TestProposeMapsEdit_RefusesTooManyOrTwice(t *testing.T) {
	s := adminScope(t, alphaCong, adminID)
	one := `{"map": "Blk 100A", "territory": null, "units": ["15"], "new_name": null, "address": null, "lat": null, "lng": null}`
	argErr(t, s, proposeMapsEdit, `{"change": "unit_add", "where": null, "floors": null, "to_territory": null, "maps": [`+
		one+`, `+one+`]}`, "listed twice")
	many := strings.TrimSuffix(strings.Repeat(one+",", maxEditMaps+1), ",")
	argErr(t, s, proposeMapsEdit, `{"change": "unit_add", "where": null, "floors": null, "to_territory": null, "maps": [`+many+`]}`, "at most 60 maps")
}

func TestTerritoryMaps_ShowsEachMapsShape(t *testing.T) {
	app := newTestApp(t)
	exec(t, app, `UPDATE maps SET type = 'multi' WHERE id = 'testmapalphcf01'`, nil)
	// A building with no 2nd floor: floors 1 and 3.
	exec(t, app, `UPDATE addresses SET floor = 3 WHERE map = 'testmapalphcf01' AND floor = 2`, nil)
	s := scopeFor(t, app, alphaCong)
	r := run(t, s, territoryMaps, `{"territory": "T01"}`)
	byName := map[string]map[string]any{}
	for _, row := range r.Rows {
		byName[row["map"].(string)] = row
	}
	cf := byName["Multi Floor Blk"]
	if cf["kind"] != "building" || cf["lowest_floor"] != 1 || cf["top_floor"] != 3 ||
		fmt.Sprint(cf["missing_floors"]) != "[2]" || cf["units"] != "01, 02" || cf["homes"] != 4 {
		t.Fatalf("Multi Floor Blk = %v", cf)
	}
	if a := byName["Blk 100A"]; a["kind"] != "houses" || a["units"] != "10 to 14" || a["lowest_floor"] != nil {
		t.Fatalf("Blk 100A = %v", a)
	}
}

func TestCompactUnits(t *testing.T) {
	for _, c := range []struct {
		in   []string
		want string
	}{
		{[]string{"101", "102", "103", "104", "106"}, "101 to 104, 106"},
		{[]string{"01", "02", "03", "1A"}, "01 to 03, 1A"},
		{[]string{"1", "2"}, "1, 2"},
		// A change of width is a new run.
		{[]string{"8", "9", "10", "11", "12"}, "8, 9, 10 to 12"},
		{nil, ""},
	} {
		if got := compactUnits(c.in); got != c.want {
			t.Errorf("compactUnits(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}
