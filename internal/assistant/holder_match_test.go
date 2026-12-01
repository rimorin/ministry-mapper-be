package assistant

import (
	"slices"
	"strings"
	"testing"
)

func TestHolderMatch_KeepsOnlyTheClosestFit(t *testing.T) {
	names := map[string]string{"u1": "Ann", "u2": "Anne Lim", "u3": "Ann Tan"}
	rows := []holderRow{
		{Publisher: "Ann", Assignees: []string{"u1"}},
		{Publisher: "Anne Lim", Assignees: []string{"u2"}},
		{Publisher: "Ann Tan", Assignees: []string{"u3"}},
		{Publisher: "Ann & Bob"},
		{Publisher: "Annn"}, // a typo matches nothing
	}
	// Ann's own link and the one she shares, not Anne's or Ann Tan's.
	m := holderMatch{typed: nameWords("Ann"), name: "Ann", names: names}
	if got := m.keep(rows); !slices.Equal(got, []bool{true, false, false, true, false}) {
		t.Errorf("Ann keeps %v", got)
	}
	// With no Ann at all, the closest fit is the start of a name.
	m = holderMatch{typed: nameWords("Anne"), name: "Anne", names: names}
	if got := m.keep(rows); !slices.Equal(got, []bool{false, true, false, false, false}) {
		t.Errorf("Anne keeps %v", got)
	}
	// The whole name typed on a shared link finds it.
	m = holderMatch{typed: nameWords("Ann & Bob"), name: "Ann & Bob", names: names}
	if got := m.keep(rows); !slices.Equal(got, []bool{false, false, false, true, false}) {
		t.Errorf("Ann & Bob keeps %v", got)
	}
}

func TestModelView_TokensEachNameInAList(t *testing.T) {
	tool := Tool{PersonListColumns: []string{"accounts"}}
	people := newPseudonyms("testcongalpha01")
	out := modelView(Result{Columns: []string{"accounts"}, Rows: []map[string]any{{"accounts": "王芳, Li, Alpha Publisher"}}}, tool, nil, people)
	for _, name := range []string{"王芳", "Li", "Alpha"} {
		if strings.Contains(out, name) {
			t.Errorf("model view %s names %q", out, name)
		}
	}
	if strings.Count(out, "Person ") != 3 {
		t.Errorf("model view %s should carry three tokens", out)
	}
}
