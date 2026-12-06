package handlers

import (
	"net/http"
	"slices"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

type inboxThread struct {
	Map       string `json:"map"`
	MapName   any    `json:"map_name"`
	Territory string `json:"territory"`
	Unread    int    `json:"unread"`
	Message   string `json:"message"`
	CreatedBy string `json:"created_by"`
	Created   string `json:"created"`
}

// inboxTopic is not a collection. Messages may only be followed one map at a
// time, so this topic tells a congregation's administrators that their inbox
// changed, and the route says how.
const inboxTopic = "message-inbox/*"

// NudgeInbox tells the congregation's administrators to load the inbox again
// when a message from a publisher or conductor enters or leaves it: one
// arrives, is read, or goes while unread.
func NudgeInbox(e *core.RecordEvent) error {
	unread := func(r *core.Record) bool {
		return r.GetString("type") != "administrator" && !r.GetBool("read")
	}
	changed := unread(e.Record)
	if e.Type == core.ModelEventTypeUpdate {
		changed = changed != unread(e.Record.Original())
	}
	if changed {
		var admins []string
		err := e.App.DB().NewQuery(`SELECT user FROM roles WHERE congregation = {:congregation} AND role = 'administrator'`).
			Bind(dbx.Params{"congregation": e.Record.GetString("congregation")}).Column(&admins)
		if err != nil {
			e.App.Logger().Error("NudgeInbox: administrators", "error", err)
		}
		nudge(e.App, inboxTopic, func(userId string) bool { return slices.Contains(admins, userId) })
	}
	return e.Next()
}

// HandleGetMessageInbox lists, for a congregation's administrators, the maps
// with messages from publishers and conductors nobody has read yet, newest
// first, each with its latest such message. It is a route because messages may
// only be listed and followed one map at a time.
func HandleGetMessageInbox(c *core.RequestEvent, app core.App) error {
	var body struct {
		Congregation string `json:"congregation"`
	}
	if err := c.BindBody(&body); err != nil || body.Congregation == "" {
		return apis.NewBadRequestError("A congregation is required.", err)
	}
	if !AuthorizeByRole(app, c.Auth.Id, body.Congregation, "administrator") {
		return apis.NewForbiddenError("Administrator access required.", nil)
	}

	var rows []struct {
		Map       string `db:"map"`
		MapName   string `db:"map_name"`
		Territory string `db:"territory"`
		Unread    int    `db:"unread"`
		Message   string `db:"message"`
		CreatedBy string `db:"created_by"`
		Created   string `db:"created"`
	}
	err := app.DB().NewQuery(`
		WITH unread AS (
			SELECT map, message, created_by, created,
			       ROW_NUMBER() OVER (PARTITION BY map ORDER BY created DESC, id DESC) AS n,
			       COUNT(*) OVER (PARTITION BY map) AS unread
			FROM messages
			WHERE congregation = {:congregation} AND type != 'administrator' AND read = FALSE
		)
		SELECT u.map, u.unread, u.created,
		       COALESCE(u.message, '')     AS message,
		       COALESCE(u.created_by, '')  AS created_by,
		       COALESCE(m.description, '') AS map_name,
		       COALESCE(t.code, '')        AS territory
		FROM unread u
		JOIN maps m ON m.id = u.map
		LEFT JOIN territories t ON t.id = m.territory
		WHERE u.n = 1
		ORDER BY u.created DESC
	`).Bind(dbx.Params{"congregation": body.Congregation}).All(&rows)
	if err != nil {
		return newServerError(err)
	}

	threads := make([]inboxThread, len(rows))
	for i, row := range rows {
		threads[i] = inboxThread{
			Map:       row.Map,
			MapName:   localizedText(row.MapName),
			Territory: row.Territory,
			Unread:    row.Unread,
			Message:   row.Message,
			CreatedBy: row.CreatedBy,
			Created:   row.Created,
		}
	}
	return c.JSON(http.StatusOK, map[string]any{"threads": threads})
}
