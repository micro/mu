package apps

import _ "embed"

// learningJS is injected after window.mu, before app code. It is local UI only;
// activity state grants no account permissions and never invokes an agent.
//
//go:embed static/learning.js
var learningJS string

func learningShim() string { return "<script>" + learningJS + "</script>" }
