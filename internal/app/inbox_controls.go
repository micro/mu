package app

// InboxSections distinguishes communication destinations from message filters.
func InboxSections(active string) string {
	return ViewNavigation("Inbox sections", active, []ViewLink{
		{Key: "messages", Label: "Messages", URL: "/inbox"},
		{Key: "chats", Label: "Chats", URL: "/inbox?view=chats"},
	}, false)
}

// InboxViewNavigation is shared by the conversation inbox and its mail
// folders. The agent mailbox path is retained for its normal filters.
func InboxViewNavigation(path, active string) string {
	return InboxSections("messages") + inboxFolders(path, active, "")
}
func inboxFolders(path, active, actions string) string {
	if active == "" {
		active = "all"
	}
	return FilteredActions("Message filters", active, []ViewLink{
		{Key: "all", Label: "All", URL: path},
		{Key: "unread", Label: "Unread", URL: path + "?filter=unread"},
		{Key: "saved", Label: "Saved", URL: path + "?filter=saved"},
		{Key: "sent", Label: "Sent", URL: path + "?filter=sent"},
		{Key: "junk", Label: "Junk", URL: "/inbox?view=junk"},
	}, actions)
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
	controls := inboxFolders(path, filter, ActionLink("/inbox/new", "New message")+LinkMenu("Mail options", []ViewLink{{Label: "Outbox", URL: "/mail?view=outbox"}, {Label: "Mail settings", URL: settingsURL}}))
	controls += searchBar(action, placeholder, query, csrf, true)
	return PageControls("", InboxSections("messages"), controls)
}
