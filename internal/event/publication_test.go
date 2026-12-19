package event

import (
	"testing"
	"time"
)

func TestPublicationChangedCarriesReferenceOnly(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	sub := Subscribe(ContentPublished)
	defer sub.Close()
	PublicationChanged("post", "saved-id", "owner-id", "revision-id")
	select {
	case got := <-sub.Chan:
		if got.Data["kind"] != "post" || got.Data["id"] != "saved-id" || got.Data["owner"] != "owner-id" || got.Data["revision"] != "revision-id" {
			t.Fatalf("wrong publication reference: %#v", got.Data)
		}
		if _, ok := got.Data["text"]; ok {
			t.Fatal("publication event copied content onto the broker")
		}
		if _, ok := got.Data["title"]; ok {
			t.Fatal("publication event copied a title onto the broker")
		}
	case <-time.After(time.Second):
		t.Fatal("publication reference was not delivered")
	}
}

func TestPublicationRevisionSeparatesBoundaries(t *testing.T) {
	if PublicationRevision("ab", "c") == PublicationRevision("a", "bc") {
		t.Fatal("length-delimited revision parts collided")
	}
	if PublicationRevision("public", "body") == PublicationRevision("private", "body") {
		t.Fatal("visibility change retained a revision")
	}
}
