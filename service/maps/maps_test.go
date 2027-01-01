package maps

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mu/internal/auth"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestOSKeyAndFetch(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("OS_MAPS_KEY", "")
	t.Setenv("OS_API_KEY", "")
	if Configured() {
		t.Fatal("configured without a key")
	}
	if !strings.Contains(mapPane("world"), `data-os-fallback="false"`) {
		t.Fatal("world fallback enabled without a key")
	}
	t.Setenv("OS_API_KEY", "fallback & key")
	if !Configured() {
		t.Fatal("OS_API_KEY was not recognized")
	}
	if !strings.Contains(mapPane("world"), `data-os-fallback="true"`) {
		t.Fatal("world fallback not enabled")
	}
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.os.uk" || r.URL.Query().Get("key") != "fallback & key" || r.URL.Path != "/maps/raster/v1/zxy/Road_3857/9/255/170.png" {
			t.Errorf("unexpected upstream request: %s", r.URL.Redacted())
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("tile")), Header: make(http.Header)}, nil
	})
	b, err := fetch("test", styles["road"], 9, 255, 170)
	if err != nil || string(b) != "tile" {
		t.Fatalf("fetch = %q, %v", b, err)
	}
	t.Setenv("OS_MAPS_KEY", "preferred")
	if mapsKey() != "preferred" {
		t.Fatal("OS_MAPS_KEY should take precedence")
	}
	http.DefaultTransport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("connection failed")
	})
	_, err = fetch("test", styles["road"], 9, 254, 170)
	if err == nil || strings.Contains(err.Error(), "preferred") {
		t.Fatalf("unexpected fetch error: %v", err)
	}
}

func TestColdOSTileRequiresSession(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("OS_API_KEY", "test-key")
	w := httptest.NewRecorder()
	TileHandler(w, httptest.NewRequest(http.MethodGet, "/maps/tiles/road/9/255/170.png", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("cold tile without a session: %d", w.Code)
	}
}

func TestOSTileHandlerUsesKeyAndCaches(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("OS_MAPS_KEY", "")
	t.Setenv("OS_API_KEY", "test-key")
	const owner = "maps-tile-test"
	auth.SetAccountForTest(&auth.Account{ID: owner, Name: owner})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
		old := http.DefaultTransport
		t.Cleanup(func() { http.DefaultTransport = old })
		calls := 0
		http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.URL.Host != "api.os.uk" || r.URL.Query().Get("key") != "test-key" {
				t.Error("unexpected OS request")
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("tile")), Header: make(http.Header)}, nil
		})
		for _, signedIn := range []bool{true, false} {
			r := httptest.NewRequest(http.MethodGet, "/maps/tiles/road/14/8186/5448.png", nil)
			if signedIn {
				r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
			}
			w := httptest.NewRecorder()
			TileHandler(w, r)
			if w.Code != http.StatusOK || w.Body.String() != "tile" {
				t.Fatalf("signed in %t: %d %q", signedIn, w.Code, w.Body.String())
			}
		}
		if calls != 1 {
			t.Fatalf("upstream calls = %d, want 1", calls)
		}
	}
}
