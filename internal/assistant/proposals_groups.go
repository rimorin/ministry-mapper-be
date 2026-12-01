package assistant

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	maxGroupEdits     = 10
	maxGroupNameRunes = 50
	maxGroupPeople    = 50
)

// GroupEdit is one group on a group change card. Add and Remove are the
// people the admin named; AddIDs and RemoveIDs are accounts taken whole from
// other groups or the group itself.
type GroupEdit struct {
	Group     string       `json:"group"` // empty when Create
	Name      string       `json:"name"`
	Create    bool         `json:"create,omitempty"`
	Rename    string       `json:"rename,omitempty"`
	Delete    bool         `json:"delete,omitempty"`
	Members   []string     `json:"members"`
	Add       []LinkPerson `json:"add,omitempty"`
	AddIDs    []string     `json:"addIds,omitempty"`
	Remove    []LinkPerson `json:"remove,omitempty"`
	RemoveIDs []string     `json:"removeIds,omitempty"`
}

// matchAmong is matchMembers over the given people, without remembered pairings.
func matchAmong(names []string, among []member) []LinkPerson {
	people := make([]LinkPerson, len(names))
	var picked []string
	for i, name := range names {
		people[i].Name = name
		typed := nameWords(name)
		if len(typed) == 0 {
			continue
		}
		best, hits := matchNone, []string(nil)
		for _, m := range among {
			switch kind := matchKind(typed, nameWords(m.Name)); {
			case kind == matchNone:
			case best == matchNone || kind < best:
				best, hits = kind, []string{m.ID}
			case kind == best:
				hits = append(hits, m.ID)
			}
		}
		if len(hits) == 1 && best != matchNear && !slices.Contains(picked, hits[0]) {
			people[i].Picked = hits[0]
			picked = append(picked, hits[0])
			continue
		}
		people[i].Suggested = hits[:min(len(hits), maxSuggested)]
	}
	return people
}

// groupName reads a new group name; a person's name in it arrives as a token.
func groupName(s Scope, raw string) (string, error) {
	name, err := unmaskTokens(s, strings.TrimSpace(raw))
	if err != nil {
		return "", err
	}
	if name == "" || utf8.RuneCountInString(name) > maxGroupNameRunes {
		return "", badArgs("a group's name must be 1 to %d characters", maxGroupNameRunes)
	}
	return name, nil
}

func peopleNames(s Scope, raw []string) ([]string, error) {
	if len(raw) > maxGroupPeople {
		return nil, badArgs("name at most %d people per group; use add_members_of for a whole group", maxGroupPeople)
	}
	names := make([]string, len(raw))
	for i, r := range raw {
		name, err := publisherName(s, r)
		if err != nil {
			return nil, err
		}
		names[i] = name
	}
	return names, nil
}

func personOutcomes(list []LinkPerson, missing string) []string {
	out := make([]string, len(list))
	for i, p := range list {
		switch {
		case p.Picked != "":
			out[i] = "matched"
		case len(p.Suggested) > 0:
			out[i] = "choose_on_card"
		default:
			out[i] = missing
		}
	}
	return out
}

var proposeGroupEdit = Tool{
	Name: "propose_group_edit",
	Description: "Prepare changes to the congregation's groups of members: make a group, rename one, delete one, " +
		"and put people in or take them out. Write what each group should end up with; moving someone is taking " +
		"them out of one group and putting them in another, in one call. Copying or merging a group is " +
		"add_members_of; emptying one is remove_all. Nothing changes until the asker confirms on a card, which " +
		"shows who joins and leaves each group. Use it only when the admin asks to change groups.",
	Params: object(map[string]any{
		"edits": map[string]any{
			"type":        "array",
			"description": "One entry per group the request changes, at most 10.",
			"items": object(map[string]any{
				"group":          map[string]any{"type": "string", "description": "The group's name as the admin wrote it, or the new group's name when create is true."},
				"create":         map[string]any{"type": "boolean", "description": "True to make this group; it must not exist yet."},
				"rename_to":      nullable("string", "The group's new name, or null."),
				"add":            map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "People to put in: their tokens, or names as the admin wrote them."},
				"add_members_of": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Other groups whose members are all put in, by name: to copy or merge a group."},
				"remove":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "People to take out: their tokens, or names as the admin wrote them."},
				"remove_all":     map[string]any{"type": "boolean", "description": "True to take everyone out."},
				"delete":         map[string]any{"type": "boolean", "description": "True to delete the group; nothing else may change on it."},
			}),
		},
	}),
	Run: func(s Scope, raw json.RawMessage) (Result, error) {
		var args struct {
			Edits []struct {
				Group        string   `json:"group"`
				Create       bool     `json:"create"`
				RenameTo     *string  `json:"rename_to"`
				Add          []string `json:"add"`
				AddMembersOf []string `json:"add_members_of"`
				Remove       []string `json:"remove"`
				RemoveAll    bool     `json:"remove_all"`
				Delete       bool     `json:"delete"`
			} `json:"edits"`
		}
		if err := decodeArgs(raw, &args); err != nil {
			return Result{}, err
		}
		if !s.MemberLinks {
			return Result{}, badArgs("this congregation does not use groups")
		}
		if len(args.Edits) == 0 || len(args.Edits) > maxGroupEdits {
			return Result{}, badArgs("edits must change 1 to %d groups", maxGroupEdits)
		}
		groups, err := congregationGroups(s)
		if err != nil {
			return Result{}, err
		}
		people, err := congregationMembers(s)
		if err != nil {
			return Result{}, err
		}

		// The card deletes groups first, so their names are free.
		deleting := map[string]bool{}
		for _, e := range args.Edits {
			if !e.Delete {
				continue
			}
			if g, err := findGroup(s, groups, e.Group); err == nil {
				deleting[g.ID] = true
			}
		}
		var taken []string
		for _, g := range groups {
			if !deleting[g.ID] {
				taken = append(taken, g.Name)
			}
		}
		claim := func(name, raw string) error {
			if slices.ContainsFunc(taken, func(other string) bool { return sameGroupName(name, other) }) {
				return badArgs("a group is already called %q", raw)
			}
			taken = append(taken, name)
			return nil
		}
		seen := map[string]bool{}
		var warnings []string
		edits := make([]GroupEdit, 0, len(args.Edits))
		for _, e := range args.Edits {
			var edit GroupEdit
			if e.Create {
				if given(e.RenameTo) {
					return Result{}, badArgs("a new group takes the name in group; leave rename_to empty")
				}
				name, err := groupName(s, e.Group)
				if err != nil {
					return Result{}, err
				}
				if err := claim(name, e.Group); err != nil {
					return Result{}, err
				}
				edit = GroupEdit{Name: name, Create: true, Members: []string{}}
			} else {
				g, err := findGroup(s, groups, e.Group)
				if err != nil {
					return Result{}, err
				}
				if seen[g.ID] {
					return Result{}, badArgs("%q is changed twice; give each group one entry", e.Group)
				}
				seen[g.ID] = true
				edit = GroupEdit{Group: g.ID, Name: g.Name, Members: append([]string{}, g.Members...)}
			}
			if e.Delete {
				if e.Create || e.RenameTo != nil || len(e.Add) > 0 || len(e.AddMembersOf) > 0 || len(e.Remove) > 0 || e.RemoveAll {
					return Result{}, badArgs("a group being deleted takes no other change")
				}
				edit.Delete = true
				if len(edit.Members) > 0 && !slices.Contains(warnings, "deletes_members") {
					warnings = append(warnings, "deletes_members")
				}
				edits = append(edits, edit)
				continue
			}
			if given(e.RenameTo) {
				name, err := groupName(s, *e.RenameTo)
				if err != nil {
					return Result{}, err
				}
				// A new spelling of its own name clashes with nothing.
				if !sameGroupName(name, edit.Name) {
					if err := claim(name, *e.RenameTo); err != nil {
						return Result{}, err
					}
				}
				edit.Rename = name
			}
			if len(e.Add) > 0 {
				names, err := peopleNames(s, e.Add)
				if err != nil {
					return Result{}, err
				}
				if edit.Add, err = matchMembers(s, names); err != nil {
					return Result{}, err
				}
			}
			for _, other := range e.AddMembersOf {
				g, err := findGroup(s, groups, other)
				if err != nil {
					return Result{}, err
				}
				for _, id := range g.Members {
					if !slices.Contains(edit.AddIDs, id) && !slices.Contains(edit.Members, id) &&
						slices.ContainsFunc(people, func(p member) bool { return p.ID == id }) {
						edit.AddIDs = append(edit.AddIDs, id)
					}
				}
			}
			if len(e.Remove) > 0 {
				names, err := peopleNames(s, e.Remove)
				if err != nil {
					return Result{}, err
				}
				inGroup := slices.DeleteFunc(slices.Clone(people), func(p member) bool { return !slices.Contains(edit.Members, p.ID) })
				edit.Remove = matchAmong(names, inGroup)
			}
			if e.RemoveAll {
				edit.RemoveIDs = append([]string{}, edit.Members...)
			}
			if !edit.Create && edit.Rename == "" && len(edit.Add) == 0 && len(edit.AddIDs) == 0 &&
				len(edit.Remove) == 0 && len(edit.RemoveIDs) == 0 {
				return Result{}, badArgs("nothing to change on %q", e.Group)
			}
			edits = append(edits, edit)
		}
		return Result{Proposal: &Proposal{Warnings: warnings, Data: map[string]any{"edits": edits}}}, nil
	},
}

// groupEditView is the model's copy of a group change, by position, without names.
func groupEditView(edits []GroupEdit) []map[string]any {
	view := make([]map[string]any, len(edits))
	for i, e := range edits {
		action := "change"
		switch {
		case e.Create:
			action = "create"
		case e.Delete:
			action = "delete"
		case e.Rename != "":
			action = "rename"
		}
		v := map[string]any{"edit": i + 1, "action": action,
			"putting_in": len(e.Add) + len(e.AddIDs), "taking_out": len(e.Remove) + len(e.RemoveIDs)}
		if len(e.Add) > 0 {
			v["people_in"] = personOutcomes(e.Add, "no_account")
		}
		if len(e.Remove) > 0 {
			v["people_out"] = personOutcomes(e.Remove, "not_in_group")
		}
		view[i] = v
	}
	return view
}
