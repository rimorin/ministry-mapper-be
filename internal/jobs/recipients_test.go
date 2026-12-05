//go:build testdata

package jobs

import (
	"slices"
	"testing"
)

// Only administrators get the congregation's digests.
func TestCongregationRecipients_AreAdministrators(t *testing.T) {
	app := setupMessagesTestApp(t)

	recipients, err := fetchCongregationRecipients(app, "testcongalpha01")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range recipients {
		got = append(got, r.Email)
	}
	slices.Sort(got)
	if want := []string{"admin@alpha.test"}; !slices.Equal(got, want) {
		t.Errorf("recipients = %v, want %v", got, want)
	}
}
