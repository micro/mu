package studio

import (
	"strings"
	"testing"
	"time"

	"mu/service/video"
)

func TestVideoPublicationStatus(t *testing.T) {
	for _, items := range [][]*video.Result{nil, {nil}, {{}}} {
		if !strings.Contains(videoPublicationStatus(items), "No publication time") {
			t.Fatal("missing cache data must not imply a successful refresh")
		}
	}
	item := &video.Result{Title: "private title", Published: time.Unix(0, 0)}
	got := videoPublicationStatus([]*video.Result{item})
	if !strings.Contains(got, "1970-01-01T00:00:00Z") || !strings.Contains(got, "last refresh time is unknown") || strings.Contains(got, item.Title) {
		t.Fatal(got)
	}
}
