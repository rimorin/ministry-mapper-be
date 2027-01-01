package handlers

import (
	"testing"
	"time"
)

func TestAddCodeTry_StopsAtTwentyADay(t *testing.T) {
	start := time.Date(2027, 1, 1, 8, 0, 0, 0, time.UTC)
	var tries []time.Time
	allowedAt := func(after time.Duration) bool {
		var allowed bool
		tries, allowed = addCodeTry(tries, start.Add(after))
		return allowed
	}

	for burst := range 4 {
		at := time.Duration(burst) * codeTriesEvery
		for range codeTries {
			if !allowedAt(at) {
				t.Fatalf("a try %s in was refused", at)
			}
		}
		if allowedAt(at + codeTriesEvery - time.Second) {
			t.Fatalf("a sixth try within 10 minutes of %s was allowed", at)
		}
	}
	if allowedAt(23 * time.Hour) {
		t.Error("the 21st try in a day was allowed")
	}
	if !allowedAt(24 * time.Hour) {
		t.Error("still refused a day after the first tries")
	}
}
