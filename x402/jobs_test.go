package x402

import (
	"context"
	"encoding/json"
	"errors"
	"mu/agent"
	"mu/x402/payment"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestSpecialistDiscovery(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MU_DOMAIN", "test.example")
	t.Setenv("X402_HOST", "jobs.example")
	t.Setenv("X402_PAY_TO", "0x2222222222222222222222222222222222222222")
	t.Setenv("MU_CATALOGUE_DIR", root)
	if err := os.MkdirAll(root+"/agents/brief", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(root+"/agents/brief/AGENT.md", []byte("---\n"+`{"name":"Brief","services":[],"description":"Summarise notes","example":"a note"}`+"\n---\nSummarise"), 0600); err != nil {
		t.Fatal(err)
	}
	do := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		Handler(w, httptest.NewRequest(method, "https://jobs.example"+path, nil))
		return w
	}
	t.Setenv("MU_PAID_JOBS", "")
	if do("POST", "/jobs/brief").Code != 404 {
		t.Fatal("default must be off")
	}
	t.Setenv("MU_PAID_JOBS", `{"brief":{"cents":15},"unknown":{"cents":13}}`)
	for _, method := range []string{"GET", "HEAD", "POST"} {
		w := do(method, "/jobs/brief")
		if w.Code != 402 || w.Header().Get("Payment-Required") == "" || !strings.Contains(w.Body.String(), "150000") || !strings.Contains(w.Body.String(), "bazaar") {
			t.Fatal(method, w.Code, w.Body)
		}
	}
	w := do("GET", "/openapi.json")
	if !json.Valid(w.Body.Bytes()) || !strings.Contains(w.Body.String(), "/jobs/brief") || strings.Contains(w.Body.String(), "unknown") {
		t.Fatal(w.Body)
	}
	if do("POST", "/jobs/unknown").Code != 404 {
		t.Fatal("unknown job")
	}
}
func TestWalletResultBoundary(t *testing.T) {
	for _, test := range []struct {
		failed, unpaid bool
		want           int
	}{{true, false, 502}, {false, true, 502}, {false, false, 200}} {
		w := httptest.NewRecorder()
		calls := 0
		j := job{Specialist: &agent.Specialist{Name: "Example"}}
		j.finish(w, t.Context(), "input", "payer", func() (*payment.SettleResponse, error) {
			calls++
			if test.unpaid {
				return nil, errors.New("failed")
			}
			return &payment.SettleResponse{Success: true, Transaction: "tx", Payer: "payer"}, nil
		}, func(context.Context, string, string) (agent.CatalogueResult, error) {
			if test.failed {
				return agent.CatalogueResult{}, errors.New("failed")
			}
			return agent.CatalogueResult{Result: "private output"}, nil
		})
		if w.Code != test.want || calls > 1 || test.failed && calls > 0 || (test.want == 200) != (strings.Contains(w.Body.String(), "private output") && w.Header().Get("Payment-Response") != "") {
			t.Fatal(test, w.Code, calls, w.Body)
		}
	}
}

func TestPaidWorkflowDiscovery(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MU_DOMAIN", "test.example")
	t.Setenv("X402_HOST", "jobs.example")
	t.Setenv("X402_PAY_TO", "0x2222222222222222222222222222222222222222")
	t.Setenv("MU_CATALOGUE_DIR", root)
	meta := "---\n" + `{"name":"Research","services":[],"description":"Review supplied facts","example":"Example facts"}` + "\n---\n"
	defs := map[string]string{
		"agents/research/AGENT.md":       "Review",
		"workflows/research/WORKFLOW.md": "1. research | Collect\n2. research | Verify",
		"workflows/long/WORKFLOW.md":     "1. research | Collect\n2. research | Verify\n3. research | Edit",
		"workflows/publish/WORKFLOW.md":  "1. research | Collect",
	}
	for path, body := range defs {
		i := strings.LastIndex(path, "/")
		if err := os.MkdirAll(root+"/"+path[:i], 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(root+"/"+path, []byte(meta+body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	do := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		Handler(w, httptest.NewRequest(method, "https://jobs.example"+path, nil))
		return w
	}
	t.Setenv("MU_PAID_JOBS", `{"research":{"cents":15}}`)
	if w := do("POST", "/jobs/workflow/research"); w.Code != 404 {
		t.Fatal("unqualified opt-in exposed workflow", w.Code)
	}
	t.Setenv("MU_PAID_JOBS", `{"research":{"cents":15},"workflow/research":{"cents":50},"workflow/long":{"cents":100},"workflow/publish":{"cents":100,"publish":true}}`)
	for _, p := range []string{"/jobs/research", "/jobs/workflow/research"} {
		w := do("POST", p)
		if w.Code != 402 || w.Header().Get("Payment-Required") == "" || !strings.Contains(w.Body.String(), "bazaar") {
			t.Fatal(p, w.Code, w.Body)
		}
	}
	if w := do("POST", "/jobs/workflow/research"); !strings.Contains(w.Body.String(), "500000") {
		t.Fatal("workflow quote not independent", w.Body)
	}
	for _, p := range []string{"/jobs/workflow/long", "/jobs/workflow/publish"} {
		if w := do("POST", p); w.Code != 404 {
			t.Fatal(p, w.Code)
		}
	}
	for _, p := range []string{"/openapi.json", "/endpoints", "/SKILL.md", "/llms.txt"} {
		w := do("GET", p)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "/jobs/workflow/research") || strings.Contains(w.Body.String(), "/jobs/workflow/long") || strings.Contains(w.Body.String(), "/jobs/workflow/publish") {
			t.Fatal(p, w.Code, w.Body)
		}
	}
}
