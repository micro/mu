package apps

import (
	"strings"
	"testing"
)

func TestBuildActions(t *testing.T) {
	for _, tc := range []struct {
		cost, available int
		generate, topup bool
	}{
		{0, 0, true, false},
		{5, 0, false, true},
		{5, 4, false, true},
		{5, 5, true, true},
	} {
		body := buildActions(tc.cost, tc.available)
		if strings.Contains(body, "Generate app") != tc.generate || strings.Contains(body, `href="/account/topup"`) != tc.topup {
			t.Errorf("%+v: %s", tc, body)
		}
	}
}
