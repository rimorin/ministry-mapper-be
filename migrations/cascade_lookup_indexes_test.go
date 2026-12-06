//go:build testdata

package migrations

import (
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/tests"
)

func TestCascadeLookupsUseIndexes(t *testing.T) {
	app, err := tests.NewTestApp("../test_pb_data")
	if err != nil {
		t.Fatal(err)
	}
	defer app.Cleanup()

	for _, idx := range cascadeLookupIndexes {
		collection, err := app.FindCollectionByNameOrId(idx.collection)
		if err != nil {
			t.Fatal(err)
		}
		if collection.GetIndex(idx.name) == "" {
			t.Errorf("%s is not listed on %s", idx.name, idx.collection)
		}
	}

	for name, query := range map[string]string{
		"idx_addresses_log_address":  "SELECT addresses_log.id FROM addresses_log WHERE addresses_log.address = 'x' LIMIT 8000",
		"idx_address_options_option": "SELECT address_options.id FROM address_options WHERE address_options.option = 'x' LIMIT 8000",
	} {
		var plan []struct {
			Detail string `db:"detail"`
		}
		if err := app.DB().NewQuery("EXPLAIN QUERY PLAN " + query).All(&plan); err != nil {
			t.Fatal(err)
		}
		if len(plan) != 1 || !strings.Contains(plan[0].Detail, "INDEX "+name) {
			t.Errorf("%s: plan %+v, want a search on %s", query, plan, name)
		}
	}
}
