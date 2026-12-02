package apps

import _ "embed"

// The host owns playback and browser history; app documents remain sandboxed.
//
//go:embed static/media.js
var appMediaBridgeJS string
