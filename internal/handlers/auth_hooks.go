package handlers

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"ministry-mapper/internal/links"
)

// authOrLink authorizes via link-id (if present) or role. Link-id takes precedence.
func authOrLink(e *core.RecordRequestEvent, app core.App) error {
	if e.HasSuperuserAuth() {
		return e.Next()
	}

	rec := e.Record
	mapId := rec.GetString("map")

	linkId := e.Request.Header.Get("link-id")
	if linkId != "" {
		if mapId != "" && AuthorizeLinkAccess(app, linkId, authID(e.Auth), mapId) {
			return e.Next()
		}
		return apis.NewForbiddenError("Unauthorized", nil)
	}

	congId := rec.GetString("congregation")
	if e.Auth != nil && congId != "" && AuthorizeByRole(app, e.Auth.Id, congId) {
		return e.Next()
	}

	return apis.NewForbiddenError("Unauthorized", nil)
}

// adminOnly authorizes if the user is an administrator for the congregation.
func adminOnly(e *core.RecordRequestEvent, app core.App, congId string) error {
	if e.HasSuperuserAuth() {
		return e.Next()
	}
	if e.Auth == nil {
		return apis.NewForbiddenError("Auth required", nil)
	}
	if !AuthorizeByRole(app, e.Auth.Id, congId, "administrator") {
		return apis.NewForbiddenError("Administrator access required", nil)
	}
	return e.Next()
}

// keepLastAdministrator refuses a role update or delete that would leave the role's
// congregation without an enabled administrator: only an administrator can grant
// roles, so nobody but a superuser could restore access. Bind it after adminOnly so
// a caller without access gets a 403 and learns nothing about the other roles.
func keepLastAdministrator(e *core.RecordRequestEvent, app core.App, deleting bool) error {
	if e.HasSuperuserAuth() {
		return e.Next()
	}
	original := e.Record.Original()
	if original.GetString("role") != "administrator" {
		return e.Next()
	}
	congId := original.GetString("congregation")
	if !deleting && e.Record.GetString("role") == "administrator" && e.Record.GetString("congregation") == congId {
		return e.Next()
	}

	var others struct {
		N int `db:"n"`
	}
	err := app.DB().NewQuery(`
		SELECT COUNT(*) AS n FROM roles r
		JOIN users u ON u.id = r.user
		WHERE r.congregation = {:congregation} AND r.role = 'administrator'
		  AND r.id != {:id} AND u.disabled = FALSE
	`).Bind(dbx.Params{"congregation": congId, "id": original.Id}).One(&others)
	if err != nil {
		return newServerError(err)
	}
	if others.N == 0 {
		return apis.NewBadRequestError("A congregation must keep at least one administrator", nil)
	}
	return e.Next()
}

// adminOrConductor authorizes if the user is an administrator or conductor for the congregation.
func adminOrConductor(e *core.RecordRequestEvent, app core.App, congId string) error {
	if e.HasSuperuserAuth() {
		return e.Next()
	}
	if e.Auth == nil {
		return apis.NewForbiddenError("Auth required", nil)
	}
	if !AuthorizeByRole(app, e.Auth.Id, congId, "administrator", "conductor") {
		return apis.NewForbiddenError("Administrator or conductor access required", nil)
	}
	return e.Next()
}

// getCongId returns the congregation ID from the record, using Original() for updates/deletes.
func getCongId(e *core.RecordRequestEvent, useOriginal bool) string {
	if useOriginal && e.Record.Original() != nil {
		return e.Record.Original().GetString("congregation")
	}
	return e.Record.GetString("congregation")
}

// requireTerritoryInCongregation refuses a map whose territory sits in another
// congregation: ProcessTerritoryAggregates sums maps by territory without
// looking at the congregation, so a mismatch skews the other congregation's
// progress. Territory is optional, so a map without one is left alone, and one
// message covers both missing and foreign so the response cannot be used to
// probe territory ids. Mirrors the check in /map/territory/update.
func requireTerritoryInCongregation(app core.App, record *core.Record, congId string) error {
	territoryId := record.GetString("territory")
	if territoryId == "" {
		return nil
	}
	if getTerritoryCongregation(app, territoryId) != congId {
		return apis.NewBadRequestError("Invalid territory", nil)
	}
	return nil
}

var mapIdPattern = regexp.MustCompile(`map\s*=\s*['"]([^'"]+)['"]`)
var congIdPattern = regexp.MustCompile(`congregation\s*=\s*['"]([^'"]+)['"]`)
var territoryIdPattern = regexp.MustCompile(`territory\s*=\s*['"]([^'"]+)['"]`)
var userIdPattern = regexp.MustCompile(`user\s*=\s*['"]([^'"]+)['"]`)

func extractIdsFromFilter(re *regexp.Regexp, filter string) []string {
	matches := re.FindAllStringSubmatch(filter, -1)
	ids := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) >= 2 {
			ids = append(ids, m[1])
		}
	}
	return ids
}

func extractUserIdFromFilter(filter string) string {
	matches := userIdPattern.FindStringSubmatch(filter)
	if len(matches) >= 2 {
		return matches[1]
	}
	return ""
}

func uniqueStrings(ss []string) []string {
	seen := make(map[string]struct{}, len(ss))
	out := make([]string, 0, len(ss))
	for _, s := range ss {
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	return out
}

// settleMessage makes a new message say what its poster is, not what the
// request claims. A message's type, its pin and its congregation decide who
// reads it as an instruction and which digest carries it, so they follow from
// who posted it: a share link posts as a publisher on its own map, staff post
// under their role in the map's congregation, and only an administrator pins.
func settleMessage(e *core.RecordRequestEvent, app core.App) error {
	if e.HasSuperuserAuth() {
		return e.Next()
	}
	var where struct {
		Congregation string `db:"congregation"`
	}
	err := app.DB().NewQuery(`SELECT congregation FROM maps WHERE id = {:id}`).
		Bind(dbx.Params{"id": e.Record.GetString("map")}).One(&where)
	if err != nil || where.Congregation == "" {
		return apis.NewBadRequestError("Invalid map", nil)
	}
	e.Record.Set("congregation", where.Congregation)

	if linkId := e.Request.Header.Get("link-id"); linkId != "" {
		var link struct {
			Publisher string `db:"publisher"`
		}
		_ = app.DB().NewQuery(`SELECT COALESCE(publisher, '') AS publisher FROM assignments WHERE id = {:id}`).
			Bind(dbx.Params{"id": linkId}).One(&link)
		e.Record.Set("created_by", link.Publisher)
		e.Record.Set("type", "publisher")
		e.Record.Set("pinned", false)
		e.Record.Set("read", false)
		return e.Next()
	}

	// The role was checked against the congregation the request named; the
	// map's own is the one that counts.
	if e.Auth == nil || !AuthorizeByRole(app, e.Auth.Id, where.Congregation) {
		return apis.NewForbiddenError("Unauthorized", nil)
	}
	e.Record.Set("created_by", e.Auth.GetString("name"))
	if AuthorizeByRole(app, e.Auth.Id, where.Congregation, "administrator") {
		e.Record.Set("type", "administrator")
		return e.Next()
	}
	e.Record.Set("type", "conductor")
	e.Record.Set("pinned", false)
	e.Record.Set("read", false)
	return e.Next()
}

// settleMessageUpdate lets an administrator only read and pin a message;
// everything else, a field added later included, stays as posted. Only an
// administrator's own message is an instruction.
func settleMessageUpdate(e *core.RecordRequestEvent) error {
	original := e.Record.Original()
	if e.HasSuperuserAuth() || original == nil {
		return e.Next()
	}
	for _, field := range e.Record.Collection().Fields.FieldNames() {
		switch field {
		case "read", "pinned", "created", "updated":
			continue
		}
		if e.Record.GetString(field) != original.GetString(field) {
			return apis.NewBadRequestError("Only whether a message is read or pinned can change", nil)
		}
	}
	if e.Record.GetBool("pinned") && !original.GetBool("pinned") && e.Record.GetString("type") != "administrator" {
		return apis.NewBadRequestError("Only an administrator's message can be pinned", nil)
	}
	return e.Next()
}

func mapInCongregation(app core.App, mapId, congId string) bool {
	if mapId == "" || congId == "" {
		return false
	}
	var found int
	err := app.DB().NewQuery(`
		SELECT COUNT(*) FROM maps WHERE id = {:id} AND congregation = {:congregation}
	`).Bind(dbx.Params{"id": mapId, "congregation": congId}).Row(&found)
	return err == nil && found > 0
}

func getTerritoryCongregation(app core.App, territoryId string) string {
	var result struct {
		Congregation string `db:"congregation"`
	}
	err := app.DB().NewQuery(`
		SELECT congregation FROM territories WHERE id = {:id}
	`).Bind(dbx.Params{"id": territoryId}).One(&result)
	if err != nil {
		return ""
	}
	return result.Congregation
}

// validateSubscription reports whether a realtime subscription to a map-scoped
// collection is confined to the maps scopeFor allows for its link-id, or for
// the signed-in account when it has none. A link-id takes precedence.
//
// Never rewrite the subscription string: it is the SSE channel name. The server
// broadcasts under the string it stored and the client listens under the string
// it sent, so any change silently stops delivery for that client. Scope is
// therefore enforced by refusing over-broad filters, not by narrowing them.
func validateSubscription(app core.App, collName string, sub string, scopeFor func(linkId string) []string) bool {
	u, err := url.Parse(sub)
	if err != nil {
		return false
	}

	type subOpts struct {
		Query   map[string]any `json:"query"`
		Headers map[string]any `json:"headers"`
	}
	var opts subOpts
	if raw := u.Query().Get("options"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &opts); err != nil {
			return false
		}
	}

	clientFilter, _ := opts.Query["filter"].(string)
	var linkId string
	if h, ok := opts.Headers["link-id"]; ok {
		linkId, _ = h.(string)
	}
	if linkId == "" {
		if h, ok := opts.Headers["link_id"]; ok {
			linkId, _ = h.(string)
		}
	}

	mapIds := uniqueStrings(extractIdsFromFilter(mapIdPattern, clientFilter))
	// A link-id is scoped to exactly one map; reject multi-map filters.
	if len(mapIds) == 0 || (linkId != "" && len(mapIds) > 1) {
		return false
	}
	allowed := scopeFor(linkId)
	allowedSet := toSet(allowed)
	for _, id := range mapIds {
		if !allowedSet[id] {
			return false
		}
	}
	return !filterEscapesMapScope(app, collName, clientFilter, allowed)
}

// hasRoleAnywhere checks if the user holds one of the given roles in any congregation.
func hasRoleAnywhere(app core.App, userId string, roles ...string) bool {
	var v struct {
		V int `db:"v"`
	}
	params := dbx.Params{"userId": userId}
	placeholders := make([]string, len(roles))
	for i, role := range roles {
		key := fmt.Sprintf("role%d", i)
		params[key] = role
		placeholders[i] = "{:" + key + "}"
	}
	err := app.DB().NewQuery(`
		SELECT 1 as v FROM roles
		WHERE user = {:userId} AND role IN (` + strings.Join(placeholders, ", ") + `)
		LIMIT 1
	`).Bind(params).One(&v)
	return err == nil
}

// holdsAnyRole reports whether userId is a member of the congregation in any
// role, publisher included. It answers "is this person one of ours", never
// "may this person see our data": that is AuthorizeByRole.
func holdsAnyRole(app core.App, userId, congregationId string) bool {
	var v struct {
		V int `db:"v"`
	}
	err := app.DB().NewQuery(`
		SELECT 1 AS v FROM roles WHERE user = {:user} AND congregation = {:congregation} LIMIT 1
	`).Bind(dbx.Params{"user": userId, "congregation": congregationId}).One(&v)
	return err == nil
}

// mayHoldLink reports whether the account is a member that can sign in.
func mayHoldLink(app core.App, userId, congregationId string) bool {
	var v struct {
		V int `db:"v"`
	}
	err := app.DB().NewQuery(`
		SELECT 1 AS v FROM roles r
		JOIN users u ON u.id = r.user
		WHERE r.user = {:user} AND r.congregation = {:congregation}
		  AND u.disabled = FALSE AND u.verified = TRUE
		LIMIT 1
	`).Bind(dbx.Params{"user": userId, "congregation": congregationId}).One(&v)
	return err == nil
}

// sharesCongregation reports whether viewer holds a staff role in a congregation
// where subject holds any role. It is one-way on purpose: staff see the
// publishers on their roster, and a publisher sees no user record. The names
// of a publisher's partners come from /assignments/mine instead.
func sharesCongregation(app core.App, viewer, subject string) bool {
	var v struct {
		V int `db:"v"`
	}
	err := app.DB().NewQuery(`
		SELECT 1 AS v FROM roles a
		JOIN roles b ON b.congregation = a.congregation
		WHERE a.user = {:viewer} AND a.role IN ` + staffRoleSQL + ` AND b.user = {:subject}
		LIMIT 1
	`).Bind(dbx.Params{"viewer": viewer, "subject": subject}).One(&v)
	return err == nil
}

// userInLinkCongregation reports whether userId holds a staff role in the
// congregation of the unexpired assignment linkId that opens for authId. A
// link shows who made it and who wrote its messages, never the publishers it
// was given to.
func userInLinkCongregation(app core.App, linkId, authId, userId string) bool {
	var v struct {
		V int `db:"v"`
	}
	err := app.DB().NewQuery(`
		SELECT 1 AS v FROM assignments a
		JOIN roles r ON r.congregation = a.congregation
		WHERE a.id = {:link} AND a.expiry_date > datetime('now') AND r.user = {:user}
			AND r.role IN ` + staffRoleSQL + ` AND ` + linkOpensTo + `
		LIMIT 1
	`).Bind(dbx.Params{"link": linkId, "user": userId, "auth": authId}).One(&v)
	return err == nil
}

// linkRecordOpensTo is linkOpensTo read off a link's own record, for its
// holder seeing the link itself: a deleted link is gone from the database by
// the time its realtime event goes out, and the map page waits for that event.
func linkRecordOpensTo(app core.App, link *core.Record, authId string) bool {
	congId := link.GetString("congregation")
	return !link.GetBool("accounts_only") || slices.Contains(link.GetStringSlice("assignees"), authId) ||
		(authId != "" && congId != "" && AuthorizeByRole(app, authId, congId))
}

// authorizedForAllCongregations checks that the user has a staff role in every congregation listed.
// Returns false for an empty list.
func authorizedForAllCongregations(app core.App, userId string, congIds []string) bool {
	if len(congIds) == 0 {
		return false
	}
	for _, congId := range congIds {
		if !AuthorizeByRole(app, userId, congId) {
			return false
		}
	}
	return true
}

var protectedCollections = map[string]bool{
	"messages":        true,
	"addresses":       true,
	"address_options": true,
}

// authorized validates link-id (takes precedence when present) or role access.
// Returns "" when access is granted, otherwise the forbidden error message.
func authorized(hasSuperuser bool, linkId string, auth *core.Record, authCheck func() bool, linkCheck func(linkId, authId string) bool, authErrMsg string) string {
	if hasSuperuser {
		return ""
	}
	if linkId != "" {
		if linkCheck(linkId, authID(auth)) {
			return ""
		}
		return "Unauthorized"
	}
	if auth != nil && authCheck() {
		return ""
	}
	return authErrMsg
}

// authorizeList validates access for a LIST request without advancing the
// hook chain — callers must call filterListResults before calling e.Next().
func authorizeList(e *core.RecordsListRequestEvent, authCheck func() bool, linkCheck func(linkId, authId string) bool) error {
	if msg := authorized(e.HasSuperuserAuth(), e.Request.Header.Get("link-id"), e.Auth, authCheck, linkCheck, "Unauthorized"); msg != "" {
		return apis.NewForbiddenError(msg, nil)
	}
	return nil
}

// authorizeView validates access for a VIEW request.
func authorizeView(e *core.RecordRequestEvent, authCheck func() bool, linkCheck func(linkId, authId string) bool) error {
	if msg := authorized(e.HasSuperuserAuth(), e.Request.Header.Get("link-id"), e.Auth, authCheck, linkCheck, "Auth required"); msg != "" {
		return apis.NewForbiddenError(msg, nil)
	}
	return e.Next()
}

// scopeEnrich applies a record's view scope to ?expand= and realtime, which the
// request hooks never see.
//
// An expanded record out of scope has its fields hidden rather than an error
// returned: expandFetch loads a relation for every row at once and only logs
// the error, so refusing one record would drop the expand for all of them. A
// realtime broadcast can be refused outright; PocketBase skips just that
// client's message.
func scopeEnrich(e *core.RecordEnrichEvent, authCheck func(auth *core.Record) bool, linkCheck func(linkId, authId string) bool) error {
	info := e.RequestInfo
	if info == nil || (info.Context != core.RequestInfoContextExpand && info.Context != core.RequestInfoContextRealtime) {
		return e.Next()
	}

	check := func() bool { return authCheck(info.Auth) }
	if authorized(info.HasSuperuserAuth(), info.Headers["link_id"], info.Auth, check, linkCheck, "Unauthorized") == "" {
		return e.Next()
	}

	if info.Context == core.RequestInfoContextRealtime {
		return apis.NewForbiddenError("Unauthorized", nil)
	}
	e.Record.Hide(e.Record.Collection().Fields.FieldNames()...)
	return e.Next()
}

// linkMapListAuth validates map access for LIST requests.
// If link-id is present it takes precedence and must be valid; otherwise role check is used.
// All map IDs present in the filter must be authorized.
func linkMapListAuth(e *core.RecordsListRequestEvent, app core.App) error {
	mapIds := uniqueStrings(extractIdsFromFilter(mapIdPattern, e.Request.URL.Query().Get("filter")))
	if err := authorizeList(e,
		func() bool { return len(mapIds) > 0 && authorizeUserForMaps(app, e.Auth.Id, mapIds) },
		// A link-id is scoped to exactly one map; reject multi-map filters.
		func(linkId, authId string) bool {
			return len(mapIds) == 1 && AuthorizeLinkAccess(app, linkId, authId, mapIds[0])
		},
	); err != nil {
		return err
	}
	if e.HasSuperuserAuth() {
		return e.Next()
	}

	keep, err := mapScopeKeep(app, e.Auth, e.Request.Header.Get("link-id"))
	if err != nil {
		return apis.NewForbiddenError("Unauthorized", nil)
	}
	filterListResults(e, keep)
	return e.Next()
}

// RegisterAuthHooks registers authorization hooks for all create/update/delete operations
// and list/view hooks that replace @collection joins with efficient indexed queries.
func RegisterAuthHooks(app core.App) {
	// --- List/View hooks (post-query authorization) ---

	// Realtime subscribe: validate link-id authorization at subscribe time.
	// PB's built-in filter check (realtimeCanAccessRecord) handles per-event scoping.
	app.OnRealtimeSubscribeRequest().BindFunc(func(e *core.RealtimeSubscribeRequestEvent) error {
		if e.HasSuperuserAuth() {
			return e.Next()
		}

		// The SDK sends every subscription of a client at once, often one per
		// map card, so each scope is loaded once per request.
		scopes := map[string][]string{}
		scopeFor := func(linkId string) []string {
			ids, ok := scopes[linkId]
			if !ok {
				ids, _ = resolveMapScopeIDs(app, e.Auth, linkId)
				scopes[linkId] = ids
			}
			return ids
		}

		filtered := make([]string, 0, len(e.Subscriptions))
		for _, sub := range e.Subscriptions {
			collName := sub
			if idx := strings.IndexByte(sub, '?'); idx >= 0 {
				collName = sub[:idx]
			}
			collName = strings.SplitN(collName, "/", 2)[0]
			// A collection answers to its id as well as its name, and
			// PocketBase broadcasts under both, so the check must not depend
			// on which one the client wrote.
			if collection, err := app.FindCachedCollectionByNameOrId(collName); err == nil {
				collName = collection.Name
			}

			if !protectedCollections[collName] {
				filtered = append(filtered, sub)
				continue
			}

			// Appended verbatim: the string is the client's SSE channel name.
			if validateSubscription(app, collName, sub, scopeFor) {
				filtered = append(filtered, sub)
			}
		}

		e.Subscriptions = filtered
		return e.Next()
	})

	// messages LIST: auth user needs role in congregation, link-id needs map assignment.
	app.OnRecordsListRequest("messages").BindFunc(func(e *core.RecordsListRequestEvent) error {
		return linkMapListAuth(e, app)
	})

	// addresses LIST + address_options LIST: validate map access.
	app.OnRecordsListRequest("addresses").BindFunc(func(e *core.RecordsListRequestEvent) error {
		return linkMapListAuth(e, app)
	})
	app.OnRecordsListRequest("address_options").BindFunc(func(e *core.RecordsListRequestEvent) error {
		return linkMapListAuth(e, app)
	})

	// maps LIST: auth user must have role in every congregation referenced by the filter.
	app.OnRecordsListRequest("maps").BindFunc(func(e *core.RecordsListRequestEvent) error {
		if e.HasSuperuserAuth() {
			return e.Next()
		}
		if e.Auth == nil {
			return apis.NewForbiddenError("Auth required", nil)
		}
		filter := e.Request.URL.Query().Get("filter")
		congIds := uniqueStrings(extractIdsFromFilter(congIdPattern, filter))
		for _, territoryId := range uniqueStrings(extractIdsFromFilter(territoryIdPattern, filter)) {
			if cid := getTerritoryCongregation(app, territoryId); cid != "" {
				congIds = append(congIds, cid)
			}
		}
		congIds = uniqueStrings(congIds)
		if len(congIds) == 0 {
			return apis.NewForbiddenError("Missing congregation or territory filter", nil)
		}
		if !authorizedForAllCongregations(app, e.Auth.Id, congIds) {
			return apis.NewForbiddenError("Unauthorized", nil)
		}

		keep, err := congregationScopeKeep(app, e.Auth.Id)
		if err != nil {
			return apis.NewForbiddenError("Unauthorized", nil)
		}
		filterListResults(e, keep)
		return e.Next()
	})

	// territories LIST: auth user must have role in every congregation referenced by the filter.
	app.OnRecordsListRequest("territories").BindFunc(func(e *core.RecordsListRequestEvent) error {
		if e.HasSuperuserAuth() {
			return e.Next()
		}
		if e.Auth == nil {
			return apis.NewForbiddenError("Auth required", nil)
		}
		filter := e.Request.URL.Query().Get("filter")
		congIds := uniqueStrings(extractIdsFromFilter(congIdPattern, filter))
		if len(congIds) == 0 {
			return apis.NewForbiddenError("Missing congregation filter", nil)
		}
		if !authorizedForAllCongregations(app, e.Auth.Id, congIds) {
			return apis.NewForbiddenError("Unauthorized", nil)
		}

		keep, err := congregationScopeKeep(app, e.Auth.Id)
		if err != nil {
			return apis.NewForbiddenError("Unauthorized", nil)
		}
		filterListResults(e, keep)
		return e.Next()
	})

	// territories VIEW: validate role or link-id for the territory's congregation.
	app.OnRecordViewRequest("territories").BindFunc(func(e *core.RecordRequestEvent) error {
		congId := e.Record.GetString("congregation")
		return authorizeView(e,
			func() bool {
				return congId != "" && AuthorizeByRole(app, e.Auth.Id, congId)
			},
			func(linkId, authId string) bool {
				return congId != "" && AuthorizeLinkForCongregation(app, linkId, authId, congId)
			},
		)
	})

	// address_options VIEW: validate role or link-id for the record's map.
	app.OnRecordViewRequest("address_options").BindFunc(func(e *core.RecordRequestEvent) error {
		mapId := e.Record.GetString("map")
		return authorizeView(e,
			func() bool {
				return authorizeUserForMap(app, e.Auth.Id, mapId)
			},
			func(linkId, authId string) bool {
				return mapId != "" && AuthorizeLinkAccess(app, linkId, authId, mapId)
			},
		)
	})

	// maps VIEW: validate role or link-id for this map.
	app.OnRecordViewRequest("maps").BindFunc(func(e *core.RecordRequestEvent) error {
		return authorizeView(e,
			func() bool {
				congId := e.Record.GetString("congregation")
				return congId != "" && AuthorizeByRole(app, e.Auth.Id, congId)
			},
			func(linkId, authId string) bool {
				return AuthorizeLinkAccess(app, linkId, authId, e.Record.Id)
			},
		)
	})

	// users LIST: the rule admits only superusers; this keeps a rolled-back rule
	// admin-only.
	app.OnRecordsListRequest("users").BindFunc(func(e *core.RecordsListRequestEvent) error {
		if e.HasSuperuserAuth() {
			return e.Next()
		}
		if e.Auth == nil {
			return apis.NewForbiddenError("Auth required", nil)
		}
		if !hasRoleAnywhere(app, e.Auth.Id, "administrator") {
			return apis.NewForbiddenError("Administrator access required", nil)
		}
		return e.Next()
	})

	// congregations VIEW: validate role or link-id for the congregation.
	app.OnRecordViewRequest("congregations").BindFunc(func(e *core.RecordRequestEvent) error {
		return authorizeView(e,
			func() bool {
				return AuthorizeByRole(app, e.Auth.Id, e.Record.Id)
			},
			func(linkId, authId string) bool {
				return AuthorizeLinkForCongregation(app, linkId, authId, e.Record.Id)
			},
		)
	})

	// maps, territories and congregations: the same scope as their view hooks.
	app.OnRecordEnrich("maps").BindFunc(func(e *core.RecordEnrichEvent) error {
		congId := e.Record.GetString("congregation")
		return scopeEnrich(e,
			func(auth *core.Record) bool { return congId != "" && AuthorizeByRole(app, auth.Id, congId) },
			func(linkId, authId string) bool { return AuthorizeLinkAccess(app, linkId, authId, e.Record.Id) },
		)
	})
	app.OnRecordEnrich("territories").BindFunc(func(e *core.RecordEnrichEvent) error {
		congId := e.Record.GetString("congregation")
		return scopeEnrich(e,
			func(auth *core.Record) bool { return congId != "" && AuthorizeByRole(app, auth.Id, congId) },
			func(linkId, authId string) bool {
				return congId != "" && AuthorizeLinkForCongregation(app, linkId, authId, congId)
			},
		)
	})
	app.OnRecordEnrich("congregations").BindFunc(func(e *core.RecordEnrichEvent) error {
		return scopeEnrich(e,
			func(auth *core.Record) bool { return AuthorizeByRole(app, auth.Id, e.Record.Id) },
			func(linkId, authId string) bool {
				return AuthorizeLinkForCongregation(app, linkId, authId, e.Record.Id)
			},
		)
	})

	// users: oneself and those sharing a congregation, as the roster needs.
	app.OnRecordEnrich("users").BindFunc(func(e *core.RecordEnrichEvent) error {
		userId := e.Record.Id
		return scopeEnrich(e,
			func(auth *core.Record) bool {
				return auth.Id == userId || sharesCongregation(app, auth.Id, userId)
			},
			func(linkId, authId string) bool { return userInLinkCongregation(app, linkId, authId, userId) },
		)
	})

	// assignments: a record's id is the link token, and nothing else scopes a
	// realtime subscription to this collection, so without this any signed-in
	// account could listen for other congregations' links. Open to the
	// congregation's staff, to the accounts on the link, and to its holder.
	app.OnRecordEnrich("assignments").BindFunc(func(e *core.RecordEnrichEvent) error {
		record := e.Record
		congId := record.GetString("congregation")
		return scopeEnrich(e,
			func(auth *core.Record) bool {
				return auth.Id == record.GetString("user") || slices.Contains(record.GetStringSlice("assignees"), auth.Id) ||
					(congId != "" && AuthorizeByRole(app, auth.Id, congId))
			},
			func(linkId, authId string) bool { return linkId == record.Id && linkRecordOpensTo(app, record, authId) },
		)
	})

	// roles: the same scope as the roles list, a member's own row or the roster
	// of a congregation they are staff in.
	app.OnRecordEnrich("roles").BindFunc(func(e *core.RecordEnrichEvent) error {
		record := e.Record
		congId := record.GetString("congregation")
		return scopeEnrich(e,
			func(auth *core.Record) bool {
				return auth.Id == record.GetString("user") || (congId != "" && AuthorizeByRole(app, auth.Id, congId))
			},
			func(_, _ string) bool { return false },
		)
	})

	// The subscribe check runs once, so without this an open connection keeps
	// receiving a map's rows after its link expires or the role is removed.
	for name := range protectedCollections {
		app.OnRecordEnrich(name).BindFunc(func(e *core.RecordEnrichEvent) error {
			mapId := e.Record.GetString("map")
			return scopeEnrich(e,
				func(auth *core.Record) bool { return authorizeUserForMap(app, auth.Id, mapId) },
				func(linkId, authId string) bool { return AuthorizeLinkAccess(app, linkId, authId, mapId) },
			)
		})
	}

	// options LIST: validate auth user has role in every congregation in the filter,
	// or link-id belongs to the single congregation queried.
	app.OnRecordsListRequest("options").BindFunc(func(e *core.RecordsListRequestEvent) error {
		filter := e.Request.URL.Query().Get("filter")
		congIds := uniqueStrings(extractIdsFromFilter(congIdPattern, filter))
		if err := authorizeList(e,
			func() bool {
				return authorizedForAllCongregations(app, e.Auth.Id, congIds)
			},
			// A link-id is congregation-scoped; reject multi-congregation filters.
			func(linkId, authId string) bool {
				return len(congIds) == 1 && AuthorizeLinkForCongregation(app, linkId, authId, congIds[0])
			},
		); err != nil {
			return err
		}
		if e.HasSuperuserAuth() {
			return e.Next()
		}

		var keep func(*core.Record) bool
		if linkId := e.Request.Header.Get("link-id"); linkId != "" {
			// Already validated above as exactly one authorized congregation.
			congId := congIds[0]
			keep = func(r *core.Record) bool { return r.GetString("congregation") == congId }
		} else {
			k, err := congregationScopeKeep(app, e.Auth.Id)
			if err != nil {
				return apis.NewForbiddenError("Unauthorized", nil)
			}
			keep = k
		}
		filterListResults(e, keep)
		return e.Next()
	})

	// options VIEW: validate role or link-id for the option's congregation.
	app.OnRecordViewRequest("options").BindFunc(func(e *core.RecordRequestEvent) error {
		congId := e.Record.GetString("congregation")
		return authorizeView(e,
			func() bool {
				return congId != "" && AuthorizeByRole(app, e.Auth.Id, congId)
			},
			func(linkId, authId string) bool {
				return congId != "" && AuthorizeLinkForCongregation(app, linkId, authId, congId)
			},
		)
	})

	// roles LIST: auth user must have a staff role in every congregation referenced by the filter.
	app.OnRecordsListRequest("roles").BindFunc(func(e *core.RecordsListRequestEvent) error {
		if e.HasSuperuserAuth() {
			return e.Next()
		}
		if e.Auth == nil {
			return apis.NewForbiddenError("Auth required", nil)
		}
		filter := e.Request.URL.Query().Get("filter")
		congIds := uniqueStrings(extractIdsFromFilter(congIdPattern, filter))

		keep, err := ownOrStaffScopeKeep(app, e.Auth.Id)
		if err != nil {
			return apis.NewForbiddenError("Unauthorized", nil)
		}

		if len(congIds) > 0 {
			if !authorizedForAllCongregations(app, e.Auth.Id, congIds) {
				return apis.NewForbiddenError("Unauthorized", nil)
			}
			filterListResults(e, keep)
			return e.Next()
		}
		// user= filter only: allow if querying own roles
		userId := extractUserIdFromFilter(filter)
		if userId == e.Auth.Id {
			filterListResults(e, keep)
			return e.Next()
		}
		return apis.NewForbiddenError("Unauthorized", nil)
	})

	// users VIEW: the same scope as the enrich hook.
	app.OnRecordViewRequest("users").BindFunc(func(e *core.RecordRequestEvent) error {
		if e.HasSuperuserAuth() {
			return e.Next()
		}
		if e.Auth == nil {
			return apis.NewForbiddenError("Auth required", nil)
		}
		if e.Auth.Id != e.Record.Id && !sharesCongregation(app, e.Auth.Id, e.Record.Id) {
			return apis.NewForbiddenError("Not an account in your congregations.", nil)
		}
		return e.Next()
	})

	// assignments LIST: auth user must have role in the map's congregation or be querying own assignments.
	app.OnRecordsListRequest("assignments").BindFunc(func(e *core.RecordsListRequestEvent) error {
		if e.HasSuperuserAuth() {
			return e.Next()
		}
		if e.Auth == nil {
			return apis.NewForbiddenError("Auth required", nil)
		}
		filter := e.Request.URL.Query().Get("filter")
		mapIds := extractIdsFromFilter(mapIdPattern, filter)

		keep, err := ownOrStaffScopeKeep(app, e.Auth.Id)
		if err != nil {
			return apis.NewForbiddenError("Unauthorized", nil)
		}

		if len(mapIds) > 0 {
			if !authorizeUserForMaps(app, e.Auth.Id, mapIds) {
				return apis.NewForbiddenError("Unauthorized", nil)
			}
			filterListResults(e, keep)
			return e.Next()
		}
		// user= filter: allow self-query or admin/conductor
		userId := extractUserIdFromFilter(filter)
		if userId == e.Auth.Id {
			filterListResults(e, keep)
			return e.Next()
		}
		if !hasRoleAnywhere(app, e.Auth.Id, "administrator", "conductor") {
			return apis.NewForbiddenError("Unauthorized", nil)
		}
		filterListResults(e, keep)
		return e.Next()
	})

	// assignments VIEW: link-id takes precedence when present; otherwise role check.
	app.OnRecordViewRequest("assignments").BindFunc(func(e *core.RecordRequestEvent) error {
		congId := e.Record.GetString("congregation")
		return authorizeView(e,
			func() bool { return congId != "" && AuthorizeByRole(app, e.Auth.Id, congId) },
			func(linkId, authId string) bool {
				return linkId == e.Record.Id && linkRecordOpensTo(app, e.Record, authId)
			},
		)
	})

	// --- Create/Update/Delete hooks (pre-operation authorization) ---

	// Pattern A: Any staff role OR link access
	// messages create
	// (addresses/address_options create/update/delete go through the custom
	// /address/* routes, not this generic API — their createRule/updateRule/
	// deleteRule are superuser-only, so hooks registered here would never run.)
	app.OnRecordCreateRequest("messages").BindFunc(func(e *core.RecordRequestEvent) error {
		return authOrLink(e, app)
	})
	app.OnRecordCreateRequest("messages").BindFunc(func(e *core.RecordRequestEvent) error {
		return settleMessage(e, app)
	})

	// Pattern B: Administrator only
	// maps create/update/delete
	//
	// createRule only requires a logged-in caller, so without this hook any
	// account could add maps to another congregation's territory.
	app.OnRecordCreateRequest("maps").BindFunc(func(e *core.RecordRequestEvent) error {
		congId := getCongId(e, false)
		if !e.HasSuperuserAuth() {
			if err := requireTerritoryInCongregation(app, e.Record, congId); err != nil {
				return err
			}
		}
		return adminOnly(e, app, congId)
	})
	app.OnRecordUpdateRequest("maps").BindFunc(func(e *core.RecordRequestEvent) error {
		// adminOnly authorises against the congregation the map belongs to now,
		// so a change of congregation escapes it — and, moved together with the
		// territory, slips past the check below too. No route moves a map
		// between congregations.
		if !e.HasSuperuserAuth() {
			if original := e.Record.Original(); original != nil &&
				e.Record.GetString("congregation") != original.GetString("congregation") {
				return apis.NewBadRequestError("A map cannot be moved to another congregation", nil)
			}
			if err := requireTerritoryInCongregation(app, e.Record, e.Record.GetString("congregation")); err != nil {
				return err
			}
		}
		return adminOnly(e, app, getCongId(e, true))
	})
	app.OnRecordDeleteRequest("maps").BindFunc(func(e *core.RecordRequestEvent) error {
		return adminOnly(e, app, getCongId(e, true))
	})

	// messages update/delete
	app.OnRecordUpdateRequest("messages").BindFunc(func(e *core.RecordRequestEvent) error {
		return adminOnly(e, app, getCongId(e, true))
	})
	// The check above looks at the congregation the record had, as for roles.
	app.OnRecordUpdateRequest("messages").BindFunc(func(e *core.RecordRequestEvent) error {
		return settleMessageUpdate(e)
	})
	app.OnRecordDeleteRequest("messages").BindFunc(func(e *core.RecordRequestEvent) error {
		return adminOnly(e, app, getCongId(e, true))
	})

	// roles create/update/delete
	app.OnRecordCreateRequest("roles").BindFunc(func(e *core.RecordRequestEvent) error {
		return adminOnly(e, app, getCongId(e, false))
	})
	app.OnRecordUpdateRequest("roles").BindFunc(func(e *core.RecordRequestEvent) error {
		return adminOnly(e, app, getCongId(e, true))
	})
	// A role row is one person's place in one congregation, and only the role
	// on it changes. The check above looks at the congregation the row had,
	// so a row moved to another congregation would carry its role into a
	// place the caller has no say over.
	app.OnRecordUpdateRequest("roles").BindFunc(func(e *core.RecordRequestEvent) error {
		if e.HasSuperuserAuth() {
			return e.Next()
		}
		if original := e.Record.Original(); original != nil &&
			(e.Record.GetString("congregation") != original.GetString("congregation") ||
				e.Record.GetString("user") != original.GetString("user")) {
			return apis.NewBadRequestError("A role cannot be moved to another congregation or person", nil)
		}
		return e.Next()
	})
	app.OnRecordUpdateRequest("roles").BindFunc(func(e *core.RecordRequestEvent) error {
		return keepLastAdministrator(e, app, false)
	})
	app.OnRecordDeleteRequest("roles").BindFunc(func(e *core.RecordRequestEvent) error {
		return adminOnly(e, app, getCongId(e, true))
	})
	app.OnRecordDeleteRequest("roles").BindFunc(func(e *core.RecordRequestEvent) error {
		return keepLastAdministrator(e, app, true)
	})

	// territories create/update/delete
	app.OnRecordCreateRequest("territories").BindFunc(func(e *core.RecordRequestEvent) error {
		return adminOnly(e, app, getCongId(e, false))
	})
	app.OnRecordUpdateRequest("territories").BindFunc(func(e *core.RecordRequestEvent) error {
		return adminOnly(e, app, getCongId(e, true))
	})
	app.OnRecordUpdateRequest("territories").BindFunc(func(e *core.RecordRequestEvent) error {
		if original := e.Record.Original(); !e.HasSuperuserAuth() && original != nil &&
			e.Record.GetString("congregation") != original.GetString("congregation") {
			return apis.NewBadRequestError("A territory cannot be moved to another congregation", nil)
		}
		return e.Next()
	})
	app.OnRecordDeleteRequest("territories").BindFunc(func(e *core.RecordRequestEvent) error {
		return adminOnly(e, app, getCongId(e, true))
	})

	// congregations update — congregation ID is the record ID itself
	app.OnRecordUpdateRequest("congregations").BindFunc(func(e *core.RecordRequestEvent) error {
		return adminOnly(e, app, e.Record.Id)
	})

	// Pattern C: Administrator or conductor
	// assignments create/delete
	app.OnRecordCreateRequest("assignments").BindFunc(func(e *core.RecordRequestEvent) error {
		return adminOrConductor(e, app, getCongId(e, false))
	})
	// The role above is checked against the congregation the record names, so
	// the map has to be one of that congregation's: a link is a key to its
	// map, and would otherwise open a map the caller has no role for. Who
	// made the link is the caller, whatever the request says.
	app.OnRecordCreateRequest("assignments").BindFunc(func(e *core.RecordRequestEvent) error {
		if e.HasSuperuserAuth() {
			return e.Next()
		}
		if !mapInCongregation(app, e.Record.GetString("map"), getCongId(e, false)) {
			return apis.NewBadRequestError("Invalid map", nil)
		}
		if e.Auth != nil {
			e.Record.Set("user", e.Auth.Id)
		}
		return e.Next()
	})
	// A link can only be given to a member of its congregation, publishers
	// included: an assignee's "My maps" would otherwise reach a map in a
	// congregation that never added them.
	app.OnRecordCreateRequest("assignments").BindFunc(func(e *core.RecordRequestEvent) error {
		if e.HasSuperuserAuth() {
			return e.Next()
		}
		congId := getCongId(e, false)
		for _, assignee := range e.Record.GetStringSlice("assignees") {
			if !mayHoldLink(app, assignee, congId) {
				return apis.NewBadRequestError("An assignee is not a member of this congregation", nil)
			}
		}
		return e.Next()
	})
	// Whoever holds a link can open its map, so the end date the browser sends
	// is held to the longest a link of its type may last. It is the longest
	// any congregation may set, not this one's hours, which a page open since
	// they changed would not know; the hour's grace covers a phone clock that
	// runs fast. assignments has no update rule, so a link's end is set here.
	app.OnRecordCreateRequest("assignments").BindFunc(func(e *core.RecordRequestEvent) error {
		if e.HasSuperuserAuth() {
			return e.Next()
		}
		limit := links.MaxNormalHours * time.Hour
		if e.Record.GetString("type") == "personal" {
			limit = links.MaxPersonalDays * 24 * time.Hour
		}
		if e.Record.GetDateTime("expiry_date").Time().After(time.Now().Add(limit + time.Hour)) {
			return apis.NewBadRequestError("The link lasts too long", nil)
		}
		return e.Next()
	})
	app.OnRecordDeleteRequest("assignments").BindFunc(func(e *core.RecordRequestEvent) error {
		return adminOrConductor(e, app, getCongId(e, true))
	})

	registerGroupHooks(app)
}
