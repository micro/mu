package markets

import (
	"math"
	"strings"
	"testing"
	"time"
)

func TestPublicPreviewUsesAvailableQuotes(t *testing.T) {
	if publicPreview(nil) != "" {
		t.Fatal("empty cache advertises prices")
	}
	body := publicPreview(map[string]PriceData{
		"BTC":  {Price: 40000, UpdatedAt: time.Now().Add(-time.Hour)},
		"ETH":  {Price: 0},
		"OIL":  {Price: math.NaN()},
		"GOLD": {Price: 1800},
	})
	for _, want := range []string{"BTC", "$40000.00", "stale", "GOLD", "$1800.00", "Time unavailable", "USD"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(body, "ETH") || strings.Contains(body, "OIL") {
		t.Fatal("invalid quote shown")
	}
}
