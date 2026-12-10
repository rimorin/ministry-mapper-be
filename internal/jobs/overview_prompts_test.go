package jobs

import (
	"strings"
	"testing"
)

// The messages overview prompt carries the shared writing rules and never hands
// the model the name of the person who wrote a message.
func TestOverviewPrompts_PlainLanguageAndNoNames(t *testing.T) {
	messages := []messagesData{{Publisher: "Bro Lim", Message: "Unit 07-03 is missing from the map.", Date: "02 Aug 2026", MapName: "Blk 412"}}

	cases := map[string]struct{ system, user string }{}
	sys, user := BuildMessagesPrompt(messages, "Alpha")
	cases["messages"] = struct{ system, user string }{sys, user}

	for name, c := range cases {
		if !strings.Contains(c.system, "Sentences of 15 words or fewer") || !strings.Contains(c.system, "Never invent") {
			t.Errorf("%s: system prompt lacks the shared writing rules", name)
		}
		for _, person := range []string{"Bro Lim", "Publisher:", "From:"} {
			if strings.Contains(c.user, person) {
				t.Errorf("%s: user message must not carry the author (%q)", name, person)
			}
		}
	}
	if !strings.Contains(cases["messages"].system, `"todo"`) {
		t.Error("messages prompt must ask for the todo list")
	}
}

func TestGenerateOverviews_SkipSmallLists(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "would-fail-if-called")
	two := []messagesData{{Message: "a"}, {Message: "b"}}
	if s := generateMessagesAISummary(two, "Alpha"); s.Available {
		t.Error("two messages must not be summarised")
	}
}
