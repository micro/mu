package server

import (
	"net/http"

	microerrors "go-micro.dev/v6/errors"
	"google.golang.org/protobuf/proto"

	"google.golang.org/protobuf/types/dynamicpb"
	"mu/internal/api"
	"mu/internal/mucp"
	"mu/internal/service"
)

// contractOperations binds an explicitly selected, implemented service contract.
// It never scans the schema directory or exposes other registered services.
// All requests still traverse the existing service gateway and its account,
// authorization and charging checks.
func contractOperations(spec service.Spec) []mucp.Operation {
	var out []mucp.Operation
	for _, action := range spec.Actions() {
		out = append(out, mucp.Operation{Service: spec.Name, Endpoint: action.RPC, Writes: action.Writes || action.Destructive,
			Request: func() proto.Message { return dynamicpb.NewMessage(action.Contract.Input()) },
			Handle: func(_ http.ResponseWriter, r *http.Request, owner, _ string, q proto.Message) (proto.Message, error) {
				response, err := service.Invoke(service.WithAccount(r.Context(), owner), action.RPC, q)
				if err != nil {
					e := microerrors.FromError(err)
					code := map[int32]string{400: "invalid_arguments", 401: "unauthenticated", 403: "forbidden", 404: "not_found", 409: "conflict", 413: "invalid_arguments", 422: "invalid_arguments", 429: "rate_limited"}[e.Code]
					if code != "" {
						return nil, api.Fail(int(e.Code), code, e.Detail)
					}
				}
				return response, err
			},
		})
	}
	return out
}
