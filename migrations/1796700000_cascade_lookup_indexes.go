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
// Saving a collection with a changed index list rebuilds every index on its
// table while holding the write lock (about 8 s on production-sized data), so
// release this at a quiet hour.
var cascadeLookupIndexes = []struct{ collection, name, column string }{
	{"addresses_log", "idx_addresses_log_address", "`address`"},
	{"address_options", "idx_address_options_option", "`option`"},
}

func init() {
	m.Register(func(app core.App) error {
		for _, idx := range cascadeLookupIndexes {
			collection, err := app.FindCollectionByNameOrId(idx.collection)
			if err != nil || collection.GetIndex(idx.name) != "" {
				continue
			}
			// Staging got these as plain SQL indexes, not listed on the
			// collection, from an earlier version of this migration.
			if _, err := app.DB().NewQuery("DROP INDEX IF EXISTS " + idx.name).Execute(); err != nil {
				return err
			}
			collection.AddIndex(idx.name, false, idx.column, "")
			if err := app.Save(collection); err != nil {
				return err
			}
		}
		return nil
	}, func(app core.App) error {
		for _, idx := range cascadeLookupIndexes {
			collection, err := app.FindCollectionByNameOrId(idx.collection)
			if err != nil || collection.GetIndex(idx.name) == "" {
				continue
			}
			collection.RemoveIndex(idx.name)
			if err := app.Save(collection); err != nil {
				return err
			}
		}
		return nil
	})
}
