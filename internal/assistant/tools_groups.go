package assistant

import (
	"encoding/json"
	"slices"
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"
)

type group struct {
	ID      string
	Name    string
	Members []string // user ids
}

func congregationGroups(s Scope) ([]group, error) {
	var rows []struct {
		ID      string `db:"id"`
		Name    string `db:"name"`
		Members string `db:"members"`
	}
	err := s.App.DB().NewQuery(`SELECT id, name, COALESCE(members, '[]') AS members FROM groups
		WHERE congregation = {:congregation} ORDER BY lower(name)`).
		Bind(dbx.Params{"congregation": s.CongregationID}).All(&rows)
	if err != nil {
		return nil, err
	}
	groups := make([]group, len(rows))
	for i, r := range rows {
		groups[i] = group{ID: r.ID, Name: r.Name}
		_ = json.Unmarshal([]byte(r.Members), &groups[i].Members)
	}
	return groups, nil
}

// groupWords drops the word "group" and punctuation, so "group 2", "Group 2"
// and "2" all name Group 2.
func groupWords(name string) string {
	words := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return r == ' ' || r == '-' || r == '_' || r == '.' || r == ','
	})
	return strings.Join(slices.DeleteFunc(words, func(w string) bool { return w == "group" || w == "grp" }), " ")
}

// findGroup is the group of that name in any case, else the one group it
// fits once "group" is dropped.
func findGroup(s Scope, groups []group, raw string) (group, error) {
	name, err := unmaskTokens(s, strings.TrimSpace(raw))
	if err != nil {
		return group{}, err
	}
	for _, g := range groups {
		if strings.EqualFold(g.Name, name) {
			return g, nil
		}
	}
	var fits []group
	for _, g := range groups {
		if sameGroupName(g.Name, name) {
			fits = append(fits, g)
		}
	}
	if len(fits) == 1 {
		return fits[0], nil
	}
	return group{}, badArgs("no group is called %q; call groups to list them", raw)
}

// member is anyone with a role here whose account works and has a name.
type member struct {
	ID   string `db:"id"`
	Name string `db:"name"`
	Role string `db:"role"`
}

func congregationMembers(s Scope) ([]member, error) {
	var people []member
	err := s.App.DB().NewQuery(`
		SELECT u.id, u.name, MIN(r.role) AS role FROM roles r JOIN users u ON u.id = r.user
		WHERE r.congregation = {:congregation} AND u.disabled = FALSE AND TRIM(COALESCE(u.name, '')) != ''
		GROUP BY u.id ORDER BY lower(u.name), u.id
	`).Bind(dbx.Params{"congregation": s.CongregationID}).All(&people)
	return people, err
}

func groupsOf(groups []group) map[string][]string {
	in := map[string][]string{}
	for _, g := range groups {
		for _, id := range g.Members {
			in[id] = append(in[id], g.Name)
		}
	}
	return in
}

func accountNames(s Scope) (map[string]string, error) {
	var rows []struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	err := s.App.DB().NewQuery(`SELECT DISTINCT u.id, COALESCE(u.name, '') AS name FROM roles r JOIN users u ON u.id = r.user
		WHERE r.congregation = {:congregation}`).Bind(dbx.Params{"congregation": s.CongregationID}).All(&rows)
	names := make(map[string]string, len(rows))
	for _, r := range rows {
		names[r.ID] = strings.TrimSpace(r.Name)
	}
	return names, err
}

// linkNameParts splits the names typed on a link: "Ann, Bob & Cara".
func linkNameParts(publisher string) []string {
	replacer := strings.NewReplacer("&", ",", "/", ",", " and ", ",", " AND ", ",", " And ", ",")
	return slices.DeleteFunc(strings.Split(replacer.Replace(publisher), ","), func(part string) bool {
		return strings.TrimSpace(part) == ""
	})
}

type holderRow struct {
	Publisher string
	Assignees []string
}

// holderMatch picks the links given to a person or a group. A person matches
// the name typed on a link, a part of it, or an account on it, keeping only
// the closest kind of match among all the links. Nothing set keeps every link.
type holderMatch struct {
	typed []string
	name  string
	only  []string
	names map[string]string
}

func linkHolderMatch(s Scope, person, groupName *string, names map[string]string) (holderMatch, error) {
	m := holderMatch{names: names}
	if given(person) {
		name, err := publisherName(s, *person)
		if err != nil {
			return m, err
		}
		if m.typed = nameWords(name); len(m.typed) == 0 {
			return m, badArgs("person must be a name")
		}
		m.name = name
	}
	if given(groupName) {
		groups, err := congregationGroups(s)
		if err != nil {
			return m, err
		}
		g, err := findGroup(s, groups, *groupName)
		if err != nil {
			return m, err
		}
		m.only = append([]string{}, g.Members...)
	}
	return m, nil
}

func (m holderMatch) kind(row holderRow) int {
	if eqFold(row.Publisher, m.name) {
		return matchExact
	}
	var kinds []int
	for _, name := range linkNameParts(row.Publisher) {
		kinds = append(kinds, strictKind(m.typed, nameWords(name)))
	}
	for _, id := range row.Assignees {
		kinds = append(kinds, strictKind(m.typed, nameWords(m.names[id])))
	}
	return closest(kinds)
}

func (m holderMatch) keep(rows []holderRow) []bool {
	kinds := make([]int, len(rows))
	if m.typed != nil {
		for i, row := range rows {
			kinds[i] = m.kind(row)
		}
	}
	best := closest(kinds)
	out := make([]bool, len(rows))
	for i, row := range rows {
		out[i] = (m.typed == nil || kinds[i] != matchNone && kinds[i] == best) &&
			(m.only == nil || slices.ContainsFunc(row.Assignees, func(id string) bool { return slices.Contains(m.only, id) }))
	}
	return out
}

// strictKind is matchKind without likely typos.
func strictKind(typed, name []string) int {
	if k := matchKind(typed, name); k != matchNear {
		return k
	}
	return matchNone
}

// closest is the strictest of kinds that matches, or matchNone.
func closest(kinds []int) int {
	best := matchNone
	for _, k := range kinds {
		if k != matchNone && (best == matchNone || k < best) {
			best = k
		}
	}
	return best
}

func given(p *string) bool { return p != nil && strings.TrimSpace(*p) != "" }

// sameGroupName reports whether two group names are the same in any case or
// once "group" is dropped.
func sameGroupName(a, b string) bool {
	return strings.EqualFold(a, b) || groupWords(a) != "" && groupWords(a) == groupWords(b)
}

func matchingLinks(m holderMatch, links []openLink) []openLink {
	rows := make([]holderRow, len(links))
	for i, l := range links {
		rows[i] = holderRow{Publisher: l.Publisher, Assignees: l.accounts()}
	}
	keep := m.keep(rows)
	var out []openLink
	for i, l := range links {
		if keep[i] {
			out = append(out, l)
		}
	}
	return out
}

const noGroupsNote = "This congregation does not use groups."

var groupsTool = Tool{
	Name: "groups",
	Description: "The congregation's groups of members, as kept on the People screen. With nothing set, every " +
		"group and how many are in it. With group, who is in that group. With person, which groups someone is " +
		"in. With ungrouped, the members in no group. To give a group's members maps, list them here or with " +
		"members, then pass their tokens to the link functions as they are.",
	PersonColumns: []string{"name"},
	TextColumns:   []string{"group", "groups"},
	Params: object(map[string]any{
		"group":     nullable("string", "A group's name, as the admin wrote it, to list who is in it."),
		"person":    nullable("string", "A person's token or name, to list the groups they are in."),
		"ungrouped": nullable("boolean", "True for only the members in no group."),
	}),
	Run: func(s Scope, raw json.RawMessage) (Result, error) {
		var args struct {
			Group     *string `json:"group"`
			Person    *string `json:"person"`
			Ungrouped *bool   `json:"ungrouped"`
		}
		if err := decodeArgs(raw, &args); err != nil {
			return Result{}, err
		}
		if !s.MemberLinks {
			return Result{Columns: []string{"group", "members"}, Note: noGroupsNote}, nil
		}
		groups, err := congregationGroups(s)
		if err != nil {
			return Result{}, err
		}
		people, err := congregationMembers(s)
		if err != nil {
			return Result{}, err
		}
		in := groupsOf(groups)

		switch {
		case given(args.Group):
			g, err := findGroup(s, groups, *args.Group)
			if err != nil {
				return Result{}, err
			}
			r := Result{Columns: []string{"name", "role", "groups"}}
			for _, p := range people {
				if slices.Contains(g.Members, p.ID) {
					r.Rows = append(r.Rows, map[string]any{"name": p.Name, "role": p.Role, "groups": strings.Join(in[p.ID], ", ")})
				}
			}
			return truncate(r, maxLimit), nil

		case given(args.Person):
			name, err := publisherName(s, *args.Person)
			if err != nil {
				return Result{}, err
			}
			kinds := make([]int, len(people))
			for i, p := range people {
				kinds[i] = strictKind(nameWords(name), nameWords(p.Name))
			}
			best := closest(kinds)
			r := Result{Columns: []string{"name", "groups"}}
			for i, p := range people {
				if kinds[i] != matchNone && kinds[i] == best {
					r.Rows = append(r.Rows, map[string]any{"name": p.Name, "groups": strings.Join(in[p.ID], ", ")})
				}
			}
			if len(r.Rows) == 0 {
				return Result{}, badArgs("no member is called %q", *args.Person)
			}
			return truncate(r, maxLimit), nil

		case args.Ungrouped != nil && *args.Ungrouped:
			r := Result{Columns: []string{"name", "role"}}
			for _, p := range people {
				if len(in[p.ID]) == 0 {
					r.Rows = append(r.Rows, map[string]any{"name": p.Name, "role": p.Role})
				}
			}
			return truncate(r, maxLimit), nil
		}

		r := Result{Columns: []string{"group", "members"}}
		if len(groups) == 0 {
			r.Note = "There are no groups yet; an administrator can make one."
		}
		for _, g := range groups {
			active := 0
			for _, p := range people {
				if slices.Contains(g.Members, p.ID) {
					active++
				}
			}
			r.Rows = append(r.Rows, map[string]any{"group": g.Name, "members": active})
		}
		return truncate(r, maxLimit), nil
	},
}
