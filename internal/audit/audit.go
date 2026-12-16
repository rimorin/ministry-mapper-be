// Package audit writes audit_log, the record of who changed what that
// superusers read in the dashboard. A row is written with the app the change
// itself is saved with, so inside a transaction both commit or neither does.
package audit

import (
	"encoding/json"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// SourceHeader marks a request the admin assistant made. The browser sets it,
// so it labels a row and proves nothing.
const SourceHeader = "X-Source"

// Entry is one change. Action is "<thing>.<verb>", such as "map.reset".
type Entry struct {
	Action       string
	Collection   string
	Record       string
	Congregation string
	Summary      string
	Changes      map[string]any
}

// Write records entry against the caller of e: an account, a superuser, or
// whoever holds the link in its link-id header.
func Write(app core.App, e *core.RequestEvent, entry Entry) error {
	row, err := newRow(app, entry)
	if err != nil {
		return err
	}
	setActor(row, e)
	return app.SaveNoValidate(row)
}

// WriteSignIn records a sign-in or a failed one, with where it came from:
// account is who signed in, or nil with email the address that was tried.
func WriteSignIn(app core.App, e *core.RequestEvent, entry Entry, account *core.Record, email string) error {
	row, err := newRow(app, entry)
	if err != nil {
		return err
	}
	row.Set("actor_type", "anonymous")
	if account != nil {
		row.Set("actor_type", "user")
		row.Set("actor", account.Id)
		if account.IsSuperuser() {
			row.Set("actor_type", "superuser")
			row.Set("actor", "")
		}
		email = account.Email()
	}
	row.Set("actor_email", email)
	row.Set("source", "app")
	row.Set("ip", e.RealIP())
	// Anyone may try to sign in, so the header is cut to what a browser sends:
	// a forged one could otherwise fill a year of rows.
	agent := e.Request.UserAgent()
	if len(agent) > 300 {
		agent = strings.ToValidUTF8(agent[:300], "")
	}
	row.Set("user_agent", agent)
	return app.SaveNoValidate(row)
}

func setActor(row *core.Record, e *core.RequestEvent) {
	link := e.Request.Header.Get("link-id")
	switch {
	case e.Auth != nil && e.Auth.IsSuperuser():
		row.Set("actor_type", "superuser")
	case e.Auth != nil:
		row.Set("actor_type", "user")
		row.Set("actor", e.Auth.Id)
	case link != "":
		row.Set("actor_type", "link")
	default:
		row.Set("actor_type", "anonymous")
	}
	if e.Auth != nil {
		row.Set("actor_email", e.Auth.Email())
	}
	row.Set("link", link)
	row.Set("source", Source(e))
}

// Source is where a request came from: "assistant" or "app".
func Source(e *core.RequestEvent) string {
	if e.Request.Header.Get(SourceHeader) == "assistant" {
		return "assistant"
	}
	return "app"
}

// WriteSystem records a change a job made.
func WriteSystem(app core.App, entry Entry) error {
	row, err := newRow(app, entry)
	if err != nil {
		return err
	}
	row.Set("actor_type", "system")
	row.Set("source", "system")
	return app.SaveNoValidate(row)
}

func newRow(app core.App, entry Entry) (*core.Record, error) {
	collection, err := app.FindCachedCollectionByNameOrId("audit_log")
	if err != nil {
		return nil, err
	}
	row := core.NewRecord(collection)
	row.Set("action", entry.Action)
	row.Set("collection", entry.Collection)
	row.Set("record", entry.Record)
	row.Set("congregation", entry.Congregation)
	row.Set("summary", entry.Summary)
	if len(entry.Changes) > 0 {
		row.Set("changes", entry.Changes)
	}
	return row, nil
}

// Values whose text is never kept: what was written about a home or in a
// message may be personal. The row says only that it changed.
var redacted = map[string]bool{"notes": true, "message": true, "password": true}

// Housekeeping fields the app rewrites on its own.
var skipped = map[string]bool{"tokenKey": true, "aggregates": true, "progress": true, "last_login": true}

// Changes lists each field that differs between before and after as
// [old, new].
func Changes(before, after *core.Record) map[string]any {
	changes := map[string]any{}
	for _, field := range after.Collection().Fields {
		name := field.GetName()
		if skipped[name] || field.Type() == core.FieldTypeAutodate {
			continue
		}
		old, _ := json.Marshal(before.Get(name))
		now, _ := json.Marshal(after.Get(name))
		if string(old) == string(now) {
			continue
		}
		if redacted[name] {
			changes[name] = "changed"
			continue
		}
		changes[name] = []json.RawMessage{old, now}
	}
	return changes
}

// Label is how a summary names a record: a map by its address, anything else
// by its code or name.
func Label(record *core.Record) string {
	if record.Collection().Name == "maps" {
		if v := strings.TrimSpace(record.GetString("description")); v != "" {
			return v
		}
	}
	for _, name := range []string{"code", "name", "email", "publisher", "role"} {
		if v := strings.TrimSpace(record.GetString(name)); v != "" {
			return v
		}
	}
	return record.Id
}
