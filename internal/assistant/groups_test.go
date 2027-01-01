//go:build testdata

package assistant

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"
)

// The seed has Group 1 in alpha with the conductor and the publisher; the
// link testassignalpha01 is on Blk 100A, given by name to "Test Publisher Alpha".
const (
	alphaGroup  = "testgroupalpha1"
	adminID     = "testuseralpha01"
	conductorID = "testuseralpha02"
	publisherID = "testuseralpha04"
)

func groupScope(t *testing.T) Scope {
	t.Helper()
	s := adminScope(t, alphaCong, adminID)
	s.MemberLinks = true
	return s
}

func sqlExec(t *testing.T, s Scope, query string, params dbx.Params) {
	t.Helper()
	if _, err := s.App.DB().NewQuery(query).Bind(params).Execute(); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func insertGroup(t *testing.T, s Scope, id, congregation, name string, members ...string) {
	t.Helper()
	raw, _ := json.Marshal(members)
	sqlExec(t, s, `INSERT INTO groups (id, congregation, name, members)
		VALUES ({:id}, {:congregation}, {:name}, {:members})`,
		dbx.Params{"id": id, "congregation": congregation, "name": name, "members": string(raw)})
}

func setAssignees(t *testing.T, s Scope, link string, users ...string) {
	t.Helper()
	raw, _ := json.Marshal(users)
	sqlExec(t, s, `UPDATE assignments SET assignees = {:a} WHERE id = {:id}`, dbx.Params{"a": string(raw), "id": link})
}

func argErr(t *testing.T, s Scope, tool Tool, args, want string) {
	t.Helper()
	_, err := tool.Run(s, json.RawMessage(args))
	wantArgError(t, err, want)
}

func TestGroups_ListsMembersAndWhoIsWhere(t *testing.T) {
	s := groupScope(t)
	insertGroup(t, s, "testgroupalpha2", alphaCong, "Group 2", adminID)

	r := run(t, s, groupsTool, `{"group": null, "person": null, "ungrouped": null}`)
	if got := column(r, "group"); !slices.Equal(got, []any{"Group 1", "Group 2"}) {
		t.Fatalf("groups = %v", got)
	}
	if got := column(r, "members"); !slices.Equal(got, []any{2, 1}) {
		t.Errorf("sizes = %v", got)
	}
	// "group 1" and "1" both name Group 1.
	for _, name := range []string{"group 1", "1"} {
		r = run(t, s, groupsTool, `{"group": "`+name+`", "person": null, "ungrouped": null}`)
		if got := column(r, "name"); !slices.Equal(got, []any{"Alpha Conductor", "Alpha Publisher"}) {
			t.Errorf("%s members = %v", name, got)
		}
	}
	r = run(t, s, groupsTool, `{"group": null, "person": "Alpha Admin", "ungrouped": null}`)
	if got := column(r, "groups"); !slices.Equal(got, []any{"Group 2"}) {
		t.Errorf("Alpha Admin's groups = %v", got)
	}
	// A likely typo is not taken for someone, as with links.
	argErr(t, s, groupsTool, `{"group": null, "person": "Alpha Admn", "ungrouped": null}`, "no member is called")
	r = run(t, s, groupsTool, `{"group": null, "person": null, "ungrouped": true}`)
	if got := column(r, "name"); !slices.Equal(got, []any{"Alpha ReadOnly"}) {
		t.Errorf("ungrouped = %v", got)
	}
	argErr(t, s, groupsTool, `{"group": "Group 9", "person": null, "ungrouped": null}`, "no group")

	s.MemberLinks = false
	if r = run(t, s, groupsTool, `{"group": null, "person": null, "ungrouped": null}`); len(r.Rows) != 0 || r.Note != noGroupsNote {
		t.Errorf("without member links: %+v", r)
	}
}

func TestMembers_FiltersByGroupAndSaysWhichGroups(t *testing.T) {
	s := groupScope(t)
	r := run(t, s, members, `{"without_link": null, "territory": null, "group": "Group 1"}`)
	if got := column(r, "name"); !slices.Equal(got, []any{"Alpha Conductor", "Alpha Publisher"}) {
		t.Fatalf("Group 1 members = %v", got)
	}
	if got := column(r, "groups"); !slices.Equal(got, []any{"Group 1", "Group 1"}) {
		t.Errorf("groups column = %v", got)
	}
}

func TestAssignments_NamesAccountsAndFindsByPersonOrGroup(t *testing.T) {
	s := groupScope(t)
	setAssignees(t, s, "testassignalpha01", publisherID)
	active := func(extra string) Result {
		return run(t, s, assignments, `{"which": "active", "territory": null, "map": null, "type": null,
			"expiring_within_hours": null, "within_days": null, "by_me": null, "limit": null`+extra+`}`)
	}
	r := active(`, "person": null, "group": null`)
	found := false
	for _, row := range r.Rows {
		if row["publisher"] == "Test Publisher Alpha" {
			found = true
			if row["accounts"] != "Alpha Publisher" {
				t.Errorf("accounts = %v", row["accounts"])
			}
		}
	}
	if !found {
		t.Fatal("the seeded link is missing")
	}
	for _, filter := range []string{`, "person": "Alpha Publisher", "group": null`, `, "person": "Test Publisher Alpha", "group": null`, `, "person": null, "group": "Group 1"`} {
		r = active(filter)
		if got := column(r, "publisher"); !slices.Equal(got, []any{"Test Publisher Alpha"}) {
			t.Errorf("%s: publishers = %v", filter, got)
		}
	}
	if r = active(`, "person": "Alpha Admin", "group": null`); len(r.Rows) != 0 {
		t.Errorf("Alpha Admin holds nothing, got %v", column(r, "publisher"))
	}
}

func groupEdits(t *testing.T, p Proposal) []GroupEdit {
	t.Helper()
	edits, ok := p.Data["edits"].([]GroupEdit)
	if !ok {
		t.Fatalf("no edits: %+v", p.Data)
	}
	return edits
}

func TestGroupEdit_MovesCopiesCreatesAndDeletes(t *testing.T) {
	s := groupScope(t)
	insertGroup(t, s, "testgroupalpha2", alphaCong, "Group 2", adminID)

	// A move is out of one group and into another, on one card.
	p := propose(t, s, proposeGroupEdit, `{"edits": [
		{"group": "Group 1", "create": false, "rename_to": null, "add": [], "add_members_of": [], "remove": ["Alpha Conductor"], "remove_all": false, "delete": false},
		{"group": "Group 2", "create": false, "rename_to": null, "add": ["Alpha Conductor"], "add_members_of": [], "remove": [], "remove_all": false, "delete": false}]}`)
	edits := groupEdits(t, p)
	if edits[0].Group != alphaGroup || edits[0].Remove[0].Picked != conductorID {
		t.Errorf("out of Group 1: %+v", edits[0])
	}
	if edits[1].Add[0].Picked != conductorID || !slices.Equal(edits[1].Members, []string{adminID}) {
		t.Errorf("into Group 2: %+v", edits[1])
	}
	// The model learns what changes, by position, never who or which group.
	view := proposalView(p)
	if strings.Contains(view, "Group") || strings.Contains(view, "Alpha") || strings.Contains(view, conductorID) {
		t.Errorf("model view names someone: %s", view)
	}
	if !strings.Contains(view, `"people_out":["matched"]`) {
		t.Errorf("model view %s", view)
	}

	// A new group copying another's members, and a delete warned about.
	p = propose(t, s, proposeGroupEdit, `{"edits": [
		{"group": "Group 3", "create": true, "rename_to": null, "add": [], "add_members_of": ["Group 1"], "remove": [], "remove_all": false, "delete": false},
		{"group": "Group 2", "create": false, "rename_to": null, "add": [], "add_members_of": [], "remove": [], "remove_all": false, "delete": true}]}`)
	edits = groupEdits(t, p)
	if !edits[0].Create || edits[0].Name != "Group 3" || !slices.Equal(edits[0].AddIDs, []string{conductorID, publisherID}) {
		t.Errorf("copy: %+v", edits[0])
	}
	if !edits[1].Delete || !slices.Equal(p.Warnings, []string{"deletes_members"}) {
		t.Errorf("delete: %+v %v", edits[1], p.Warnings)
	}

	// Someone not in the group comes back with no match, for the card to say.
	p = propose(t, s, proposeGroupEdit, `{"edits": [{"group": "Group 1", "create": false, "rename_to": "Team One", "add": [], "add_members_of": [], "remove": ["Alpha ReadOnly"], "remove_all": false, "delete": false}]}`)
	edits = groupEdits(t, p)
	if edits[0].Rename != "Team One" || edits[0].Remove[0].Picked != "" || len(edits[0].Remove[0].Suggested) != 0 {
		t.Errorf("rename and a stranger: %+v", edits[0])
	}

	// A person's name in a new group's name reached the model as a token.
	token := newPseudonyms(alphaCong).token("Alpha Conductor")
	p = propose(t, s, proposeGroupEdit, `{"edits": [{"group": "`+token+`'s group", "create": true, "rename_to": null, "add": [], "add_members_of": [], "remove": [], "remove_all": false, "delete": false}]}`)
	if got := groupEdits(t, p)[0].Name; got != "Alpha Conductor's group" {
		t.Errorf("new group name = %q", got)
	}
	argErr(t, s, proposeGroupEdit, `{"edits": [{"group": "2", "create": true, "rename_to": null, "add": [], "add_members_of": [], "remove": [], "remove_all": false, "delete": false}]}`, "already called")
	argErr(t, s, proposeGroupEdit, `{"edits": [{"group": "group 2", "create": true, "rename_to": null, "add": [], "add_members_of": [], "remove": [], "remove_all": false, "delete": false}]}`, "already called")
	argErr(t, s, proposeGroupEdit, `{"edits": [{"group": "Group 1", "create": false, "rename_to": "Group 2", "add": [], "add_members_of": [], "remove": [], "remove_all": false, "delete": false}]}`, "already called")
	// A new spelling of a group's own name, and a deleted group's name taken
	// by a new one, clash with nothing.
	p = propose(t, s, proposeGroupEdit, `{"edits": [{"group": "Group 2", "create": false, "rename_to": "2", "add": [], "add_members_of": [], "remove": [], "remove_all": false, "delete": false}]}`)
	if got := groupEdits(t, p)[0].Rename; got != "2" {
		t.Errorf("own name respelled = %q", got)
	}
	p = propose(t, s, proposeGroupEdit, `{"edits": [
		{"group": "Group 2", "create": true, "rename_to": null, "add": [], "add_members_of": [], "remove": [], "remove_all": false, "delete": false},
		{"group": "Group 2", "create": false, "rename_to": null, "add": [], "add_members_of": [], "remove": [], "remove_all": false, "delete": true}]}`)
	if edits = groupEdits(t, p); !edits[0].Create || !edits[1].Delete {
		t.Errorf("replace a group: %+v", edits)
	}
	argErr(t, s, proposeGroupEdit, `{"edits": [{"group": "Group 1", "create": false, "rename_to": null, "add": ["Alpha Admin"], "add_members_of": [], "remove": [], "remove_all": false, "delete": true}]}`, "no other change")
	argErr(t, s, proposeGroupEdit, `{"edits": [{"group": "Group 1", "create": false, "rename_to": null, "add": [], "add_members_of": [], "remove": [], "remove_all": false, "delete": false}]}`, "nothing to change")
}

func TestLinkMembers_AddsAndTakesOffOnOneLink(t *testing.T) {
	s := groupScope(t)
	setAssignees(t, s, "testassignalpha01", publisherID)
	p := propose(t, s, proposeLinkMembers, `{"map": "Blk 100A", "territory": null, "holder": null, "add": ["Alpha Conductor"], "remove": ["Alpha Publisher"]}`)
	if p.Items[0].ID != "testassignalpha01" || p.People[0].Picked != conductorID {
		t.Fatalf("proposal: %+v", p)
	}
	remove, _ := p.Data["remove"].([]LinkPerson)
	if !slices.Equal(p.Data["before"].([]string), []string{publisherID}) || len(remove) != 1 || remove[0].Picked != publisherID {
		t.Errorf("data: %+v", p.Data)
	}

	// Two open links on the map: say whose.
	sqlExec(t, s, `INSERT INTO assignments (id, map, congregation, publisher, type, expiry_date, assignees, user, created, updated)
		VALUES ('testassignalpha09', 'testmapalpha01a', {:c}, 'Other Pair', 'normal', '2099-01-01 00:00:00.000Z', '[]', {:u}, '2026-11-01 00:00:00.000Z', '2026-11-01 00:00:00.000Z')`,
		dbx.Params{"c": alphaCong, "u": adminID})
	argErr(t, s, proposeLinkMembers, `{"map": "Blk 100A", "territory": null, "holder": null, "add": ["Alpha Conductor"], "remove": []}`, "say whose")
	p = propose(t, s, proposeLinkMembers, `{"map": "Blk 100A", "territory": null, "holder": "Other Pair", "add": ["Alpha Conductor"], "remove": []}`)
	if p.Items[0].ID != "testassignalpha09" {
		t.Errorf("holder picked %s", p.Items[0].ID)
	}
}

func TestLinkRevoke_ByAccountAcrossMapsLeavesSharedLinks(t *testing.T) {
	s := groupScope(t)
	setAssignees(t, s, "testassignalpha01", publisherID)
	p := propose(t, s, proposeLinkRevoke, `{"map": null, "territory": null, "publisher": "Alpha Publisher"}`)
	if p.Target != nil || len(p.Items) != 1 || p.Items[0].ID != "testassignalpha01" || !strings.HasPrefix(p.Items[0].Label, "Blk 100A · ") {
		t.Fatalf("by account: %+v", p)
	}
	setAssignees(t, s, "testassignalpha01", publisherID, conductorID)
	argErr(t, s, proposeLinkRevoke, `{"map": null, "territory": null, "publisher": "Alpha Publisher"}`, "propose_link_members")
	// Naming the map is choosing that link, shared or not.
	if p = propose(t, s, proposeLinkRevoke, `{"map": "Blk 100A", "territory": null, "publisher": "Alpha Publisher"}`); len(p.Items) != 1 {
		t.Errorf("shared link on a named map: %+v", p.Items)
	}
	argErr(t, s, proposeLinkRevoke, `{"map": null, "territory": null, "publisher": null}`, "name the map")
}

func TestGroupLinks_OneCardForManyLinks(t *testing.T) {
	s := groupScope(t)
	p := propose(t, s, proposeGroupLinks, `{"territory": "T01", "groups": [["Alpha Conductor", "Alpha Publisher"], ["Someone New"]], "near_me": false, "near_place": null, "together": null}`)
	rows, _ := p.Data["rows"].([][]int)
	if len(rows) != 2 || !slices.Equal(rows[0], []int{0, 1}) || !slices.Equal(rows[1], []int{2}) {
		t.Fatalf("rows = %v", p.Data["rows"])
	}
	if p.People[0].Picked != conductorID || p.People[1].Picked != publisherID || p.People[2].Picked != "" {
		t.Errorf("people = %+v", p.People)
	}
	if view := proposalView(p); !strings.Contains(view, `"links":2`) {
		t.Errorf("model view %s", view)
	}
	argErr(t, s, proposeGroupLinks, `{"territory": "T01", "groups": [], "near_me": false, "near_place": null, "together": null}`, "1 to 20")
}

func TestReorder(t *testing.T) {
	list := []string{"a", "b", "c", "d"}
	one, last := 1, 99
	cases := []struct {
		picks    []string
		position *int
		want     []string
	}{
		{[]string{"c", "a"}, nil, []string{"c", "a", "b", "d"}},
		{[]string{"d"}, &one, []string{"d", "a", "b", "c"}},
		{[]string{"a"}, &last, []string{"b", "c", "d", "a"}},
	}
	for _, c := range cases {
		if got := reorder(list, c.picks, c.position); !slices.Equal(got, c.want) {
			t.Errorf("reorder(%v, %v) = %v, want %v", c.picks, c.position, got, c.want)
		}
	}
}

func TestStructureChanges(t *testing.T) {
	s := groupScope(t)

	p := propose(t, s, proposeTerritoryCode, `{"territory": "T01", "new_code": "W01"}`)
	if p.Kind != "territory_code" || p.From != "T01" || p.To != "W01" || p.Target.ID != "testterralpha01" {
		t.Errorf("territory code: %+v", p)
	}
	argErr(t, s, proposeTerritoryCode, `{"territory": "T01", "new_code": "t02"}`, "already has the code")

	p = propose(t, s, proposeMapOrder, `{"territory": "T01", "order": [], "move": "Blk 100B", "position": 1}`)
	before, after := p.Data["before"].([]orderedMap), p.Data["after"].([]orderedMap)
	if after[0].Name != "Blk 100B" || before[0].Name != "Blk 100A" || len(before) != len(after) {
		t.Errorf("map order: %v -> %v", before, after)
	}
	argErr(t, s, proposeMapOrder, `{"territory": "T01", "order": ["Blk 100A"], "move": null, "position": null}`, "already in that order")

	p = propose(t, s, proposeUnitOrder, `{"map": "Blk 100A", "territory": null, "order": ["14", "13"], "move": null, "position": null}`)
	if got := p.Data["after"].([]string); !slices.Equal(got[:2], []string{"14", "13"}) {
		t.Errorf("unit order: %v", got)
	}

	p = propose(t, s, proposeUnitRename, `{"map": "Blk 100A", "territory": null, "renames": [{"from": "10", "to": "10A"}]}`)
	if got := p.Data["renames"].([]UnitRename); len(got) != 1 || got[0] != (UnitRename{From: "10", To: "10A"}) {
		t.Errorf("unit rename: %v", got)
	}
	argErr(t, s, proposeUnitRename, `{"map": "Blk 100A", "territory": null, "renames": [{"from": "10", "to": "11"}]}`, "already has a unit")
	argErr(t, s, proposeUnitRename, `{"map": "Blk 100A", "territory": null, "renames": [{"from": "99", "to": "99A"}]}`, "no unit")
	argErr(t, s, proposeUnitRename, `{"map": "Blk 100A", "territory": null, "renames": [{"from": "10", "to": "10 A"}]}`, "letters, digits and hyphens")
}

func onboardPeople(t *testing.T, p Proposal) []OnboardPerson {
	t.Helper()
	people, ok := p.Data["people"].([]OnboardPerson)
	if !ok {
		t.Fatalf("no people: %+v", p.Data)
	}
	return people
}

func TestOnboard_FindsAccountsAndSaysHowEachFared(t *testing.T) {
	s := groupScope(t)
	p := propose(t, s, proposeOnboard, `{"people": ["Beta Admin", "Alpha Conductor", "Nobody Here", "Beta"], "role": "publisher", "groups": ["Group 1"]}`)
	people := onboardPeople(t, p)
	if p.Kind != "onboard" || p.To != "publisher" {
		t.Fatalf("proposal: %+v", p)
	}
	// Someone from elsewhere with an account, found by name: new here.
	if people[0].Picked != "testuserbeta001" || people[0].Candidates[0].Role != "" {
		t.Errorf("Beta Admin: %+v", people[0])
	}
	// A member already: keeps the role, joins the group.
	if people[1].Picked != conductorID || people[1].Candidates[0].Role != "conductor" {
		t.Errorf("Alpha Conductor: %+v", people[1])
	}
	if len(people[2].Candidates) != 0 {
		t.Errorf("Nobody Here: %+v", people[2])
	}
	// The card reads the list, so no match is an empty list, never null.
	if raw, _ := json.Marshal(people[2]); !strings.Contains(string(raw), `"candidates":[]`) {
		t.Errorf("Nobody Here sent as %s", raw)
	}
	// Several accounts start with "Beta": the admin picks on the card.
	if people[3].Picked != "" || len(people[3].Candidates) < 2 {
		t.Errorf("Beta: %+v", people[3])
	}
	groups, _ := p.Data["groups"].([]map[string]string)
	if len(groups) != 1 || groups[0]["id"] != alphaGroup {
		t.Errorf("groups: %v", groups)
	}
	view := proposalView(p)
	if !strings.Contains(view, `"people":["new","already_member","no_account","choose_on_card"]`) {
		t.Errorf("model view %s", view)
	}
	if strings.Contains(view, "Beta") || strings.Contains(view, "Alpha") || strings.Contains(view, "@") {
		t.Errorf("model view names someone: %s", view)
	}

	// The asker is told apart, not offered to themselves.
	p = propose(t, s, proposeOnboard, `{"people": ["Alpha Admin"], "role": "conductor", "groups": []}`)
	if people = onboardPeople(t, p); len(people[0].Candidates) != 0 || people[0].Outcome != "self" {
		t.Errorf("the asker: %+v", people[0])
	}

	// The same words in another order are an exact fit; a likely typo is never
	// offered; the same person twice is said so.
	p = propose(t, s, proposeOnboard, `{"people": ["Admin Beta", "Bta Admin", "Beta Admin"], "role": "read_only", "groups": []}`)
	people = onboardPeople(t, p)
	if people[0].Picked != "testuserbeta001" || people[0].Outcome != "new" {
		t.Errorf("reversed name: %+v", people[0])
	}
	if len(people[1].Candidates) != 0 || people[1].Outcome != "no_account" {
		t.Errorf("typo: %+v", people[1])
	}
	if people[2].Picked != "" || people[2].Outcome != "same_account" {
		t.Errorf("written twice: %+v", people[2])
	}
	argErr(t, s, proposeOnboard, `{"people": ["Beta Admin"], "role": "publisher", "groups": ["Group 9"]}`, "no group")

	// Someone invited here is a member before their first sign-in.
	sqlExec(t, s, `UPDATE users SET verified = FALSE WHERE id = '`+conductorID+`'`, nil)
	p = propose(t, s, proposeOnboard, `{"people": ["Alpha Conductor"], "role": "publisher", "groups": []}`)
	if people = onboardPeople(t, p); people[0].Outcome != "already_member" {
		t.Errorf("invited: %+v", people[0])
	}

	// A disabled account cannot sign in: it is said so, not offered, and not
	// mistaken for someone with no account.
	sqlExec(t, s, `UPDATE users SET disabled = TRUE WHERE id = 'testuserbeta001'`, nil)
	p = propose(t, s, proposeOnboard, `{"people": ["Beta Admin", "Beta"], "role": "publisher", "groups": []}`)
	people = onboardPeople(t, p)
	if people[0].Outcome != "disabled" || len(people[0].Candidates) != 0 || people[0].Picked != "" {
		t.Errorf("disabled: %+v", people[0])
	}
	if slices.ContainsFunc(people[1].Candidates, func(c Candidate) bool { return c.UserID == "testuserbeta001" }) {
		t.Errorf("disabled account offered: %+v", people[1])
	}
	s.MemberLinks = false
	argErr(t, s, proposeOnboard, `{"people": ["Beta Admin"], "role": "publisher", "groups": []}`, "publisher role is not available")
}
