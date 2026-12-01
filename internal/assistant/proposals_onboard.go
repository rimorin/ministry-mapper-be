package assistant

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"ganigeorgiev.com/pocketbase/dbx"
)

const (
	maxOnboardPeople     = 20
	maxOnboardCandidates = 10
	maxOnboardScan       = 2000
)

// OnboardPerson is one person an onboarding card names, with the accounts
// that may be theirs; a candidate's Role is the one they hold here, if any.
type OnboardPerson struct {
	Name       string      `json:"name"`
	Candidates []Candidate `json:"candidates"`
	Picked     string      `json:"picked,omitempty"`
	More       bool        `json:"more,omitempty"` // more matched than Candidates holds
	Outcome    string      `json:"outcome"`
}

type accountRow struct {
	UserID   string `db:"user_id"`
	Name     string `db:"name"`
	Email    string `db:"email"`
	Role     string `db:"role"`
	Disabled bool   `db:"disabled"`
	kind     int
}

// onboardAccounts reads the accounts across the app whose name or email
// starts with name, or whose name has a word starting with one of words. The
// same name sorts first, so the cap never leaves it out.
func onboardAccounts(s Scope, name string, words []string) ([]accountRow, error) {
	params := dbx.Params{"congregation": s.CongregationID, "prefix": likePrefix(name), "name": strings.TrimSpace(name)}
	where := []string{`lower(u.email) LIKE lower({:prefix}) ESCAPE '\'`, `lower(u.name) LIKE lower({:prefix}) ESCAPE '\'`}
	for i, w := range words {
		if utf8.RuneCountInString(w) >= 2 {
			key := "w" + string(rune('a'+i))
			params[key] = w
			where = append(where, "instr(' ' || lower(u.name), ' ' || lower({:"+key+"})) > 0")
		}
	}
	var rows []accountRow
	err := s.App.DB().NewQuery(`
		SELECT u.id AS user_id, COALESCE(u.name, '') AS name, u.email, u.disabled,
		       COALESCE((SELECT r.role FROM roles r WHERE r.user = u.id AND r.congregation = {:congregation}
		                 ORDER BY CASE r.role WHEN 'administrator' THEN 0 WHEN 'conductor' THEN 1
		                          WHEN 'read_only' THEN 2 ELSE 3 END LIMIT 1), '') AS role
		FROM users u
		WHERE (` + strings.Join(where, " OR ") + `)
		ORDER BY lower(u.name) = lower({:name}) DESC, lower(u.name)
		LIMIT ` + strconv.Itoa(maxOnboardScan)).Bind(params).All(&rows)
	return rows, err
}

// onboardPerson keeps the accounts of the closest kind of match, never a
// likely typo, and picks one only when it is the single exact fit. Disabled
// accounts are never offered.
func onboardPerson(s Scope, name string) (OnboardPerson, error) {
	person := OnboardPerson{Name: name, Candidates: []Candidate{}}
	words := nameWords(name)
	rows, err := onboardAccounts(s, name, words)
	if err != nil {
		return person, err
	}
	best := matchNone
	for i := range rows {
		r := &rows[i]
		switch {
		case strings.EqualFold(strings.TrimSpace(r.Email), strings.TrimSpace(name)):
			r.kind = matchExact
		case len(words) > 0:
			r.kind = matchKind(words, nameWords(r.Name))
		}
		if r.kind == matchNone && strings.HasPrefix(strings.ToLower(r.Email), strings.ToLower(strings.TrimSpace(name))) {
			r.kind = matchStart
		}
		if r.kind == matchNear {
			r.kind = matchNone
		}
		if r.kind != matchNone && (best == matchNone || r.kind < best) {
			best = r.kind
		}
	}
	rows = slices.DeleteFunc(rows, func(r accountRow) bool { return r.kind == matchNone || r.kind != best })

	n := len(rows)
	rows = slices.DeleteFunc(rows, func(r accountRow) bool { return r.UserID == s.UserID })
	if n > 0 && len(rows) == 0 {
		person.Outcome = "self"
		return person, nil
	}
	n = len(rows)
	rows = slices.DeleteFunc(rows, func(r accountRow) bool { return r.Disabled })
	if n > 0 && len(rows) == 0 {
		person.Outcome = "disabled"
		return person, nil
	}
	person.More = len(rows) > maxOnboardCandidates
	for _, r := range rows[:min(len(rows), maxOnboardCandidates)] {
		person.Candidates = append(person.Candidates, Candidate{UserID: r.UserID, Name: r.Name, Email: r.Email, Role: r.Role})
	}
	switch {
	case len(person.Candidates) == 0:
		person.Outcome = "no_account"
	case len(person.Candidates) == 1 && best == matchExact:
		person.Picked = person.Candidates[0].UserID
		person.Outcome = "new"
		if person.Candidates[0].Role != "" {
			person.Outcome = "already_member"
		}
	default:
		person.Outcome = "choose_on_card"
	}
	return person, nil
}

var proposeOnboard = Tool{
	Name: "propose_onboard",
	Description: "Prepare to bring several people into the congregation at once: give those with no role here a " +
		"role and put everyone in groups, on one card. Each is found by their name or email as the admin wrote " +
		"it, among the accounts in the app; someone with no account must sign up first. Someone who already " +
		"has a role here keeps it and only joins the groups: to change existing members' roles, use " +
		"propose_role_change instead. Nothing changes until the asker confirms on the card. Use it when the " +
		"admin asks to add, invite or onboard people.",
	Params: object(map[string]any{
		"people": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "At most 20 people: each one's name or email as the admin wrote it, or their token."},
		"role":   enumOf("The role to give those who have none here. A publisher only works the maps given to them.", assignableRoles...),
		"groups": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Groups to put everyone in, by name; empty for none."},
	}),
	Run: func(s Scope, raw json.RawMessage) (Result, error) {
		var args struct {
			People []string `json:"people"`
			Role   string   `json:"role"`
			Groups []string `json:"groups"`
		}
		if err := decodeArgs(raw, &args); err != nil {
			return Result{}, err
		}
		if len(args.People) == 0 || len(args.People) > maxOnboardPeople {
			return Result{}, badArgs("people must name 1 to %d people", maxOnboardPeople)
		}
		if !slices.Contains(assignableRoles, args.Role) {
			return Result{}, badArgs("role must be one of %s", strings.Join(assignableRoles, ", "))
		}
		if err := publisherRoleOff(s, args.Role); err != nil {
			return Result{}, err
		}
		var groups []map[string]string
		if len(args.Groups) > 0 {
			if !s.MemberLinks {
				return Result{}, badArgs("this congregation does not use groups")
			}
			all, err := congregationGroups(s)
			if err != nil {
				return Result{}, err
			}
			for _, raw := range args.Groups {
				g, err := findGroup(s, all, raw)
				if err != nil {
					return Result{}, err
				}
				if !slices.ContainsFunc(groups, func(have map[string]string) bool { return have["id"] == g.ID }) {
					groups = append(groups, map[string]string{"id": g.ID, "name": g.Name})
				}
			}
		}

		people := make([]OnboardPerson, len(args.People))
		var picked []string
		for i, raw := range args.People {
			name, err := publisherName(s, raw)
			if err != nil {
				return Result{}, err
			}
			if utf8.RuneCountInString(name) < minUserSearchRunes {
				return Result{}, badArgs("write at least %d characters of each person's name or email", minUserSearchRunes)
			}
			if people[i], err = onboardPerson(s, name); err != nil {
				return Result{}, err
			}
			if pick := people[i].Picked; pick != "" {
				if slices.Contains(picked, pick) {
					people[i].Picked, people[i].Outcome = "", "same_account"
				} else {
					picked = append(picked, pick)
				}
			}
		}
		var warnings []string
		if args.Role == roleAdministrator {
			warnings = append(warnings, "grants_admin")
		}
		return Result{Proposal: &Proposal{
			To:       args.Role,
			Warnings: warnings,
			Data:     map[string]any{"people": people, "groups": groups},
		}}, nil
	},
}
