package blob

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestS3GetDistinguishesMissingObject(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	store := &s3Store{
		endpoint: server.URL, bucket: "bucket", region: "test",
		accessKey: "access", secretKey: "secret", client: server.Client(), now: time.Now,
	}
	if _, err := store.Get("images/gen/missing.png"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing object = %v", err)
	}
}

func TestGetPrimaryDoesNotMaskObjectStoreFailureWithLocalFallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "provider unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("S3_ENDPOINT", server.URL)
	t.Setenv("S3_BUCKET", "bucket")
	t.Setenv("S3_REGION", "test")
	t.Setenv("S3_ACCESS_KEY_ID", "access")
	t.Setenv("S3_SECRET_ACCESS_KEY", "secret")
	key := "images/gen/fallback.png"
	if err := (Local{}).Put(key, []byte("old local copy"), "image/png"); err != nil {
		t.Fatal(err)
	}
	if got, err := Get(key); err != nil || string(got) != "old local copy" {
		t.Fatalf("ordinary fallback = %q, %v", got, err)
	}
	if _, err := GetPrimary(key); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("primary outage = %v", err)
	}
}

func TestPrimaryOperationsRejectIncompleteObjectStoreConfiguration(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("S3_ENDPOINT", "https://objects.example.test")
	t.Setenv("S3_BUCKET", "bucket")
	t.Setenv("S3_ACCESS_KEY_ID", "")
	t.Setenv("S3_SECRET_ACCESS_KEY", "")
	key := "images/gen/config-error.png"

	if _, err := GetPrimary(key); err == nil || !strings.Contains(err.Error(), "required") {
		t.Fatalf("primary read configuration error = %v", err)
	}
	if err := PutPrimary(key, []byte("image"), "image/png"); err == nil || !strings.Contains(err.Error(), "required") {
		t.Fatalf("primary write configuration error = %v", err)
	}
	if err := DeletePrimary(key); err == nil || !strings.Contains(err.Error(), "required") {
		t.Fatalf("primary delete configuration error = %v", err)
	}
	if _, err := (Local{}).Get(key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("misconfigured primary wrote local fallback: %v", err)
	}
}

func TestWalkPortableListsDurableObjectsAndSkipsDerivedData(t *testing.T) {
	objects := map[string]string{
		"files/alice/report":                 "report bytes",
		"files/alice/report.thumb640.jpg":    "derived preview",
		"files/alice/second":                 "second file",
		"images/daily/2026-12-18.png":        "daily image",
		"images/gen/generated.png":           "generated image",
		"browser/shots/0123456789abcdef.png": "browser shot",
		"imgcache/ignored":                   "derived remote cache",
		"tiles/os/1/0/0.png":                 "derived map tile",
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" || r.Header.Get("x-amz-content-sha256") == "" {
			t.Errorf("unsigned S3 request: %s", r.URL)
		}
		if r.URL.Query().Get("list-type") == "2" {
			prefix := r.URL.Query().Get("prefix")
			token := r.URL.Query().Get("continuation-token")
			var keys []string
			truncated := false
			next := ""
			switch {
			case prefix == "files/" && token == "":
				keys = []string{"files/", "files/alice/report", "files/alice/report.thumb640.jpg"}
				truncated, next = true, "next page"
			case prefix == "files/" && token == "next page":
				keys = []string{"files/alice/second"}
			case prefix == "images/daily/":
				keys = []string{"images/daily/2026-12-18.png"}
			case prefix == "images/gen/":
				keys = []string{"images/gen/generated.png"}
			case prefix == "browser/shots/":
				keys = []string{"browser/shots/0123456789abcdef.png"}
			}
			w.Header().Set("Content-Type", "application/xml")
			fmt.Fprint(w, "<ListBucketResult>")
			for _, key := range keys {
				fmt.Fprintf(w, "<Contents><Key>%s</Key></Contents>", key)
			}
			fmt.Fprintf(w, "<IsTruncated>%t</IsTruncated>", truncated)
			if next != "" {
				fmt.Fprintf(w, "<NextContinuationToken>%s</NextContinuationToken>", next)
			}
			fmt.Fprint(w, "</ListBucketResult>")
			return
		}

		key, _ := url.PathUnescape(strings.TrimPrefix(r.URL.EscapedPath(), "/bucket/"))
		content, ok := objects[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(content)) //nolint:errcheck
	}))
	defer server.Close()

	t.Setenv("S3_ENDPOINT", server.URL)
	t.Setenv("S3_BUCKET", "bucket")
	t.Setenv("S3_REGION", "test-region")
	t.Setenv("S3_ACCESS_KEY_ID", "fixture-access")
	t.Setenv("S3_SECRET_ACCESS_KEY", "fixture-secret")

	got := map[string]string{}
	if err := WalkPortable(func(key string, content []byte) error {
		got[key] = string(content)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"files/alice/report":                 "report bytes",
		"files/alice/second":                 "second file",
		"images/daily/2026-12-18.png":        "daily image",
		"images/gen/generated.png":           "generated image",
		"browser/shots/0123456789abcdef.png": "browser shot",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("portable objects = %#v, want %#v", got, want)
	}
}

func TestWalkPortableRejectsIncompleteObjectStoreConfiguration(t *testing.T) {
	t.Setenv("S3_ENDPOINT", "https://objects.example.test")
	t.Setenv("S3_BUCKET", "bucket")
	t.Setenv("S3_ACCESS_KEY_ID", "")
	t.Setenv("S3_SECRET_ACCESS_KEY", "")
	if err := WalkPortable(func(string, []byte) error { return nil }); err == nil || !strings.Contains(err.Error(), "required") {
		t.Fatalf("configuration error = %v", err)
	}
}
