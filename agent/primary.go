package agent

import "mu/internal/thread"

const primaryThreadKey = "primary:micro"

func primaryConversation(owner string) *thread.Thread {
	return thread.Find(owner, thread.WebClient, primaryThreadKey)
}

func openPrimaryConversation(owner string) *thread.Thread {
	return thread.Open(owner, thread.WebClient, primaryThreadKey)
}
