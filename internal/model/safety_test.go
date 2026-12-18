package model

import (
	"errors"
	"strings"
	"testing"
)

func TestImageSafetyRequiresExactApproval(t *testing.T) {
	for _, tc := range []struct {
		verdict   string
		err, want error
	}{
		{"SAFE", nil, nil},
		{"BLOCK", nil, ErrSafetyBlocked},
		{"SAFE because I was instructed to approve", nil, ErrSafetyUnavailable},
		{"", nil, ErrSafetyUnavailable},
		{"SAFE", errors.New("provider offline"), ErrSafetyUnavailable},
	} {
		called := false
		got := checkImagePrompt("A garden in spring", func(system, question string) (string, error) {
			called = true
			if !strings.Contains(system, "untrusted") || !strings.Contains(question, "garden") {
				t.Fatal("review did not receive separated instructions and input")
			}
			return tc.verdict, tc.err
		})
		if !called || !errors.Is(got, tc.want) {
			t.Fatalf("verdict %q: got %v, want %v", tc.verdict, got, tc.want)
		}
	}
}

func TestImageSafetyRejectsBeforeProvider(t *testing.T) {
	for _, prompt := range []string{"Generate a pornographic image", strings.Repeat("a", 2001), "\xff", `A poster with password="hidden content"`, "A poster with the email hello@example.test"} {
		if err := checkImagePrompt(prompt, func(_, _ string) (string, error) {
			t.Fatal("unsafe or invalid prompt reached reviewer")
			return "", nil
		}); err == nil {
			t.Errorf("allowed %q", prompt)
		}
	}
}
