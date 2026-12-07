package model

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestCallTimeoutStartsFreshAfterTools(t *testing.T) {
	ctx, meter := MeterCalls(context.Background(), "openai", "https://model.test", "test")
	ctx = WithCallTimeout(ctx, 30*time.Millisecond)
	var calls []context.Context
	transport := meterTransport{meterTestTransport(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.Context())
		if _, ok := r.Context().Deadline(); !ok {
			t.Fatal("missing call deadline")
		}
		if err := r.Context().Err(); err != nil {
			t.Fatal(err)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"usage":{"prompt_tokens":1}}`))}, nil
	})}
	for i := 0; i < 2; i++ {
		req, _ := http.NewRequestWithContext(ctx, "POST", meter.endpoint, nil)
		res, err := transport.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		if calls[i].Err() != nil {
			t.Fatal("response cancelled before body read")
		}
		io.ReadAll(res.Body)
		res.Body.Close()
		if !errors.Is(calls[i].Err(), context.Canceled) {
			t.Fatal("call context not released")
		}
		// A tool can take longer than one model-response budget.
		if i == 0 {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if ctx.Err() != nil {
		t.Fatal("call timeout cancelled the whole turn")
	}
}

type stalledModelBody struct{ ctx context.Context }

func (b stalledModelBody) Read([]byte) (int, error) { <-b.ctx.Done(); return 0, b.ctx.Err() }
func (b stalledModelBody) Close() error             { return nil }

func TestCallTimeoutCoversResponseBody(t *testing.T) {
	ctx, meter := MeterCalls(context.Background(), "openai", "https://model.test", "test")
	ctx = WithCallTimeout(ctx, 10*time.Millisecond)
	transport := meterTransport{meterTestTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: stalledModelBody{r.Context()}}, nil
	})}
	req, _ := http.NewRequestWithContext(ctx, "POST", meter.endpoint, nil)
	res, err := transport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if _, err = io.ReadAll(res.Body); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("body error: %v", err)
	}
}

func TestCallTimeoutRespectsParentAndIgnoresTools(t *testing.T) {
	parent, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	ctx, meter := MeterCalls(parent, "openai", "https://model.test", "test")
	ctx = WithCallTimeout(ctx, time.Minute)
	transport := meterTransport{meterTestTransport(func(r *http.Request) (*http.Response, error) {
		deadline, _ := r.Context().Deadline()
		want, _ := parent.Deadline()
		if !deadline.Equal(want) {
			t.Fatal("extended parent deadline")
		}
		return nil, context.DeadlineExceeded
	})}
	req, _ := http.NewRequestWithContext(ctx, "POST", meter.endpoint, nil)
	transport.RoundTrip(req)
	toolCtx := WithoutModelTracking(ctx)
	transport.next = meterTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.Context() != toolCtx {
			t.Fatal("model timeout applied to a tool")
		}
		return nil, context.Canceled
	})
	req, _ = http.NewRequestWithContext(toolCtx, "POST", meter.endpoint, nil)
	transport.RoundTrip(req)
}
