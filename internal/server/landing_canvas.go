package server

// landingCanvas explains the five workspace destinations without duplicating navigation.
func landingCanvas() string {
	return `<section class="landing-section" aria-labelledby="landing-includes"><h2 id="landing-includes">What’s in your workspace</h2>
<dl class="landing-areas">
<div><dt>Home</dt><dd>Open your apps, return to recent activity and see your day at a glance.</dd></div>
<div><dt>Inbox</dt><dd>Read your mail and follow conversations with people and agents.</dd></div>
<div><dt>Agents</dt><dd>Talk to Micro and the assistants you create.</dd></div>
<div><dt>Apps</dt><dd>Discover, open and install apps for everyday activities.</dd></div>
<div><dt>Services</dt><dd>Use calendar, tasks, docs, files, chat and other tools directly.</dd></div>
</dl></section>`
}
