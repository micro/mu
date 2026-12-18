package agent

import "testing"

func TestExportFlowsReturnsDeepAccountSnapshot(t *testing.T) {
	flowMu.Lock()
	before := flowStore
	flowStore = map[string]*Flow{
		"mine":  {ID: "mine", AccountID: "owner", Status: "running", Steps: []FlowStep{{ID: "step", Status: "running", Args: map[string]any{"nested": map[string]any{"value": "original"}}}}},
		"other": {ID: "other", AccountID: "someone-else", Status: "done"},
	}
	flowMu.Unlock()
	defer func() {
		flowMu.Lock()
		flowStore = before
		flowMu.Unlock()
	}()

	got, err := ExportFlows("owner")
	if err != nil || len(got) != 1 || got[0].ID != "mine" {
		t.Fatalf("snapshot = %#v, %v", got, err)
	}
	got[0].Status = "changed"
	got[0].Steps[0].Status = "changed"
	got[0].Steps[0].Args["nested"].(map[string]any)["value"] = "changed"
	flowMu.RLock()
	original := flowStore["mine"]
	if original.Status != "running" || original.Steps[0].Status != "running" || original.Steps[0].Args["nested"].(map[string]any)["value"] != "original" {
		flowMu.RUnlock()
		t.Fatal("export snapshot aliases the live flow")
	}
	flowMu.RUnlock()
}
