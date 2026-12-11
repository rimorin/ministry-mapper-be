package assistant

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"
)

// assistant_guide answers "what can you do" from toolGuides rather than the
// prompt, so it keeps up with the functions and its limits are quotable.

type guide struct {
	tool     string
	area     string
	does     string
	examples []string
	accounts bool // needs Scope.MemberLinks
}

// undoMinutes is how long a card offers Undo (UNDO_WINDOW_MS in the front end).
const undoMinutes = 5

const (
	areaPlaces   = "Territories and maps"
	areaHomes    = "Homes"
	areaActivity = "Activity and coverage"
	areaLinks    = "Giving out maps"
	areaPeople   = "People and groups"
	areaMessages = "Messages and reports"
	areaSetup    = "Setting up maps"
	areaSettings = "Settings"
)

// toolGuides has an entry for every function but assistant_guide. {territory}
// and {map} become the congregation's own; [name] stands for a person.
var toolGuides = []guide{
	{"find_places", areaPlaces, "Find a territory or map by its code, its name or part of it", []string{"Find {map}", "Which territory is {map} in?"}, false},
	{"territory_overview", areaPlaces, "See each territory's progress, current round and when it was last worked", []string{"Which territories have not been completed in 6 months?", "Which territory is closest to being completed?"}, false},
	{"map_overview", areaPlaces, "See each map's progress and which maps are free to give out", []string{"Which maps are free to assign?", "Which maps have the most homes not done?"}, false},
	{"map_details", areaPlaces, "Show everything about one map", []string{"Show me {map}", "How is {map} doing?"}, false},
	{"territory_maps", areaPlaces, "List a territory's maps as they are built: floors, units and location", []string{"List the maps in {territory} with their floors", "Compare this file with {territory}"}, false},
	{"maps_near", areaPlaces, "Find the maps nearest you or a place", []string{"What is free to work near me?", "Which maps are closest to {map}?"}, false},
	{"data_quality", areaPlaces, "Find setup problems, such as maps without a location", []string{"Which maps do not have a location yet?", "What needs fixing in our setup?"}, false},

	{"homes", areaHomes, "Find or count homes by status, floor, household type or note", []string{"Which units in {map} are not done?", "Which homes have reached the try limit?"}, false},
	{"propose_home_update", areaHomes, "Change one home's status, note or household type", []string{"Mark unit 05-12 in {map} as do not call", "Add a note to unit 03-01 in {map}: gate locked"}, false},
	{"propose_homes_status", areaHomes, "Change the status of many homes on one map", []string{"Mark floors 1 to 5 of {map} as done"}, false},
	{"propose_tries_reset", areaHomes, "Send homes at the nobody-home limit back to not done", []string{"Reset the homes that reached the nobody-home limit in {territory}"}, false},
	{"propose_dnc_return", areaHomes, "Send old do-not-call homes back to be visited again", []string{"Return do-not-call homes marked over 2 years ago"}, false},
	{"propose_reset", areaHomes, "Reset a map or a whole territory to start it again", []string{"Reset {map}", "Reset territory {territory}"}, false},

	{"activity", areaActivity, "Count visits over time, by day, week, month, weekday or hour", []string{"How many homes did we reach this month?", "What time of day are people most often home?"}, false},
	{"who_worked", areaActivity, "See who came out and how often", []string{"Who came out today?", "Who came out most often this month?"}, false},
	{"territory_rounds", areaActivity, "Read the coverage record of each territory's rounds, like the S-13", []string{"Which territories were completed this service year?", "How long does a round of {territory} take?"}, false},
	{"change_history", areaActivity, "See who changed what and when", []string{"What changed on the maps this week?", "When was {territory} last reset?"}, false},
	{"calculate", areaActivity, "Work out totals, differences and percentages from the figures", []string{"How many more homes did we reach than last month?"}, false},

	{"assignments", areaLinks, "See who has which map and which links were given out", []string{"Who has a map out right now?", "Which links were given out this week?"}, false},
	{"members", areaLinks, "See which members have a map and who has none", []string{"Who has no map yet?", "Who is on {map}?"}, true},
	{"propose_share_link", areaLinks, "Give a map to one or more people with a share link", []string{"Give {map} to [name] and [name]"}, false},
	{"propose_quick_link", areaLinks, "Give out a map the app picks in a territory, near you or a place", []string{"Give [name] a map in {territory} near me"}, false},
	{"propose_group_links", areaLinks, "Give out many maps at once, such as a group in pairs", []string{"Give [name], [name], [name] and [name] maps in pairs in {territory}"}, false},
	{"propose_link_members", areaLinks, "Add people to a map someone already has, or take them off it", []string{"Add [name] to the map [name] has"}, true},
	{"propose_link_revoke", areaLinks, "Take back a map, or every map someone has", []string{"Take back {map}", "Take back the maps [name] has"}, false},

	{"people_and_roles", areaPeople, "See who has access and their role", []string{"Who are our administrators?", "Who has not signed in for 3 months?"}, false},
	{"propose_role_grant", areaPeople, "Give access to someone who has an account in the app", []string{"Give [name] read-only access"}, false},
	{"propose_role_change", areaPeople, "Change or remove someone's access", []string{"Make [name] a conductor", "Remove [name]'s access"}, false},
	{"propose_onboard", areaPeople, "Bring several people in at once, each with a role", []string{"Add [name], [name] and [name] as conductors"}, false},
	{"groups", areaPeople, "See the groups and who is in each", []string{"Who is in Group 2?", "Who is in no group?"}, true},
	{"propose_group_edit", areaPeople, "Make, rename or delete groups and move people between them", []string{"Move [name] from Group 1 to Group 2", "Make a group called Tuesday group"}, true},

	{"feedback", areaMessages, "Read publishers' messages and the notes on homes", []string{"Are there any notes about dogs?", "What did publishers report this week?"}, false},
	{"propose_pin_message", areaMessages, "Pin an instruction on a map for publishers", []string{"Pin on {map}: use the side gate"}, false},
	{"propose_unpin_message", areaMessages, "Take down a map's pinned instructions", []string{"Unpin the instructions on {map}"}, false},
	{"propose_mark_read", areaMessages, "Mark unread messages as read", []string{"Mark all unread messages as read"}, false},
	{"propose_report_email", areaMessages, "Email you the activity report", []string{"Email me the report"}, false},

	{"propose_territory_create", areaSetup, "Make a new territory, with or without maps", []string{"Create territory T09 called Woodlands Ring"}, false},
	{"propose_maps_create", areaSetup, "Add new maps to a territory, many at once", []string{"Add Blk 701 to {territory}, floors 1 to 12, units 01 to 08"}, false},
	{"propose_file_import", areaSetup, "Set up territories and maps from a spreadsheet saved as CSV, a whole congregation at once", []string{"Create the territories and maps in this file", "Add the maps in this file to {territory}"}, false},
	{"propose_maps_edit", areaSetup, "Make the same change to many maps: floors, units, territory, names or locations", []string{"Add a floor on top of every block in {territory}", "Set the locations of the maps in {territory} from this file"}, false},
	{"propose_rename", areaSetup, "Rename a map or a territory", []string{"Rename {map} to Block 412"}, false},
	{"propose_territory_code", areaSetup, "Change a territory's code", []string{"Change {territory}'s code to W05"}, false},
	{"propose_map_move", areaSetup, "Move a map to another territory", []string{"Move {map} to T02"}, false},
	{"propose_map_order", areaSetup, "Change the order of a territory's maps", []string{"In {territory}, put {map} last"}, false},
	{"propose_floor_add", areaSetup, "Add a floor to a building", []string{"Add a floor on top of {map}"}, false},
	{"propose_unit_add", areaSetup, "Add units or houses to a map", []string{"Add units 09 and 10 to {map}"}, false},
	{"propose_unit_order", areaSetup, "Change the order of a map's units", []string{"In {map}, put unit 08 first"}, false},
	{"propose_unit_rename", areaSetup, "Renumber units, keeping their homes and notes", []string{"Rename unit 01 to 1A in {map}"}, false},
	{"propose_map_location", areaSetup, "Set a map's location to where you are standing", []string{"Set the location of {map} to where I am"}, false},

	{"congregation_settings", areaSettings, "Read the congregation's settings", []string{"What is our nobody-home try limit?", "How long do share links last?"}, false},
	{"propose_settings", areaSettings, "Change the try limit, a link's hours or the completion percentage", []string{"Set the nobody-home try limit to 3"}, false},
}

var assistantGuide = Tool{
	Name: "assistant_guide",
	Description: "What you can do for the asker and how to use you: what their role lets them ask and change, " +
		"with requests to try, and how cards, Undo, files and photos work. Call it when the admin asks what " +
		"you can do, how to use you, for help or for examples.",
	Params:    object(map[string]any{}),
	ModelOnly: true,
	Run: func(s Scope, _ json.RawMessage) (Result, error) {
		r := Result{Columns: []string{"area", "can", "try"}, Note: guideNote}
		places, err := guidePlaces(s)
		if err != nil {
			return Result{}, err
		}
		for _, g := range toolGuides {
			if !atLeast(s.Role, toolRoles[g.tool]) || g.accounts && !s.MemberLinks {
				continue
			}
			r.Rows = append(r.Rows, map[string]any{"area": g.area, "can": g.does, "try": places.Replace(strings.Join(g.examples, " | "))})
		}
		return r, nil
	},
}

// guidePlaces fills the examples with the congregation's first territory and
// map, or made-up ones.
func guidePlaces(s Scope) (*strings.Replacer, error) {
	var place struct {
		Code string `db:"code"`
		Map  string `db:"map"`
	}
	err := s.App.DB().NewQuery(`SELECT t.code AS code, COALESCE((SELECT m.description FROM maps m
		WHERE m.territory = t.id ORDER BY m.sequence, m.description LIMIT 1), '') AS map
		FROM territories t WHERE t.congregation = {:congregation} ORDER BY t.code LIMIT 1`).
		Bind(dbx.Params{"congregation": s.CongregationID}).One(&place)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	code, name := cmp.Or(place.Code, "T01"), cmp.Or(resolveLocalized(place.Map, s.Locale), "Blk 412")
	return strings.NewReplacer("{territory}", code, "{map}", name), nil
}

var guideNote = fmt.Sprintf("These are what the asker's role allows. Ask in your own words. Answers come from the "+
	"congregation's data. Changes are prepared on a card and nothing changes until the admin confirms it; most "+
	"can be undone from the card for %d minutes, but not resets, taking back links or emails. The assistant never "+
	"deletes territories, maps, floors or units, which administrators delete on the app's own screens, and "+
	"cannot set a change for later. One answer holds up to %d "+
	"cards (%d when setting up maps from a file), and a card up to %d new or changed maps. A question can carry up to %d "+
	"photos, such as a building's letterboxes in parts, or one CSV, TSV, TXT or JSON file of up to %d MB: save a spreadsheet as "+
	"CSV first. Name a territory by its code, such as T01, and a map by its name. In the examples, [name] is a "+
	"person's name.",
	undoMinutes, maxProposals, maxImportCards, maxNewMaps, MaxImages, MaxFileBytes/1_000_000)
