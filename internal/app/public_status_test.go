package app

import (
	"testing"
	"time"
)

func TestPublicModelEvidence(t *testing.T) {
	now := time.Now()
	bad := &APILogEntry{Kind: "model", Time: now, Status: 503}
	good := &APILogEntry{Kind: "model", Time: now, Outcome: "done"}
	old := &APILogEntry{Kind: "model", Time: now.Add(-16 * time.Minute), Status: 500}
	for _, tc := range []struct {
		want  string
		calls []*APILogEntry
	}{
		{"unknown", []*APILogEntry{old}},
		{"degraded", []*APILogEntry{old, bad}},
		{"unavailable", []*APILogEntry{bad, bad}},
		{"degraded", []*APILogEntry{bad, good}},
		{"operational", []*APILogEntry{good}},
	} {
		if got := publicStatusAt(now, tc.calls); got.State != tc.want || got.Capabilities[1].State != tc.want {
			t.Errorf("want %s, got %+v", tc.want, got)
		}
	}
}
