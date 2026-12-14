package handlers

import (
	"errors"
	"fmt"
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"ministry-mapper/internal/authz"
)

// serverError wraps a raw infrastructure error so PocketBase responds with HTTP 500
// and the Sentry middleware captures the real cause via the causer interface.
type serverError struct{ cause error }

func (e *serverError) Error() string { return e.cause.Error() }
func (e *serverError) Cause() error  { return e.cause }
func (e *serverError) Unwrap() error {
	return router.NewInternalServerError("Something went wrong while processing your request.", nil)
}

func newServerError(cause error) error { return &serverError{cause: cause} }

// wrapTransactionError passes through business-logic ApiErrors (400/403/404) unchanged
// and wraps all other errors in a serverError so Sentry captures the real cause.
// Use after RunInTransaction when the transaction body can return both types.
func wrapTransactionError(err error) error {
	var apiErr *router.ApiError
	if errors.As(err, &apiErr) {
		return err
	}
	return newServerError(err)
}

// authID returns "" for superuser auth since there's no matching users record
// for a "changed_by" relation to point to.
func authID(auth *core.Record) string {
	if auth == nil || auth.Collection().Name == core.CollectionNameSuperusers {
		return ""
	}
	return auth.Id
}

// authEmail is the actor's email for audit logs, superusers included.
func authEmail(auth *core.Record) string {
	if auth == nil {
		return ""
	}
	return auth.Email()
}

// userEmail is a user's email for audit logs, or "" if there is no such user.
func userEmail(app core.App, id string) string {
	if id == "" {
		return ""
	}
	user, err := app.FindRecordById("users", id)
	if err != nil {
		return ""
	}
	return user.Email()
}

func fetchAddressByCode(app core.App, code string, mapId string) (*core.Record, error) {
	return app.FindFirstRecordByFilter("addresses", "code = {:code} && map = {:map}", dbx.Params{"code": code, "map": mapId})
}

func fetchAddressesByCode(app core.App, code string, mapId string) ([]*core.Record, error) {
	return app.FindRecordsByFilter("addresses", "code = {:code} && map = {:map}", "", 0, 0, dbx.Params{"code": code, "map": mapId})
}

func fetchAddressesByMap(app core.App, mapId string) ([]*core.Record, error) {
	return app.FindRecordsByFilter("addresses", "map = {:id}", "", 0, 0, dbx.Params{"id": mapId})
}

// fetchMapFloors returns the distinct floor levels for a given map.
func fetchMapFloors(app core.App, mapId string) ([]int, error) {
	floors := []struct {
		Level int `db:"floor"`
	}{}
	err := app.DB().NewQuery("SELECT DISTINCT floor FROM addresses WHERE map = {:id}").Bind(dbx.Params{"id": mapId}).All(&floors)
	if err != nil {
		return nil, err
	}
	result := make([]int, len(floors))
	for i, floor := range floors {
		result[i] = int(floor.Level)
	}
	return result, nil
}

// fetchMapScalar runs an aggregate query selecting a single int column `v`
// for the given map, defaulting to 1 when the result is 0/NULL.
func fetchMapScalar(app core.App, sql string, mapId string) (int, error) {
	result := struct {
		V int `db:"v"`
	}{}
	err := app.DB().NewQuery(sql).Bind(dbx.Params{"map": mapId}).One(&result)
	if result.V == 0 {
		result.V = 1
	}
	return result.V, err
}

// fetchMapMaxSequence returns the maximum address sequence for a map, defaulting to 1.
func fetchMapMaxSequence(app core.App, mapId string) (int, error) {
	return fetchMapScalar(app, "SELECT MAX(sequence) as v FROM addresses WHERE map = {:map}", mapId)
}

func fetchMapData(app core.App, mapId string) (*core.Record, error) {
	return app.FindRecordById("maps", mapId)
}

var (
	staffRoles   = authz.StaffRoles
	staffRoleSQL = authz.StaffRoleSQL
)

// AuthorizeByRole checks if userId has one of the specified roles in the given congregation.
// If no allowedRoles are provided, any staff role grants access.
func AuthorizeByRole(app core.App, userId string, congregationId string, allowedRoles ...string) bool {
	var v struct {
		V int `db:"v"`
	}

	if len(allowedRoles) == 0 {
		allowedRoles = staffRoles
	}

	params := dbx.Params{"userId": userId, "congId": congregationId}
	placeholders := make([]string, len(allowedRoles))
	for i, role := range allowedRoles {
		key := fmt.Sprintf("role%d", i)
		params[key] = role
		placeholders[i] = "{:" + key + "}"
	}

	query := fmt.Sprintf(`
		SELECT 1 as v FROM roles
		WHERE user = {:userId} AND congregation = {:congId} AND role IN (%s)
		LIMIT 1
	`, strings.Join(placeholders, ", "))

	err := app.DB().NewQuery(query).Bind(params).One(&v)
	return err == nil
}

// linkOpensTo is the condition, on assignments a, that the caller {:auth} may
// use the link: one kept to its accounts opens only for those accounts and the
// congregation's staff, so a copy passed on opens nothing. {:auth} is "" for a
// caller who is not signed in.
var linkOpensTo = `(NOT a.accounts_only
	OR EXISTS (SELECT 1 FROM json_each(a.assignees) WHERE value = {:auth})
	OR EXISTS (SELECT 1 FROM roles r WHERE r.user = {:auth} AND r.congregation = a.congregation
		AND r.role IN ` + staffRoleSQL + `))`

type openedLink struct {
	Map          string `db:"map"`
	Congregation string `db:"congregation"`
}

// openLink loads an unexpired link that authId may use.
func openLink(app core.App, linkId, authId string) (openedLink, bool) {
	var link openedLink
	err := app.DB().NewQuery(`
		SELECT a.map, a.congregation FROM assignments a
		WHERE a.id = {:link} AND a.expiry_date > datetime('now') AND ` + linkOpensTo + `
		LIMIT 1
	`).Bind(dbx.Params{"link": linkId, "auth": authId}).One(&link)
	return link, err == nil
}

// AuthorizeLinkAccess checks that a link opens the given map for authId.
func AuthorizeLinkAccess(app core.App, linkId, authId, mapId string) bool {
	link, ok := openLink(app, linkId, authId)
	return ok && link.Map == mapId
}

// AuthorizeLinkForCongregation checks that a link of the given congregation
// opens for authId.
func AuthorizeLinkForCongregation(app core.App, linkId, authId, congregationId string) bool {
	link, ok := openLink(app, linkId, authId)
	return ok && link.Congregation == congregationId
}

// AuthorizeMapAccess checks if the request has access to the given map.
// If link-id is present it takes precedence and must be valid; otherwise role check is used.
func AuthorizeMapAccess(c *core.RequestEvent, app core.App, mapId string) bool {
	if c.HasSuperuserAuth() {
		return true
	}
	linkId := c.Request.Header.Get("link-id")
	if linkId != "" {
		return AuthorizeLinkAccess(app, linkId, authID(c.Auth), mapId)
	}
	return c.Auth != nil && authorizeUserForMap(app, c.Auth.Id, mapId)
}

// resolveActor returns the identity to attribute an address change to, derived
// server-side rather than trusted from the request body: the authenticated
// user's name, or the linked assignment's publisher name for link-id access.
func resolveActor(c *core.RequestEvent, app core.App) string {
	if c.Auth != nil {
		return c.Auth.GetString("name")
	}
	linkId := c.Request.Header.Get("link-id")
	if linkId == "" {
		return ""
	}
	assignment, err := app.FindRecordById("assignments", linkId)
	if err != nil {
		return ""
	}
	return assignment.GetString("publisher")
}

// authorizeUserForMap checks if userId has a staff role in the map's congregation.
func authorizeUserForMap(app core.App, userId string, mapId string) bool {
	var v struct {
		V int `db:"v"`
	}
	err := app.DB().NewQuery(`
		SELECT 1 as v FROM roles r
		JOIN maps m ON m.congregation = r.congregation
		WHERE m.id = {:mapId} AND r.user = {:userId} AND r.role IN ` + staffRoleSQL + `
		LIMIT 1
	`).Bind(dbx.Params{"mapId": mapId, "userId": userId}).One(&v)
	return err == nil
}

// authorizeUserForMaps checks if userId has a staff role in the congregation of every
// map in mapIds using a single query. Returns true only if all maps are authorized.
func authorizeUserForMaps(app core.App, userId string, mapIds []string) bool {
	if len(mapIds) == 0 {
		return false
	}
	unique := make(map[string]struct{}, len(mapIds))
	for _, id := range mapIds {
		unique[id] = struct{}{}
	}
	params := dbx.Params{"userId": userId}
	placeholders := make([]string, 0, len(unique))
	i := 0
	for id := range unique {
		key := fmt.Sprintf("m%d", i)
		params[key] = id
		placeholders = append(placeholders, "{:"+key+"}")
		i++
	}
	var result struct {
		Cnt int `db:"cnt"`
	}
	err := app.DB().NewQuery(
		`SELECT COUNT(DISTINCT m.id) as cnt FROM roles r
		JOIN maps m ON m.congregation = r.congregation
		WHERE m.id IN (` + strings.Join(placeholders, ",") + `) AND r.user = {:userId} AND r.role IN ` + staffRoleSQL,
	).Bind(params).One(&result)
	return err == nil && result.Cnt == len(unique)
}

func fetchDefaultCongregationOption(app core.App, congregation string) (*core.Record, error) {
	return app.FindFirstRecordByFilter("options", "congregation = {:congregation} && is_default = 1", dbx.Params{"congregation": congregation})
}

func fetchMapAddressCodes(app core.App, mapId string, floor int) ([]*core.Record, error) {
	return app.FindRecordsByFilter("addresses", "floor = {:floor} && map = {:id}", "", 0, 0, dbx.Params{"id": mapId, "floor": floor})
}

// fetchMapMaxFloor returns the highest floor number for a map, defaulting to 1.
func fetchMapMaxFloor(app core.App, mapId string) (int, error) {
	return fetchMapScalar(app, "SELECT MAX(floor) as v FROM addresses WHERE map = {:map}", mapId)
}

// fetchMapLowestFloor returns the lowest floor number for a map, defaulting to 1.
func fetchMapLowestFloor(app core.App, mapId string) (int, error) {
	return fetchMapScalar(app, "SELECT MIN(floor) as v FROM addresses WHERE map = {:map}", mapId)
}
