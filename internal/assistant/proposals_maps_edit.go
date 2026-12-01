package assistant

import (
	"encoding/json"
	"slices"
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"
)

const (
	maxEditMaps   = 60
	maxFloorsOnce = 10
)

type editSpec struct {
	Map       string   `json:"map"`
	Territory *string  `json:"territory"`
	Units     []string `json:"units"`
	NewName   *string  `json:"new_name"`
	Address   *string  `json:"address"`
	Lat       *float64 `json:"lat"`
	Lng       *float64 `json:"lng"`
}

var proposeMapsEdit = Tool{
	Name: "propose_maps_edit",
	Description: "Prepare the same kind of change to several existing maps, up to 60, on one card: add " +
		"floors on top or below, add units, move them to another territory, rename them, or set their " +
		"locations from addresses or coordinates. Each map may have its own units, name or address, as from a " +
		"file. For one map use the single-map functions. Nothing changes until the asker confirms on a card.",
	Params: object(map[string]any{
		"change": enumOf("floor_add adds floors with the same units as the top or lowest floor; unit_add adds "+
			"units on every floor; move moves the maps to to_territory; rename gives each a new_name; location "+
			"sets each map's place from its address, or lat and lng.", "floor_add", "unit_add", "move", "rename", "location"),
		"where":        nullableEnum("For floor_add: top adds above the top floor, bottom below the lowest.", "top", "bottom"),
		"floors":       nullable("integer", "For floor_add: how many floors to add to each map, 1 when null."),
		"to_territory": nullable("string", "For move: the code of the territory the maps go to."),
		"maps": map[string]any{
			"type": "array",
			"items": object(map[string]any{
				"map":       mapArg,
				"territory": mapTerritoryArg,
				"units": map[string]any{"type": []string{"array", "null"}, "items": map[string]any{"type": "string"},
					"description": "For unit_add: this map's new units, such as 15 or 15A."},
				"new_name": nullable("string", "For rename: this map's new name, exactly as the admin wants it."),
				"address": nullable("string", "For location: the full address to find the map: block or house "+
					"number, street and postcode. Null to look up the map's name."),
				"lat": nullable("number", "For location: latitude, only when the admin or a file gives it."),
				"lng": nullable("number", "For location: longitude, only when the admin or a file gives it."),
			}),
		},
	}),
	Run: func(s Scope, raw json.RawMessage) (Result, error) {
		var args struct {
			Change      string     `json:"change"`
			Where       *string    `json:"where"`
			Floors      *int       `json:"floors"`
			ToTerritory *string    `json:"to_territory"`
			Maps        []editSpec `json:"maps"`
		}
		if err := decodeArgs(raw, &args); err != nil {
			return Result{}, err
		}
		if len(args.Maps) == 0 {
			return Result{}, badArgs("maps needs at least one map")
		}
		if len(args.Maps) > maxEditMaps {
			return Result{}, badArgs("at most %d maps at a time", maxEditMaps)
		}
		edit := mapsEdit{s: s, data: map[string]any{"change": args.Change}}
		switch args.Change {
		case "floor_add":
			edit.where, edit.floors = "top", 1
			if args.Where != nil {
				edit.where = *args.Where
			}
			if args.Floors != nil {
				edit.floors = *args.Floors
			}
			if edit.where != "top" && edit.where != "bottom" {
				return Result{}, badArgs("where must be top or bottom")
			}
			if edit.floors < 1 || edit.floors > maxFloorsOnce {
				return Result{}, badArgs("floors must be 1 to %d", maxFloorsOnce)
			}
			edit.data["where"] = edit.where
		case "move":
			if !given(args.ToTerritory) {
				return Result{}, badArgs("to_territory is required to move maps")
			}
			id, code, err := territoryByCode(s, *args.ToTerritory)
			if err != nil {
				return Result{}, err
			}
			edit.toID = id
			edit.data["to_territory"], edit.data["to_territory_id"] = code, id
		case "unit_add", "rename", "location":
		default:
			return Result{}, badArgs("change must be floor_add, unit_add, move, rename or location")
		}

		seen := map[string]bool{}
		var targets []map[string]any
		var unchanged []string
		for _, m := range args.Maps {
			target, stored, err := mapTarget(s, m.Map, m.Territory)
			if err != nil {
				return Result{}, err
			}
			if seen[target.ID] {
				return Result{}, badArgs("%s is listed twice; list each map once", target.Name)
			}
			seen[target.ID] = true
			row, err := edit.plan(target, stored, m)
			if err != nil {
				return Result{}, err
			}
			if row == nil {
				unchanged = append(unchanged, target.Name)
				continue
			}
			targets = append(targets, row)
		}
		if len(targets) == 0 {
			return Result{}, badArgs("nothing to change: %s already have it", strings.Join(unchanged, ", "))
		}
		if args.Change == "rename" {
			if err := edit.namesFree(targets); err != nil {
				return Result{}, err
			}
		}
		edit.data["targets"] = targets
		p := Proposal{Data: edit.data}
		if len(unchanged) > 0 {
			p.Data["unchanged"] = unchanged
			p.Warnings = append(p.Warnings, "some_unchanged")
		}
		if args.Change == "location" && slices.ContainsFunc(targets, func(t map[string]any) bool { return t["previous"] != "" }) {
			p.Warnings = append(p.Warnings, "replaces_location")
		}
		return Result{Proposal: &p}, nil
	},
}

type mapsEdit struct {
	s      Scope
	data   map[string]any
	where  string
	floors int
	toID   string
}

// plan works out what changes for one map, or nil when nothing would.
func (e mapsEdit) plan(target Target, stored string, m editSpec) (map[string]any, error) {
	row := map[string]any{"id": target.ID, "name": target.Name, "territory_id": target.TerritoryID}
	db := e.s.App.DB()
	switch e.data["change"] {
	case "floor_add":
		var shape struct {
			Type   string `db:"type"`
			Top    int    `db:"top"`
			Bottom int    `db:"bottom"`
			Floors int    `db:"floors"`
		}
		if err := db.NewQuery(`SELECT COALESCE(m.type, '') AS type, COALESCE(MAX(a.floor), 0) AS top,
			COALESCE(MIN(a.floor), 0) AS bottom, COUNT(DISTINCT a.floor) AS floors
			FROM maps m LEFT JOIN addresses a ON a.map = m.id WHERE m.id = {:id}`).
			Bind(dbx.Params{"id": target.ID}).One(&shape); err != nil {
			return nil, err
		}
		if shape.Type != "multi" {
			return nil, badArgs("%s is a map of houses, which has no floors; add units instead", target.Name)
		}
		if shape.Floors == 0 {
			return nil, badArgs("%s has no homes yet, so there is no floor to copy", target.Name)
		}
		if shape.Floors+e.floors > maxMapFloors {
			return nil, badArgs("%s: a map may have at most %d floors", target.Name, maxMapFloors)
		}
		// The floors /map/floor/add makes, one at a time, with no floor 0.
		edge, step := shape.Top, 1
		if e.where == "bottom" {
			edge, step = shape.Bottom, -1
		}
		floors := make([]int, 0, e.floors)
		for f := edge; len(floors) < e.floors; {
			f += step
			if f != 0 {
				floors = append(floors, f)
			}
		}
		var units []string
		if err := db.NewQuery(`SELECT code FROM addresses WHERE map = {:id} AND floor = {:floor} ORDER BY sequence`).
			Bind(dbx.Params{"id": target.ID, "floor": edge}).Column(&units); err != nil {
			return nil, err
		}
		// edge must still be the top or lowest floor when the card runs.
		row["new_floors"], row["units"], row["edge"] = floors, units, edge
	case "unit_add":
		if len(m.Units) == 0 {
			return nil, badArgs("%s needs its units to add", target.Name)
		}
		var existing []string
		if err := db.NewQuery(`SELECT DISTINCT code FROM addresses WHERE map = {:id}`).
			Bind(dbx.Params{"id": target.ID}).Column(&existing); err != nil {
			return nil, err
		}
		var add []string
		for _, raw := range m.Units {
			unit := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "#"))
			if !unitCodePattern.MatchString(unit) {
				return nil, badArgs("%s: unit %q may only have letters, digits and hyphens", target.Name, raw)
			}
			if !containsFold(existing, unit) && !containsFold(add, unit) {
				add = append(add, unit)
			}
		}
		if len(add) == 0 {
			return nil, nil
		}
		if len(add) > maxNewUnits {
			return nil, badArgs("%s: add at most %d units at a time", target.Name, maxNewUnits)
		}
		var floors int
		if err := db.NewQuery(`SELECT COUNT(DISTINCT floor) FROM addresses WHERE map = {:id}`).
			Bind(dbx.Params{"id": target.ID}).Row(&floors); err != nil {
			return nil, err
		}
		row["units"], row["floors"] = add, max(floors, 1)
	case "move":
		if target.TerritoryID == e.toID {
			return nil, nil
		}
		var code string
		if err := db.NewQuery(`SELECT COALESCE((SELECT code FROM territories WHERE id = {:id}), '')`).
			Bind(dbx.Params{"id": target.TerritoryID}).Row(&code); err != nil {
			return nil, err
		}
		row["from"] = code
	case "rename":
		if m.NewName == nil {
			return nil, badArgs("%s needs its new_name", target.Name)
		}
		name, err := newName(*m.NewName)
		if err != nil {
			return nil, err
		}
		if name == target.Name {
			return nil, nil
		}
		row["to"], row["value"], row["previous"] = name, renamed(stored, name, e.s.Locale), stored
	case "location":
		var location string
		if err := db.NewQuery(`SELECT COALESCE(coordinates, '') FROM maps WHERE id = {:id}`).
			Bind(dbx.Params{"id": target.ID}).Row(&location); err != nil {
			return nil, err
		}
		address := target.Name
		if given(m.Address) {
			address = strings.TrimSpace(*m.Address)
		}
		row["address"], row["previous"] = address, location
		switch {
		case m.Lat == nil && m.Lng == nil:
		case !validLatLng(m.Lat, m.Lng):
			return nil, badArgs("%s: lat and lng go together: lat between -90 and 90, lng between -180 and 180", target.Name)
		default:
			row["lat"], row["lng"] = *m.Lat, *m.Lng
		}
	}
	return row, nil
}

// namesFree refuses a new name already in its territory or given twice there:
// the card renames maps one at a time.
func (e mapsEdit) namesFree(targets []map[string]any) error {
	given := map[string]bool{}
	for _, t := range targets {
		territory, name := t["territory_id"].(string), t["to"].(string)
		key := territory + "\x00" + strings.ToLower(name)
		if given[key] {
			return badArgs("%s is given to two maps; each map in a territory needs its own name", name)
		}
		given[key] = true
		var taken int
		if err := e.s.App.DB().NewQuery(`SELECT COUNT(*) FROM maps WHERE territory = {:territory} AND id != {:id}
			AND (lower(description) = lower({:name}) OR instr(lower(description), lower(json_quote({:name}))) > 0)`).
			Bind(dbx.Params{"territory": territory, "id": t["id"], "name": name}).Row(&taken); err != nil {
			return err
		}
		if taken > 0 {
			return badArgs("its territory already has a map named %q", name)
		}
	}
	return nil
}
