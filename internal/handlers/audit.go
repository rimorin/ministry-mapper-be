package handlers

import (
	"ministry-mapper/internal/audit"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// Custom data on an address, never saved: it carries the account, link and
// source behind a change to LogAddressStatusChange.
const (
	changedByUserKey  = "audit_user"
	changedViaLinkKey = "audit_link"
	changedFromKey    = "audit_source"
)

func tagAddressActor(c *core.RequestEvent, address *core.Record) {
	address.Set(changedByUserKey, authID(c.Auth))
	address.Set(changedViaLinkKey, c.Request.Header.Get("link-id"))
	address.Set(changedFromKey, audit.Source(c))
}

// mapName is how an audit summary names a map: its address and territory.
func mapName(app core.App, mapID string) string {
	var m struct {
		Description string `db:"description"`
		Territory   string `db:"territory"`
	}
	err := app.DB().NewQuery(`
		SELECT m.description, COALESCE(t.code, '') AS territory
		FROM maps m LEFT JOIN territories t ON t.id = m.territory
		WHERE m.id = {:id}
	`).Bind(dbx.Params{"id": mapID}).One(&m)
	if err != nil {
		return mapID
	}
	if m.Territory == "" {
		return m.Description
	}
	return m.Description + " (" + m.Territory + ")"
}
