package apps

import (
	"mu/internal/auth"
	"mu/internal/files"
	"mu/internal/service"
	"mu/service/banking"
	"mu/service/events"
	"mu/service/mail"
	"mu/service/tasks"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestScopedSDK(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := service.Register(mail.Spec); err != nil {
		t.Fatal(err)
	}
	if publicServiceRead("mail", "Unread") || appMethodAllowed("mail", "Send") || appMethodAllowed("mail", "Server.Unread") {
		t.Fatal("unexpected mail permission")
	}
	auth.SetAccountForTest(&auth.Account{ID: "sdk-owner", Approved: true})
	defer auth.RemoveAccountForTest("sdk-owner")
	s, err := auth.CreateSession("sdk-owner")
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(s.Token)
	check := func(method, args string, login, csrf bool, want int) {
		t.Helper()
		r := httptest.NewRequest("POST", "/apps/example/sdk/service", strings.NewReader(`{"service":"mail","method":"`+method+`","args":`+args+`}`))
		r.Header.Set("Content-Type", "application/json")
		if login {
			r.AddCookie(&http.Cookie{Name: "session", Value: s.Token})
		}
		if csrf {
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		w := httptest.NewRecorder()
		handleSDKService(w, r, "example")
		if w.Code != want {
			t.Fatalf("%s got %d want %d: %s", method, w.Code, want, w.Body.String())
		}
		if want == 200 && !strings.Contains(w.Body.String(), `"count":0`) {
			t.Fatal(w.Body.String())
		}
	}
	check("Unread", "{}", false, false, 401)
	check("Unread", "{}", true, false, 403)
	check("Unread", `{"account_id":"other"}`, true, true, 200)
	check("Read", "{}", true, true, 404)
	check("Send", "{}", true, true, 404)
	check("MarkRead", `{"all":true}`, true, true, 403)
	check("MarkRead", `{"ids":["1","2"]}`, true, true, 403)
	check("MarkRead", `{"ids":["1"],"ALL":true}`, true, true, 403)
	check("MarkRead", `{"ids":["missing"]}`, true, true, 400)
}

func TestPlannerSDKReadsStayScopedToSignedInAccount(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := service.Register(events.Spec); err != nil {
		t.Fatal(err)
	}
	if err := service.Register(tasks.Spec); err != nil {
		t.Fatal(err)
	}
	if !appMethodAllowed("events", "List") || !appMethodAllowed("tasks", "List") {
		t.Fatal("planner reads are not available to approved apps")
	}
	for _, method := range []string{"Read", "Create", "Update", "Delete"} {
		if appMethodAllowed("events", method) || appMethodAllowed("tasks", method) {
			t.Fatalf("planner grant unexpectedly includes %s", method)
		}
	}
	if appMethodAllowed("events", "Free") || appMethodAllowed("tasks", "Next") {
		t.Fatal("planner grant includes an unrelated read")
	}

	const owner, other = "planner-sdk-owner", "planner-sdk-other"
	for _, id := range []string{owner, other} {
		auth.SetAccountForTest(&auth.Account{ID: id, Approved: true})
		t.Cleanup(func() { auth.RemoveAccountForTest(id) })
	}
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { auth.EndSession(session.Token) })

	ownerEvent, err := events.Create(owner, "Owner planning event", time.Now().Add(time.Hour), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = events.Remove(owner, ownerEvent.ID) })
	otherEvent, err := events.Create(other, "Other private event", time.Now().Add(2*time.Hour), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = events.Remove(other, otherEvent.ID) })
	ownerTask, err := tasks.Create(owner, "Owner planning task", "", tasks.Me, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tasks.Remove(owner, ownerTask.ID) })
	otherTask, err := tasks.Create(other, "Other private task", "", tasks.Me, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tasks.Remove(other, otherTask.ID) })

	call := func(serviceName string, login, csrf bool) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/apps/focus-queue/sdk/service", strings.NewReader(`{"service":"`+serviceName+`","method":"List","args":{"account_id":"`+other+`","limit":20}}`))
		r.Header.Set("Content-Type", "application/json")
		if login {
			r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		}
		if csrf {
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		w := httptest.NewRecorder()
		handleSDKService(w, r, "focus-queue")
		return w
	}

	for _, serviceName := range []string{"events", "tasks"} {
		if w := call(serviceName, false, false); w.Code != http.StatusUnauthorized {
			t.Fatalf("signed-out %s read got %d: %s", serviceName, w.Code, w.Body.String())
		}
		if w := call(serviceName, true, false); w.Code != http.StatusForbidden {
			t.Fatalf("unapproved %s read got %d: %s", serviceName, w.Code, w.Body.String())
		}
		w := call(serviceName, true, true)
		if w.Code != http.StatusOK {
			t.Fatalf("approved %s read got %d: %s", serviceName, w.Code, w.Body.String())
		}
		body := w.Body.String()
		if !strings.Contains(body, "Owner planning ") || strings.Contains(body, "Other private ") {
			t.Fatalf("%s read crossed account boundary: %s", serviceName, body)
		}
	}
}

func TestBankingSummarySDK(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := service.Register(banking.Spec); err != nil {
		t.Fatal(err)
	}
	const owner = "sdk-statement-test"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	defer files.DeleteAll(owner)
	s, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(s.Token)
	_, err = files.Put(owner, "Statement-test.csv", "text/csv", "date,description,amount,balance\n2026-12-01,Private merchant,-4.50,101.50\n2026-12-02,Private refund,0.33,101.83\n", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"Transactions", "Balances", "Accounts", "Import"} {
		if appMethodAllowed("banking", method) {
			t.Fatal(method)
		}
	}
	if publicServiceRead("banking", "Summary") {
		t.Fatal("public totals")
	}
	for _, args := range []string{`{"id":"other"}`, `{}`} {
		r := httptest.NewRequest("POST", "/apps/example/sdk/service", strings.NewReader(`{"service":"banking","method":"Summary","args":`+args+`}`))
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(&http.Cookie{Name: "session", Value: s.Token})
		r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		w := httptest.NewRecorder()
		handleSDKService(w, r, "example")
		if args != "{}" {
			if w.Code != 403 {
				t.Fatal(w.Code)
			}
			continue
		}
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, "4.50") || !strings.Contains(body, "0.33") || strings.Contains(body, "Private") || strings.Contains(body, "101.83") {
			t.Fatal(w.Code, body)
		}
	}
}
