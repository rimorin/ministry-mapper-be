package setup

import (
	"path/filepath"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

func openDB(t *testing.T, connect core.DBConnectFunc, path string) *dbx.DB {
	t.Helper()
	db, err := connect(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// A PocketBase upgrade that changes its connection settings must change ours.
func TestDBConnectKeepsPocketBaseSettings(t *testing.T) {
	dir := t.TempDir()
	ours := openDB(t, DBConnect, filepath.Join(dir, "ours.db"))
	theirs := openDB(t, core.DefaultDBConnect, filepath.Join(dir, "theirs.db"))

	for _, pragma := range []string{
		"busy_timeout", "journal_mode", "journal_size_limit", "synchronous",
		"foreign_keys", "temp_store", "cache_size", "auto_vacuum", "automatic_index",
		"cell_size_check", "locking_mode", "mmap_size", "query_only",
		"recursive_triggers", "secure_delete", "trusted_schema", "wal_autocheckpoint",
	} {
		var got, want string
		if err := ours.NewQuery("PRAGMA " + pragma).Row(&got); err != nil {
			t.Fatalf("%s: %v", pragma, err)
		}
		if err := theirs.NewQuery("PRAGMA " + pragma).Row(&want); err != nil {
			t.Fatalf("%s: %v", pragma, err)
		}
		if got != want {
			t.Errorf("PRAGMA %s = %s; PocketBase's default is %s", pragma, got, want)
		}
	}
}

// writeDuringTransaction reads in a transaction, has another connection write
// (as Litestream does), then writes in the transaction.
func writeDuringTransaction(t *testing.T, connect core.DBConnectFunc) (otherErr, txErr error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data.db")
	db := openDB(t, connect, path)
	if _, err := db.NewQuery("CREATE TABLE t (n INTEGER); INSERT INTO t VALUES (1)").Execute(); err != nil {
		t.Fatal(err)
	}
	other := openDB(t, func(p string) (*dbx.DB, error) {
		return dbx.Open("sqlite", p+"?_pragma=busy_timeout(0)")
	}, path)

	txErr = db.Transactional(func(tx *dbx.Tx) error {
		var n int
		if err := tx.NewQuery("SELECT n FROM t").Row(&n); err != nil {
			return err
		}
		_, otherErr = other.NewQuery("UPDATE t SET n = 10").Execute()
		_, err := tx.NewQuery("UPDATE t SET n = {:n}").Bind(dbx.Params{"n": n + 1}).Execute()
		return err
	})
	return otherErr, txErr
}

func TestDBConnectTransactionHoldsTheWriteLockFromTheStart(t *testing.T) {
	// The failure this connection avoids: the other write lands, and the
	// transaction's own write then fails with SQLITE_BUSY_SNAPSHOT.
	if otherErr, txErr := writeDuringTransaction(t, core.DefaultDBConnect); otherErr != nil || txErr == nil || !strings.Contains(txErr.Error(), "(517)") {
		t.Fatalf("with PocketBase's default: other write %v, transaction %v; want the transaction to fail with 517", otherErr, txErr)
	}

	// The other writer is held off (Litestream waits with its own busy
	// timeout) and the transaction commits.
	otherErr, txErr := writeDuringTransaction(t, DBConnect)
	if txErr != nil {
		t.Fatalf("transaction failed: %v", txErr)
	}
	if otherErr == nil {
		t.Fatal("another connection wrote while the transaction was open")
	}
}
