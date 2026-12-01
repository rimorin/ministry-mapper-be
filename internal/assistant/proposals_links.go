package assistant

import (
	"encoding/json"

	"ganigeorgiev.com/pocketbase/dbx"
)

const (
	maxBatchLinks  = 20
	maxBatchPeople = 60
)

type openLink struct {
	ID        string `db:"id"`
	Map       string `db:"map"`
	MapName   string `db:"map_name"`
	Publisher string `db:"publisher"`
	Assignees string `db:"assignees"`
	Expiry    string `db:"expiry"`
}

func (l openLink) accounts() []string {
	var ids []string
	_ = json.Unmarshal([]byte(l.Assignees), &ids)
	return ids
}

func openLinks(s Scope, mapID, territoryID string) ([]openLink, error) {
	var rows []openLink
	err := s.App.DB().NewQuery(`
		SELECT a.id, a.map, COALESCE(m.description, '') AS map_name, COALESCE(a.publisher, '') AS publisher,
		       COALESCE(a.assignees, '') AS assignees, a.expiry_date AS expiry
		FROM assignments a JOIN maps m ON m.id = a.map
		WHERE a.congregation = {:congregation} AND a.expiry_date > {:now} AND ({:map} = '' OR a.map = {:map})
		  AND ({:territory} = '' OR m.territory = {:territory})
		ORDER BY a.expiry_date
	`).Bind(dbx.Params{"congregation": s.CongregationID, "now": dbTime(s.Now), "map": mapID, "territory": territoryID}).All(&rows)
	return rows, err
}

// holders counts the people a link is for, by its accounts or the names typed on it.
func (l openLink) holders() int {
	return max(len(l.accounts()), len(linkNameParts(l.Publisher)))
}

var proposeLinkMembers = Tool{
	Name: "propose_link_members",
	Description: "Prepare to change who an open share link is given to, without making a new link: add people, " +
		"take people off, or swap one for another (take off and add in one call). Only accounts can be added. " +
		"When the map has several open links, holder says whose. Nothing changes until the asker confirms on a " +
		"card. Use it when the admin asks to add someone to a map someone already has, take someone off a " +
		"shared map, or correct who a map went to.",
	Params: object(map[string]any{
		"map":       mapArg,
		"territory": mapTerritoryArg,
		"holder":    nullable("string", "Someone on the link to change, when the map has several open links: their token or name."),
		"add":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "People to add: their tokens, or names as the admin wrote them."},
		"remove":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "People to take off: their tokens, or names as the admin wrote them."},
	}),
	Run: func(s Scope, raw json.RawMessage) (Result, error) {
		var args struct {
			mapRef
			Holder *string  `json:"holder"`
			Add    []string `json:"add"`
			Remove []string `json:"remove"`
		}
		if err := decodeArgs(raw, &args); err != nil {
			return Result{}, err
		}
		if !s.MemberLinks {
			return Result{}, badArgs("this congregation does not give links to accounts")
		}
		if len(args.Add) == 0 && len(args.Remove) == 0 {
			return Result{}, badArgs("say who to add or take off")
		}
		target, err := args.target(s)
		if err != nil {
			return Result{}, err
		}
		links, err := openLinks(s, target.ID, "")
		if err != nil {
			return Result{}, err
		}
		names, err := accountNames(s)
		if err != nil {
			return Result{}, err
		}
		match, err := linkHolderMatch(s, args.Holder, nil, names)
		if err != nil {
			return Result{}, err
		}
		links = matchingLinks(match, links)
		switch {
		case len(links) == 0:
			return Result{}, badArgs("%s has no open link like that", target.Name)
		case len(links) > 1:
			return Result{}, badArgs("%s has %d open links; say whose with holder", target.Name, len(links))
		}
		link := links[0]
		before := link.accounts()
		p := Proposal{
			Target: &target,
			Items:  []Item{{ID: link.ID, Map: target.ID, Label: link.Publisher, Detail: link.Expiry}},
			Value:  link.Publisher,
		}
		if len(args.Add) > 0 {
			added, err := linkNames(s, args.Add)
			if err != nil {
				return Result{}, err
			}
			if p.People, err = matchMembers(s, added); err != nil {
				return Result{}, err
			}
		}
		var remove []LinkPerson
		if len(args.Remove) > 0 {
			if len(args.Remove) > maxLinkPeople {
				return Result{}, badArgs("remove names at most %d people", maxLinkPeople)
			}
			removed, err := peopleNames(s, args.Remove)
			if err != nil {
				return Result{}, err
			}
			on := make([]member, 0, len(before))
			for _, id := range before {
				on = append(on, member{ID: id, Name: names[id]})
			}
			remove = matchAmong(removed, on)
		}
		p.Data = map[string]any{"before": before, "remove": remove}
		return Result{Proposal: &p}, nil
	},
}

var proposeGroupLinks = Tool{
	Name: "propose_group_links",
	Description: "Prepare many quick links at once, for handing out maps to a group: one link per entry of groups, " +
		"each a list of people who work together, all in one territory, on one card confirmed in one go. Each " +
		"link gets a different map, picked when the asker confirms as Quick Link does. Use it for three or more " +
		"links in one request, such as giving a group maps in pairs; split the people into pairs yourself " +
		"unless the admin said otherwise. near_me, near_place and together work as on propose_quick_link.",
	Params: object(map[string]any{
		"territory":  map[string]any{"type": "string", "description": "The territory's exact code."},
		"groups":     map[string]any{"type": "array", "items": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, "description": "One entry per link, at most 20: the people it is for, as tokens or names as the admin wrote them."},
		"near_me":    map[string]any{"type": "boolean", "description": "True for maps near the admin; false to pick by workload alone."},
		"near_place": nullable("string", "A map name or territory code to start from, when the admin names a place. Not with near_me."),
		"together":   nullable("boolean", "True when the maps should be close to one another."),
	}),
	Run: func(s Scope, raw json.RawMessage) (Result, error) {
		var args struct {
			Territory string     `json:"territory"`
			Groups    [][]string `json:"groups"`
			NearMe    bool       `json:"near_me"`
			NearPlace *string    `json:"near_place"`
			Together  *bool      `json:"together"`
		}
		if err := decodeArgs(raw, &args); err != nil {
			return Result{}, err
		}
		if len(args.Groups) == 0 || len(args.Groups) > maxBatchLinks {
			return Result{}, badArgs("groups must list 1 to %d links", maxBatchLinks)
		}
		territoryID, code, err := territoryByCode(s, args.Territory)
		if err != nil {
			return Result{}, err
		}
		data, err := quickLinkPlace(s, code, args.NearMe, args.NearPlace, args.Together)
		if err != nil {
			return Result{}, err
		}
		// Each link names its people by their position in all.
		var all []string
		rows := make([][]int, len(args.Groups))
		for i, group := range args.Groups {
			names, err := linkNames(s, group)
			if err != nil {
				return Result{}, err
			}
			for _, name := range names {
				rows[i] = append(rows[i], len(all))
				all = append(all, name)
			}
		}
		if len(all) > maxBatchPeople {
			return Result{}, badArgs("one card gives maps to at most %d people", maxBatchPeople)
		}
		data["rows"] = rows
		p := Proposal{Target: territoryTarget(territoryID, code), Data: data}
		if p.People, err = linkPeople(s, all); err != nil {
			return Result{}, err
		}
		if p.People == nil {
			p.People = make([]LinkPerson, len(all))
			for i, name := range all {
				p.People[i].Name = name
			}
		}
		return Result{Proposal: &p}, nil
	},
}
