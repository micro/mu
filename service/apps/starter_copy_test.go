package apps

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"mu/internal/auth"
)

func TestStarterSourceBoundaries(t *testing.T) {
	calls := 0
	fetch := func(_ context.Context, target string, limit int64) ([]byte, error) {
		calls++
		if target != starterCopies["atlas"].source || limit != MaxHTMLSize {
			t.Fatal("unexpected source")
		}
		return []byte("modified content"), nil
	}
	for _, key := range []string{"https://example.org", "../atlas", "atlas"} {
		if _, body, err := loadStarterCopy(context.Background(), key, fetch); err == nil || body != "" {
			t.Fatal("accepted unverified source", key)
		}
	}
	if calls != 1 {
		t.Fatal("unexpected network requests", calls)
	}
}

func TestAtlasStarterOptions(t *testing.T) {
	for _, admin := range []bool{true, false} {
		r := httptest.NewRequest("GET", "/studio?view=new-app&starter=atlas", nil)
		page := buildForm(r, &auth.Account{ID: "atlas-maker", Admin: admin, Agent: true}, nil)
		if strings.Contains(page, "Create private copy") != admin || !strings.Contains(page, "Build Atlas") {
			t.Fatal("expected copy for operators and an editable brief for everyone")
		}
	}
}
