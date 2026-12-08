//go:build testdata

package jobs

import (
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
)

// PocketBase's daily WAL checkpoint and long writes hold its one write
// connection; the scan must not queue behind them.
func TestCheckDatabaseIntegrity_DoesNotWaitForTheWriteConnection(t *testing.T) {
	app, err := tests.NewTestApp("../../test_pb_data")
	if err != nil {
		t.Fatal(err)
	}
	defer app.Cleanup()

	held, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- app.RunInTransaction(func(core.App) error {
			close(held)
			<-release
			return nil
		})
	}()
	<-held
	defer func() {
		close(release)
		<-done
	}()

	finished := make(chan error, 1)
	go func() { finished <- checkDatabaseIntegrity(app) }()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("integrity check waited for the write connection")
	}
}
