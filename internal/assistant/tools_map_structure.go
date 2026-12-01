package assistant

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"
)

const maxStructureMaps = 100

var territoryMaps = Tool{
	Name: "territory_maps",
	Description: "Every map in one territory as it is built: its kind, lowest and top floor, floors it lacks " +
		"between them, its units in order and its homes, and whether it has a location. Use it to compare a " +
		"file or a list with what a territory already has, and before changing many maps at once.",
	Params: object(map[string]any{
		"territory": map[string]any{"type": "string", "description": "The territory's code."},
	}),
	Run: func(s Scope, raw json.RawMessage) (Result, error) {
		var args struct {
			Territory string `json:"territory"`
		}
		if err := decodeArgs(raw, &args); err != nil {
			return Result{}, err
		}
		territoryID, _, err := territoryByCode(s, args.Territory)
		if err != nil {
			return Result{}, err
		}
		var rows []struct {
			ID          string `db:"id"`
			Description string `db:"description"`
			Type        string `db:"type"`
			Location    string `db:"location"`
		}
		if err := s.App.DB().NewQuery(`SELECT id, COALESCE(description, '') AS description, COALESCE(type, '') AS type,
			COALESCE(coordinates, '') AS location FROM maps WHERE territory = {:territory} ORDER BY sequence, description`).
			Bind(dbx.Params{"territory": territoryID}).All(&rows); err != nil {
			return Result{}, err
		}
		var homes []struct {
			Map   string `db:"map"`
			Floor int    `db:"floor"`
			Code  string `db:"code"`
		}
		if err := s.App.DB().NewQuery(`SELECT map, floor, code FROM addresses WHERE territory = {:territory}
			ORDER BY map, floor, sequence`).Bind(dbx.Params{"territory": territoryID}).All(&homes); err != nil {
			return Result{}, err
		}
		byMap := map[string]map[int][]string{}
		for _, h := range homes {
			if byMap[h.Map] == nil {
				byMap[h.Map] = map[int][]string{}
			}
			byMap[h.Map][h.Floor] = append(byMap[h.Map][h.Floor], h.Code)
		}
		r := Result{Columns: []string{"map", "kind", "lowest_floor", "top_floor", "missing_floors", "units", "homes", "has_location"}}
		for _, m := range rows[:min(len(rows), maxStructureMaps)] {
			floors := byMap[m.ID]
			_, located := parsePoint(m.Location)
			row := map[string]any{
				"map":          resolveLocalized(m.Description, s.Locale),
				"kind":         map[bool]string{true: "building", false: "houses"}[m.Type == "multi"],
				"has_location": located,
			}
			numbers := make([]int, 0, len(floors))
			units, count := []string{}, 0
			for floor, codes := range floors {
				numbers = append(numbers, floor)
				count += len(codes)
				if len(codes) > len(units) {
					units = codes
				}
			}
			slices.Sort(numbers)
			row["homes"], row["units"] = count, compactUnits(units)
			if m.Type == "multi" && len(numbers) > 0 {
				lowest, top := numbers[0], numbers[len(numbers)-1]
				row["lowest_floor"], row["top_floor"] = lowest, top
				var missing []int
				for f := lowest; f <= top; f++ {
					if f != 0 && !slices.Contains(numbers, f) {
						missing = append(missing, f)
					}
				}
				if len(missing) > 0 {
					row["missing_floors"] = missing
				}
			}
			r.Rows = append(r.Rows, row)
		}
		r.Total = len(rows)
		return r, nil
	},
}

// compactUnits writes units in order, three or more consecutive whole numbers
// of the same width as one range, so a building's units read as
// "101-108, 110" and a long street stays short.
func compactUnits(units []string) string {
	var parts []string
	for i := 0; i < len(units); {
		j := i
		a, err := strconv.Atoi(units[i])
		if err == nil {
			for j+1 < len(units) {
				b, err := strconv.Atoi(units[j+1])
				if err != nil || b != a+(j+1-i) || len(units[j+1]) != len(units[i]) {
					break
				}
				j++
			}
		}
		if j-i >= 2 {
			parts = append(parts, fmt.Sprintf("%s-%s", units[i], units[j]))
		} else {
			parts = append(parts, units[i:j+1]...)
		}
		i = j + 1
	}
	return strings.Join(parts, ", ")
}
