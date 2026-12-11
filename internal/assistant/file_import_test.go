//go:build testdata

package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestParseUnits_CellsAsTyped(t *testing.T) {
	for _, c := range []struct{ cell, want string }{
		{"671-685 odd", "671,673,675,677,679,681,683,685"},
		{"odd 1 to 7", "1,3,5,7"},
		{"01-04", "01,02,03,04"},
		{"#01 - #03, 3A", "01,02,03,3A"},
		{"1-15 except 4, 13", "1,2,3,5,6,7,8,9,10,11,12,14,15"},
		{"1-9 except 4-6", "1,2,3,7,8,9"},
		{"1-9 except 6-4", "1,2,3,7,8,9"},
		{"01-06 except 02-03", "01,04,05,06"},
		{"1-5 except even 3-3", "1,2,3,4,5"},
		{"2, 4 and 6", "2,4,6"},
		{"12A 12B 12C", "12A,12B,12C"},
		{"795 to 789 (odd)", "795,793,791,789"},
	} {
		parts, skip, err := parseUnits(c.cell)
		if err != nil {
			t.Errorf("%q: %v", c.cell, err)
			continue
		}
		got, err := expandUnits(parts, skip)
		if err != nil || strings.Join(got, ",") != c.want {
			t.Errorf("%q = %v (%v), want %s", c.cell, got, err, c.want)
		}
	}
	if _, _, err := parseUnits("1/2"); err == nil {
		t.Error("a unit with a slash must be refused")
	}
	parts, skip, err := parseUnits("1-800 except 1-600")
	if got, _ := expandUnits(parts, skip); err != nil || len(got) != 200 || got[0] != "601" {
		t.Errorf("a long run left out must leave the rest: %v", err)
	}
	if _, _, err := parseUnits("1-8 except 1-1000000000"); err == nil {
		t.Error("a run left out past a floor's units must be refused, not counted out")
	}
}

func TestParseFloors(t *testing.T) {
	for _, c := range []struct {
		cell        string
		lowest, top int
	}{{"2-25", 2, 25}, {"2 to 25", 2, 25}, {"-1–12", -1, 12}, {"12", 0, 12}} {
		lowest, top, err := parseFloors(c.cell)
		if err != nil || lowest != c.lowest || top != c.top {
			t.Errorf("%q = %d, %d (%v)", c.cell, lowest, top, err)
		}
	}
	if _, _, err := parseFloors("B1 to 12"); err == nil {
		t.Error("a basement written as B1 must not be read as floor 1")
	}
}

func TestColumnIndex_ByHeaderOrLetter(t *testing.T) {
	header := []string{"Territory", "Blk", "Street"}
	for name, want := range map[string]int{"blk": 1, " Street ": 2, "A": 0, "c": 2, "AA": 26} {
		if got, err := columnIndex(header, 30, name); err != nil || got != want {
			t.Errorf("%q = %d (%v), want %d", name, got, err, want)
		}
	}
	_, err := columnIndex(header, 30, "Postcode")
	wantArgError(t, err, `no column "Postcode"`)
	_, err = columnIndex(header, 3, "St")
	wantArgError(t, err, `no column "St"`)
}

func importArgsJSON(over map[string]any) string {
	args := map[string]any{
		"layout": "map_per_row", "header_row": true, "kind": "building", "territory_column": "Territory",
		"territory": nil, "territory_name_column": nil, "territory_name": nil, "map_columns": []string{"Blk"}, "floors_column": "Floors",
		"lowest_floor_column": nil, "top_floor_column": nil, "lowest_floor": nil, "skip_floors_column": nil,
		"units_column": "Units", "floor_column": nil, "unit_column": nil, "address_columns": []string{},
		"lat_column": nil, "lng_column": nil,
	}
	for k, v := range over {
		args[k] = v
	}
	raw, _ := json.Marshal(args)
	return string(raw)
}

func runImport(t *testing.T, s Scope, text, args string) Result {
	t.Helper()
	s.File = &File{Name: "congregation.csv", Text: text}
	r, err := proposeFileImport.Run(s, json.RawMessage(args))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestFileImport_OneCardPerTerritory(t *testing.T) {
	s := adminScope(t, alphaCong, "testuseralpha01")
	text := "Territory,Name,Blk,Street,Postcode,Floors,Units\n" +
		",,Blk 999,Nowhere,000000,1-2,1-2\n" + // no territory
		"T01,,Blk 100A,Bedok North Ave 2,460100,2-5,1-4\n" + // already in the app
		"T01,,Blk 101,Bedok North Ave 2,460101,2-5,1-4\n" +
		"W05,Woodlands Ring,Blk 701,Woodlands Ave 1,730701,1-12,01-08\n" +
		"W05,,Blk 702,Woodlands Ave 1,730702,,01-08\n" + // no floors
		"W05,,Blk 703,Woodlands Ave 1,730703,1-3,1/2\n" + // units unreadable
		"W05,,Blk 701,Woodlands Ave 1,730701,1-12,01-08\n" + // repeated
		",,Blk 704,Woodlands Ave 1,730704,1-2,1-2\n" // still W05
	r := runImport(t, s, text, importArgsJSON(map[string]any{
		"territory_name_column": "Name", "address_columns": []string{"Blk", "Street", "Postcode"},
	}))
	if len(r.Proposals) != 2 {
		t.Fatalf("cards = %+v, note = %s", r.Proposals, r.Note)
	}
	existing, created := r.Proposals[0], r.Proposals[1]
	if existing.Kind != "maps_create" || existing.Target.ID != "testterralpha01" || existing.Data["homes"] != 16 {
		t.Errorf("T01 card = %+v", existing)
	}
	plan := existing.Data["maps"].([]map[string]any)[0]
	if plan["name"] != "Blk 101" || plan["address"] != "Blk 101 Bedok North Ave 2 460101" || plan["type"] != "multi" {
		t.Errorf("T01 plan = %v", plan)
	}
	if created.Kind != "territory_create" || created.Target.Name != "W05" || created.Value != "Woodlands Ring" ||
		created.Data["homes"] != 96+4 {
		t.Errorf("W05 card = %+v", created)
	}
	if !slices.Equal(existing.Warnings, []string{"file_skipped"}) ||
		!slices.Equal(existing.Data["skipped_rows"].([]int), []int{2, 6, 7, 8}) || len(created.Warnings) != 0 {
		t.Errorf("left-out rows go on the first card: %v %v", existing.Warnings, existing.Data["skipped_rows"])
	}
	for _, want := range []string{"1 maps are already in the app and were left out: Blk 100A.", "row 2 (Blk 999): no territory code",
		"row 6 (Blk 702): no floors given", "row 7 (Blk 703): units", "row 8 (Blk 701): repeated in the file"} {
		if !strings.Contains(r.Note, want) {
			t.Errorf("note lacks %q: %s", want, r.Note)
		}
	}
	if len(r.Rows) != 2 || r.Rows[1]["territory"] != "W05" || r.Rows[1]["new"] != true || r.Rows[1]["maps"] != 2 {
		t.Errorf("rows = %v", r.Rows)
	}
}

func TestFileImport_OneRowAHome(t *testing.T) {
	s := adminScope(t, alphaCong, "testuseralpha01")
	var b strings.Builder
	b.WriteString("Territory\tBlock\tUnit\n")
	for _, floor := range []int{2, 3, 5} { // no 4th floor
		for _, unit := range []string{"01", "02", "03"} {
			fmt.Fprintf(&b, "W06\tBlk 801\t#%02d-%s\n", floor, unit)
		}
	}
	b.WriteString("W06\tBlk 802\t#02-01\nW06\tBlk 802\t#02-02\nW06\tBlk 802\t#03-01\n") // floor 3 lacks 02
	b.WriteString("W06\tBlk 801\t#02-01\n")                                             // the same home again
	s.File = &File{Name: "homes.tsv", Text: b.String()}
	r, err := proposeFileImport.Run(s, json.RawMessage(importArgsJSON(map[string]any{
		"layout": "home_per_row", "map_columns": []string{"Block"}, "floors_column": nil, "units_column": nil,
		"unit_column": "Unit",
	})))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Proposals) != 1 {
		t.Fatalf("cards = %+v, note = %s", r.Proposals, r.Note)
	}
	plan := r.Proposals[0].Data["maps"].([]map[string]any)[0]
	if plan["name"] != "Blk 801" || plan["lowest_floor"] != 2 || plan["top_floor"] != 5 ||
		!slices.Equal(plan["skip_floors"].([]int), []int{4}) || strings.Join(plan["units"].([]string), ",") != "01,02,03" ||
		plan["homes"] != 9 {
		t.Errorf("plan = %v", plan)
	}
	if !strings.Contains(r.Note, "row 11 (Blk 802): floor 3 does not have the same units") {
		t.Errorf("note = %s", r.Note)
	}
}

func TestFileImport_HousesAndAFixedTerritory(t *testing.T) {
	s := adminScope(t, alphaCong, "testuseralpha01")
	r := runImport(t, s, "Jalan Mawar;1-9 odd;1,3521;103,8198\nJalan Melur;2-10 even;;\n", importArgsJSON(map[string]any{
		"header_row": false, "kind": "houses", "territory_column": nil, "territory": "T02", "territory_name": "Ignored",
		"map_columns":   []string{"A"},
		"floors_column": nil, "units_column": "B", "lat_column": "C", "lng_column": "D",
	}))
	if len(r.Proposals) != 1 || r.Proposals[0].Kind != "maps_create" || r.Proposals[0].Data["homes"] != 10 {
		t.Fatalf("cards = %+v, note = %s", r.Proposals, r.Note)
	}
	created := runImport(t, s, "Blk 1,1-2,1-2\n", importArgsJSON(map[string]any{
		"header_row": false, "territory_column": nil, "territory": "T20", "territory_name": "Tampines West",
		"map_columns": []string{"A"}, "floors_column": "B", "units_column": "C",
	}))
	if p := created.Proposals[0]; p.Kind != "territory_create" || p.Target.Name != "T20" || p.Value != "Tampines West" {
		t.Errorf("new territory card = %+v", p)
	}
	plans := r.Proposals[0].Data["maps"].([]map[string]any)
	if plans[0]["type"] != "single" || plans[0]["lat"] != 1.3521 || plans[1]["lat"] != nil {
		t.Errorf("plans = %v", plans)
	}
}

func TestFileImport_HomeAndBlockInOneCell(t *testing.T) {
	s := adminScope(t, alphaCong, "testuseralpha01")
	r := runImport(t, s, "Address,Postal\n\"#02-101, Blk 412 Bedok North Ave 2\",460412\n\"#02-103, Blk 412 Bedok North Ave 2\",460412\n"+
		"\"#03-101, Blk 412 Bedok North Ave 2\",460412\n\"#03-103, Blk 412 Bedok North Ave 2\",460412\n", importArgsJSON(map[string]any{
		"layout": "home_per_row", "territory_column": nil, "territory": "T02", "map_columns": []string{"Address"},
		"floors_column": nil, "units_column": nil, "unit_column": "Address", "address_columns": []string{"Address", "Postal"},
	}))
	if len(r.Proposals) != 1 {
		t.Fatalf("cards = %+v, note = %s", r.Proposals, r.Note)
	}
	plan := r.Proposals[0].Data["maps"].([]map[string]any)[0]
	if plan["name"] != "Blk 412 Bedok North Ave 2" || plan["address"] != "Blk 412 Bedok North Ave 2 460412" ||
		plan["lowest_floor"] != 2 || plan["top_floor"] != 3 || strings.Join(plan["units"].([]string), ",") != "101,103" {
		t.Errorf("plan = %v", plan)
	}
}

func TestFileImport_BlankCellsRepeatTheOneAbove(t *testing.T) {
	s := adminScope(t, alphaCong, "testuseralpha01")
	r := runImport(t, s, "Territory\tStreet\tHouse no.\nT02\tJalan Mawar\t1\n\t\t3\n\tJalan Melur\t2\n\t\t4\n", importArgsJSON(map[string]any{
		"layout": "home_per_row", "kind": "houses", "map_columns": []string{"Street"}, "floors_column": nil,
		"units_column": nil, "unit_column": "House no.",
	}))
	if len(r.Proposals) != 1 || r.Proposals[0].Kind != "maps_create" {
		t.Fatalf("cards = %+v, note = %s", r.Proposals, r.Note)
	}
	plans := r.Proposals[0].Data["maps"].([]map[string]any)
	if len(plans) != 2 || plans[0]["name"] != "Jalan Mawar" || strings.Join(plans[0]["units"].([]string), ",") != "1,3" ||
		strings.Join(plans[1]["units"].([]string), ",") != "2,4" {
		t.Errorf("plans = %v", plans)
	}
}

func TestFileImport_SplitsCardsAndStopsAtTheCap(t *testing.T) {
	s := adminScope(t, alphaCong, "testuseralpha01")
	var b strings.Builder
	b.WriteString("Territory,Blk,Floors,Units\n")
	for i := range 70 { // an existing territory: two cards
		fmt.Fprintf(&b, "T02,Blk %d,1-2,1-2\n", 1000+i)
	}
	for i := range 65 { // a new one: the first 60 now, the rest once it exists
		fmt.Fprintf(&b, "N01,Blk %d,1-2,1-2\n", 2000+i)
	}
	for i := range maxImportCards { // more territories than the cap allows
		fmt.Fprintf(&b, "X%02d,Blk 1,1-2,1-2\n", i)
	}
	r := runImport(t, s, b.String(), importArgsJSON(nil))
	if len(r.Proposals) != maxImportCards {
		t.Fatalf("cards = %d, want %d", len(r.Proposals), maxImportCards)
	}
	count := func(p Proposal) int { return len(p.Data["maps"].([]map[string]any)) }
	if count(r.Proposals[0]) != 60 || count(r.Proposals[1]) != 10 || r.Proposals[2].Kind != "territory_create" ||
		count(r.Proposals[2]) != 60 {
		t.Errorf("card sizes: %d %d %s %d", count(r.Proposals[0]), count(r.Proposals[1]), r.Proposals[2].Kind, count(r.Proposals[2]))
	}
	// 5 maps of N01 plus 3 territories past the cap.
	if !strings.Contains(r.Note, "8 maps are not prepared yet") {
		t.Errorf("note = %s", r.Note)
	}
}

func TestFileImport_RefusesWhatItCannotRead(t *testing.T) {
	s := adminScope(t, alphaCong, "testuseralpha01")
	for _, c := range []struct{ file, args, want string }{
		{"Blk,Floors,Units\nBlk 1,1-2,1-2\n", importArgsJSON(map[string]any{"territory_column": nil}), "ask the admin which territory"},
		{"Territory,Blk,Floors,Units\n", importArgsJSON(map[string]any{"units_column": "Homes"}), `no column "Homes"`},
		{"Territory,Blk,Floors\n", importArgsJSON(map[string]any{"units_column": nil}), "needs units_column"},
	} {
		s.File = &File{Name: "f.csv", Text: c.file}
		_, err := proposeFileImport.Run(s, json.RawMessage(c.args))
		wantArgError(t, err, c.want)
	}
	s.File = &File{Name: "maps.json", Text: `[{"name": "Blk 1"}]`}
	_, err := proposeFileImport.Run(s, json.RawMessage(importArgsJSON(nil)))
	wantArgError(t, err, "JSON file cannot be imported")
	s.File = nil
	_, err = proposeFileImport.Run(s, json.RawMessage(importArgsJSON(nil)))
	wantArgError(t, err, "no file is attached")
}

func TestAsk_ImportCardsPassTheUsualCardLimit(t *testing.T) {
	var b strings.Builder
	b.WriteString("Territory,Blk,Floors,Units\n")
	for i := range maxProposals + 5 {
		fmt.Fprintf(&b, "Y%02d,Blk 1,1-2,1-2\n", i)
	}
	chat := &scriptedChat{t: t, replies: []string{
		toolCalls([2]string{"propose_file_import", importArgsJSON(nil)}),
		final("The 15 cards are ready to confirm below.", true),
	}}
	resp, err := Ask(context.Background(), chat, scopeFor(t, newTestApp(t), alphaCong), Request{
		Question: "Create the territories in this file", File: &File{Name: "all.csv", Text: b.String()},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Proposals) != maxProposals+5 {
		t.Fatalf("cards = %d", len(resp.Proposals))
	}
	for _, p := range resp.Proposals {
		if p.ID == "" || slices.Contains(p.Warnings, "file_rows") {
			t.Fatalf("card = %+v", p)
		}
	}
}

func TestAsk_ASecondImportReplacesTheFirst(t *testing.T) {
	chat := &scriptedChat{t: t, replies: []string{
		toolCalls([2]string{"propose_file_import", importArgsJSON(nil)}),
		toolCalls([2]string{"propose_file_import", importArgsJSON(nil)}),
		final("The 2 cards are ready to confirm below.", true),
	}}
	resp, err := Ask(context.Background(), chat, scopeFor(t, newTestApp(t), alphaCong), Request{
		Question: "Create the territories in this file",
		File:     &File{Name: "mac.csv", Text: "Territory,Blk,Floors,Units\rY01,Blk 1,1-2,1-2\rY02,Blk 2,1-2,1-2\r"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Proposals) != 2 {
		t.Fatalf("cards = %d, want the second import's 2 only", len(resp.Proposals))
	}
}

func TestFileForModel_ShowsTheStartOfALargeFile(t *testing.T) {
	line := "T01,Blk 1,1-25,1-8," + strings.Repeat("x", 100) + "\n"
	big := File{Name: "big.csv", Text: strings.Repeat(line, shownFileBytes/len(line)+10)}
	var out struct{ Content, Note string }
	_ = json.Unmarshal([]byte(fileForModel(big, 0, nameMask{}, newPseudonyms(alphaCong))), &out)
	if strings.Count(out.Content, "\n") != shownFileLines-1 || !strings.Contains(out.Note, "Only propose_file_import reads all of it") {
		t.Errorf("lines = %d, note = %s", strings.Count(out.Content, "\n"), out.Note)
	}
	small := File{Name: "small.csv", Text: strings.Repeat(line, 100)}
	_ = json.Unmarshal([]byte(fileForModel(small, 0, nameMask{}, newPseudonyms(alphaCong))), &out)
	if out.Content != small.Text {
		t.Error("a file within the limit is shown whole")
	}
}
