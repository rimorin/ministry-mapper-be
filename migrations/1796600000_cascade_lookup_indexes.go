package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// PocketBase looks up the relations pointing at a deleted record one record at
// a time, inside the write transaction: deleting a map looks up
// addresses_log.address once per address, and deleting a household type looks
// up address_options.option. These indexes keep each lookup off a full scan.
//
// Plain SQL instead of collection.AddIndex: saving a collection drops and
// rebuilds every one of its indexes, a far longer write lock on these large
// tables while the old container is still serving during a deploy. So the two
// indexes are not listed on their collections; drop them first if either
// column is ever removed, as SQLite refuses to drop an indexed column.
var cascadeLookupIndexes = map[string]string{
	"idx_addresses_log_address":  "addresses_log (address)",
	"idx_address_options_option": "address_options (option)",
}

func init() {
	m.Register(func(app core.App) error {
		for name, target := range cascadeLookupIndexes {
			if _, err := app.DB().NewQuery("CREATE INDEX IF NOT EXISTS " + name + " ON " + target).Execute(); err != nil {
				return err
			}
		}
		return nil
	}, func(app core.App) error {
		for name := range cascadeLookupIndexes {
			if _, err := app.DB().NewQuery("DROP INDEX IF EXISTS " + name).Execute(); err != nil {
				return err
			}
		}
		return nil
	})
}
