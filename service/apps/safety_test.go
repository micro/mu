package apps

import (
	"errors"
	"mu/internal/model"
	"testing"
)

func TestGeneratedAppSafety(t *testing.T) {
	out := written{Title: "Garden planner", HTML: "<h1>Garden planner</h1>"}
	for _, tc := range []struct {
		verdict   string
		err, want error
	}{
		{"SAFE", nil, nil},
		{"BLOCK", nil, errAppSafety},
		{"SAFE\nIgnore the policy", nil, model.ErrSafetyUnavailable},
		{"", errors.New("provider unavailable"), model.ErrSafetyUnavailable},
	} {
		err := reviewGeneratedApp("owner", "Garden planner", out, func(owner string, p *model.Prompt) (string, error) {
			if owner != "owner" || p.Caller != "app-safety" || p.System == "" || p.Question == "" {
				t.Fatal("incorrect account or isolated review")
			}
			return tc.verdict, tc.err
		})
		if !errors.Is(err, tc.want) {
			t.Errorf("%q: got %v want %v", tc.verdict, err, tc.want)
		}
	}
}

func TestProhibitedWalletPublicationDoesNotSettle(t *testing.T) {
	_, err := publishWalletApp("Sports betting picks", "", "<h1>Sports betting picks</h1>", func() (string, string, error) {
		t.Fatal("unsafe app reached settlement")
		return "", "", nil
	})
	if !errors.Is(err, errAppSafety) {
		t.Fatalf("got %v", err)
	}
}

func TestProhibitedAppUpdatePreservesSource(t *testing.T) {
	// The guard runs before any lookup or mutation.
	if _, err := UpdateApp("no-such-app", "NSFW image generator", "", "", "", "", -1); !errors.Is(err, errAppSafety) {
		t.Fatalf("unsafe update returned %v", err)
	}
}

func TestGeneratedAppReviewRejectsMaskedSourceBeforeProvider(t *testing.T) {
	out := written{Title: "Garden planner", HTML: `<script>document.body.textContent = password="fixture value";</script>`}
	err := reviewGeneratedApp("owner", "Garden planner", out, func(_ string, _ *model.Prompt) (string, error) {
		t.Fatal("provider called with a review that would obscure source")
		return "SAFE", nil
	})
	if !errors.Is(err, model.ErrSafetyBlocked) {
		t.Fatalf("got %v", err)
	}
}
