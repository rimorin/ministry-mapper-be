package assistant

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"ministry-mapper/internal/links"

	"ganigeorgiev.com/pocketbase/dbx"
)

const (
	// maxItems bounds the records one card changes.
	maxItems = 50
	// farMeters is how far a map's new location may be from its old one before
	// the card warns that it may be the wrong map.
	farMeters    = 500
	maxNoteRunes = 1000
)

var homeStatuses = []string{"not_done", "done", "not_home", "do_not_call", "invalid"}

// placeScope narrows a query to a map or a territory, whichever was named.
func placeScope(s Scope, mapName, territory *string) (mapID, territoryID string, err error) {
	territoryID, err = territoryIDByCode(s, territory)
	if err != nil {
		return "", "", err
	}
	mapID, err = mapIDByName(s, territoryID, mapName)
	return mapID, territoryID, err
}

var proposeMarkRead = Tool{
	Name: "propose_mark_read",
	Description: "Prepare to mark unread messages from publishers as read, on one map, one territory or the " +
		"whole congregation. Nothing changes until the asker confirms on a card. Use it only when the admin " +
		"asks to mark messages or feedback read.",
	Params: object(map[string]any{
		"map":       nullable("string", "An exact map name, to mark only that map's messages."),
		"territory": nullable("string", "A territory code, to mark only that territory's messages."),
	}),
	Run: func(s Scope, raw json.RawMessage) (Result, error) {
		var args struct {
			Map       *string `json:"map"`
			Territory *string `json:"territory"`
		}
		if err := decodeArgs(raw, &args); err != nil {
			return Result{}, err
		}
		mapID, territoryID, err := placeScope(s, args.Map, args.Territory)
		if err != nil {
			return Result{}, err
		}
		var rows []struct {
			ID   string `db:"id"`
			Map  string `db:"map"`
			Name string `db:"name"`
		}
		err = s.App.DB().NewQuery(`
			SELECT msg.id, msg.map, COALESCE(m.description, '') AS name
			FROM messages msg JOIN maps m ON m.id = msg.map
			WHERE msg.congregation = {:congregation} AND msg.read = FALSE AND msg.type != 'administrator'
			  AND ({:map} = '' OR msg.map = {:map}) AND ({:territory} = '' OR m.territory = {:territory})
			ORDER BY msg.created
			LIMIT {:limit}`).
			Bind(dbx.Params{"congregation": s.CongregationID, "map": mapID, "territory": territoryID, "limit": maxItems + 1}).
			All(&rows)
		if err != nil {
			return Result{}, err
		}
		if len(rows) == 0 {
			return Result{}, badArgs("there are no unread messages there")
		}
		p := Proposal{}
		if len(rows) > maxItems {
			rows = rows[:maxItems]
			p.Warnings = append(p.Warnings, "more_unread")
		}
		for _, r := range rows {
			p.Items = append(p.Items, Item{ID: r.ID, Map: r.Map, Label: resolveLocalized(r.Name, s.Locale)})
		}
		return Result{Proposal: &p}, nil
	},
}

var proposeUnpinMessage = Tool{
	Name: "propose_unpin_message",
	Description: "Prepare to unpin the instructions pinned on a map, so publishers stop seeing them. Nothing " +
		"changes until the asker confirms on a card. Use it only when the admin asks to unpin or take down an " +
		"instruction.",
	Params: object(map[string]any{
		"map":       mapArg,
		"territory": mapTerritoryArg,
	}),
	Run: func(s Scope, raw json.RawMessage) (Result, error) {
		var args struct {
			mapRef
		}
		if err := decodeArgs(raw, &args); err != nil {
			return Result{}, err
		}
		target, err := args.target(s)
		if err != nil {
			return Result{}, err
		}
		var rows []struct {
			ID      string `db:"id"`
			Message string `db:"message"`
		}
		err = s.App.DB().NewQuery(`SELECT id, COALESCE(message, '') AS message FROM messages
			WHERE map = {:map} AND pinned = TRUE AND type = 'administrator' ORDER BY created`).
			Bind(dbx.Params{"map": target.ID}).All(&rows)
		if err != nil {
			return Result{}, err
		}
		if len(rows) == 0 {
			return Result{}, badArgs("%s has no pinned instruction", target.Name)
		}
		p := Proposal{Target: &target}
		for _, r := range rows {
			p.Items = append(p.Items, Item{ID: r.ID, Map: target.ID, Label: r.Message})
		}
		return Result{Proposal: &p}, nil
	},
}

var proposeMapLocation = Tool{
	Name: "propose_map_location",
	Description: "Prepare to set a map's location to where the admin is standing now. Call it even if no " +
		"location has been shared: the call is what lets the admin share it. Nothing changes until the admin " +
		"confirms on a card. Use it only when the admin asks to set a map's location to theirs.",
	Params: object(map[string]any{
		"map":       mapArg,
		"territory": mapTerritoryArg,
	}),
	Run: func(s Scope, raw json.RawMessage) (Result, error) {
		var args struct {
			mapRef
		}
		if err := decodeArgs(raw, &args); err != nil {
			return Result{}, err
		}
		target, err := args.target(s)
		if err != nil {
			return Result{}, err
		}
		if s.Origin == nil {
			return Result{}, needLocationError{}
		}
		var location string
		if err := s.App.DB().NewQuery(`SELECT COALESCE(coordinates, '') FROM maps WHERE id = {:id}`).
			Bind(dbx.Params{"id": target.ID}).Row(&location); err != nil {
			return Result{}, err
		}
		p := Proposal{
			Target: &target, Previous: location,
		}
		if old, ok := parsePoint(location); ok && distanceMeters(old, *s.Origin) > farMeters {
			p.Warnings = append(p.Warnings, "moves_far")
		}
		return Result{Proposal: &p}, nil
	},
}

var proposeLinkRevoke = Tool{
	Name: "propose_link_revoke",
	Description: "Prepare to take back maps: delete a map's active share links, or only a given publisher's. With " +
		"a publisher and no map, every link given to them, by the name typed on it or their account. A link " +
		"they share with others is left for propose_link_members to take them off. Nothing changes until the " +
		"asker confirms on a card. Use it only when the admin asks to take back a map or stop a link.",
	Params: object(map[string]any{
		"map":       nullable("string", "The map's exact name, or null with a publisher for all their maps."),
		"territory": mapTerritoryArg,
		"publisher": nullable("string", "Only this publisher's links: their token, or the name as the admin wrote it."),
	}),
	Run: func(s Scope, raw json.RawMessage) (Result, error) {
		var args struct {
			Map       *string `json:"map"`
			Territory *string `json:"territory"`
			Publisher *string `json:"publisher"`
		}
		if err := decodeArgs(raw, &args); err != nil {
			return Result{}, err
		}
		person := given(args.Publisher)
		var target *Target
		mapID, territoryID := "", ""
		switch {
		case given(args.Map):
			t, err := mapRef{Map: *args.Map, Territory: args.Territory}.target(s)
			if err != nil {
				return Result{}, err
			}
			target, mapID = &t, t.ID
		case !person:
			return Result{}, badArgs("name the map, or the publisher whose maps to take back")
		default:
			id, err := territoryIDByCode(s, args.Territory)
			if err != nil {
				return Result{}, err
			}
			territoryID = id
		}
		links, err := openLinks(s, mapID, territoryID)
		if err != nil {
			return Result{}, err
		}
		shared := 0
		if person {
			names, err := accountNames(s)
			if err != nil {
				return Result{}, err
			}
			match, err := linkHolderMatch(s, args.Publisher, nil, names)
			if err != nil {
				return Result{}, err
			}
			links = matchingLinks(match, links)
			// Taking back cannot be undone, so a loose fit to several people asks which.
			if !slices.ContainsFunc(links, func(l openLink) bool { return eqFold(l.Publisher, match.name) }) {
				holders := map[string]bool{}
				for _, l := range links {
					holders[strings.ToLower(strings.TrimSpace(l.Publisher))] = true
				}
				if len(holders) > 1 {
					return Result{}, badArgs("that name fits %d people's links; ask the admin which one, by full name", len(holders))
				}
			}
			// Without a map, shared links stay: taking one takes it from the others too.
			if target == nil {
				n := len(links)
				links = slices.DeleteFunc(links, func(l openLink) bool { return l.holders() > 1 })
				shared = n - len(links)
			}
		}
		if len(links) == 0 {
			switch {
			case shared > 0:
				return Result{}, badArgs("their %d open links are shared with others; take them off with propose_link_members", shared)
			case target == nil:
				return Result{}, badArgs("that publisher has no active link")
			case person:
				return Result{}, badArgs("%s has no active link from that publisher", target.Name)
			}
			return Result{}, badArgs("%s has no active link", target.Name)
		}
		p := Proposal{Warnings: []string{"stops_now"}, Target: target}
		for _, l := range links {
			label := l.Publisher
			if target == nil {
				label = resolveLocalized(l.MapName, s.Locale) + " · " + l.Publisher
			}
			p.Items = append(p.Items, Item{ID: l.ID, Map: l.Map, Label: label, Detail: l.Expiry})
		}
		if shared > 0 {
			p.Data = map[string]any{"shared": shared}
		}
		return Result{Proposal: &p}, nil
	},
}

// quickLinkPlace is the place a quick link card looks from: the admin's
// position, a named place's, or nothing. The model never sees the position.
func quickLinkPlace(s Scope, code string, nearMe bool, nearPlace *string, together *bool) (map[string]any, error) {
	data := map[string]any{"near_me": nearMe}
	if given(nearPlace) {
		place := strings.TrimSpace(*nearPlace)
		if nearMe {
			return nil, badArgs("use near_me or near_place, not both")
		}
		// A name several maps share most likely means the one in this territory.
		origin, _, err := placeOrigin(s, place, nil)
		if bad := (argError{}); errors.As(err, &bad) && strings.HasPrefix(bad.msg, "several") {
			origin, _, err = placeOrigin(s, place, &code)
		}
		if err != nil {
			return nil, err
		}
		data["near"], data["origin"] = place, map[string]float64{"lat": origin.Lat, "lng": origin.Lng}
	}
	if nearMe && s.Origin == nil {
		return nil, needLocationError{}
	}
	if together != nil && *together {
		data["together"] = true
	}
	return data, nil
}

var proposeQuickLink = Tool{
	Name: "propose_quick_link",
	Description: "Prepare a share link for a map the app picks in a territory, as Quick Link does, for when the " +
		"admin names a territory and not a map: the map still needing work with the fewest people on it, the " +
		"nearest first when near_me is set. The map is picked when the asker confirms, so it is not known " +
		"yet. To give several groups a map each, call it once for each group: confirmed in turn, each gets a " +
		"different map. With near_me, call it even if no location has been shared: the call is what lets the " +
		"admin share it. With near_place the map is the nearest to a map or territory the admin names " +
		"instead (\"starting near Blk 301\"). With together, groups asked for in one request are given maps " +
		"close to one another. Distances are worked out by the app. Use it only when the admin asks to give " +
		"out a map without saying which.",
	Params: object(map[string]any{
		"territory":  map[string]any{"type": "string", "description": "The territory's exact code."},
		"publishers": publishersArg,
		"near_me":    map[string]any{"type": "boolean", "description": "True when the admin asks for a map near them or where they are standing; false to pick by workload alone, as when planning ahead."},
		"near_place": nullable("string", "A map name or territory code to start from, as the admin wrote it, when they ask for a map near a place and not near themselves. Not with near_me."),
		"together":   nullable("boolean", "True on every call of a request that asks for the groups' maps to be close to each other, in the same area or within walking distance."),
	}),
	Run: func(s Scope, raw json.RawMessage) (Result, error) {
		var args struct {
			Territory  string   `json:"territory"`
			Publishers []string `json:"publishers"`
			NearMe     bool     `json:"near_me"`
			NearPlace  *string  `json:"near_place"`
			Together   *bool    `json:"together"`
		}
		if err := decodeArgs(raw, &args); err != nil {
			return Result{}, err
		}
		territoryID, code, err := territoryByCode(s, args.Territory)
		if err != nil {
			return Result{}, err
		}
		names, err := linkNames(s, args.Publishers)
		if err != nil {
			return Result{}, err
		}
		data, err := quickLinkPlace(s, code, args.NearMe, args.NearPlace, args.Together)
		if err != nil {
			return Result{}, err
		}
		p := Proposal{
			Target: territoryTarget(territoryID, code),
			Value:  strings.Join(names, ", "),
			Data:   data,
		}
		if p.People, err = linkPeople(s, names); err != nil {
			return Result{}, err
		}
		// Someone who still holds a link here is given the map all the same:
		// a pair that finished early wants the next one. The card says who.
		var accounts []string
		for _, person := range p.People {
			if person.Picked != "" {
				accounts = append(accounts, person.Picked)
			}
		}
		held, err := links.HeldInTerritory(s.App, territoryID, s.CongregationID, names, accounts)
		if err != nil {
			return Result{}, err
		}
		if len(held) > 0 {
			for i := range held {
				held[i].Map = resolveLocalized(held[i].Map, s.Locale)
			}
			p.Data["already"] = held
		}
		return Result{Proposal: &p}, nil
	},
}

// homeState is a home's fields that a home update can change, as the card
// compares them before confirming and restores them on Undo.
type homeState struct {
	Status    string   `json:"status"`
	Notes     string   `json:"notes"`
	Tries     int      `json:"not_home_tries"`
	DncTime   string   `json:"dnc_time"`
	Types     []string `json:"types"`
	TypeNames []string `json:"type_names"`
}

// normalCodeSQL is normalCode in SQL, for a home aliased a.
const normalCodeSQL = `(CASE WHEN ltrim(lower(a.code), '0') = '' THEN lower(a.code) ELSE ltrim(lower(a.code), '0') END)`

// unitCondition is the SQL that finds the homes the units name, for a home
// aliased a, or "" for no units. A unit is its code alone ("12", or "12-A" on
// a street) or, as results print a building's home, its floor and code
// ("#05-12", "#-1-12"); leading zeros do not matter. Every function that
// takes a unit reads it here, so what one prints another accepts.
func unitCondition(units []string, params dbx.Params) string {
	var any []string
	for i, unit := range units {
		u := strings.TrimPrefix(strings.TrimSpace(unit), "#")
		if u == "" {
			continue
		}
		whole := fmt.Sprintf("unit%d", i)
		params[whole] = normalCode(u)
		condition := normalCodeSQL + " = {:" + whole + "}"
		// The floor ends at the first hyphen after any minus sign of its own.
		if cut := strings.Index(u[1:], "-") + 1; cut > 0 {
			if floor, err := strconv.Atoi(strings.TrimSpace(u[:cut])); err == nil {
				params[whole+"floor"], params[whole+"code"] = floor, normalCode(u[cut+1:])
				condition += " OR (COALESCE(a.floor, 0) = {:" + whole + "floor} AND " + normalCodeSQL + " = {:" + whole + "code})"
			}
		}
		any = append(any, condition)
	}
	if len(any) == 0 {
		return ""
	}
	return "(" + strings.Join(any, " OR ") + ")"
}

var proposeHomeUpdate = Tool{
	Name: "propose_home_update",
	Description: "Prepare a change to one home on a map: its status, its note, or its household type. Nothing " +
		"changes until the asker confirms on a card. Use it only when the admin asks to change a home.",
	Params: object(map[string]any{
		"map":            mapArg,
		"territory":      mapTerritoryArg,
		"unit":           map[string]any{"type": "string", "description": "The home as the admin wrote it, such as #05-12 or 23."},
		"status":         nullableEnum("The new status, if it changes.", homeStatuses...),
		"notes_action":   nullableEnum("add appends to the note, replace overwrites it, clear empties it.", "add", "replace", "clear"),
		"notes":          nullable("string", "With add or replace: the note text, in the admin's words."),
		"household_type": nullable("string", "The new household type, by name, replacing the current ones."),
	}),
	Run: func(s Scope, raw json.RawMessage) (Result, error) {
		var args struct {
			mapRef
			Unit          string  `json:"unit"`
			Status        *string `json:"status"`
			NotesAction   *string `json:"notes_action"`
			Notes         *string `json:"notes"`
			HouseholdType *string `json:"household_type"`
		}
		if err := decodeArgs(raw, &args); err != nil {
			return Result{}, err
		}
		if args.Status == nil && args.NotesAction == nil && args.HouseholdType == nil {
			return Result{}, badArgs("say what changes: status, notes_action or household_type")
		}
		target, err := args.target(s)
		if err != nil {
			return Result{}, err
		}

		params := dbx.Params{"map": target.ID}
		unit := unitCondition([]string{args.Unit}, params)
		if unit == "" {
			return Result{}, badArgs("unit is required, such as #05-12")
		}
		var homes []struct {
			ID      string `db:"id"`
			Code    string `db:"code"`
			Floor   int    `db:"floor"`
			MapType string `db:"map_type"`
			Status  string `db:"status"`
			Notes   string `db:"notes"`
			Tries   int    `db:"tries"`
			DncTime string `db:"dnc_time"`
		}
		err = s.App.DB().NewQuery(`
			SELECT a.id, a.code, COALESCE(a.floor, 0) AS floor, COALESCE(m.type, '') AS map_type,
			       COALESCE(a.status, '') AS status, COALESCE(a.notes, '') AS notes,
			       COALESCE(a.not_home_tries, 0) AS tries, COALESCE(a.dnc_time, '') AS dnc_time
			FROM addresses a JOIN maps m ON m.id = a.map
			WHERE a.map = {:map} AND ` + unit + ` ORDER BY a.floor`).
			Bind(params).All(&homes)
		if err != nil {
			return Result{}, err
		}
		switch len(homes) {
		case 0:
			return Result{}, badArgs("%s has no home %s", target.Name, args.Unit)
		case 1:
		default:
			return Result{}, badArgs("%s has %s on several floors; give the floor, as in %s",
				target.Name, args.Unit, home(homes[0].MapType, homes[0].Floor, homes[0].Code))
		}
		h := homes[0]

		var options []struct {
			ID          string `db:"id"`
			Code        string `db:"code"`
			Description string `db:"description"`
			Current     bool   `db:"current"`
		}
		err = s.App.DB().NewQuery(`
			SELECT o.id, COALESCE(o.code, '') AS code, COALESCE(o.description, '') AS description,
			       EXISTS (SELECT 1 FROM address_options ao WHERE ao.address = {:address} AND ao.option = o.id) AS current
			FROM options o WHERE o.congregation = {:congregation} ORDER BY o.sequence`).
			Bind(dbx.Params{"address": h.ID, "congregation": s.CongregationID}).All(&options)
		if err != nil {
			return Result{}, err
		}

		before := homeState{Status: h.Status, Notes: h.Notes, Tries: h.Tries, DncTime: h.DncTime, Types: []string{}, TypeNames: []string{}}
		for _, o := range options {
			if o.Current {
				before.Types = append(before.Types, o.ID)
				before.TypeNames = append(before.TypeNames, resolveLocalized(o.Description, s.Locale))
			}
		}
		after := before

		if args.Status != nil && *args.Status != h.Status {
			after.Status = *args.Status
			switch after.Status {
			case "not_home":
				// The same start the status form gives a first nobody-home visit.
				after.Tries = 1
			case "do_not_call":
				after.DncTime = s.Now.UTC().Format(time.RFC3339)
			}
		}
		if args.NotesAction != nil {
			text := ""
			if args.Notes != nil {
				if text, err = unmaskTokens(s, strings.TrimSpace(*args.Notes)); err != nil {
					return Result{}, err
				}
			}
			switch *args.NotesAction {
			case "add":
				if text == "" {
					return Result{}, badArgs("notes is required with add")
				}
				if after.Notes == "" {
					after.Notes = text
				} else {
					after.Notes += "\n" + text
				}
			case "replace":
				if text == "" {
					return Result{}, badArgs("notes is required with replace; use clear to empty the note")
				}
				after.Notes = text
			case "clear":
				after.Notes = ""
			}
			if utf8.RuneCountInString(after.Notes) > maxNoteRunes {
				return Result{}, badArgs("the note would be over %d characters", maxNoteRunes)
			}
		}
		if args.HouseholdType != nil {
			want := strings.TrimSpace(*args.HouseholdType)
			found := false
			for _, o := range options {
				name := resolveLocalized(o.Description, s.Locale)
				if eqFold(name, want) || eqFold(o.Code, want) ||
					slices.ContainsFunc(nameVariants(o.Description), func(v string) bool { return eqFold(v, want) }) {
					after.Types, after.TypeNames = []string{o.ID}, []string{name}
					found = true
					break
				}
			}
			// Part of a name is enough when it fits one type, as it is for homes.
			types := make([]householdOption, len(options))
			for i, o := range options {
				types[i] = householdOption{ID: o.ID, Code: o.Code, Description: o.Description}
			}
			if matches := matchingOptions(types, want); !found && len(matches) == 1 {
				o := matches[0]
				after.Types, after.TypeNames = []string{o.ID}, []string{resolveLocalized(o.Description, s.Locale)}
				found = true
			}
			if !found {
				return Result{}, badArgs("no one household type is named %q; the congregation's types are %s", want, optionLabels(types))
			}
		}

		if after.Status == before.Status && after.Notes == before.Notes && sameSet(after.Types, before.Types) {
			return Result{}, badArgs("that home already has those details")
		}
		var warnings []string
		if before.Status == "do_not_call" && after.Status != "do_not_call" {
			warnings = append(warnings, "leaves_do_not_call")
		}
		label := home(h.MapType, h.Floor, h.Code)
		if _, namedFloor := params["unit0floor"]; namedFloor && h.Floor != 0 && h.MapType != "multi" {
			// The admin had to name the floor, so the card does too.
			label = fmt.Sprintf("#%02d-%s", h.Floor, h.Code)
		}
		previous, _ := json.Marshal(before)
		value, _ := json.Marshal(after)
		return Result{Proposal: &Proposal{
			Warnings: warnings,
			Target:   &target, From: before.Status, To: after.Status,
			Previous: string(previous), Value: string(value),
			Items: []Item{{ID: h.ID, Map: target.ID, Label: label}},
		}}, nil
	},
}

func sameSet(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}
