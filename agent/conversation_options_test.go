package agent

import (
	"strings"
	"testing"
)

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

func TestMicroConversationStyle(t *testing.T) {
	ordinary := QueryOpts{interactive: true}
	named := PlatformOpts(Platform(DefaultPlatformAgent))
	named.interactive = true
	for _, opts := range []QueryOpts{
		ordinary, named, conversationOptions("How could we improve Micro?", ordinary),
	} {
		prompt := nativeSystem(opts)
		if strings.Count(prompt, microConversationStyle) != 1 || strings.Contains(strings.ToLower(prompt), "quote exact values") {
			t.Fatal("inconsistent Micro conversation instructions")
		}
	}
	for _, opts := range []QueryOpts{
		{}, {interactive: true, System: "Specialist"}, {interactive: true, RawReply: true},
		{NoTools: true, System: "Return only JSON."},
	} {
		if strings.Contains(nativeSystem(opts), microConversationStyle) {
			t.Fatal("Micro style leaked into another task")
		}
	}
}
