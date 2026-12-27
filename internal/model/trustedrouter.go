package model

import (
	"net/http"
	"strings"

	gmai "go-micro.dev/v6/model"
	"go-micro.dev/v6/model/openai"

	"mu/internal/privacy"
	"mu/internal/settings"
)

// TrustedRouter is an OpenAI-compatible gateway, registered here the same way
// as AI/ML API. The host is fixed, so the key is only ever sent to
// api.trustedrouter.com. go-micro's openai client appends /v1/chat/completions,
// so the base carries no /v1.
const trustedRouterBaseURL = "https://api.trustedrouter.com"

// ModelTrustedRouter is the default TrustedRouter model for interactive and
// background calls. Override with TRUSTEDROUTER_MODEL. It supports tool
// calling, because the native agent uses it.
const ModelTrustedRouter = "deepseek/deepseek-v4-flash"

// ProviderTrustedRouter is the AI_PROVIDER name for TrustedRouter.
const ProviderTrustedRouter = "trustedrouter"

func init() {
	gmai.Register(ProviderTrustedRouter, func(opts ...gmai.Option) gmai.Model {
		// After the caller's options, so a base URL handed in by a caller
		// cannot redirect this key to another host.
		opts = append(opts, gmai.WithBaseURL(trustedRouterBaseURL))
		return privacy.New(openai.NewProvider, opts...)
	})
	gmai.RegisterStream(ProviderTrustedRouter)
}

func getTrustedRouterAPIKey() string {
	return settings.Get("TRUSTEDROUTER_API_KEY")
}

// TrustedRouterKey is the configured TrustedRouter API key, if any.
func TrustedRouterKey() string {
	return getTrustedRouterAPIKey()
}

// TrustedRouterModel is the model id sent to TrustedRouter.
func TrustedRouterModel() string {
	if m := settings.Get("TRUSTEDROUTER_MODEL"); m != "" {
		return m
	}
	return ModelTrustedRouter
}

// TrustedRouterHosted reports whether a model id is the one this instance has
// configured for TrustedRouter, and TrustedRouter is the provider to serve it.
//
// Its ids are provider/model, so deepseek/… and qwen/… match isAtlasModel's
// prefixes and would stop on a missing Atlas key. Only the configured id is
// claimed, and only when AI_PROVIDER says TrustedRouter or no other provider of
// such ids has a key: every other instance routes exactly as before.
func TrustedRouterHosted(model string) bool {
	if getTrustedRouterAPIKey() == "" || model != TrustedRouterModel() {
		return false
	}
	if want := settings.Get("AI_PROVIDER"); strings.TrimSpace(want) != "" {
		return normaliseProvider(want) == ProviderTrustedRouter
	}
	return getAtlasAPIKey() == "" && getOpenRouterAPIKey() == "" && getAIMLAPIKey() == ""
}

// titleTransport names this app on requests to TrustedRouter and leaves every
// other request alone. go-micro's openai client has no header option.
type titleTransport struct{ next http.RoundTripper }

func (t titleTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme == "https" && req.URL.Host == "api.trustedrouter.com" {
		req = req.Clone(req.Context())
		req.Header.Set("X-Title", "Micro")
	}
	return t.next.RoundTrip(req)
}
