package app

// InboxSections distinguishes communication destinations from message filters.
func InboxSections(active string) string {
	switch active {
	case "mail", "junk":
		active = "mail"
	case "sms", "whatsapp", "messages":
		active = "messages"
	case "chats", "chat", "assistant":
		active = "chats"
	default:
		active = "all"
	}
	return ViewNavigation("Inbox sections", active, []ViewLink{
		{Key: "all", Label: "All", URL: "/inbox"},
		{Key: "messages", Label: "Messages", URL: "/inbox?filter=messages"},
		{Key: "chats", Label: "Chats", URL: "/inbox?view=chats"},
		{Key: "mail", Label: "Mail", URL: "/inbox?filter=mail"},
	}, false)
}

// InboxClient maps the public filter to the stored thread channel.
func InboxClient(filter string) string {
	switch filter {
	case "assistant":
		return "web"
	case "mail", "chat", "sms", "whatsapp", "calendar":
		return filter
	}
	return ""
}

// InboxViewNavigation is shared by the conversation inbox and its mail
// folders. The agent mailbox path is retained for its normal filters.
func InboxViewNavigation(path, active string) string {
	return InboxSections(active) + inboxFolders(path, active, "")
}
func inboxFolders(path, active, actions string) string {
	if active == "" {
		active = "all"
	}
	links := []ViewLink{
		{Key: "all", Label: "All", URL: path},
		{Key: "unread", Label: "Unread", URL: path + "?filter=unread"},
		{Key: "saved", Label: "Saved", URL: path + "?filter=saved"},
		{Key: "sent", Label: "Sent", URL: path + "?filter=sent"},
	}
	links = append(links, ViewLink{Key: "messages", Label: "Messages", URL: path + "?filter=messages"})
	for _, key := range []string{"mail", "assistant", "chat", "sms", "whatsapp", "calendar"} {
		links = append(links, ViewLink{Key: key, Label: ClientName(InboxClient(key)), URL: path + "?filter=" + key})
	}
	links = append(links, ViewLink{Key: "junk", Label: "Junk", URL: "/inbox?view=junk"})
	return FilteredActions("Message filters", active, links, actions)
}

// InboxControls keeps actions and a private POST search consistent across
// Inbox views. Search terms must never appear in URLs or reverse-proxy logs.
func InboxControls(path, filter, query, csrf, settingsURL string) string {
	action, placeholder := path, "Search your inbox"
	switch filter {
	case "junk":
		action, placeholder = "/inbox?view=junk", "Search junk mail"
	default:
		if filter == "messages" || filter == "unread" || filter == "saved" || filter == "sent" || InboxClient(filter) != "" {
			action += "?filter=" + filter
		}
	}
	actions := ActionLink("/inbox/new", "New message")
	if filter == "mail" || filter == "junk" || filter == "sent" {
		actions += ActionLinks([]ViewLink{{Label: "Outbox", URL: "/mail?view=outbox"}, {Label: "Mail settings", URL: settingsURL}})
	}
	if path == "/inbox" && (filter == "" || filter == "all" || filter == "mail") {
		actions += TextLink("Open Mail", "/mail")
	}
	controls := inboxFolders(path, filter, actions)
	controls += searchBar(action, placeholder, query, csrf, true)
	return PageControls("", InboxSections(filter), controls)
}
