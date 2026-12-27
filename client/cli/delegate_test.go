package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDelegateOrigins(t *testing.T) {
	var reads, submits atomic.Int32
	reply := func(w http.ResponseWriter, r *http.Request, token string) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("credential crossed origins")
		}
		w.Header().Set("Micro-Protocol", "mucp/1")
		w.Header().Set("Micro-Id", r.Header.Get("Micro-Id"))
	}
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply(w, r, "home")
		if r.Header.Get("Micro-Endpoint") != "Notes.Get" {
			t.Error("expected Notes.Get")
		}
		reads.Add(1)
		fmt.Fprint(w, `{"text":"Silver"}`)
	}))
	defer src.Close()
	dst := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply(w, r, "away")
		switch r.Header.Get("Micro-Endpoint") {
		case "Assistant.ListAgents":
			fmt.Fprint(w, `{"agents":[{"id":"studio"}]}`)
		case "Assistant.Submit":
			var q struct {
				Request struct{ AgentID, Prompt string }
			}
			if json.NewDecoder(r.Body).Decode(&q) != nil || q.Request.AgentID != "studio" || !strings.Contains(q.Request.Prompt, "Silver") {
				t.Error("missing brief")
			}
			submits.Add(1)
			fmt.Fprint(w, `{"id":"op","state":"OPERATION_STATE_SUCCEEDED","result":{"text":"Done"}}`)
		default:
			t.Error("unexpected operation")
		}
	}))
	defer dst.Close()
	t.Setenv("MU_TOKEN", "home")
	t.Setenv("MU_DEST_SERVER", dst.URL)
	t.Setenv("MU_DEST_TOKEN", "away")
	var out bytes.Buffer
	runCommand := func(host, who string) error {
		return runWithConfig(context.Background(), []string{"--server", src.URL, "delegate", host, who, "Brief", "Review"}, nil, &out, io.Discard, "")
	}
	if runCommand(src.URL, "studio") == nil || runCommand(dst.URL, "unknown") == nil || reads.Load() != 0 {
		t.Fatal("invalid target obtained a note")
	}
	if err := runCommand(dst.URL, "studio"); err != nil || reads.Load() != 1 || submits.Load() != 1 || out.String() != "Done\n" {
		t.Fatal(err, out.String())
	}
}
