package events

import (
	"html"

	"mu/internal/app"
)

// Draft is a server-validated handoff into the event editor. SourceRef is
// posted back for the composing product to revalidate; SourceURL is only
// rendered after that validation and never accepted directly from a browser.
type Draft struct {
	Title       string
	Note        string
	SourceRef   string
	SourceURL   string
	SourceLabel string
	BackLabel   string
}

// eventForm keeps creation separate from the agenda and briefing settings.
func eventForm(csrf string, draft *Draft) string {
	title, note, source, cancel, backLabel := "", "", "", "/events", "All events"
	if draft != nil {
		title = draft.Title
		note = draft.Note
		cancel = draft.SourceURL
		backLabel = draft.BackLabel
		if backLabel == "" {
			backLabel = "Source"
		}
		source = `<input type="hidden" name="source" value="` + html.EscapeString(draft.SourceRef) + `">` +
			`<p class="text-sm text-muted">` + html.EscapeString(draft.SourceLabel) + ` · <a href="` + html.EscapeString(draft.SourceURL) + `">View source</a></p>`
	}
	return app.EditorPage(cancel, backLabel, `<form method="POST" action="/events" class="form record-editor" onsubmit="var d=this.whenlocal.value;if(d){this.when.value=new Date(d).toISOString()}">`+app.CSRFField(csrf)+
		`<input type="hidden" name="action" value="create"><input type="hidden" name="when" value="">`+source+`
 <label class="field-label">Title<input type="text" name="title" required maxlength="140" placeholder="What is happening?" value="`+html.EscapeString(title)+`"></label>
 <label class="field-label">Date and time<input type="datetime-local" name="whenlocal" required></label>
	<label class="field-label">Note (optional)<textarea name="note" rows="3" maxlength="280">`+html.EscapeString(note)+`</textarea></label>
	<div class="form-actions"><button type="submit">Schedule</button><a href="`+html.EscapeString(cancel)+`" class="btn btn-quiet">Cancel</a></div>
 </form>`)
}
