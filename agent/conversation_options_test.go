package agent

import "testing"

func TestMicroAdviceStaysInConversation(t *testing.T) {
	for _, q := range []string{
		"Listen. I need micro to be my daily driver. What's it going to take to do that.",
		"What would it take to make Micro useful every day?",
		"How could we simplify Micro’s navigation?",
	} {
		for _, system := range []string{"", PlatformOpts(Platform(DefaultPlatformAgent)).System} {
			opts := QueryOpts{interactive: true, System: system, History: []QueryMessage{{Role: "user", Text: "I work on mobile"}}}
			got := conversationOptions(q, opts)
			if !got.NoTools || len(selectedServices(got, []string{"mail", "recall"})) != 0 || len(got.History) != 1 || got.History[0].Text != "I work on mobile" {
				t.Fatalf("expected advice from conversation alone for %q", q)
			}
		}
	}
}

func TestMicroAdvicePreservesExplicitWorkAndAgentScope(t *testing.T) {
	for _, q := range []string{
		"Check my inbox and tell me what we should do about Micro",
		"What do you think of Micro based on my previous messages?",
		"How can I improve Micro? Search for alternatives.",
		"Read my mail",
	} {
		if conversationOptions(q, QueryOpts{interactive: true}).NoTools {
			t.Fatalf("blocked tools for %q", q)
		}
	}
	for _, opts := range []QueryOpts{
		{}, {interactive: true, Public: true}, {interactive: true, System: "Specialist"},
		{interactive: true, Tools: []string{"news"}}, {interactive: true, Extra: "attached reading"},
	} {
		if conversationOptions("How should we improve Micro?", opts).NoTools {
			t.Fatal("overrode a separate execution context")
		}
	}
}
