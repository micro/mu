package api

import (
	"net/http"
	"testing"

	microerrors "go-micro.dev/v6/errors"
)

func TestRESTStatusPreservesUpstreamFailure(t *testing.T) {
	for _, status := range []int{http.StatusBadGateway, http.StatusServiceUnavailable} {
		if got := restStatus("", microerrors.New("provider", "upstream failure", int32(status))); got != status {
			t.Fatalf("status %d mapped to %d", status, got)
		}
	}
}
