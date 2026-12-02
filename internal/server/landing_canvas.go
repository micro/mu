package server

// landingCanvas uses the same surfaces, controls and icons as the runtime.
// Capability descriptions link to real destinations without invented personal data.
func landingCanvas() string {
	return `<section class="landing-canvas" aria-label="Explore Micro"><div class="canvas-heading"><span>Your personal space</span></div>
<div class="canvas-widgets"><article class="record-card"><div class="metadata-row"><img src="/docs.svg" width="24" height="24" alt=""><h2>Notes</h2></div><p>Keep ideas, lists and things you want to remember.</p><a href="/notes">Open notes</a></article>
<article class="record-card"><div class="metadata-row"><img src="/events.svg" width="24" height="24" alt=""><h2>Reminders</h2></div><p>See what’s coming up and set reminders for your day.</p><a href="/events">Open reminders</a></article>
<article class="record-card"><div class="metadata-row"><img src="/chat.png" width="24" height="24" alt=""><h2>Conversations</h2></div><p>Questions, plans and things to come back to.</p><a href="/inbox">Open inbox</a></article></div>
<a class="canvas-ask composer" href="/app/"><span>Ask Micro</span><span class="canvas-send" aria-hidden="true">→</span></a>
<div class="canvas-apps"><a class="launcher-tile" href="/apps"><img src="/apps.svg" width="44" height="44" alt=""><span>Learning apps</span></a><a class="launcher-tile" href="/video"><img src="/video.png" width="44" height="44" alt=""><span>Videos</span></a><a class="launcher-tile" href="/home?view=feed"><img src="/news.png" width="44" height="44" alt=""><span>Feed</span></a><a class="launcher-tile" href="/agents"><img src="/agent.svg" width="44" height="44" alt=""><span>Agents</span></a></div>
</section>`
}
