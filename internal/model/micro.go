package model

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	gmai "go-micro.dev/v6/model"
	_ "go-micro.dev/v6/model/anthropic"
	_ "go-micro.dev/v6/model/atlascloud"
	_ "go-micro.dev/v6/model/gemini"
	_ "go-micro.dev/v6/model/openai"

	"mu/internal/app"
	"mu/internal/settings"
	"mu/internal/usage"
)

// resolveProvider picks the go-micro ai provider and credentials for a model,
// mirroring mu's existing routing: Atlas Cloud for its models, OpenRouter
// for provider/model slugs, then Anthropic if a key is set, then OpenRouter
// as the remaining cloud option, otherwise a local OpenAI-compatible server.
func resolveProvider(model string) (provider, apiKey, baseURL string, err error) {
	if p, k, base, ok := PreferredProvider(); ok && GLMModel(p, model) != "" {
		return p, k, base, nil
	}
	if TrustedRouterHosted(model) {
		return ProviderTrustedRouter, getTrustedRouterAPIKey(), trustedRouterBaseURL, nil
	}
	if GeminiHosted(model) {
		if key := getGeminiAPIKey(); key != "" {
			return ProviderGemini, key, "", nil
		}
		return "", "", "", fmt.Errorf("selected Gemini model has no configured key")
	}
	if isAtlasModel(model) && getAtlasAPIKey() != "" {
		return "atlascloud", getAtlasAPIKey(), "", nil
	}
	if isOpenRouterModel(model) && getOpenRouterAPIKey() != "" {
		return "openrouter", getOpenRouterAPIKey(), openRouterBaseURL, nil
	}
	if isAtlasModel(model) {
		return "", "", "", fmt.Errorf("selected Atlas model has no configured key")
	}
	// AI/ML API ids are provider/model too. Only reached with no OpenRouter
	// key, so an instance that has one routes exactly as before.
	if isOpenRouterModel(model) && getAIMLAPIKey() != "" {
		return ProviderAIMLAPI, getAIMLAPIKey(), aimlapiBaseURL, nil
	}
	// TrustedRouter ids have the same shape, after both of those.
	if isOpenRouterModel(model) && getTrustedRouterAPIKey() != "" {
		return ProviderTrustedRouter, getTrustedRouterAPIKey(), trustedRouterBaseURL, nil
	}
	if isOpenRouterModel(model) {
		return "", "", "", fmt.Errorf("selected OpenRouter model has no configured key")
	}
	// What this instance was told to prefer, before the built-in order.
	//
	// After the two branches above and not before them: those are a model
	// naming its own provider, which is the more specific statement and wins.
	// See PreferredProvider.
	if p, k, base, ok := PreferredProvider(); ok {
		return p, k, base, nil
	}
	if strings.TrimSpace(settings.Get("AI_PROVIDER")) != "" {
		return "", "", "", fmt.Errorf("selected AI provider is unavailable")
	}
	if key := settings.Get("ANTHROPIC_API_KEY"); key != "" {
		return "anthropic", key, "", nil
	}
	if key := getOpenRouterAPIKey(); key != "" {
		return "openrouter", key, openRouterBaseURL, nil
	}
	if key := getAIMLAPIKey(); key != "" {
		return ProviderAIMLAPI, key, aimlapiBaseURL, nil
	}
	if key := getTrustedRouterAPIKey(); key != "" {
		return ProviderTrustedRouter, key, trustedRouterBaseURL, nil
	}
	localURL := settings.Get("OPENAI_BASE_URL")
	localKey := settings.Get("OPENAI_API_KEY")
	if localURL == "" {
		localURL = detectOllama()
	}
	if localURL != "" {
		if localKey == "" {
			localKey = "ollama"
		}
		return "openai", localKey, localURL, nil
	}
	// Atlas as the remaining option, whatever the model was.
	//
	// Above, Atlas is only claimed for models whose names say Atlas — so an
	// instance whose only credential is ATLAS_API_KEY fell through every branch
	// and got "no AI provider configured". Configured() says that instance is
	// set up, because a key is a key; the agent is gated on and every foreground
	// request fails. Background ones did not, because BackgroundModel already
	// returns an Atlas model when there is an Atlas key, so the same instance
	// summarised articles happily and could not answer a question.
	//
	// Last, so a local server still wins: getAtlasAPIKey falls back to
	// OPENAI_API_KEY, and somebody running Ollama with a key set should not be
	// routed to a paid cloud on the strength of it.
	if key := getAtlasAPIKey(); key != "" {
		return "atlascloud", key, "", nil
	}
	return "", "", "", fmt.Errorf("no AI provider configured — set ANTHROPIC_API_KEY, ATLAS_API_KEY, OPENROUTER_API_KEY, AIMLAPI_API_KEY, TRUSTEDROUTER_API_KEY or OPENAI_BASE_URL (Ollama)")
}

// modelFor is the model id the resolved provider will actually accept.
//
// The provider and the model are chosen by separate rules, so a model can
// arrive somewhere that has never heard of it. An OpenAI-compatible local
// server already had this handled below; OpenRouter needs the same, because two
// ordinary configurations send it a Claude id it answers with a 400:
// ANTHROPIC_MODEL left set from a previous provider, which DefaultModel returns
// before it considers OpenRouter at all, and any caller still holding a
// hard-coded default. Both mean the same thing — this is not a slug OpenRouter
// knows — and the answer to both is the configured slug.
func modelFor(provider, model string) string {
	if mapped := GLMModel(provider, model); mapped != "" {
		return mapped
	}
	// Atlas is reached either because the model named it, or as the last
	// remaining provider — and in the second case the model is whatever
	// DefaultModel returned, which with no Anthropic key is a Claude id Atlas
	// has never heard of. Same failure as OpenRouter's below, same answer.
	if provider == "atlascloud" {
		if isAtlasModel(model) {
			return model
		}
		return AtlasModel()
	}
	// Reached by the built-in order with whatever DefaultModel returned, which
	// can be a Claude id left in ANTHROPIC_MODEL. Their catalogue ids are
	// provider/model, so anything else gets the configured one.
	if provider == ProviderAIMLAPI {
		if !isOpenRouterModel(model) || isAtlasModel(model) {
			return AIMLAPIModel()
		}
		return model
	}
	if provider == ProviderTrustedRouter {
		if !isOpenRouterModel(model) || isAtlasModel(model) {
			return TrustedRouterModel()
		}
		return model
	}
	if provider != "openrouter" {
		return model
	}
	// isOpenRouterModel only asks whether it looks like provider/model, and an
	// Atlas slug looks the same. Atlas is claimed first wherever both could
	// match, so reaching here with one means there was no Atlas key and it is
	// not a slug OpenRouter has either.
	if !isOpenRouterModel(model) || isAtlasModel(model) {
		return OpenRouterModel()
	}
	return model
}

// generateViaMicro routes an LLM request through go-micro's ai package — the
// framework is the spine for every model call. The system prompt is sent
// separately, prior turns become conversation history, and the final user
// message is the prompt.
//
// maxTok caps the response length (via go-micro's WithMaxTokens). Cheap
// background callers get a tighter cap to reduce latency and cost.
func generateViaMicro(model, systemPrompt string, messages []map[string]string, caller string, maxTok int, explicitProvider ...string) (reply string, err error) {
	return generateViaMicroMeasured(nil, model, systemPrompt, messages, caller, maxTok, explicitProvider...)
}

func generateViaMicroMeasured(usageCtx context.Context, model, systemPrompt string, messages []map[string]string, caller string, maxTok int, explicitProvider ...string) (reply string, err error) {
	if err := checkBackground(caller); err != nil {
		return "", err
	}
	// Every exit from this function is a verdict on whether the model answers.
	defer func() { recordHealth(err) }()

	var provider, apiKey, baseURL string
	explicit := len(explicitProvider) > 0 && explicitProvider[0] != ""
	if explicit {
		provider, apiKey, model, baseURL, err = ResolveLLM(LLM{Provider: explicitProvider[0], ID: model}, false)
	} else {
		provider, apiKey, baseURL, err = resolveProvider(model)
	}
	if err != nil {
		return "", err
	}

	switch caller {
	case "article-summary", "auto-tag-post", "auto-tag-note", "topic-generation", "topic-summary":
		maxTok = 512
	}

	useModel := model
	if !explicit {
		useModel = modelFor(provider, model)
	}
	if !explicit && provider == "openai" && strings.HasPrefix(model, "claude") {
		useModel = detectLocalModel(baseURL, apiKey)
		if useModel == "" {
			return "", fmt.Errorf("no local model available")
		}
	}

	maxTok = appOutputLimit(provider, useModel, caller, maxTok)
	opts := []gmai.Option{gmai.WithAPIKey(apiKey), gmai.WithModel(useModel)}
	if baseURL != "" {
		// The library appends its own /v1; the setting carries one. See
		// ProviderBaseURL.
		opts = append(opts, gmai.WithBaseURL(ProviderBaseURL(baseURL)))
	}
	if maxTok > 0 {
		opts = append(opts, gmai.WithMaxTokens(maxTok))
	}
	m := gmai.New(provider, opts...)

	// Split mu's flat message list: skip the system role (sent separately),
	// keep prior turns as history, and pull the final user turn as the prompt.
	var history []gmai.Message
	for _, msg := range messages {
		if msg["role"] == "system" {
			continue
		}
		history = append(history, gmai.Message{Role: msg["role"], Content: msg["content"]})
	}
	var question string
	if n := len(history); n > 0 && history[n-1].Role == "user" {
		if s, ok := history[n-1].Content.(string); ok {
			question = s
		}
		history = history[:n-1]
	}

	app.Log("ai", "[LLM] via go-micro %s/%s", provider, useModel)
	started := time.Now()
	var used gmai.Usage
	defer func() { logModelCall(provider, useModel, caller, "generate", started, err, used) }()
	ctx, cancel := context.WithTimeout(context.Background(), generationTimeout(caller, maxTok))
	defer cancel()
	usage.RecordModels(1)
	resp, err := m.Generate(ctx, &gmai.Request{
		SystemPrompt: systemPrompt,
		Messages:     history,
		Prompt:       question,
	})
	if err != nil {
		// A deadline during a body read can surface as a JSON decode error.
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("%s: %w", provider, err)
	}

	used = resp.Usage
	recordUsage(caller, useModel, resp.Usage.InputTokens, resp.Usage.OutputTokens, 0, 0)
	app.RecordRequestCost(usageCtx, app.ProviderCost{Provider: provider, Model: useModel, Cents: estimateCostCents(useModel, resp.Usage.InputTokens, resp.Usage.OutputTokens, 0, 0), InputTokens: resp.Usage.InputTokens, OutputTokens: resp.Usage.OutputTokens})
	app.Log("ai", "[LLM] Usage [%s]: input=%d output=%d (go-micro %s)",
		caller, resp.Usage.InputTokens, resp.Usage.OutputTokens, provider)
	return generationText(resp, provider, useModel, caller, maxTok)
}

// streamViaMicro streams a model response through go-micro, invoking onToken
// for each content chunk and returning the full text. If the provider does not
// support streaming, it falls back to a single Generate call and emits the
// whole reply at once — so every caller works regardless of provider.
func streamViaMicro(model, systemPrompt string, messages []map[string]string, caller string, maxTok int, onToken func(string), explicitProvider ...string) (reply string, err error) {
	if err := checkBackground(caller); err != nil {
		return "", err
	}
	defer func() { recordHealth(err) }()

	var provider, apiKey, baseURL string
	explicit := len(explicitProvider) > 0 && explicitProvider[0] != ""
	if explicit {
		provider, apiKey, model, baseURL, err = ResolveLLM(LLM{Provider: explicitProvider[0], ID: model}, false)
	} else {
		provider, apiKey, baseURL, err = resolveProvider(model)
	}
	if err != nil {
		return "", err
	}
	switch caller {
	case "article-summary", "auto-tag-post", "auto-tag-note", "topic-generation", "topic-summary":
		maxTok = 512
	}

	useModel := model
	if !explicit {
		useModel = modelFor(provider, model)
	}
	if !explicit && provider == "openai" && strings.HasPrefix(model, "claude") {
		useModel = detectLocalModel(baseURL, apiKey)
		if useModel == "" {
			return "", fmt.Errorf("no local model available")
		}
	}

	opts := []gmai.Option{gmai.WithAPIKey(apiKey), gmai.WithModel(useModel)}
	if baseURL != "" {
		// The library appends its own /v1; the setting carries one. See
		// ProviderBaseURL.
		opts = append(opts, gmai.WithBaseURL(ProviderBaseURL(baseURL)))
	}
	if maxTok > 0 {
		opts = append(opts, gmai.WithMaxTokens(maxTok))
	}
	m := gmai.New(provider, opts...)

	var history []gmai.Message
	for _, msg := range messages {
		if msg["role"] == "system" {
			continue
		}
		history = append(history, gmai.Message{Role: msg["role"], Content: msg["content"]})
	}
	var question string
	if n := len(history); n > 0 && history[n-1].Role == "user" {
		if s, ok := history[n-1].Content.(string); ok {
			question = s
		}
		history = history[:n-1]
	}
	req := &gmai.Request{SystemPrompt: systemPrompt, Messages: history, Prompt: question}

	started := time.Now()
	var used gmai.Usage
	logStream := true
	defer func() {
		if logStream {
			logModelCall(provider, useModel, caller, "stream", started, err, used)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), llmTimeout)
	defer cancel()
	usage.RecordModels(1)
	stream, err := m.Stream(ctx, req)
	if err != nil {
		// Provider can't stream — fall back to a single Generate.
		if errors.Is(err, gmai.ErrStreamingUnsupported) {
			logStream = false
			out, gerr := generateViaMicro(model, systemPrompt, messages, caller, maxTok, explicitProvider...)
			if gerr != nil {
				return "", gerr
			}
			if onToken != nil && out != "" {
				onToken(out)
			}
			return out, nil
		}
		return "", fmt.Errorf("%s: %w", provider, err)
	}
	defer stream.Close()

	app.Log("ai", "[LLM] streaming via go-micro %s/%s", provider, useModel)
	var sb strings.Builder

	for {
		resp, rerr := stream.Recv()
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return sb.String(), rerr
		}
		if resp.Reply != "" {
			sb.WriteString(resp.Reply)
			if onToken != nil {
				onToken(resp.Reply)
			}
		}
		// The final chunk carries token usage (no content).
		if resp.Usage.TotalTokens > 0 || resp.Usage.InputTokens > 0 || resp.Usage.OutputTokens > 0 {
			used = resp.Usage
		}
	}
	recordUsage(caller, useModel, used.InputTokens, used.OutputTokens, 0, 0)
	app.Log("ai", "[LLM] Usage [%s]: input=%d output=%d (go-micro %s stream)",
		caller, used.InputTokens, used.OutputTokens, provider)
	return sb.String(), nil
}

func logModelCall(provider, model, caller, method string, started time.Time, err error, used gmai.Usage) {
	outcome := "done"
	if err != nil {
		outcome = "error"
	}
	detail := ""
	if err != nil {
		detail = ProviderErrorDetail(err.Error())
	}
	duration := time.Since(started)
	app.RecordExternalCall(app.APILogEntry{Kind: "model", Time: started, Service: provider, Method: method, Model: model, Outcome: outcome, Error: detail, ErrorKind: string(gmai.ClassifyError(err)), Duration: duration, InputTokens: used.InputTokens, OutputTokens: used.OutputTokens})
	app.Log("timing", "phase=model caller=%s provider=%s model=%s status=%s duration_ms=%.3f", caller, provider, model, outcome, float64(duration)/float64(time.Millisecond))
}

// ErrEmptyText identifies a successful call without usable output.
var ErrEmptyText = errors.New("model returned empty text")

// Text-only requests must never treat pending tool calls as completed writing.
func completedText(resp *gmai.Response) (string, error) {
	if resp == nil {
		return "", fmt.Errorf("model returned no response")
	}
	if len(resp.ToolCalls) > 0 {
		return "", fmt.Errorf("model returned tool calls to a text-only request")
	}
	switch strings.ToLower(resp.StopReason) {
	case "length", "max_tokens", "tool_calls", "tool_use", "content_filter":
		return "", fmt.Errorf("model response is incomplete: %s", resp.StopReason)
	}
	if strings.TrimSpace(resp.Reply) == "" {
		return "", ErrEmptyText
	}
	return resp.Reply, nil
}

// DeepSeek V4 shares the completion budget between reasoning and visible HTML.
// Give Studio room for both on the first call. Keep other callers unchanged.
const deepSeekAppTokens = 32000

func deepSeekBuild(provider, model, caller string) bool {
	return (caller == "app-build" || caller == "app-edit") && provider == ProviderAtlasCloud && strings.HasPrefix(strings.ToLower(model), "deepseek-ai/deepseek-v4")
}

func appOutputLimit(provider, model, caller string, limit int) int {
	if deepSeekBuild(provider, model, caller) {
		budget := deepSeekAppTokens
		if strings.HasPrefix(strings.ToLower(model), "deepseek-ai/deepseek-v4.1-flash") {
			budget = 64000
			if n, err := strconv.Atoi(settings.Get("ATLAS_FLASH_APP_TOKENS")); err == nil && n >= 32000 && n <= 128000 {
				budget = n
			}
		}
		return max(limit, budget)
	}
	return limit
}

func generationText(resp *gmai.Response, provider, model, caller string, limit int) (string, error) {
	text, err := completedText(resp)
	// The Atlas adapter does not forward finish_reason. Avoid paying for
	// another identical full-budget request when no HTML was returned.
	if errors.Is(err, ErrEmptyText) && limit >= deepSeekAppTokens && deepSeekBuild(provider, model, caller) {
		if resp.Usage.OutputTokens < limit {
			return "", errors.New("The model returned no app. You can edit the request and try again.")
		}
		return "", fmt.Errorf("The model used all %d output tokens without returning an app. Try a smaller first version.", limit)
	}
	return text, err
}

func generationTimeout(caller string, maxTokens int) time.Duration {
	if (caller == "app-build" || caller == "app-edit") && maxTokens >= deepSeekAppTokens {
		return time.Duration((maxTokens+7999)/8000) * llmTimeout
	}
	if (caller == "app-build" || caller == "app-edit") && maxTokens > 8000 {
		return 2 * llmTimeout
	}
	return llmTimeout
}
