package app

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"mu/internal/auth"
	"mu/internal/flag"
)

type reportTestSource struct{ calls int }

func (*reportTestSource) Delete(string) error    { return nil }
func (*reportTestSource) Get(string) interface{} { return nil }
func (*reportTestSource) RefreshCache()          {}
func (s *reportTestSource) ReportPublic(id, username string) (int, bool, error) {
	s.calls++
	return flag.AddRevision("post", id, "revision-1", username)
}

func TestReportRequiresPostSessionAndCSRF(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	owner := "reporting-account"
	auth.SetAccountForTest(&auth.Account{ID: owner, Name: owner})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	source := &reportTestSource{}
	previous, hadPrevious := flag.Deleter("post")
	flag.RegisterDeleter("post", source)
	t.Cleanup(func() {
		if hadPrevious {
			flag.RegisterDeleter("post", previous)
		}
	})

	request := func(method string, csrf bool) *http.Request {
		r := httptest.NewRequest(method, "/report?type=post&id=public-post", nil)
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		if csrf {
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		return r
	}

	w := httptest.NewRecorder()
	ReportHandler(w, request(http.MethodGet, true))
	if w.Code != http.StatusMethodNotAllowed || source.calls != 0 {
		t.Fatalf("GET report = %d, calls=%d", w.Code, source.calls)
	}
	w = httptest.NewRecorder()
	ReportHandler(w, request(http.MethodPost, false))
	if w.Code != http.StatusForbidden || source.calls != 0 {
		t.Fatalf("report without CSRF = %d, calls=%d", w.Code, source.calls)
	}
	w = httptest.NewRecorder()
	ReportHandler(w, request(http.MethodPost, true))
	if w.Code != http.StatusOK || source.calls != 1 {
		t.Fatalf("verified report = %d, calls=%d, body=%s", w.Code, source.calls, w.Body.String())
	}
}
