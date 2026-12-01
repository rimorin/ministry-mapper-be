//go:build testdata

package assistant

import (
	"slices"
	"strings"
	"testing"
)

func TestToolGuides_CoverEveryFunction(t *testing.T) {
	listed := map[string]bool{}
	var areas []string
	for _, g := range toolGuides {
		if listed[g.tool] {
			t.Errorf("%s is in the guide twice", g.tool)
		}
		listed[g.tool] = true
		if _, ok := findTool(g.tool); !ok {
			t.Errorf("the guide lists %s, which is not a function", g.tool)
		}
		if g.area == "" || g.does == "" || len(g.examples) == 0 {
			t.Errorf("%s needs an area, what it does and an example", g.tool)
		}
		// The guide is read area by area, so each area's entries sit together.
		if n := len(areas); n == 0 || areas[n-1] != g.area {
			if slices.Contains(areas, g.area) {
				t.Errorf("%s is apart from the rest of %q", g.tool, g.area)
			}
			areas = append(areas, g.area)
		}
	}
	for _, tool := range Tools {
		if tool.Name != assistantGuide.Name && !listed[tool.Name] {
			t.Errorf("%s is missing from the guide", tool.Name)
		}
	}
	// The note gives one figure for both kinds of map card.
	if maxEditMaps != maxNewMaps {
		t.Errorf("guideNote says a card holds %d maps, but changed maps are capped at %d", maxNewMaps, maxEditMaps)
	}
}

func TestAssistantGuide_FollowsRoleAndCongregation(t *testing.T) {
	byDoes := map[string]guide{}
	for _, g := range toolGuides {
		byDoes[g.does] = g
	}
	s := scopeFor(t, newTestApp(t), alphaCong)
	listed := func(role string, memberLinks bool) []string {
		t.Helper()
		s.Role, s.MemberLinks = role, memberLinks
		r, err := assistantGuide.Run(s, nil)
		if err != nil {
			t.Fatal(err)
		}
		var tools []string
		for _, row := range r.Rows {
			tools = append(tools, byDoes[row["can"].(string)].tool)
		}
		return tools
	}

	readOnly := listed(roleReadOnly, true)
	if !slices.Contains(readOnly, "homes") ||
		slices.ContainsFunc(readOnly, func(tool string) bool { return strings.HasPrefix(tool, "propose_") }) {
		t.Errorf("a read-only helper is offered changes: %v", readOnly)
	}
	conductor := listed(roleConductor, true)
	if !slices.Contains(conductor, "propose_share_link") || slices.Contains(conductor, "propose_maps_create") {
		t.Errorf("conductor guide = %v", conductor)
	}
	admin := listed(roleAdministrator, true)
	if len(admin) != len(toolGuides) {
		t.Errorf("an administrator sees %d of %d entries", len(admin), len(toolGuides))
	}
	if without := listed(roleAdministrator, false); slices.Contains(without, "groups") || !slices.Contains(without, "propose_onboard") {
		t.Errorf("without links to accounts, guide = %v", without)
	}
}

func TestAssistantGuide_GoesToTheModelOnly(t *testing.T) {
	s := scopeFor(t, newTestApp(t), alphaCong)
	s.Role = roleReadOnly
	step, out, err := runTool(s, newPseudonyms("salt"), "assistant_guide", "{}")
	if err != nil || step.Error != "" {
		t.Fatalf("err = %v, step = %+v", err, step)
	}
	if step.Result != nil {
		t.Errorf("the panel was given the guide's rows: %+v", step.Result)
	}
	// The examples name the congregation's own first territory and map.
	for _, want := range []string{"Show me Blk 100A", "List the maps in T01 with", "CSV", "300 KB"} {
		if !strings.Contains(out, want) {
			t.Errorf("the model's copy lacks %q: %s", want, out)
		}
	}
	if strings.Contains(out, "{map}") || strings.Contains(out, "{territory}") {
		t.Errorf("a placeholder is left: %s", out)
	}
}
