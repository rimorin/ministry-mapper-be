package setup

import "ganigeorgiev.com/pocketbase/dbx"

// dbPragmas are core.DefaultDBConnect's (TestDBConnectKeepsPocketBaseSettings
// keeps them in step) plus _txlock=immediate. A transaction then takes the
// write lock at BEGIN, where busy_timeout waits for it. A deferred one that
// reads first and another process (Litestream) writes before it does fails at
// once with SQLITE_BUSY_SNAPSHOT (517), which no busy_timeout retries.
const dbPragmas = "?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=journal_size_limit(200000000)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-32000)&_defensive=1&_txlock=immediate"

// DBConnect opens data.db and auxiliary.db. PocketBase only starts
// transactions on its single-connection write pool, so immediate costs reads
// nothing.
func DBConnect(dbPath string) (*dbx.DB, error) {
	return dbx.Open("sqlite", dbPath+dbPragmas)
}
