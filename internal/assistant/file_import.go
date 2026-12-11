package assistant

import (
	"cmp"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// propose_file_import builds the cards for every map in an attached table in
// code. The model only says which column holds what, so a file of hundreds of
// maps costs one short call and no unit is copied out by hand.

const (
	// maxImportCards bounds the cards one import prepares; each is still
	// confirmed on its own.
	maxImportCards = 40
	// maxLeftOutReasons keeps the model's copy short; the card lists every row.
	maxLeftOutReasons = 50
)

type importArgs struct {
	Layout              string   `json:"layout"`
	HeaderRow           bool     `json:"header_row"`
	Kind                string   `json:"kind"`
	TerritoryColumn     *string  `json:"territory_column"`
	Territory           *string  `json:"territory"`
	TerritoryNameColumn *string  `json:"territory_name_column"`
	TerritoryName       *string  `json:"territory_name"`
	MapColumns          []string `json:"map_columns"`
	FloorsColumn        *string  `json:"floors_column"`
	LowestFloorColumn   *string  `json:"lowest_floor_column"`
	TopFloorColumn      *string  `json:"top_floor_column"`
	LowestFloor         *int     `json:"lowest_floor"`
	SkipFloorsColumn    *string  `json:"skip_floors_column"`
	UnitsColumn         *string  `json:"units_column"`
	FloorColumn         *string  `json:"floor_column"`
	UnitColumn          *string  `json:"unit_column"`
	AddressColumns      []string `json:"address_columns"`
	LatColumn           *string  `json:"lat_column"`
	LngColumn           *string  `json:"lng_column"`
}

// table reads the attached file as rows of cells, split on tabs, semicolons
// (as spreadsheets save CSV where the comma is the decimal mark) or commas,
// whichever the first line has most of.
func (f File) table() ([][]string, error) {
	if strings.ToLower(filepath.Ext(f.Name)) == ".json" {
		return nil, badArgs("a JSON file cannot be imported; prepare its maps with propose_maps_create")
	}
	r := csv.NewReader(strings.NewReader(f.Text))
	r.FieldsPerRecord, r.LazyQuotes = -1, true
	first, _, _ := strings.Cut(f.Text, "\n")
	for _, sep := range []rune{'\t', ';'} {
		if strings.Count(first, string(sep)) > strings.Count(first, string(r.Comma)) {
			r.Comma = sep
		}
	}
	rows, err := r.ReadAll()
	if err != nil {
		return nil, badArgs("the file could not be read as a table: %v", err)
	}
	return rows, nil
}

// columnIndex finds a column by its header, or by its letter as a spreadsheet
// shows it (A, B, ... AA) within the file's widest row.
func columnIndex(header []string, width int, name string) (int, error) {
	name = strings.TrimSpace(name)
	for i, h := range header {
		if eqFold(h, name) {
			return i, nil
		}
	}
	if columnLetters.MatchString(name) {
		i := 0
		for _, r := range strings.ToUpper(name) {
			i = i*26 + int(r-'A') + 1
		}
		if i <= width {
			return i - 1, nil
		}
	}
	return 0, badArgs("the file has no column %q; name a column by its header or by its letter, such as C", name)
}

func cellAt(row []string, i int) string {
	if i < 0 || i >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[i])
}

// joinCells joins the cells with spaces, leaving out empty ones.
func joinCells(row []string, cols []int) string {
	parts := make([]string, 0, len(cols))
	for _, i := range cols {
		parts = append(parts, cellAt(row, i))
	}
	return strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
}

var (
	columnLetters = regexp.MustCompile(`^[A-Za-z]{1,2}$`)
	floorRange    = regexp.MustCompile(`(?i)^(-?\d+)\s*(?:-|–|—|to)\s*(-?\d+)$`)
	unitRun       = regexp.MustCompile(`(?i)^(?:(odd|even)\s+)?#?(\d+)\s*(?:-|–|—|to)\s*#?(\d+)(?:\s*\(?(odd|even)\)?)?$`)
	unitSkip      = regexp.MustCompile(`(?i)\b(?:except|excluding|without|skip|no)\b`)
	listBreak     = regexp.MustCompile(`(?i)\s*(?:[,;\n]|&|\band\b)\s*`)
	floorInUnit   = regexp.MustCompile(`^#?(-?\d+)-([A-Za-z0-9]+)$`)
	homeFirst     = regexp.MustCompile(`^(#?-?\d+-[A-Za-z0-9]+)\s*,?\s*(.*)$`)
)

// parseFloors reads a floors cell such as "2-25" or "2 to 25", or a lone top
// floor, for which lowest is 0.
func parseFloors(cell string) (lowest, top int, err error) {
	if m := floorRange.FindStringSubmatch(cell); m != nil {
		lowest, _ = strconv.Atoi(m[1])
		top, _ = strconv.Atoi(m[2])
		return lowest, top, nil
	}
	if top, err = strconv.Atoi(cell); err == nil {
		return 0, top, nil
	}
	return 0, 0, fmt.Errorf("floors %q are not a range such as 2-25", cell)
}

// parseNumbers reads a list of floors such as "4, 13 and 14".
func parseNumbers(cell string) ([]int, error) {
	var out []int
	for _, part := range listBreak.Split(unitSkip.ReplaceAllString(cell, ""), -1) {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			return nil, fmt.Errorf("floors to leave out %q are not numbers", cell)
		}
		out = append(out, n)
	}
	return out, nil
}

// parseUnits reads a units cell such as "671-685 odd, 3A" or "1-15 except 4,
// 13" into runs and codes; a hyphen between two whole numbers is a run.
func parseUnits(cell string) ([]unitPart, []string, error) {
	main, skipped := cell, ""
	if loc := unitSkip.FindStringIndex(cell); loc != nil {
		main, skipped = cell[:loc[0]], cell[loc[1]:]
	}
	var parts []unitPart
	for _, token := range listBreak.Split(main, -1) {
		if token = strings.TrimSpace(token); token == "" {
			continue
		}
		if m := unitRun.FindStringSubmatch(token); m != nil {
			p := unitPart{From: &m[2], To: &m[3]}
			if only := strings.ToLower(m[1] + m[4]); only != "" {
				p.Only = &only
			}
			parts = append(parts, p)
			continue
		}
		codes := strings.Fields(strings.ReplaceAll(token, "#", ""))
		for _, c := range codes {
			if !unitCodePattern.MatchString(c) {
				return nil, nil, fmt.Errorf("units %q are not runs such as 1-8 or codes such as 3A", cell)
			}
		}
		parts = append(parts, unitPart{Codes: codes})
	}
	var skip []string
	for _, s := range listBreak.Split(skipped, -1) {
		s = strings.TrimSpace(s)
		m := unitRun.FindStringSubmatch(s)
		if m == nil {
			if s != "" {
				skip = append(skip, s)
			}
			continue
		}
		from, _ := strconv.Atoi(m[2])
		to, _ := strconv.Atoi(m[3])
		from, to = min(from, to), max(from, to)
		if to-from >= 2*maxUnitsPerFloor {
			return nil, nil, fmt.Errorf("units left out %q run past a floor's %d units", s, maxUnitsPerFloor)
		}
		only := strings.ToLower(m[1] + m[4])
		for n := from; n <= to; n++ {
			if only == "" || (only == "odd") == (n%2 == 1) {
				skip = append(skip, strconv.Itoa(n))
			}
		}
	}
	return parts, skip, nil
}

// importMap is one map gathered from the file, before it is checked.
type importMap struct {
	row                      int
	territory, territoryName string
	name                     string
	spec                     newMapSpec
	// For one row a home: units by floor, in the order the file lists them.
	floors map[int][]string
	units  []string
	err    error
}

type leftOut struct {
	Row    int
	Map    string
	Reason string
}

// importTerritory is one territory code from the file, with its maps planned.
// id is empty for a territory the import creates.
type importTerritory struct {
	code, name, id string
	// taken holds the names of maps already in the app; planned, those from the file.
	taken, planned map[string]bool
	plans          []map[string]any
	homes          []int
}

var proposeFileImport = Tool{
	Name: "propose_file_import",
	Description: "Prepare cards that create every map in the attached table, one card per territory (new " +
		"territories are created with their maps), reading each row itself. Give only which column holds what, " +
		"by its header or its letter. A blank territory cell, or a blank map cell with one row a home, repeats " +
		"the one above. Rows it cannot use are left out and listed, with why; maps already in the " +
		"app are left out too, so asking again with the same file prepares only what is missing. Nothing changes " +
		"until the asker sets each map's location and confirms on a card. Use it whenever an attached CSV, TSV or " +
		"TXT table lists maps to create.",
	TextColumns: []string{"name"},
	Params: object(map[string]any{
		"layout":     enumOf("map_per_row: each row is a map (a block or a street); home_per_row: each row is one home.", "map_per_row", "home_per_row"),
		"header_row": map[string]any{"type": "boolean", "description": "True when the first row holds column names."},
		"kind": enumOf("building for blocks with floors, houses for streets of houses, mixed when the file has both: "+
			"a map is then a building when its row gives floors (or its homes give floors).", "building", "houses", "mixed"),
		"territory_column":      nullable("string", "The column holding each map's territory code, or null when the whole file is one territory."),
		"territory":             nullable("string", "The territory code for the whole file, when it has no territory column: as the admin said it, never guessed."),
		"territory_name_column": nullable("string", "The column holding a new territory's name, or null."),
		"territory_name":        nullable("string", "A new territory's name for the whole file, as the admin said it, or null to name it by its code."),
		"map_columns": map[string]any{"type": "array", "items": map[string]any{"type": "string"},
			"description": "The columns that make a map's name, joined with spaces, such as [\"Blk\", \"Street\"]."},
		"floors_column":       nullable("string", "map_per_row: a column of floor ranges such as 2-25 or 2 to 25."),
		"lowest_floor_column": nullable("string", "map_per_row: a column of lowest floors, when the floors are in two columns."),
		"top_floor_column":    nullable("string", "map_per_row: a column of top floors."),
		"lowest_floor":        nullable("integer", "The lowest floor for every building whose row gives only its top floor, when the admin said it."),
		"skip_floors_column":  nullable("string", "map_per_row: a column of floors a building does not have, such as 4, 13."),
		"units_column": nullable("string", "map_per_row: the column of each floor's units or each street's houses, in visiting "+
			"order, such as 671-685 odd, 3A or 1-15 except 4. A hyphen between two whole numbers is a run."),
		"floor_column": nullable("string", "home_per_row: the column of each home's floor, or null when the unit holds it, as in #05-12."),
		"unit_column":  nullable("string", "home_per_row: the column of each home's unit or house number."),
		"address_columns": map[string]any{"type": "array", "items": map[string]any{"type": "string"},
			"description": "The columns that make the address to find each map: block or house number, street and postcode. Empty to search by the map's name."},
		"lat_column": nullable("string", "A column of latitudes, when the file has them."),
		"lng_column": nullable("string", "A column of longitudes, when the file has them."),
	}),
	Run: func(s Scope, raw json.RawMessage) (Result, error) {
		var args importArgs
		if err := decodeArgs(raw, &args); err != nil {
			return Result{}, err
		}
		if s.File == nil {
			return Result{}, badArgs("no file is attached; ask the admin to attach it")
		}
		rows, err := s.File.table()
		if err != nil {
			return Result{}, err
		}
		found, err := gatherMaps(rows, args)
		if err != nil {
			return Result{}, err
		}
		return planImport(s, found)
	},
}

// importColumns are the column choices, as indexes; -1 is not given.
type importColumns struct {
	territory, territoryName, floors, lowest, top, skip, units, floor, unit, lat, lng int
	mapName, address                                                                  []int
	// unitInName is one column holding a home and its map, as an export's
	// "#02-101, Blk 412 Bedok North Ave 2".
	unitInName bool
}

func resolveColumns(header []string, width int, args importArgs) (importColumns, error) {
	var c importColumns
	for _, single := range []struct {
		dst  *int
		name *string
	}{
		{&c.territory, args.TerritoryColumn}, {&c.territoryName, args.TerritoryNameColumn},
		{&c.floors, args.FloorsColumn}, {&c.lowest, args.LowestFloorColumn}, {&c.top, args.TopFloorColumn},
		{&c.skip, args.SkipFloorsColumn}, {&c.units, args.UnitsColumn}, {&c.floor, args.FloorColumn},
		{&c.unit, args.UnitColumn}, {&c.lat, args.LatColumn}, {&c.lng, args.LngColumn},
	} {
		*single.dst = -1
		if !given(single.name) {
			continue
		}
		var err error
		if *single.dst, err = columnIndex(header, width, *single.name); err != nil {
			return c, err
		}
	}
	for _, list := range []struct {
		dst   *[]int
		names []string
	}{{&c.mapName, args.MapColumns}, {&c.address, args.AddressColumns}} {
		for _, name := range list.names {
			i, err := columnIndex(header, width, name)
			if err != nil {
				return c, err
			}
			*list.dst = append(*list.dst, i)
		}
	}
	c.unitInName = args.Layout == "home_per_row" && slices.Contains(c.mapName, c.unit)
	switch {
	case c.territory < 0 && !given(args.Territory):
		return c, badArgs("give territory_column, or the territory code for the whole file; ask the admin which territory if the file does not say")
	case len(c.mapName) == 0:
		return c, badArgs("map_columns needs at least one column")
	case args.Layout == "home_per_row" && c.unit < 0:
		return c, badArgs("home_per_row needs unit_column")
	case args.Layout == "map_per_row" && c.units < 0:
		return c, badArgs("map_per_row needs units_column; ask the admin for the units if the file does not list them")
	}
	return c, nil
}

// gatherMaps reads the maps from the rows, as the column choices say.
func gatherMaps(rows [][]string, args importArgs) ([]*importMap, error) {
	var header []string
	start := 0
	if args.HeaderRow && len(rows) > 0 {
		header, start = rows[0], 1
	}
	width := 0
	for _, row := range rows {
		width = max(width, len(row))
	}
	c, err := resolveColumns(header, width, args)
	if err != nil {
		return nil, err
	}
	var fixedCode, fixedName string
	if args.Territory != nil {
		fixedCode = strings.TrimSpace(*args.Territory)
	}
	if args.TerritoryName != nil {
		fixedName = strings.TrimSpace(*args.TerritoryName)
	}
	var found []*importMap
	byKey := map[string]*importMap{}
	// A blank territory, or a blank map of one row a home, is the one above, as
	// a spreadsheet's merged cells save.
	lastTerritory, lastName := fixedCode, ""
	for i := start; i < len(rows); i++ {
		row := rows[i]
		if strings.TrimSpace(strings.Join(row, "")) == "" {
			continue
		}
		unit := cellAt(row, c.unit)
		if p := homeFirst.FindStringSubmatch(unit); c.unitInName && p != nil {
			row = slices.Clone(row)
			row[c.unit], unit = p[2], p[1]
		}
		m := &importMap{row: i + 1, territory: fixedCode, territoryName: cmp.Or(cellAt(row, c.territoryName), fixedName),
			name: joinCells(row, c.mapName)}
		if c.territory >= 0 {
			m.territory = cmp.Or(cellAt(row, c.territory), lastTerritory)
		}
		if args.Layout == "home_per_row" && m.name == "" {
			m.name = lastName
		}
		lastTerritory, lastName = m.territory, m.name
		key := strings.ToLower(m.territory + "\x00" + m.name)
		if first, ok := byKey[key]; ok && args.Layout == "home_per_row" {
			first.addHome(unit, cellAt(row, c.floor), c.floor >= 0, args.Kind)
			continue
		}
		found = append(found, m)
		switch {
		case m.territory == "":
			m.err = errors.New("no territory code")
			continue
		case m.name == "":
			m.err = errors.New("no map name")
			continue
		}
		if address := joinCells(row, c.address); address != "" {
			m.spec.Address = &address
		}
		// A semicolon file is saved where the comma is the decimal mark.
		lat, errLat := strconv.ParseFloat(strings.Replace(cellAt(row, c.lat), ",", ".", 1), 64)
		lng, errLng := strconv.ParseFloat(strings.Replace(cellAt(row, c.lng), ",", ".", 1), 64)
		if errLat == nil && errLng == nil {
			m.spec.Lat, m.spec.Lng = &lat, &lng
		}
		m.spec.Name = m.name
		byKey[key] = m
		if args.Layout == "home_per_row" {
			m.floors = map[int][]string{}
			m.addHome(unit, cellAt(row, c.floor), c.floor >= 0, args.Kind)
		} else {
			m.err = m.fromRow(row, c, args)
		}
	}
	if args.Layout == "home_per_row" {
		for _, m := range found {
			if m.err == nil {
				m.err = m.fromHomes(args.Kind)
			}
		}
	}
	return found, nil
}

// fromRow sets a map_per_row map's kind, floors and units from its row.
func (m *importMap) fromRow(row []string, c importColumns, args importArgs) error {
	units, skip, err := parseUnits(cellAt(row, c.units))
	if err != nil {
		return err
	}
	m.spec.Units, m.spec.Skip, m.spec.Kind = units, skip, "houses"
	if args.Kind == "houses" {
		return nil
	}
	lowest, top := 0, 0
	if v := cellAt(row, c.floors); v != "" {
		if lowest, top, err = parseFloors(v); err != nil {
			return err
		}
	}
	for _, f := range []struct {
		dst *int
		col int
	}{{&lowest, c.lowest}, {&top, c.top}} {
		if v := cellAt(row, f.col); v != "" {
			if *f.dst, err = strconv.Atoi(v); err != nil {
				return fmt.Errorf("floor %q is not a number", v)
			}
		}
	}
	if args.Kind == "mixed" && top == 0 {
		return nil
	}
	m.spec.Kind = "building"
	if top == 0 {
		return errors.New("no floors given")
	}
	if lowest == 0 {
		if args.LowestFloor == nil {
			return errors.New("only the top floor is given; ask for the lowest floor")
		}
		lowest = *args.LowestFloor
	}
	m.spec.LowestFloor, m.spec.TopFloor = &lowest, &top
	if v := cellAt(row, c.skip); v != "" {
		if m.spec.SkipFloors, err = parseNumbers(v); err != nil {
			return err
		}
	}
	return nil
}

// addHome records one home_per_row row; a unit given twice is one home.
// Without a floor column, a unit such as #05-12 gives its floor.
func (m *importMap) addHome(unit, floorCell string, floorColumn bool, kind string) {
	if m.err != nil {
		return
	}
	unit = strings.TrimPrefix(unit, "#")
	floorCell = strings.TrimPrefix(floorCell, "#")
	floor := 1
	switch {
	case unit == "":
		m.err = errors.New("a home has no unit")
		return
	case kind == "houses":
	case floorCell != "":
		n, err := strconv.Atoi(floorCell)
		if err != nil {
			m.err = fmt.Errorf("floor %q is not a number", floorCell)
			return
		}
		floor = n
	case !floorColumn && floorInUnit.MatchString(unit):
		p := floorInUnit.FindStringSubmatch(unit)
		floor, _ = strconv.Atoi(p[1])
		unit = p[2]
	case kind == "building":
		m.err = fmt.Errorf("unit %q has no floor", unit)
		return
	}
	same := func(u string) bool { return normalCode(u) == normalCode(unit) }
	if !slices.ContainsFunc(m.units, same) {
		// Early, as the card would refuse it: a wrong map column can put a
		// whole file's homes on one map.
		if len(m.units) == maxUnitsPerFloor {
			m.err = fmt.Errorf("a map may have at most %d units on a floor", maxUnitsPerFloor)
			return
		}
		m.units = append(m.units, unit)
	}
	if !slices.ContainsFunc(m.floors[floor], same) {
		m.floors[floor] = append(m.floors[floor], unit)
	}
}

// fromHomes sets a home_per_row map's kind, floors and units from its homes.
// /map/add gives every floor the same units, so a building whose floors differ
// is left out rather than built wrong.
func (m *importMap) fromHomes(kind string) error {
	m.spec.Units = []unitPart{{Codes: m.units}}
	floors := slices.Sorted(maps.Keys(m.floors))
	if kind == "houses" || kind == "mixed" && len(floors) == 1 && floors[0] == 1 {
		m.spec.Kind = "houses"
		return nil
	}
	m.spec.Kind = "building"
	for _, f := range floors {
		if len(m.floors[f]) != len(m.units) {
			return fmt.Errorf("floor %d does not have the same units as the others; prepare it with propose_maps_create", f)
		}
	}
	lowest, top := floors[0], floors[len(floors)-1]
	m.spec.LowestFloor, m.spec.TopFloor = &lowest, &top
	for f := lowest + 1; f < top; f++ {
		if _, ok := m.floors[f]; !ok && f != 0 {
			m.spec.SkipFloors = append(m.spec.SkipFloors, f)
		}
	}
	return nil
}

// planImport checks each map against its territory and puts them on cards:
// one territory's maps per card, at most maxNewMaps maps and maxCardHomes homes.
func planImport(s Scope, found []*importMap) (Result, error) {
	var order []*importTerritory
	territories := map[string]*importTerritory{}
	var out []leftOut
	var already []string
	for _, m := range found {
		if m.err != nil {
			out = append(out, leftOut{m.row, m.name, m.err.Error()})
			continue
		}
		t, err := territoryFor(s, territories, &order, m.territory)
		if err != nil {
			return Result{}, err
		}
		if t == nil {
			out = append(out, leftOut{m.row, m.name, fmt.Sprintf("territory code %q is longer than %d characters", m.territory, maxCodeRunes)})
			continue
		}
		if t.id == "" && t.name == t.code {
			if name, err := newName(m.territoryName); err == nil {
				t.name = name
			}
		}
		key := strings.ToLower(m.name)
		if t.taken[key] {
			already = append(already, m.name)
			continue
		}
		if t.planned[key] {
			out = append(out, leftOut{m.row, m.name, "repeated in the file"})
			continue
		}
		plans, homes, err := planMaps([]newMapSpec{m.spec}, nil, s.Locale)
		if err != nil {
			var bad argError
			if !errors.As(err, &bad) {
				return Result{}, err
			}
			out = append(out, leftOut{m.row, m.name, bad.msg})
			continue
		}
		t.planned[key] = true
		t.plans = append(t.plans, plans[0])
		t.homes = append(t.homes, homes)
	}

	var cards []Proposal
	notPrepared := 0
	r := Result{Columns: []string{"territory", "name", "new", "maps", "homes"}}
	for _, t := range order {
		for start := 0; start < len(t.plans); {
			if len(cards) == maxImportCards-s.cardsShown || t.id == "" && start > 0 {
				notPrepared += len(t.plans) - start
				break
			}
			end, homes := start, 0
			for end < len(t.plans) && end-start < maxNewMaps && homes+t.homes[end] <= maxCardHomes {
				homes += t.homes[end]
				end++
			}
			p := Proposal{Kind: "maps_create", Target: territoryTarget(t.id, t.code),
				Data: map[string]any{"maps": t.plans[start:end], "homes": homes}}
			if t.id == "" {
				p.Kind, p.Target, p.Value = "territory_create", &Target{Name: t.code}, t.name
			}
			cards = append(cards, p)
			r.Rows = append(r.Rows, map[string]any{"territory": t.code, "name": t.name, "new": t.id == "", "maps": end - start, "homes": homes})
			start = end
		}
	}
	if len(cards) > 0 && len(out) > 0 {
		rows := make([]int, len(out))
		for i, l := range out {
			rows[i] = l.Row
		}
		cards[0].Warnings = []string{"file_skipped"}
		cards[0].Data["skipped_rows"] = rows
	}
	r.Proposals = cards
	r.Note = importNote(cards, already, notPrepared, out)
	return r, nil
}

// territoryFor finds or starts the entry for a territory code: an existing
// territory, with its maps' names, or a new one. nil when the code is too long
// to create.
func territoryFor(s Scope, known map[string]*importTerritory, order *[]*importTerritory, code string) (*importTerritory, error) {
	key := strings.ToLower(code)
	if t, ok := known[key]; ok {
		return t, nil
	}
	t := &importTerritory{code: code, name: code, taken: map[string]bool{}, planned: map[string]bool{}}
	id, stored, err := territoryByCode(s, code)
	switch {
	case err == nil:
		t.id, t.code = id, stored
		names, err := mapNames(s, id)
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			t.taken[strings.ToLower(strings.TrimSpace(resolveLocalized(n, s.Locale)))] = true
		}
	case !errors.As(err, new(argError)):
		return nil, err
	case utf8.RuneCountInString(code) > maxCodeRunes:
		known[key] = nil
		return nil, nil
	}
	known[key] = t
	*order = append(*order, t)
	return t, nil
}

func importNote(cards []Proposal, already []string, notPrepared int, out []leftOut) string {
	mapCount, homes := 0, 0
	for _, c := range cards {
		mapCount += len(c.Data["maps"].([]map[string]any))
		homes += c.Data["homes"].(int)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Prepared %d cards with %d maps and %d homes, one row each above.", len(cards), mapCount, homes)
	if len(already) > 0 {
		shown := already[:min(len(already), maxLeftOutReasons)]
		fmt.Fprintf(&b, " %d maps are already in the app and were left out: %s.", len(already), strings.Join(shown, ", "))
	}
	if notPrepared > 0 {
		fmt.Fprintf(&b, " %d maps are not prepared yet: once these cards are confirmed, the admin attaches the file again and asks again.", notPrepared)
	}
	if len(out) > 0 {
		fmt.Fprintf(&b, " %d rows were left out; tell the admin which and why, and never guess what is missing:", len(out))
		for i, l := range out {
			if i == maxLeftOutReasons {
				fmt.Fprintf(&b, " and %d more.", len(out)-i)
				break
			}
			fmt.Fprintf(&b, " row %d (%s): %s;", l.Row, cmp.Or(l.Map, "no name"), l.Reason)
		}
	}
	return b.String()
}
