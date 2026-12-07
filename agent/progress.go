package agent

import "time"

// recordedProgress connects queued and mail turns to the same progress view
// used by streaming chats. Store labels only, not private tool arguments.
func recordedProgress(id string, hooks StreamHooks) StreamHooks {
	originalStart, originalEnd := hooks.ToolStart, hooks.ToolEnd
	hooks.ToolStart = func(run ToolRun) {
		updateFlow(id, func(f *Flow) {
			f.Steps = append(f.Steps, FlowStep{ID: run.ID, Tool: NativeToolName(run.Name), Label: run.Label, Status: "running", Started: time.Now().UTC()})
		})
		if originalStart != nil {
			originalStart(run)
		}
	}
	hooks.ToolEnd = func(run ToolRun) {
		updateFlow(id, func(f *Flow) {
			for i := len(f.Steps) - 1; i >= 0; i-- {
				if f.Steps[i].Status == "running" && ((run.ID != "" && f.Steps[i].ID == run.ID) || (run.ID == "" && f.Steps[i].Tool == NativeToolName(run.Name))) {
					f.Steps[i].Status = "done"
					f.Steps[i].Finished = time.Now().UTC()
					break
				}
			}
		})
		if originalEnd != nil {
			originalEnd(run)
		}
	}
	return hooks
}
