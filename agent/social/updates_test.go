package social

import (
	"strings"
	"testing"
	"time"
)

func TestComposeUpdate(t *testing.T) {
	sources := []updateSource{{"blog", "A useful article", "https://micro.mu/blog/post?id=1"}, {"news", "Other story", "https://example.com/news"}}
	post, _, ok := composeUpdate(`{"source":1,"text":"A thoughtful public observation."}`, sources, nil)
	if !ok || post != "A thoughtful public observation.\nhttps://micro.mu/blog/post?id=1" {
		t.Fatalf("%q %t", post, ok)
	}
	for _, answer := range []string{`{"source":0,"text":""}`, `{"source":3,"text":"Unknown"}`, `{"source":1,"text":"See https://evil.test"}`, `not JSON`, `{"source":1,"text":"` + strings.Repeat("a", 351) + `"}`, `{"source":1,"text":"First\nSecond"}`} {
		if _, _, ok := composeUpdate(answer, sources, nil); ok {
			t.Errorf("accepted %s", answer)
		}
	}
	if _, _, ok := composeUpdate("```json\n{\"source\":1,\"text\":\"A thoughtful update.\"}\n```", sources, nil); !ok {
		t.Fatal("valid fenced JSON rejected")
	}
	if _, _, ok := composeUpdate(`{"source":1,"text":"A new take"}`, sources, []string{post}); ok {
		t.Fatal("repeated source")
	}
}

func TestUpdateWindowSurvivesRestarts(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Now()
	if !reserveUpdateWindow(now) {
		t.Fatal("first window should be available")
	}
	if reserveUpdateWindow(now.Add(59 * time.Minute)) {
		t.Fatal("a restart must not replay the window")
	}
	if !reserveUpdateWindow(now.Add(time.Hour)) {
		t.Fatal("next hour should be available")
	}
}
