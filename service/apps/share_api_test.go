package apps

import (
	"context"
	"mu/internal/auth"
	"mu/internal/service"
	"testing"
)

func TestShareAPIOwnershipAndVisibility(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	auth.SetAccountForTest(&auth.Account{ID: "share-api-owner", Approved: true})
	defer auth.RemoveAccountForTest("share-api-owner")
	a, err := CreateApp("share-api-owner", "Test", "share-api-test", "", "", "<p>Game</p>", "kids", 0, false, "")
	if err != nil {
		t.Fatal(err)
	}
	call := func(owner, visibility string) error {
		return (Server{}).Share(service.WithAccount(context.Background(), owner), &ShareRequest{Slug: a.Slug, Visibility: visibility}, &ShareResponse{})
	}
	for _, owner := range []string{"", "other"} {
		if call(owner, "public") == nil {
			t.Fatal("unauthorized share")
		}
	}
	if a.Public {
		t.Fatal("unauthorized publication")
	}
	for _, v := range []string{"public", "unlisted", "private"} {
		if err := call(a.AuthorID, v); err != nil {
			t.Fatal(err)
		}
		if a.Public != (v == "public") || a.Unlisted != (v == "unlisted") {
			t.Fatal("incorrect visibility")
		}
	}
	if call(a.AuthorID, "invalid") == nil {
		t.Fatal("invalid visibility accepted")
	}
	a.Price = 5
	if call(a.AuthorID, "unlisted") == nil {
		t.Fatal("paid unlisted app accepted")
	}
}
