package payment

import (
	"context"
	"net/http"
)

type jobKey struct{}
type jobOffer struct {
	price           int
	description     string
	schema, example map[string]any
}

// JobRequest carries the operator's offer through challenge and verification.
// No client-supplied pricing or discovery metadata is accepted.
func JobRequest(r *http.Request, price int, description string, schema, example map[string]any) *http.Request {
	ctx := context.WithValue(r.Context(), jobKey{}, jobOffer{price, description, schema, example})
	return r.WithContext(context.WithValue(ctx, X402SettleKey, (*SettleHolder)(nil)))
}
func Offers(resource string, cents int) []PaymentRequirements {
	return requirementsAtCost("discovery", resource, cents)
}
