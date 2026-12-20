package setup

import (
	"html"
	"net/http"
	"strings"

	"mu/internal/model"
	"mu/internal/settings"
)

// FormConnection accepts only POST body fields. Never put a key in a URL.
func FormConnection(r *http.Request) Connection {
	return Connection{
		Provider: r.PostFormValue("provider"),
		Key:      r.PostFormValue("key"),
		BaseURL:  r.PostFormValue("base_url"),
		Model:    r.PostFormValue("model"),
	}
}

// ConnectionFields is the shared form fragment. Secrets are never rendered
// back to the browser, even after an error.
func ConnectionFields(c Connection, firstRun bool) string {
	var b strings.Builder
	selected, ok := providerByID(c.Provider)
	if !ok && !firstRun {
		selected, ok = providerByID(settings.Get("AI_PROVIDER"))
	}
	oldBase, oldErr := localBase(settings.Get("OPENAI_BASE_URL"))
	if c.BaseURL == "" && !firstRun {
		c.BaseURL = settings.Get("OPENAI_BASE_URL")
	}
	if c.BaseURL != "" {
		if base, err := localBase(c.BaseURL); err == nil {
			c.BaseURL = base
		} else {
			c.BaseURL = ""
		}
	}
	if c.Model == "" && ok && !firstRun && (selected.ID != "local" || (oldErr == nil && (c.BaseURL == "" || c.BaseURL == oldBase))) {
		c.Model = settings.Get(selected.ModelSetting)
	}
	esc := html.EscapeString
	b.WriteString(`<label class="field-label">AI provider<select name="provider" class="form-input w-full">`)
	if firstRun {
		later := ""
		if !ok {
			later = " selected"
		}
		b.WriteString(`<option value="later"` + later + `>Set up later</option>`)
	} else {
		b.WriteString(`<option value="">Choose a provider</option>`)
	}
	// Keep the established web ordering while preserving CLI choice numbers.
	providers := Providers()
	for i, p := range providers {
		if p.ID == "aimlapi" {
			copy(providers[1:i+1], providers[:i])
			providers[0] = p
			break
		}
	}
	for _, p := range providers {
		sel := ""
		if ok && selected.ID == p.ID {
			sel = " selected"
		}
		savedModel := ""
		if !firstRun {
			savedModel = settings.Get(p.ModelSetting)
		}
		b.WriteString(`<option value="` + esc(p.ID) + `"` + sel + ` data-key-url="` + esc(p.KeyURL) + `" data-model="` + esc(savedModel) + `">` + esc(p.Name) + `</option>`)
	}
	b.WriteString(`</select></label>
<div data-ai-connection-fields>
<label class="field-label">API key<input name="key" type="password" autocomplete="new-password" class="form-input w-full" placeholder="Leave blank to keep an existing key"></label>
<p class="text-muted text-sm"><a data-ai-key-link hidden target="_blank" rel="noopener noreferrer">Get an API key</a> <span data-ai-key-help>Only needed for a hosted or secured endpoint.</span></p>
<div data-ai-local-fields>
<label class="field-label">Model server URL<input name="base_url" value="` + esc(c.BaseURL) + `" placeholder="http://localhost:11434/v1" class="form-input w-full"></label>
<p class="text-muted text-sm">Ollama, llama.cpp, vLLM or another OpenAI-compatible server. This address must be reachable from Micro, not just your browser.</p>
</div>
<label class="field-label">Model<input name="model" list="ai-model-options" value="` + esc(c.Model) + `" class="form-input w-full" placeholder="Provider default or model ID"></label>
<datalist id="ai-model-options"></datalist>
<p class="text-muted text-sm">Choose a chat model that supports tool calling. Local endpoints need a model ID; if exactly one is advertised, Micro can select it.</p>
</div>`)
	return b.String()
}

// AdminForm renders the guided configuration above the advanced raw settings.
func AdminForm(c Connection, errMsg string) string {
	var b strings.Builder
	b.WriteString(`<section class="card" id="ai"><h3>AI provider</h3>`)
	if p, ok := providerByID(settings.Get("AI_PROVIDER")); ok {
		_, _, id, _, err := model.ResolveLLM(model.LLM{Provider: p.ID}, false)
		b.WriteString(`<p class="text-sm">Selected: <strong>` + html.EscapeString(p.Name) + `</strong>`)
		if err != nil {
			b.WriteString(` — configuration incomplete.</p>`)
		} else {
			b.WriteString(` · ` + html.EscapeString(id) + `. Configured, not yet tested here.</p>`)
		}
	} else if model.Configured() {
		b.WriteString(`<p class="text-sm">Automatic provider selection is configured. Choose a provider to make it explicit.</p>`)
	} else {
		b.WriteString(`<p class="text-sm">No provider configured. The core workspace still works.</p>`)
	}
	if errMsg != "" {
		b.WriteString(`<p role="alert" class="text-error">` + html.EscapeString(errMsg) + `</p>`)
	}
	if settings.Get("AGENT_MODEL") != "" {
		b.WriteString(`<p class="text-muted text-sm">An explicit AGENT_MODEL setting can override the selected provider. Review Advanced model settings if you intend to switch all requests.</p>`)
	}
	b.WriteString(`<form method="post" action="/admin/config" class="form" data-ai-provider-form>
<input type="hidden" name="action" value="ai_save">` + ConnectionFields(c, false) + `
<div class="form-actions"><button type="button" class="btn secondary" data-ai-check>Test connection</button><button type="submit" class="btn">Save provider</button></div>
<p class="text-muted text-sm" role="status" data-ai-status></p>
<p class="text-muted text-sm">Testing lists advertised models without sending an inference request. It does not confirm model access, credits or tool calling. Values set in the environment cannot be changed here.</p>
</form></section>`)
	return b.String()
}
