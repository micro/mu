package apps

import (
	"fmt"
	"strings"
	"testing"

	"mu/internal/model"
)

func TestEditIncompleteDocument(t *testing.T) {
	const source = "original game"
	var calls int
	var progress []string
	rf := refinement{caller: "app-edit", first: source, progress: func(status string) { progress = append(progress, status) }}
	_, attempts, err := rf.runWith(func(_ string, p *model.Prompt) (string, error) {
		if p.MaxTokens != buildTokens<<calls || !strings.Contains(p.Question, source) || strings.Contains(p.Question, "truncated") {
			t.Fatalf("attempt %d: unexpected repair prompt or budget: %+v", calls+1, p)
		}
		calls++
		return "<html><script>truncated", nil
	})
	if err == nil || !strings.Contains(err.Error(), "unchanged") || attempts != 3 || calls != attempts || len(progress) != 2*attempts {
		t.Fatalf("attempts=%d calls=%d status=%v error=%v", attempts, calls, progress, err)
	}
	for i, status := range progress {
		if !strings.Contains(status, fmt.Sprintf("Attempt %d of 3", i/2+1)) {
			t.Fatal(status)
		}
	}
}
