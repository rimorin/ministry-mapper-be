package assistant

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"ganigeorgiev.com/pocketbase/dbx"
)

const (
	maxUnitRenames = 20
	maxUnitRunes   = 30
)

// reorder puts the picked entries first, in the order given, and keeps the
// rest in their order after them; with one pick and a position, it moves
// that entry there instead (1 is first, anything past the end is last).
func reorder[T comparable](list, picks []T, position *int) []T {
	rest := slices.DeleteFunc(slices.Clone(list), func(v T) bool { return slices.Contains(picks, v) })
	if position != nil && len(picks) == 1 {
		at := min(max(*position, 1), len(list)) - 1
		return slices.Insert(rest, at, picks[0])
	}
	return append(slices.Clone(picks), rest...)
}

func orderParams(params map[string]any) map[string]any {
	params["order"] = map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "The ones to put first, in this order; the rest keep their order after them. Empty when moving one with position."}
	params["move"] = nullable("string", "One to move to position, instead of order.")
	params["position"] = nullable("integer", "Where move goes: 1 for first; a number past the end for last.")
	return object(params)
}

type orderArgs struct {
	Order    []string `json:"order"`
	Move     *string  `json:"move"`
	Position *int     `json:"position"`
}

func (a orderArgs) picks(find func(string) (string, error)) ([]string, *int, error) {
	if a.Move != nil && strings.TrimSpace(*a.Move) != "" {
		if a.Position == nil || len(a.Order) > 0 {
			return nil, nil, badArgs("move needs a position, and no order")
		}
		one, err := find(*a.Move)
		return []string{one}, a.Position, err
	}
	if len(a.Order) == 0 {
		return nil, nil, badArgs("give order, or move with a position")
	}
	var picks []string
	for _, raw := range a.Order {
		one, err := find(raw)
		if err != nil {
			return nil, nil, err
		}
		if !slices.Contains(picks, one) {
			picks = append(picks, one)
		}
	}
	return picks, nil, nil
}

var proposeTerritoryCode = Tool{
	Name: "propose_territory_code",
	Description: "Prepare a new code for a territory, such as T05 to W05. Nothing changes until the asker " +
		"confirms on a card. Use it only when the admin asks to change a territory's code.",
	Params: object(map[string]any{
		"territory": map[string]any{"type": "string", "description": "The territory's current code."},
		"new_code":  map[string]any{"type": "string", "description": "The new code."},
	}),
	Run: func(s Scope, raw json.RawMessage) (Result, error) {
		var args struct {
			Territory string `json:"territory"`
			NewCode   string `json:"new_code"`
		}
		if err := decodeArgs(raw, &args); err != nil {
			return Result{}, err
		}
		id, code, err := territoryByCode(s, args.Territory)
		if err != nil {
			return Result{}, err
		}
		next := strings.TrimSpace(args.NewCode)
		if next == "" || utf8.RuneCountInString(next) > maxCodeRunes {
			return Result{}, badArgs("new_code must be 1 to %d characters", maxCodeRunes)
		}
		if next == code {
			return Result{}, badArgs("%s already has that code", code)
		}
		if other, _, err := territoryByCode(s, next); err == nil && other != id {
			return Result{}, badArgs("another territory already has the code %s", next)
		}
		return Result{Proposal: &Proposal{Target: territoryTarget(id, code), From: code, To: next}}, nil
	},
}

type orderedMap struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

var proposeMapOrder = Tool{
	Name: "propose_map_order",
	Description: "Prepare a new order for the maps in a territory, as the order on the territory's page: put some " +
		"first in a given order, or move one map to a position. Nothing changes until the asker confirms on a " +
		"card. Use it only when the admin asks to reorder maps.",
	Params: orderParams(map[string]any{
		"territory": map[string]any{"type": "string", "description": "The territory's exact code."},
	}),
	Run: func(s Scope, raw json.RawMessage) (Result, error) {
		var args struct {
			Territory string `json:"territory"`
			orderArgs
		}
		if err := decodeArgs(raw, &args); err != nil {
			return Result{}, err
		}
		territoryID, code, err := territoryByCode(s, args.Territory)
		if err != nil {
			return Result{}, err
		}
		var rows []struct {
			ID   string `db:"id"`
			Name string `db:"description"`
		}
		if err := s.App.DB().NewQuery(`SELECT id, COALESCE(description, '') AS description FROM maps
			WHERE territory = {:territory} ORDER BY sequence, id`).
			Bind(dbx.Params{"territory": territoryID}).All(&rows); err != nil {
			return Result{}, err
		}
		if len(rows) < 2 {
			return Result{}, badArgs("%s has fewer than two maps", code)
		}
		names := map[string]string{}
		ids := make([]string, len(rows))
		for i, r := range rows {
			ids[i], names[r.ID] = r.ID, resolveLocalized(r.Name, s.Locale)
		}
		find := func(raw string) (string, error) {
			for _, r := range rows {
				if eqFold(names[r.ID], raw) || eqFold(r.Name, raw) {
					return r.ID, nil
				}
			}
			return "", badArgs("%s has no map called %q", code, raw)
		}
		picks, position, err := args.picks(find)
		if err != nil {
			return Result{}, err
		}
		after := reorder(ids, picks, position)
		if slices.Equal(after, ids) {
			return Result{}, badArgs("the maps are already in that order")
		}
		listed := func(order []string) []orderedMap {
			out := make([]orderedMap, len(order))
			for i, id := range order {
				out[i] = orderedMap{ID: id, Name: names[id]}
			}
			return out
		}
		return Result{Proposal: &Proposal{
			Target: territoryTarget(territoryID, code),
			Data:   map[string]any{"before": listed(ids), "after": listed(after)},
		}}, nil
	},
}

// mapUnits must order units as /map/codes does (get_map_codes.go): the card
// checks the order against that route.
func mapUnits(s Scope, mapID string) ([]string, error) {
	var codes []string
	err := s.App.DB().NewQuery(`SELECT DISTINCT code FROM addresses WHERE map = {:map} ORDER BY sequence, code`).
		Bind(dbx.Params{"map": mapID}).Column(&codes)
	return codes, err
}

// findUnit is the unit a number the admin gave stands for, leading zeros aside.
func findUnit(codes []string, mapName, raw string) (string, error) {
	want := normalCode(strings.TrimPrefix(strings.TrimSpace(raw), "#"))
	for _, code := range codes {
		if normalCode(code) == want {
			return code, nil
		}
	}
	return "", badArgs("%s has no unit %q", mapName, raw)
}

var proposeUnitOrder = Tool{
	Name: "propose_unit_order",
	Description: "Prepare a new order for a map's units, the order they are shown and visited in: put some " +
		"first in a given order, or move one unit to a position. Nothing changes until the asker confirms on " +
		"a card. Use it only when the admin asks to reorder units.",
	Params: orderParams(map[string]any{"map": mapArg, "territory": mapTerritoryArg}),
	Run: func(s Scope, raw json.RawMessage) (Result, error) {
		var args struct {
			mapRef
			orderArgs
		}
		if err := decodeArgs(raw, &args); err != nil {
			return Result{}, err
		}
		target, err := args.target(s)
		if err != nil {
			return Result{}, err
		}
		codes, err := mapUnits(s, target.ID)
		if err != nil {
			return Result{}, err
		}
		if len(codes) < 2 {
			return Result{}, badArgs("%s has fewer than two units", target.Name)
		}
		picks, position, err := args.picks(func(raw string) (string, error) { return findUnit(codes, target.Name, raw) })
		if err != nil {
			return Result{}, err
		}
		after := reorder(codes, picks, position)
		if slices.Equal(after, codes) {
			return Result{}, badArgs("the units are already in that order")
		}
		return Result{Proposal: &Proposal{Target: &target, Data: map[string]any{"before": codes, "after": after}}}, nil
	},
}

// UnitRename is one unit's new number.
type UnitRename struct {
	From string `json:"from"`
	To   string `json:"to"`
}

var proposeUnitRename = Tool{
	Name: "propose_unit_rename",
	Description: "Prepare new numbers for units on a map, on every floor, keeping their homes, statuses and " +
		"notes, such as 01 to 1A. Nothing changes until the asker confirms on a card. Use it only when the " +
		"admin asks to renumber or rename units.",
	Params: object(map[string]any{
		"map":       mapArg,
		"territory": mapTerritoryArg,
		"renames": map[string]any{
			"type": "array", "description": "At most 20 units, each with its number now and its new number.",
			"items": object(map[string]any{
				"from": map[string]any{"type": "string", "description": "The unit's number now."},
				"to":   map[string]any{"type": "string", "description": "Its new number."},
			}),
		},
	}),
	Run: func(s Scope, raw json.RawMessage) (Result, error) {
		var args struct {
			mapRef
			Renames []UnitRename `json:"renames"`
		}
		if err := decodeArgs(raw, &args); err != nil {
			return Result{}, err
		}
		if len(args.Renames) == 0 || len(args.Renames) > maxUnitRenames {
			return Result{}, badArgs("renames must list 1 to %d units", maxUnitRenames)
		}
		target, err := args.target(s)
		if err != nil {
			return Result{}, err
		}
		codes, err := mapUnits(s, target.ID)
		if err != nil {
			return Result{}, err
		}
		renames := make([]UnitRename, 0, len(args.Renames))
		var taken []string
		for _, r := range args.Renames {
			from, err := findUnit(codes, target.Name, r.From)
			if err != nil {
				return Result{}, err
			}
			to := strings.TrimSpace(r.To)
			if to == "" || utf8.RuneCountInString(to) > maxUnitRunes {
				return Result{}, badArgs("a new number must be 1 to %d characters", maxUnitRunes)
			}
			if !unitCodePattern.MatchString(to) {
				return Result{}, badArgs("new number %q may only have letters, digits and hyphens", r.To)
			}
			// Renamed one at a time, so a new number may not be in use, even by a
			// unit renamed away; only the unit itself may change its case.
			same := func(c string) bool { return normalCode(c) == normalCode(to) }
			if to == from || slices.ContainsFunc(taken, same) ||
				slices.ContainsFunc(codes, func(c string) bool { return c != from && same(c) }) {
				return Result{}, badArgs("%s already has a unit %s", target.Name, to)
			}
			if slices.ContainsFunc(renames, func(done UnitRename) bool { return done.From == from }) {
				return Result{}, badArgs("unit %s is renamed twice", from)
			}
			taken = append(taken, to)
			renames = append(renames, UnitRename{From: from, To: to})
		}
		return Result{Proposal: &Proposal{Target: &target, Data: map[string]any{"renames": renames}}}, nil
	},
}
