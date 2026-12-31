package account

import "fmt"

type ImportCounts struct{ Notes, Files, Images, AppRecords, AppStores, Contacts, Conversations, Agents, Workflows, Mail int }

func (counts ImportCounts) HTML() string {
	reviewAgents := ""
	if counts.Agents > 0 {
		reviewAgents = `<a href="/agents">Review restored agents</a>`
	}
	body := fmt.Sprintf(`<div class="page-stack"><p role="status"><strong>Import complete.</strong></p><p>Added %d notes, %d files, %d images, %d app records, %d app data stores, %d contacts, %d conversations, %d agents, %d workflows and %d mail messages to this account. Existing matching items were left unchanged.</p><p>Imported items are private. Restored agents retain their name, description, instruction and currently available service choices, but remain dormant until reviewed and saved in Studio; credentials, payments, publishing, app settings, model choice and mail addresses are not restored. Mail retains its content, attachments and read state as history, but cannot carry delivery authentication, agent tags or provider connections into this account. Conversations retain their transcript, addresses and participants, but do not restore live agent, workflow, attachment or provider connections. Workflow definitions retain their steps, but do not restore schedules, run history or grants. App definitions must be installed separately. Account identity, credentials, connections, sharing, schedules and payment records were not imported.</p><div class="form-actions"><a class="btn" href="/account#data">Back to Account</a>%s<a href="/home?view=library">Open Library</a></div></div>`, counts.Notes, counts.Files, counts.Images, counts.AppRecords, counts.AppStores, counts.Contacts, counts.Conversations, counts.Agents, counts.Workflows, counts.Mail, reviewAgents)
	return body
}
