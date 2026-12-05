//go:build testdata

package jobs

import (
	"errors"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
)

const testDataDir = "../../test_pb_data"

// setupMessagesTestApp creates a test app. Templates resolve through templateDir,
// which the package's tests point at ../../templates.
func setupMessagesTestApp(t testing.TB) *tests.TestApp {
	t.Helper()
	app, err := tests.NewTestApp(testDataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Cleanup)
	return app
}

// stubSend installs a fake sendHTMLEmail for the duration of the test and
// returns a pointer to the recorded calls.
type sentEmail struct {
	Recipients []Recipient
	Subject    string
	Body       string
}

func stubSend(t testing.TB, result error) *[]sentEmail {
	t.Helper()
	sent := []sentEmail{}
	original := sendHTMLEmail
	sendHTMLEmail = func(recipients []Recipient, subject, htmlBody, _ string) error {
		sent = append(sent, sentEmail{Recipients: recipients, Subject: subject, Body: htmlBody})
		return result
	}
	t.Cleanup(func() { sendHTMLEmail = original })
	return &sent
}

func addMessage(t testing.TB, app core.App, mapID, message, createdBy, msgType string, read bool) *core.Record {
	t.Helper()
	col, err := app.FindCollectionByNameOrId("messages")
	if err != nil {
		t.Fatalf("failed to find messages collection: %v", err)
	}
	rec := core.NewRecord(col)
	rec.Set("congregation", "testcongalpha01")
	rec.Set("map", mapID)
	rec.Set("message", message)
	rec.Set("created_by", createdBy)
	rec.Set("type", msgType)
	rec.Set("read", read)
	if err := app.SaveNoValidate(rec); err != nil {
		t.Fatalf("failed to save message: %v", err)
	}
	return rec
}

func TestProcessMessages_MarksNotifiedAndLeavesUnreadAfterSuccessfulSend(t *testing.T) {
	app := setupMessagesTestApp(t)
	sent := stubSend(t, nil)

	if err := processMessages(app); err != nil {
		t.Fatalf("processMessages returned error: %v", err)
	}

	if len(*sent) != 1 {
		t.Fatalf("expected exactly 1 email sent, got %d", len(*sent))
	}

	msg, err := app.FindRecordById("messages", "testmsgalpha01a")
	if err != nil {
		t.Fatalf("failed to reload message: %v", err)
	}
	if !msg.GetBool("notified") {
		t.Error("expected the seeded publisher message to be marked notified after a successful digest send")
	}
	if msg.GetBool("read") {
		t.Error("a digest must not mark a message read: only an administrator opening it does")
	}

	*sent = (*sent)[:0]
	if err := processMessages(app); err != nil {
		t.Fatalf("second processMessages returned error: %v", err)
	}
	if len(*sent) != 0 {
		t.Errorf("a message already in a digest must not be sent again, got %d emails", len(*sent))
	}
}

func TestProcessMessages_ConsolidatesMultipleMapsIntoOneEmailPerCongregation(t *testing.T) {
	app := setupMessagesTestApp(t)
	second := addMessage(t, app, "testmapalpha01b", "Second map message", "Test Publisher 2", "publisher", false)
	sent := stubSend(t, nil)

	if err := processMessages(app); err != nil {
		t.Fatalf("processMessages returned error: %v", err)
	}

	if len(*sent) != 1 {
		t.Fatalf("expected exactly 1 consolidated email for the congregation, got %d", len(*sent))
	}

	body := (*sent)[0].Body
	if !strings.Contains(body, "Blk 100A") || !strings.Contains(body, "Blk 100B") {
		t.Errorf("expected consolidated email to reference both map names, got body: %s", body)
	}

	reloaded, err := app.FindRecordById("messages", second.Id)
	if err != nil {
		t.Fatalf("failed to reload second message: %v", err)
	}
	if !reloaded.GetBool("notified") {
		t.Error("expected second map's message to be marked notified too")
	}
}

func TestProcessMessages_FailedSendLeavesMessagesToNotify(t *testing.T) {
	app := setupMessagesTestApp(t)
	stubSend(t, assertError)

	if err := processMessages(app); err != nil {
		t.Fatalf("processMessages should not itself return an error when a single congregation's send fails: %v", err)
	}

	msg, err := app.FindRecordById("messages", "testmsgalpha01a")
	if err != nil {
		t.Fatalf("failed to reload message: %v", err)
	}
	if msg.GetBool("notified") {
		t.Error("message should remain unnotified when the digest email failed to send")
	}
}

func TestProcessMessages_ExcludesAdministratorTypeMessages(t *testing.T) {
	app := setupMessagesTestApp(t)
	sent := stubSend(t, nil)

	if err := processMessages(app); err != nil {
		t.Fatalf("processMessages returned error: %v", err)
	}

	body := (*sent)[0].Body
	if strings.Contains(body, "Pinned admin notice") || strings.Contains(body, "Unpinned admin notice") {
		t.Error("digest should not include administrator-type messages")
	}

	pinned, err := app.FindRecordById("messages", "testmsgalphapin1")
	if err != nil {
		t.Fatalf("failed to reload pinned message: %v", err)
	}
	if pinned.GetBool("notified") {
		t.Error("administrator-type message should not be marked notified by the publisher/conductor digest")
	}
}

var assertError = errors.New("stubbed send failure")

func TestProcessMessages_SkipsMessagesAlreadyRead(t *testing.T) {
	app := setupMessagesTestApp(t)
	msg, err := app.FindRecordById("messages", "testmsgalpha01a")
	if err != nil {
		t.Fatal(err)
	}
	msg.Set("read", true)
	if err := app.SaveNoValidate(msg); err != nil {
		t.Fatal(err)
	}
	sent := stubSend(t, nil)

	if err := processMessages(app); err != nil {
		t.Fatalf("processMessages returned error: %v", err)
	}
	if len(*sent) != 0 {
		t.Errorf("a message an administrator already read is not news, got %d emails", len(*sent))
	}
}

// TestProcessMessages_IncludesOldBacklogMessages guards against a recency
// filter coming back: a message no digest has carried is sent however old.
func TestProcessMessages_IncludesOldBacklogMessages(t *testing.T) {
	app := setupMessagesTestApp(t)

	old := addMessage(t, app, "testmapalpha01b", "Old backlog message", "Test Publisher 3", "publisher", false)
	old.Set("created", time.Now().Add(-500*24*time.Hour))
	if err := app.SaveNoValidate(old); err != nil {
		t.Fatalf("failed to backdate message: %v", err)
	}

	sent := stubSend(t, nil)

	if err := processMessages(app); err != nil {
		t.Fatalf("processMessages returned error: %v", err)
	}

	body := (*sent)[0].Body
	if !strings.Contains(body, "Old backlog message") {
		t.Errorf("expected 500-day-old backlog message to be included once its congregation is triggered, got body: %s", body)
	}

	reloaded, err := app.FindRecordById("messages", old.Id)
	if err != nil {
		t.Fatalf("failed to reload old message: %v", err)
	}
	if !reloaded.GetBool("notified") {
		t.Error("expected old backlog message to be marked notified")
	}
}

// TestProcessMessages_HandlesMessageWithNoMap guards against a regression
// where a message with an empty/dangling map relation caused a nil-pointer
// panic instead of degrading gracefully.
func TestProcessMessages_HandlesMessageWithNoMap(t *testing.T) {
	app := setupMessagesTestApp(t)

	col, err := app.FindCollectionByNameOrId("messages")
	if err != nil {
		t.Fatalf("failed to find messages collection: %v", err)
	}
	rec := core.NewRecord(col)
	rec.Set("congregation", "testcongalpha01")
	rec.Set("message", "Message with no map")
	rec.Set("created_by", "Test Publisher 4")
	rec.Set("type", "publisher")
	rec.Set("read", false)
	if err := app.SaveNoValidate(rec); err != nil {
		t.Fatalf("failed to save mapless message: %v", err)
	}

	sent := stubSend(t, nil)

	if err := processMessages(app); err != nil {
		t.Fatalf("processMessages returned error: %v", err)
	}

	body := (*sent)[0].Body
	if !strings.Contains(body, "(unknown map)") {
		t.Errorf("expected fallback map name for a message with no map, got body: %s", body)
	}

	reloaded, err := app.FindRecordById("messages", rec.Id)
	if err != nil {
		t.Fatalf("failed to reload mapless message: %v", err)
	}
	if !reloaded.GetBool("notified") {
		t.Error("expected mapless message to still be marked notified")
	}
}
