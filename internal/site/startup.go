package site

// Shared stylesheet, no model calls, personal data, inline scripts or new UI
// framework. The original URL stays in place and resumes when startup completes.
const StartupHTML = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="referrer" content="no-referrer"><title>Micro</title><link rel="stylesheet" href="/mu.css"></head><body><div class="page"><header><a class="brand" href="/">Micro</a></header><main><div class="conversation"><div class="prompt-panel"><div class="prompt-welcome" role="status" aria-live="polite"><h1>Micro</h1><p>Loading your saved information…</p><p class="text-muted">This page will continue automatically.</p></div></div></div></main></div></body></html>`
