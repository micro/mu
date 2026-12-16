package agent

import (
	"context"
	"errors"
	"mu/internal/auth"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

const sampleMeta = "---\n" + `{"name":"Example","description":"Summarise","example":"A note","services":[]}` + "\n---\n"

func TestSpecialistWorkflow(t *testing.T) {
	c := Catalogue{}
	a, err := c.parse("agent", "brief", sampleMeta+"Write a short brief")
	if err != nil {
		t.Fatal(err)
	}
	c["agent/brief"] = a
	for _, line := range []string{"1. unknown | read", "2. brief | skip", "1. ../brief | escape", "1. brief | "} {
		if _, err := c.parse("workflow", "daily", sampleMeta+line); err == nil {
			t.Fatal(line)
		}
	}
	w, e := c.parse("workflow", "daily", sampleMeta+"1. brief | Summarise\n2. brief | Verify")
	if e != nil {
		t.Fatal(e)
	}
	calls := 0
	result, err := w.run(context.Background(), "person", "note", func(account, input string, o QueryOpts) (string, error) {
		calls++
		if !o.Public || !o.anonymousTools || !o.NoTools || o.RunContext == nil || account != "person" {
			t.Fatal("lost restrictions")
		}
		if calls == 2 {
			if !strings.Contains(input, "first result") || !strings.Contains(o.System, "Verify") {
				t.Fatal(input)
			}
			return "", errors.New("stop")
		}
		return "first result", nil
	})
	if err == nil || calls != 2 || len(result.Completed) != 1 {
		t.Fatal(result, err)
	}
	a.Services = []string{"mail"}
	if w.Available() {
		t.Fatal("private dependency")
	}
}
func TestCatalogueOptIn(t *testing.T) {
	t.Setenv("MU_CATALOGUE_DIR", "")
	c, e := LoadCatalogue()
	if e != nil || len(c) != 0 {
		t.Fatal(e)
	}
	root := t.TempDir()
	t.Setenv("MU_CATALOGUE_DIR", root)
	if err := os.MkdirAll(root+"/agents/brief", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(root+"/agents/brief/AGENT.md", []byte(sampleMeta+"Secret instruction"), 0600); err != nil {
		t.Fatal(err)
	}
	for method, want := range map[string]int{"GET": 200, "POST": 401, "PATCH": 405} {
		w := httptest.NewRecorder()
		CatalogueHandler(w, httptest.NewRequest(method, "/agent/run/catalogue", nil))
		if w.Code != want || strings.Contains(w.Body.String(), "Secret instruction") || method == "GET" && !strings.Contains(w.Body.String(), "brief") {
			t.Fatal(w.Code, w.Body)
		}
	}
}
func TestExternalCatalogue(t *testing.T) {
	root := os.Getenv("CATALOGUE_TEST_ROOT")
	if root == "" {
		t.Skip("no external checkout")
	}
	t.Setenv("MU_CATALOGUE_DIR", root)
	c, err := LoadCatalogue()
	if err != nil || len(c) == 0 {
		t.Fatal(err)
	}
	t.Logf("parsed %d definitions", len(c))
	for _, a := range c {
		if a.Kind == "workflow" && a.Calls < 1 {
			t.Fatal(a)
		}
		if !a.Available() {
			continue
		}
		res, e := a.run(t.Context(), "fixture", a.Example, func(account, input string, o QueryOpts) (string, error) {
			if !o.Public || !o.anonymousTools || !strings.Contains(o.System, "untrusted") {
				t.Fatal(a.Slug)
			}
			return "fixture", nil
		})
		if e != nil || len(res.Completed) != a.Calls {
			t.Fatal(a.Slug, e)
		}
	}
}

func TestSpecialistWriteScopes(t *testing.T) {
	t.Setenv("MU_CATALOGUE_DIR", "")
	const owner = "specialist_scope_test"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	for _, scopes := range [][]string{{"read", "api:agent"}, {"read", "write", auth.ScopePrefix + "news"}} {
		_, token, err := auth.CreateToken(owner, "scope", scopes, time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/agent/run/catalogue", strings.NewReader("{}"))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		CatalogueHandler(w, r)
		if w.Code != 403 {
			t.Fatalf("%v: status %d, %s", scopes, w.Code, w.Body)
		}
	}
}

func TestWalletWorkflowBounds(t *testing.T) {
	for _, fixture := range []*Specialist{{Kind: "workflow", Calls: 3}, {Kind: "workflow", Calls: 0}, {Kind: "unknown", Calls: 1}} {
		if _, err := fixture.RunWalletJob(t.Context(), "payer", "example"); err == nil {
			t.Fatal("unbounded or invalid wallet workflow accepted")
		}
	}
	c := Catalogue{}
	a, err := c.parse("agent", "brief", sampleMeta+"Read")
	if err != nil {
		t.Fatal(err)
	}
	c["agent/brief"] = a
	w, err := c.parse("workflow", "review", sampleMeta+"1. brief | Summarise\n2. brief | Verify")
	if err != nil {
		t.Fatal(err)
	}
	// Verify the same limited, isolated execution path used by wallet runs
	// without performing real model calls or spending a payment.
	calls := 0
	result, err := w.run(t.Context(), "x402:payer", "example", func(account, input string, opts QueryOpts) (string, error) {
		calls++
		if account != "x402:payer" || !opts.Public || !opts.anonymousTools || !opts.NoTools || opts.RunContext == nil {
			t.Fatal("unsafe context")
		}
		if calls == 2 && !strings.Contains(input, "first") {
			t.Fatal("missing prior result")
		}
		if calls == 1 {
			return "first", nil
		}
		return "verified", nil
	})
	if err != nil || result.Result != "verified" || len(result.Completed) != 2 || calls != 2 {
		t.Fatal(result, err)
	}
}
