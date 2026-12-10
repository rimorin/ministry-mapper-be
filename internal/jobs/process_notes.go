package jobs

import (
	"fmt"
	"log"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

type noteEntry struct {
	Unit      string
	Message   string
	Time      string
	Publisher string
}

type noteMapGroup struct {
	MapName   string
	Territory string
	Notes     []noteEntry
}

type NotesTemplateData struct {
	emailChrome
	Maps []noteMapGroup
}

// unitLabel is how an address reads in an email: the unit on a floor of a
// building, or the house number of a single-storey map.
func unitLabel(mapType string, floor float64, code string) string {
	if mapType == "single" {
		return code
	}
	return fmt.Sprintf("#%.0f - %s", floor, code)
}

type noteRow struct {
	Map       string  `db:"map"`
	MapName   string  `db:"map_name"`
	MapType   string  `db:"map_type"`
	Territory string  `db:"territory"`
	Floor     float64 `db:"floor"`
	Code      string  `db:"code"`
	Notes     string  `db:"notes"`
	Author    string  `db:"author"`
	Updated   string  `db:"updated"`
}

// notesEmail groups the notes, already in map and unit order, under their maps.
func notesEmail(rows []noteRow, congregationName string, loc *time.Location, now time.Time) NotesTemplateData {
	var data NotesTemplateData
	for i, r := range rows {
		if i == 0 || rows[i-1].Map != r.Map {
			data.Maps = append(data.Maps, noteMapGroup{MapName: r.MapName, Territory: r.Territory})
		}
		group := &data.Maps[len(data.Maps)-1]
		group.Notes = append(group.Notes, noteEntry{
			Unit:      unitLabel(r.MapType, r.Floor, r.Code),
			Message:   r.Notes,
			Time:      localDate(r.Updated, loc, "03:04 PM"),
			Publisher: r.Author,
		})
	}
	notes, maps := pluralize(len(rows), "note"), pluralize(len(data.Maps), "map")
	data.emailChrome = emailChrome{
		Preheader: fmt.Sprintf("%s on %s.", notes, maps),
		Kicker:    congregationName,
		Title:     "New notes from the field",
		Subtitle:  fmt.Sprintf("%s on %s · %s", notes, maps, now.In(loc).Format("2 Jan 2006")),
		Footer:    fmt.Sprintf("Sent to administrators of %s when publishers update notes on their maps.", congregationName),
	}
	return data
}

type CongregationData struct {
	ID string `db:"congregation"`
}

// ProcessNote emails the congregation's administrators the notes updated since
// since, word for word, grouped by map and in unit order.
func ProcessNote(congID string, app core.App, since time.Time) error {
	congRecord, err := app.FindRecordById("congregations", congID)
	if err != nil {
		return err
	}

	var rows []noteRow
	err = app.DB().NewQuery(`
		SELECT a.map, COALESCE(NULLIF(m.description, ''), m.code) AS map_name, m.type AS map_type,
		       COALESCE(t.code, '') AS territory, a.floor, a.code, a.notes,
		       COALESCE(a.last_notes_updated_by, '') AS author, a.last_notes_updated AS updated
		FROM addresses a
		JOIN maps m ON m.id = a.map
		LEFT JOIN territories t ON t.id = a.territory
		WHERE a.congregation = {:congregation} AND a.last_notes_updated > {:since} AND TRIM(a.notes) != ''
		ORDER BY t.code, map_name, a.map, a.floor, a.sequence, a.code
	`).Bind(dbx.Params{"congregation": congID, "since": dbTime(since)}).All(&rows)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}

	recipients, err := fetchCongregationRecipients(app, congID)
	if err != nil {
		return err
	}
	if len(recipients) == 0 {
		log.Printf("No recipients for notes in congregation %s", congID)
		return nil
	}

	congregationName, _ := congRecord.Get("name").(string)
	data := notesEmail(rows, congregationName, loadCongregationLocation(congRecord), time.Now())
	htmlBody, textBody, err := renderEmail("notes.html", data)
	if err != nil {
		return err
	}
	return sendHTMLEmail(recipients, fmt.Sprintf("%s: %s", congregationName, pluralize(len(rows), "new note")), htmlBody, textBody)
}

// ProcessNotes emails administrators a digest of notes updated within the last
// timeIntervalMinutes, one email per congregation.
func ProcessNotes(app core.App, timeIntervalMinutes int) error {
	since := time.Now().Add(-time.Duration(timeIntervalMinutes) * time.Minute)

	congregations := []CongregationData{}
	err := app.DB().NewQuery("SELECT DISTINCT congregation FROM addresses WHERE last_notes_updated > {:since} AND TRIM(notes) != ''").
		Bind(dbx.Params{"since": dbTime(since)}).All(&congregations)
	if err != nil {
		return err
	}

	for _, c := range congregations {
		if err := ProcessNote(c.ID, app, since); err != nil {
			log.Printf("Error processing notes for congregation %s: %v", c.ID, err)
		}
	}
	return nil
}
