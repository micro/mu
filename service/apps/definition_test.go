package apps

import (
	"context"
	"errors"
	"html"
	"mu/internal/auth"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppDefinition(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	acc := &auth.Account{ID: "definition-test", Approved: true, Admin: true}
	auth.SetAccountForTest(acc)
	defer auth.RemoveAccountForTest(acc.ID)
	const url = "/studio?view=new-app&definition=expense-tracker"
	const md = "# Expense Tracker\n\nSave food & travel. </textarea><script>bad()</script>"
	calls := 0
	fetch := func(ctx context.Context, target string, limit int64) ([]byte, error) {
		calls++
		if target != expenseDefinition || limit != 8000 {
			t.Fatal(target, limit)
		}
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("unbounded download")
		}
		return []byte(md), nil
	}
	for _, path := range []string{"/studio?view=new-app", url + "-other", "/apps/generate?definition=expense-tracker", url + "&retry=missing"} {
		buildForm(httptest.NewRequest("GET", path, nil), acc, fetch)
	}
	if calls != 0 {
		t.Fatal("unexpected definition fetch")
	}
	body := buildForm(httptest.NewRequest("GET", url, nil), acc, fetch)
	if calls != 1 || !strings.Contains(body, html.EscapeString(md)) || strings.Contains(body, "<script>bad") || !strings.Contains(body, `action="/apps/generate"`) {
		t.Fatal(body)
	}
	for _, raw := range []string{"", "# Other\n", "# Expense Tracker\n" + strings.Repeat("x", 8100)} {
		body = buildForm(httptest.NewRequest("GET", url, nil), acc, func(context.Context, string, int64) ([]byte, error) {
			if raw == "" {
				return nil, errors.New("offline")
			}
			return []byte(raw), nil
		})
		if !strings.Contains(body, "Could not load") || !strings.Contains(body, `</textarea>`) {
			t.Fatal(body)
		}
	}
}
