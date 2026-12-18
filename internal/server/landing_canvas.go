package server

// landingCanvas explains the six workspace destinations without duplicating navigation.
func landingCanvas() string {
	return `<section class="landing-section" aria-labelledby="landing-includes"><h2 id="landing-includes">What’s in your workspace</h2>
<dl class="landing-areas">
<div><dt>Home</dt><dd>Open your apps, return to recent activity and see your day at a glance.</dd></div>
<div><dt>Inbox</dt><dd>Read mail, messages, chats and invitations.</dd></div>
<div><dt>Agents</dt><dd>Talk to Micro and other agents, delegate work and schedule prompts.</dd></div>
<div><dt>Apps</dt><dd>Discover, open and install apps for everyday activities.</dd></div>
<div><dt>Studio</dt><dd>Create, refine and publish apps, agents and workflows.</dd></div>
<div><dt>Services</dt><dd>Use calendar, documents, files and other capabilities directly.</dd></div>
</dl></section>`
}
