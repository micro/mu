package server

// landingCanvas uses the same surfaces, controls and icons as the runtime.
// Capability descriptions link to real destinations without invented personal data.
func landingCanvas() string {
	return `<section class="landing-canvas" aria-label="Preview of your personal space"><div class="canvas-heading"><span>Home</span></div>
<div class="canvas-widgets"><article class="record-card"><div class="metadata-row"><img src="/apps.svg" width="24" height="24" alt=""><h2>Apps</h2></div><p>Keep a shopping list, practice spelling or open a tool you made with Micro.</p><a href="/apps">Browse apps</a></article>
<article class="record-card"><div class="metadata-row"><img src="/events.svg" width="24" height="24" alt=""><h2>Upcoming</h2></div><p>See what’s coming up and set reminders for your day.</p><a href="/events">View upcoming</a></article>
<article class="record-card"><div class="metadata-row"><img src="/chat.png" width="24" height="24" alt=""><h2>Inbox</h2></div><p>Mail, conversations and updates from your agents.</p><a href="/inbox">Open inbox</a></article></div>
<a class="canvas-ask composer" href="/home"><span>Ask Micro</span><span class="canvas-send" aria-hidden="true">→</span></a>
<nav class="canvas-apps" aria-label="Personal space destinations"><a class="launcher-tile" href="/home"><img src="/home.png" width="44" height="44" alt=""><span>Home</span></a><a class="launcher-tile" href="/apps"><img src="/apps.svg" width="44" height="44" alt=""><span>Apps</span></a><a class="launcher-tile" href="/inbox"><img src="/email.svg" width="44" height="44" alt=""><span>Inbox</span></a><a class="launcher-tile" href="/agents"><img src="/agent.svg" width="44" height="44" alt=""><span>Agents</span></a><a class="launcher-tile" href="/services"><img src="/tools.svg" width="44" height="44" alt=""><span>Services</span></a></nav>
</section>`
}
