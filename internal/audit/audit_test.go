package audit

import (
	"encoding/json"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

func TestChanges_KeepsValuesButNeverTheTextOfNotes(t *testing.T) {
	collection := core.NewBaseCollection("addresses")
	collection.Fields.Add(
		&core.TextField{Name: "code"},
		&core.TextField{Name: "notes"},
		&core.TextField{Name: "status"},
		&core.JSONField{Name: "aggregates"},
	)
	before := core.NewRecord(collection)
	before.Load(map[string]any{"code": "05-12", "notes": "gate code 1234", "status": "not_done", "aggregates": `{"done":1}`})
	after := core.NewRecord(collection)
	after.Load(map[string]any{"code": "05-12", "notes": "dog in yard", "status": "done", "aggregates": `{"done":2}`})

	raw, err := json.Marshal(Changes(before, after))
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"notes":"changed","status":["not_done","done"]}`; string(raw) != want {
		t.Errorf("changes = %s, want %s", raw, want)
	}
}

func TestChanges_NothingWhenNothingChanged(t *testing.T) {
	collection := core.NewBaseCollection("territories")
	collection.Fields.Add(&core.TextField{Name: "code"})
	before := core.NewRecord(collection)
	before.Set("code", "A01")
	after := core.NewRecord(collection)
	after.Set("code", "A01")
	if changes := Changes(before, after); len(changes) != 0 {
		t.Errorf("changes = %v, want none", changes)
	}
}
