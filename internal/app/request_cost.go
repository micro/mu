package app

import (
	"context"
	"sync"
)

// ProviderCost is measured provider usage with estimated (not invoiced) cost.
// No request arguments, provider response or credentials are retained.
type ProviderCost struct {
	Provider     string  `json:"provider"`
	Model        string  `json:"model,omitempty"`
	Cents        float64 `json:"estimated_cents"`
	InputTokens  int     `json:"input_tokens,omitempty"`
	OutputTokens int     `json:"output_tokens,omitempty"`
}

type requestCostKey struct{}
type RequestCostMeter struct {
	mu    sync.Mutex
	calls []ProviderCost
}

// WithRequestCosts starts an isolated meter for a single paid request.
func WithRequestCosts(ctx context.Context) context.Context {
	return context.WithValue(ctx, requestCostKey{}, &RequestCostMeter{})
}
func RequestCosts(ctx context.Context) *RequestCostMeter {
	if ctx == nil {
		return nil
	}
	m, _ := ctx.Value(requestCostKey{}).(*RequestCostMeter)
	return m
}
func RecordRequestCost(ctx context.Context, cost ProviderCost) {
	if m := RequestCosts(ctx); m != nil {
		m.mu.Lock()
		defer m.mu.Unlock()
		// The measured tools are bounded (at most five routing lookups).
		if len(m.calls) < 64 {
			m.calls = append(m.calls, cost)
		}
	}
}
func (m *RequestCostMeter) Snapshot() []ProviderCost {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]ProviderCost(nil), m.calls...)
}
