//go:build testdata

package jobs

import (
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

func addNote(t testing.TB, app core.App, note string, at time.Time) {
	t.Helper()
	var id string
	if err := app.DB().NewQuery("SELECT id FROM addresses WHERE congregation = 'testcongalpha01' ORDER BY id LIMIT 1").Row(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := app.DB().NewQuery("UPDATE addresses SET notes = {:note}, last_notes_updated = {:at} WHERE id = {:id}").
		Bind(dbx.Params{"note": note, "at": dbTime(at), "id": id}).Execute(); err != nil {
		t.Fatal(err)
	}
}

func setNotesSentUntil(t testing.TB, app core.App, at time.Time) {
	t.Helper()
	if _, err := app.DB().NewQuery("UPDATE congregations SET notes_sent_until = {:at} WHERE id = 'testcongalpha01'").
		Bind(dbx.Params{"at": dbTime(at)}).Execute(); err != nil {
		t.Fatal(err)
	}
}

func TestProcessNotes_FailedSendIsRetried(t *testing.T) {
	app := setupMessagesTestApp(t)
	addNote(t, app, "Large dog, call from the gate.", time.Now().Add(-5*time.Minute))

	stubSend(t, assertError)
	if err := ProcessNotes(app, 60); err != nil {
		t.Fatal(err)
	}

	sent := stubSend(t, nil)
	if err := ProcessNotes(app, 60); err != nil {
		t.Fatal(err)
	}
	if len(*sent) != 1 {
		t.Fatalf("a note whose email failed must go out on the next run, got %d emails", len(*sent))
	}

	*sent = (*sent)[:0]
	if err := ProcessNotes(app, 60); err != nil {
		t.Fatal(err)
	}
	if len(*sent) != 0 {
		t.Errorf("a note already sent must not be sent again, got %d emails", len(*sent))
	}
}

func TestProcessNotes_LateRunCatchesUp(t *testing.T) {
	app := setupMessagesTestApp(t)
	setNotesSentUntil(t, app, time.Now().Add(-3*time.Hour))
	addNote(t, app, "Renovation", time.Now().Add(-2*time.Hour))
	sent := stubSend(t, nil)

	if err := ProcessNotes(app, 60); err != nil {
		t.Fatal(err)
	}
	if len(*sent) != 1 {
		t.Fatalf("a note older than the hourly window but after the last digest must be sent, got %d emails", len(*sent))
	}
}

func TestProcessNotes_CatchUpStopsAtADay(t *testing.T) {
	app := setupMessagesTestApp(t)
	setNotesSentUntil(t, app, time.Now().Add(-21*24*time.Hour))
	addNote(t, app, "Renovation", time.Now().Add(-3*24*time.Hour))
	sent := stubSend(t, nil)

	if err := ProcessNotes(app, 60); err != nil {
		t.Fatal(err)
	}
	if len(*sent) != 0 {
		t.Errorf("a note older than a day must not be sent after a long pause, got %d emails", len(*sent))
	}
}
