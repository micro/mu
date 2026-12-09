package model

import (
	gmai "go-micro.dev/v6/model"
	"go-micro.dev/v6/model/openai"

	"mu/internal/privacy"
	"mu/internal/settings"
)

// AI/ML API is an OpenAI-compatible aggregator: one key for chat models from
// OpenAI, Anthropic, Google, DeepSeek and the rest of its catalogue. Registered
// here the same way as OpenRouter, because go-micro has no provider for it.
//
// The host is fixed. OPENAI_BASE_URL belongs to the local provider and is never
// read here, so the key is only ever sent to api.aimlapi.com. go-micro's openai
// client appends /v1/chat/completions, so the base carries no /v1.
const aimlapiBaseURL = "https://api.aimlapi.com"

// ModelAIMLAPI is the default AI/ML API model for interactive and background
// calls. Override with AIMLAPI_MODEL. It is a chat-completions model from their
// catalogue (GET /v1/models) that supports tool calling, streaming and images,
// because the native agent uses it.
const ModelAIMLAPI = "openai/gpt-4.1-mini"

// ProviderAIMLAPI is the AI_PROVIDER name for AI/ML API.
const ProviderAIMLAPI = "aimlapi"

func init() {
	gmai.Register(ProviderAIMLAPI, func(opts ...gmai.Option) gmai.Model {
		// After the caller's options, unlike OpenRouter: a base URL handed in
		// by a caller cannot redirect this key to another host.
		opts = append(opts, gmai.WithBaseURL(aimlapiBaseURL))
		return privacy.New(openai.NewProvider, opts...)
	})
	gmai.RegisterStream(ProviderAIMLAPI)
}

func getAIMLAPIKey() string {
	return settings.Get("AIMLAPI_API_KEY")
}

// AIMLAPIKey is the configured AI/ML API key, if any.
func AIMLAPIKey() string {
	return getAIMLAPIKey()
}

// AIMLAPIModel is the model id sent to AI/ML API.
func AIMLAPIModel() string {
	if m := settings.Get("AIMLAPI_MODEL"); m != "" {
		return m
	}
	return ModelAIMLAPI
}
