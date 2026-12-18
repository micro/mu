package text

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestInputBounds(t *testing.T) {
	long := strings.Repeat("a", maxInput-1) + "é"
	got, clipped := clip(long)
	if !clipped || !utf8.ValidString(got) || len(got) != maxInput-1 {
		t.Fatalf("clipped invalid UTF-8 or wrong length: %d", len(got))
	}
	s := Server{}
	ctx := context.Background()
	for _, labels := range []string{strings.Repeat("a", 2049), strings.Repeat("a,", 32) + "a", strings.Repeat("a", 129), "a,,b"} {
		if err := s.Classify(ctx, &ClassifyRequest{Text: "example", Labels: labels}, &ClassifyResponse{}); err == nil {
			t.Fatal("invalid labels reached the model")
		}
	}
	if err := s.Classify(ctx, &ClassifyRequest{Text: long, Labels: "a,b"}, &ClassifyResponse{}); err == nil {
		t.Fatal("classification silently truncated input")
	}
	if err := s.Extract(ctx, &ExtractRequest{Text: long, Schema: "name"}, &ExtractResponse{}); err == nil {
		t.Fatal("extraction silently truncated input")
	}
	if err := s.Summarise(ctx, &SummariseRequest{Text: "example", Lines: 31}, &SummariseResponse{}); err == nil {
		t.Fatal("unbounded summary")
	}
}
