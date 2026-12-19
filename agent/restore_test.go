package agent

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"mu/internal/auth"
	"mu/internal/service"
	"mu/internal/userdb"
	pb "mu/proto/assistant/v1"
	"mu/service/web"
)

func TestPrivateAgentRestoreIsDormantAndDropsAuthority(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if _, ok := service.SpecFor(web.Spec.Name); !ok {
		web.Load()
	}
	namesMu.Lock()
	namesCache, namesByAgent = nil, nil
	namesMu.Unlock()
	originalAllowance := AgentAllowance
	AgentAllowance = nil
	defer func() { AgentAllowance = originalAllowance }()

	source, err := userdb.Create(ns, "source", collection, map[string]any{
		"name": "Research", "kind": Hosted, "prompt": "Find and summarize evidence.",
		"description": "Research assistant", "services": "web,missing-provider",
		"model": "source-only-model", "profile_public": true,
		"website": "https://source.example", "booking_url": "https://source.example/book",
		"pay": map[string]any{"enabled": true, "price": 999}, "pay_secret": "source-pay-secret",
		"app": map[string]any{"published": true}, "token_id": "source-token",
		"tag": "research", "former": "oldresearch",
	}, true)
	if err != nil {
		t.Fatal(err)
	}

	prepared, err := PreparePrivateAgentRestore("destination", userdb.ExportCollection{
		Namespace: ns, Collection: collection, Records: []userdb.Record{*source},
	})
	if err != nil || len(prepared) != 1 || prepared[0].ID == source.ID {
		t.Fatalf("prepare = %+v, %v", prepared, err)
	}
	if err := ValidatePrivateAgentRestore("destination", prepared); err != nil {
		t.Fatal(err)
	}
	if added, err := RestorePrivateAgents("destination", prepared); err != nil || added != 1 {
		t.Fatalf("restore = %d, %v", added, err)
	}

	restored := For("destination", prepared[0].ID)
	if restored == nil || !restored.PendingReview || restored.Name != "Research" || restored.Prompt != "Find and summarize evidence." || len(restored.Services) != 1 || restored.Services[0] != "web" {
		t.Fatalf("restored definition = %+v", restored)
	}
	if restored.TokenID != "" || restored.Pay != nil || restored.PaySecret != "" || restored.App != nil || restored.ProfilePublic || restored.Website != "" || restored.BookingURL != "" || restored.Model != "" || restored.Tag != "" || len(restored.Former) != 0 {
		t.Fatalf("restored authority = %+v", restored)
	}
	if _, err := AskAs("destination", restored.ID); err == nil {
		t.Fatal("dormant restored agent could run")
	}
	if _, err := IssueToken("destination", restored.ID); err == nil {
		t.Fatal("dormant restored agent could issue a token")
	}
	if ForTag("destination", "research") != nil {
		t.Fatal("dormant restored agent received mail")
	}
	if len(ClientAgents("destination")) != len(Builtins()) {
		t.Fatal("dormant restored agent appeared in client discovery")
	}
	auth.SetAccountForTest(&auth.Account{ID: "destination", Name: "Destination"})
	defer auth.RemoveAccountForTest("destination")
	session, err := auth.CreateSession("destination")
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/agent/new?id="+restored.ID, nil)
	request.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
	response := httptest.NewRecorder()
	NewAgentHandler(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Review this restored agent") || strings.Contains(response.Body.String(), ">Publishing</a>") {
		t.Fatalf("restored edit page = %d %s", response.Code, response.Body.String())
	}
	if added, err := RestorePrivateAgents("destination", prepared); err != nil || added != 0 {
		t.Fatalf("safe retry = %d, %v", added, err)
	}
	if appPublished(&Agent{PendingReview: true, App: &appSettings{Published: true}}) {
		t.Fatal("dormant restored agent appeared published")
	}
	settingsRequest := httptest.NewRequest(http.MethodGet, appPath(restored)+"settings", nil)
	settingsResponse := httptest.NewRecorder()
	appSettingsHandler(settingsResponse, settingsRequest, restored)
	if settingsResponse.Code != http.StatusConflict {
		t.Fatalf("dormant app settings = %d %s", settingsResponse.Code, settingsResponse.Body.String())
	}
	if _, err := askApp(httptest.NewRequest(http.MethodPost, appPath(restored), nil), restored, "customer", &pb.AppPrompt{Prompt: "Run"}); err == nil {
		t.Fatal("dormant restored agent ran through its app")
	}

	// Saving the reviewed scope is the deliberate activation step. An ordinary
	// owner can do this for this dormant record only, without gaining access to
	// the operator's general agent builder.
	form := url.Values{"action": {"save"}, "id": {restored.ID}, "name": {restored.Name}, "prompt": {restored.Prompt}, "description": {restored.Description}, "scope_mode": {"select"}, "tools": {"web"}}
	saveRequest := httptest.NewRequest(http.MethodPost, "/agents/data", strings.NewReader(form.Encode()))
	saveRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	saveRequest.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
	saveRequest.Header.Set("X-CSRF-Token", auth.CSRFToken(saveRequest))
	saveResponse := httptest.NewRecorder()
	AgentsHandler(saveResponse, saveRequest)
	if saveResponse.Code != http.StatusOK {
		t.Fatalf("owner review save = %d %s", saveResponse.Code, saveResponse.Body.String())
	}
	active := For("destination", restored.ID)
	if active.PendingReview || active.Tag == "" || active.TokenID != "" || active.Pay != nil || active.ProfilePublic {
		t.Fatalf("activated agent = %+v", active)
	}
	if _, err := AskAs("destination", active.ID); err != nil {
		t.Fatalf("reviewed agent did not run: %v", err)
	}
	repeatRequest := httptest.NewRequest(http.MethodPost, "/agents/data", strings.NewReader(form.Encode()))
	repeatRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	repeatRequest.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
	repeatRequest.Header.Set("X-CSRF-Token", auth.CSRFToken(repeatRequest))
	repeatResponse := httptest.NewRecorder()
	AgentsHandler(repeatResponse, repeatRequest)
	if repeatResponse.Code != http.StatusForbidden {
		t.Fatalf("ordinary owner retained builder access: %d %s", repeatResponse.Code, repeatResponse.Body.String())
	}

	// A retry after the source is gone resolves to the same destination-scoped
	// ID and does not duplicate the restored definition.
	if err := userdb.Delete(ns, "source", collection, source.ID); err != nil {
		t.Fatal(err)
	}
	retry, err := PreparePrivateAgentRestore("destination", userdb.ExportCollection{
		Namespace: ns, Collection: collection, Records: []userdb.Record{*source},
	})
	if err != nil || retry[0].ID != prepared[0].ID {
		t.Fatalf("retry prepare = %+v, %v", retry, err)
	}
	// The restored record has now been deliberately edited, so replaying the
	// old archive must conflict rather than silently revert the owner's review.
	if _, err := RestorePrivateAgents("destination", retry); err == nil {
		t.Fatal("retry overwrote a reviewed agent")
	}
}

func TestPreparePrivateAgentRestoreRejectsInvalidDefinition(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Now().UTC()
	record := userdb.Record{ID: "invalid", Owner: "source", Created: now, Updated: now, Data: map[string]interface{}{
		"name": "Research", "prompt": 42,
	}}
	if _, err := PreparePrivateAgentRestore("destination", userdb.ExportCollection{Namespace: ns, Collection: collection, Records: []userdb.Record{record}}); err == nil {
		t.Fatal("invalid prompt accepted")
	}
	record.Data = map[string]interface{}{"name": strings.Repeat("n", 80), "prompt": strings.Repeat("instruction ", 900)}
	if restored, err := PreparePrivateAgentRestore("destination", userdb.ExportCollection{Namespace: ns, Collection: collection, Records: []userdb.Record{record}}); err != nil || len(restored) != 1 {
		t.Fatalf("older long definition was not preserved: %+v, %v", restored, err)
	}
	record.Data = map[string]interface{}{"name": "Legacy external agent", "prompt": ""}
	if restored, err := PreparePrivateAgentRestore("destination", userdb.ExportCollection{Namespace: ns, Collection: collection, Records: []userdb.Record{record}}); err != nil || len(restored) != 1 || restored[0].Data["prompt"] != "" {
		t.Fatalf("legacy empty instruction was not preserved: %+v, %v", restored, err)
	}
	if _, err := PreparePrivateAgentRestore("destination", userdb.ExportCollection{Namespace: "apps/fake", Collection: collection}); err == nil {
		t.Fatal("mismatched collection accepted")
	}
}
