package model

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	gmai "go-micro.dev/v6/model"
	"golang.org/x/sync/semaphore"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/codex"
	"mu/internal/settings"
)

var (
	// Limit concurrent LLM requests to prevent memory bloat
	llmSemaphore = semaphore.NewWeighted(5)
	llmTimeout   = 120 * time.Second

	// Anthropic cache stats
	cacheStatsMu        sync.Mutex
	cacheHits           int
	cacheMisses         int
	cacheReadTokens     int
	cacheCreationTokens int
)

// getAtlasAPIKey reads Atlas Cloud's key.
//
// ATLASCLOUD_API_KEY is the name, because it is the provider's own and the one
// on the live instance. ATLAS_API_KEY was ours, shorter by four characters and
// different from what an operator copying a key out of Atlas's dashboard has in
// front of them — so it stays readable, for the installs already running on it,
// and is not what anything documents.
//
// OPENAI_API_KEY last, and only because Atlas speaks the OpenAI protocol: an
// instance pointed at a compatible endpoint had one key for both.
// getAtlasAPIKey reads Atlas Cloud's key, under either of its own names.
//
// OPENAI_API_KEY was a third name on this list and is not one. That setting is
// the credential for whatever OpenAI-compatible endpoint the operator
// configured — Ollama, vLLM, llama.cpp, a proxy — and reading it here had two
// consequences, both bad.
//
// It sent that key somewhere it was never meant to go. AtlasKey() is what
// decides whether this box "has Atlas", so setting OPENAI_API_KEY for a server
// on localhost made the instance start posting it to Atlas Cloud.
//
// And it made the local endpoint unreachable. nativeLLMFor checks the Atlas key
// before it reaches the OPENAI_BASE_URL branch, so an operator who set a base
// URL and a key — which is the whole documented configuration — got Atlas and a
// DeepSeek model id instead of their own server. The one arrangement where it
// worked was AI_PROVIDER set explicitly, which takes the preferred-provider path
// above the check.
func getAtlasAPIKey() string {
	for _, k := range []string{"ATLASCLOUD_API_KEY", "ATLAS_API_KEY"} {
		if v := settings.Get(k); v != "" {
			return v
		}
	}
	return ""
}

// getGeminiAPIKey reads Google's key.
//
// GEMINI_API_KEY is the name Google's own docs and console use. GOOGLE_API_KEY
// is deliberately not read: this instance already uses it for Maps, Places and
// Calendar, and a Maps key handed to the model API is a failure at the first
// call with nothing on screen to say the two are different things.
func getGeminiAPIKey() string {
	return settings.Get("GEMINI_API_KEY")
}

// GeminiModel is the model to send Gemini when the caller did not name one —
// the counterpart of AtlasModel and OpenRouterModel.
func GeminiModel() string {
	if m := settings.Get("GEMINI_MODEL"); m != "" {
		return m
	}
	return ModelGeminiFlash
}

// Configured reports whether at least one AI provider is available — a key or
// endpoint set via env/settings, or a local Ollama detected. Used to gate the
// agent/chat and to decide whether a fresh instance still needs setup.
func Configured() bool {
	if settings.Get("ANTHROPIC_API_KEY") != "" {
		return true
	}
	if getAtlasAPIKey() != "" {
		return true
	}
	if getGeminiAPIKey() != "" {
		return true
	}
	if getOpenRouterAPIKey() != "" {
		return true
	}
	if getAIMLAPIKey() != "" {
		return true
	}
	if settings.Get("OPENAI_BASE_URL") != "" {
		return true
	}
	return detectOllama() != ""
}

// Atlas Cloud model aliases — used to route requests to Atlas Cloud
// instead of Anthropic. Any model string starting with "deepseek" or
// "qwen" is routed to Atlas Cloud automatically.
const (
	ModelDeepSeekPro   = "deepseek-ai/deepseek-v4-pro"
	ModelDeepSeekFlash = "deepseek-ai/deepseek-v4.1-flash-1214"
	ModelQwenPlus      = "qwen/qwen3.6-plus"
	ModelGLM           = "zai-org/glm-5.3"
	ModelGLMFlash      = "zai-org/glm-5.3-flash"

	// Gemini, by the aliases Google keeps pointed at the current generation
	// rather than by a pinned id.
	//
	// gemini-2.5-pro was the obvious constant to write and it is already
	// refused: "no longer available to new users. Please update your code."
	// A pinned model id is a decision with a shelf life measured in months,
	// and the place it is written down is not the place anybody revisits — the
	// same reason DefaultModel stopped naming claude-sonnet-4-6. GEMINI_MODEL
	// is how an operator pins one on purpose.
	ModelGeminiPro   = "gemini-pro-latest"
	ModelGeminiFlash = "gemini-flash-latest"

	// Anthropic, by name.
	//
	// Every other provider here had named constants and Anthropic did not, so
	// the menu could only offer "whatever DefaultModel returns" and "the cheap
	// one" — which is how an instance with an Anthropic key offered no way to
	// pick Opus. These are the three worth choosing between, and they are
	// pinned rather than aliased because Anthropic publishes no -latest alias
	// to point at instead.
	//
	// A pinned id is a decision with a shelf life, which is the argument the
	// Gemini block above makes for aliases. It applies here too: ANTHROPIC_MODEL
	// is how an operator moves the default on, and these three are what the
	// menu offers until somebody edits them.
	ModelClaudeOpus   = "claude-opus-5"
	ModelClaudeSonnet = "claude-sonnet-5"
	ModelClaudeHaiku  = "claude-haiku-4-5-20251001"
)

// DefaultModel is the model used for interactive queries (chat, agent).
// Anthropic wins when its key is set. OpenRouter is the interactive
// default only when it is the cloud provider in play — its slugs are
// provider/model, and a bare Claude id would 400.
func DefaultModel() string {
	if p, _, _, ok := PreferredProvider(); ok && p != ProviderAnthropic {
		return PreferredModel(p, false)
	}
	if m := settings.Get("ANTHROPIC_MODEL"); m != "" {
		return m
	}
	if getOpenRouterAPIKey() != "" && settings.Get("ANTHROPIC_API_KEY") == "" {
		return OpenRouterModel()
	}
	if settings.Get("ANTHROPIC_API_KEY") == "" {
		if getAtlasAPIKey() != "" {
			return AtlasModel()
		}
		if getGeminiAPIKey() != "" {
			return GeminiModel()
		}
		if getAIMLAPIKey() != "" {
			return AIMLAPIModel()
		}
	}
	// Current generation. This said claude-sonnet-4-6 — a generation behind,
	// pinned in a constant nobody revisits, on an instance whose operator
	// assumed it was getting the current model. A default model is a decision
	// with a shelf life; ANTHROPIC_MODEL is how an operator overrides it and
	// AGENT_MODEL is how they change only the agent's.
	return ModelClaudeSonnet
}

// AtlasModel is the model to send Atlas Cloud when the caller did not name one
// of theirs — the counterpart of OpenRouterModel, and for the same reason: a
// provider chosen as the last one available still has to be sent a model id it
// recognises.
func AtlasModel() string {
	if m := settings.Get("ATLAS_MODEL"); m != "" {
		return m
	}
	return ModelDeepSeekPro
}

// AtlasFlashModel follows the operator’s Flash release without upgrading cheap jobs to Pro.
func AtlasFlashModel() string {
	if m := AtlasModel(); strings.HasPrefix(m, "deepseek-ai/deepseek-v4.1-flash") {
		return m
	}
	return ModelDeepSeekFlash
}

// BackgroundModel is the model used for cheap background tasks
// (summaries, tags, moderation, topics).
func BackgroundModel() string {
	// The preferred provider's cheap end, when one is set.
	//
	// This reached for Atlas the moment an Atlas key existed, whatever the
	// instance preferred — which is how an Anthropic-first instance ended up
	// doing its summaries on DeepSeek without anybody choosing that.
	if p, _, _, ok := PreferredProvider(); ok {
		if m := PreferredModel(p, true); m != "" {
			return m
		}
	}
	if getAtlasAPIKey() != "" {
		return AtlasFlashModel()
	}
	if getOpenRouterAPIKey() != "" {
		return OpenRouterModel()
	}
	if getAIMLAPIKey() != "" && settings.Get("ANTHROPIC_API_KEY") == "" {
		return AIMLAPIModel()
	}
	return ModelClaudeHaiku
}

// AtlasHosted reports whether a model id is one Atlas Cloud serves.
//
// Exported because the agent has to make the same judgement when an operator
// names a model in AGENT_MODEL: which provider a model belongs to is this
// package's knowledge, and a second copy of the prefix list in agent/ would be
// the kind that drifts.
func AtlasHosted(model string) bool { return isAtlasModel(model) }

// GeminiHosted reports whether a model id is one Google serves.
//
// Here rather than in agent/, for the reason AtlasHosted gives: which provider
// a model belongs to is this package's knowledge, and a second copy of the
// prefix list somewhere else is the kind that drifts. It matters more for
// Gemini than for Atlas — a Gemini id is a bare name with no slash in it, which
// is Anthropic's shape, so without this a run asked for gemini-2.5-pro is sent
// to Anthropic and answered with a 400.
func GeminiHosted(model string) bool {
	return strings.HasPrefix(strings.ToLower(model), "gemini")
}

// AtlasKey and GeminiKey are the keys, for callers outside this package.
//
// Exported so the agent asks rather than reading the environment itself. It
// read ATLAS_API_KEY directly in two places, which is how a variable gets
// renamed everywhere except the one path that matters.
func AtlasKey() string  { return getAtlasAPIKey() }
func GeminiKey() string { return getGeminiAPIKey() }

// isAtlasModel returns true if the model should be routed to Atlas Cloud.
func isAtlasModel(model string) bool {
	return strings.HasPrefix(strings.ToLower(model), "zai-org/glm-") || strings.HasPrefix(model, "deepseek") ||
		strings.HasPrefix(model, "qwen") ||
		strings.HasPrefix(model, "Qwen") ||
		strings.HasPrefix(model, "glm") ||
		strings.HasPrefix(model, "kimi") ||
		strings.HasPrefix(model, "minimax")
}

// AskHTMLApp uses the authenticated owner's preview for HTML generation only.
// Keep account selection outside Prompt so a client cannot request Codex.
func AskHTMLApp(owner string, prompt *Prompt) (string, error) {
	return generate(prompt, owner)
}

func generate(prompt *Prompt, appOwner string) (string, error) {
	// Acquire semaphore to limit concurrent requests
	ctx, cancel := context.WithTimeout(context.Background(), llmTimeout+5*time.Second)
	defer cancel()

	queueStart := time.Now()
	if err := llmSemaphore.Acquire(ctx, 1); err != nil {
		app.Log("timing", "phase=model_queue caller=%s duration_ms=%.3f status=error", prompt.Caller, float64(time.Since(queueStart))/float64(time.Millisecond))
		return "", fmt.Errorf("LLM request queue full, please try again later")
	}
	app.Log("timing", "phase=model_queue caller=%s duration_ms=%.3f status=done", prompt.Caller, float64(time.Since(queueStart))/float64(time.Millisecond))
	defer llmSemaphore.Release(1)

	systemPromptText, err := BuildSystemPrompt(prompt)
	if err != nil {
		return "", err
	}

	if appOwner != "" && auth.CodexPreviewEnabled(appOwner) {
		ctx, err := codex.ForAccount(ctx, appOwner)
		if err != nil {
			return "", err
		}
		m := gmai.New("codex", gmai.WithModel(codex.Model), gmai.WithMaxTokens(prompt.MaxTokens))
		started := time.Now()
		resp, err := m.Generate(ctx, &gmai.Request{SystemPrompt: systemPromptText, Prompt: prompt.Question})
		var used gmai.Usage
		if resp != nil {
			used = resp.Usage
			recordUsage(prompt.Caller, codex.Model, used.InputTokens, used.OutputTokens, 0, 0)
		}
		if err != nil {
			logModelCall("codex", codex.Model, prompt.Caller, "generate", started, err, used)
			return "", fmt.Errorf("codex: %w", err)
		}
		reply, err := completedText(resp)
		logModelCall("codex", codex.Model, prompt.Caller, "generate", started, err, used)
		return reply, err
	}

	if prompt.Caller != "app-safety" {
		app.Log("ai", "[LLM] Question: %s", truncateLog(prompt.Question, 100))
	}

	messages := []map[string]string{
		{"role": "system", "content": systemPromptText},
	}

	for _, v := range prompt.Context {
		messages = append(messages, map[string]string{"role": "user", "content": v.Prompt})
		messages = append(messages, map[string]string{"role": "assistant", "content": v.Answer})
	}

	messages = append(messages, map[string]string{"role": "user", "content": prompt.Question})

	selection := prompt.composition().LLM
	model := selection.ID
	if model == "" && selection.Provider == "" {
		model = DefaultModel()
	}

	caller := prompt.Caller
	if caller == "" {
		caller = "unknown"
	}

	maxTok := prompt.MaxTokens
	if maxTok == 0 {
		maxTok = 4096
	}

	// Every non-streaming model call goes through go-micro's ai package.
	return generateViaMicroMeasured(prompt.UsageContext, model, systemPromptText, messages, caller, maxTok, selection.Provider)
}

func generateStream(prompt *Prompt, onToken func(string)) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), llmTimeout+5*time.Second)
	defer cancel()

	queueStart := time.Now()
	if err := llmSemaphore.Acquire(ctx, 1); err != nil {
		app.Log("timing", "phase=model_queue caller=%s duration_ms=%.3f status=error", prompt.Caller, float64(time.Since(queueStart))/float64(time.Millisecond))
		return "", fmt.Errorf("LLM request queue full, please try again later")
	}
	app.Log("timing", "phase=model_queue caller=%s duration_ms=%.3f status=done", prompt.Caller, float64(time.Since(queueStart))/float64(time.Millisecond))
	defer llmSemaphore.Release(1)

	systemPromptText, err := BuildSystemPrompt(prompt)
	if err != nil {
		return "", err
	}

	msgs := []map[string]string{
		{"role": "system", "content": systemPromptText},
	}
	for _, v := range prompt.Context {
		msgs = append(msgs, map[string]string{"role": "user", "content": v.Prompt})
		msgs = append(msgs, map[string]string{"role": "assistant", "content": v.Answer})
	}
	msgs = append(msgs, map[string]string{"role": "user", "content": prompt.Question})

	selection := prompt.composition().LLM
	mdl := selection.ID
	if mdl == "" && selection.Provider == "" {
		mdl = DefaultModel()
	}

	clr := prompt.Caller
	if clr == "" {
		clr = "unknown"
	}

	maxTok := prompt.MaxTokens
	if maxTok == 0 {
		maxTok = 4096
	}

	// Stream through go-micro; it falls back to a single Generate for
	// providers that don't support streaming.
	return streamViaMicro(mdl, systemPromptText, msgs, clr, maxTok, onToken, selection.Provider)
}

// CacheStats returns Anthropic prompt cache statistics
func CacheStats() (hits, misses, readTokens, creationTokens int) {
	cacheStatsMu.Lock()
	defer cacheStatsMu.Unlock()
	return cacheHits, cacheMisses, cacheReadTokens, cacheCreationTokens
}

func truncateLog(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

// ── Local model support (Ollama, llama.cpp, vLLM, etc.) ──

// detectOllama checks if Ollama is running on the default port.
func detectOllama() string {
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get("http://localhost:11434/api/tags")
	if err != nil {
		return ""
	}
	resp.Body.Close()
	if resp.StatusCode == 200 {
		app.Log("ai", "Auto-detected Ollama at localhost:11434")
		return "http://localhost:11434/v1"
	}
	return ""
}

// DetectLocalModel asks an OpenAI-compatible server what it can run, and picks
// one.
//
// For setup, which knows the endpoint and has to store a model with it: the
// model is required now — there is no default worth inventing for a server whose
// ids are whatever that machine has pulled — and asking somebody to type
// "llama3.2" at the moment they have just said "use Ollama" is asking them for
// something the server already knows.
//
// baseURL in the configured form, with the version segment on it, because that
// is what /models hangs off. Empty when the server cannot be reached or has
// nothing, and the caller stores nothing rather than a guess.
func DetectLocalModel(baseURL, apiKey string) string {
	return detectLocalModel(baseURL, apiKey)
}

// detectLocalModel finds the best available model from a local server.
func detectLocalModel(baseURL, apiKey string) string {
	client := &http.Client{Timeout: 5 * time.Second}
	req, _ := http.NewRequest("GET", baseURL+"/models", nil)
	req.Header.Set("Authorization", "Bearer "+apiKey)
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()

	var result struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	json.NewDecoder(resp.Body).Decode(&result)

	// Prefer larger models, then any available
	preferred := []string{"llama3", "llama3.1", "llama3.2", "mistral", "qwen", "gemma", "phi"}
	for _, pref := range preferred {
		for _, m := range result.Data {
			if strings.Contains(strings.ToLower(m.ID), pref) {
				app.Log("ai", "Using local model: %s", m.ID)
				return m.ID
			}
		}
	}
	if len(result.Data) > 0 {
		app.Log("ai", "Using local model: %s", result.Data[0].ID)
		return result.Data[0].ID
	}
	return ""
}

// LocalModelAvailable returns true if a local model server is reachable.
func LocalModelAvailable() bool {
	if settings.Get("OPENAI_BASE_URL") != "" {
		return true
	}
	return detectOllama() != ""
}

func init() {
	// Inject cache stats function into app package to avoid import cycle
	app.CacheStatsFunc = CacheStats
}

// ServedModel is the id to send when the selected provider is known to serve a
// model: the one configured for the OpenAI-compatible endpoint, or a GLM name
// GLMModel maps. That endpoint's ids are its own, so a deepseek/ or qwen/
// prefix on the configured one does not name Atlas. Empty otherwise.
func ServedModel(provider, id string) string {
	if provider == ProviderLocal && id != "" && id == LocalModel() {
		return id
	}
	return GLMModel(provider, id)
}

// GLMModel maps the supported GLM names to the selected provider's identifier.
// Empty means this is not one of these models or the provider does not serve it.
func GLMModel(provider, id string) string {
	name := strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(id)), "zai-org/"), "z-ai/")
	if name != "glm-5.3" && name != "glm-5.3-flash" {
		return ""
	}
	switch provider {
	case ProviderAtlasCloud:
		return "zai-org/" + name
	case ProviderOpenRouter:
		return "z-ai/" + name
	}
	return ""
}
