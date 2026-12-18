package app

import "html"

// InboxSections distinguishes communication destinations from message filters.
func InboxSections(active string) string {
	return ViewNavigation("Inbox sections", active, []ViewLink{
		{Key: "messages", Label: "Messages", URL: "/inbox"},
		{Key: "chats", Label: "Chats", URL: "/inbox?view=chats"},
		{Key: "contacts", Label: "Contacts", URL: "/contacts"},
		{Key: "groups", Label: "Groups", URL: "/groups"},
	}, false)
}

// InboxViewNavigation is shared by the conversation inbox and its mail
// folders. The agent mailbox path is retained for its normal filters.
func InboxViewNavigation(path, active string) string {
	return InboxSections("messages") + ViewNavigation("Message filters", active, []ViewLink{
		{Key: "all", Label: "All", URL: path},
		{Key: "unread", Label: "Unread", URL: path + "?filter=unread"},
		{Key: "saved", Label: "Saved", URL: path + "?filter=saved"},
		{Key: "sent", Label: "Sent", URL: path + "?filter=sent"},
		{Key: "junk", Label: "Junk", URL: "/inbox?view=junk"},
	}, true)
}

// InboxControls keeps actions and a private POST search consistent across
// Inbox views. Search terms must never appear in URLs or reverse-proxy logs.
func InboxControls(path, filter, query, csrf, settingsURL string) string {
	action, placeholder := path, "Search your inbox"
	switch filter {
	case "junk":
		action, placeholder = "/inbox?view=junk", "Search junk mail"
	case "unread", "saved", "sent":
		action += "?filter=" + filter
	}
	controls := `<div class="form-actions"><a class="btn" href="/inbox/new">New message</a><a class="btn btn-quiet" href="` + html.EscapeString(settingsURL) + `">Mail settings</a></div>`
	controls += `<form class="search-bar" method="POST" action="` + html.EscapeString(action) + `">` +
		CSRFField(csrf) +
		`<input type="search" name="q" placeholder="` + placeholder + `" value="` + html.EscapeString(query) + `" autocomplete="off"><button type="submit">Search</button>`
	if query != "" {
		controls += `<a class="ib-search-clear" href="` + html.EscapeString(action) + `">Clear</a>`
	}
	controls += `</form>`
	return PageControls("Read and reply to your messages.", InboxViewNavigation(path, filter), controls)
}
