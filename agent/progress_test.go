package agent

import (
	"testing"
	"time"
)

func TestRecordedProgress(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	id := newFlowID()
	if err := saveFlow(&Flow{ID: id, AccountID: "progress-owner", ThreadID: "progress-thread", Status: "running", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	defer func() { flowMu.Lock(); delete(flowStore, id); flowMu.Unlock() }()
	starts, ends := 0, 0
	hooks := recordedProgress(id, StreamHooks{ToolStart: func(ToolRun) { starts++ }, ToolEnd: func(ToolRun) { ends++ }})
	first := ToolRun{ID: "first", Name: "routes_Server_Directions", Label: "Checking routes and travel times"}
	second := first
	second.ID = "second"
	hooks.ToolStart(first)
	hooks.ToolStart(second)
	hooks.ToolEnd(second)
	got := flowProgress("progress-owner", "progress-thread")
	if len(got) != 2 || got[0].Status != "running" || got[1].Status != "done" {
		t.Fatalf("wrong progress: %+v", got)
	}
	if len(flowProgress("another-owner", "progress-thread")) != 0 {
		t.Fatal("foreign progress exposed")
	}
	hooks.ToolEnd(first)
	if starts != 2 || ends != 2 {
		t.Fatal("caller hooks lost")
	}
}

func TestTravelProgressLabels(t *testing.T) {
	for name, want := range map[string]string{"events_Server_List": "Checking your calendar", "routes_Server_Directions": "Checking routes and travel times", "transit_Server_Trains": "Checking public transport", "places_Server_Search": "Finding locations"} {
		got, show := nativeToolLabel(name, nil)
		if !show || got != want {
			t.Errorf("%s: %q", name, got)
		}
	}
}
