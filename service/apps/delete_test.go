package apps

import (
	"context"
	"errors"
	"testing"

	"mu/internal/auth"
	"mu/internal/data"
	"mu/internal/service"
)

func putDeleteTestApp(t *testing.T, a *App) {
	t.Helper()
	mutex.Lock()
	apps[a.Slug] = a
	mutex.Unlock()
	t.Cleanup(func() {
		mutex.Lock()
		delete(apps, a.Slug)
		mutex.Unlock()
	})
}

func TestDeleteRequiresOwnerConfirmationAndExactIdentity(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "delete-owner-test"
	auth.SetAccountForTest(&auth.Account{ID: owner, Name: "Owner"})
	defer auth.RemoveAccountForTest(owner)
	a := &App{ID: "delete-id", Slug: "delete-app-test", Name: "Delete me", AuthorID: owner, Public: true}
	putDeleteTestApp(t, a)
	server := Server{}
	ctx := service.WithAccount(context.Background(), owner)

	var read AppReadResponse
	if err := server.Read(ctx, &AppReadRequest{Slug: a.Slug}, &read); err != nil || read.ID != a.ID {
		t.Fatalf("owner did not receive exact deletion id: %q %v", read.ID, err)
	}
	var foreignRead AppReadResponse
	if err := server.Read(service.WithAccount(context.Background(), "another-account"), &AppReadRequest{Slug: a.Slug}, &foreignRead); err != nil || foreignRead.ID != "" {
		t.Fatalf("public read leaked deletion id: %q %v", foreignRead.ID, err)
	}
	for _, req := range []*DeleteRequest{
		{Slug: a.Slug, ID: a.ID},
		{Slug: a.Slug, ID: "stale-id", Confirm: true},
	} {
		if err := server.Delete(ctx, req, &DeleteResponse{}); err == nil || GetApp(a.Slug) == nil {
			t.Fatal("unsafe deletion was accepted")
		}
	}
	if err := server.Delete(service.WithAccount(context.Background(), "another-account"), &DeleteRequest{Slug: a.Slug, ID: a.ID, Confirm: true}, &DeleteResponse{}); err == nil {
		t.Fatal("another account deleted the app")
	}
	var out DeleteResponse
	if err := server.Delete(ctx, &DeleteRequest{Slug: a.Slug, ID: a.ID, Confirm: true}, &out); err != nil || !out.Deleted || GetApp(a.Slug) != nil {
		t.Fatalf("exact confirmed deletion failed: %+v %v", out, err)
	}
}

func TestDeleteManagedXYZRequiresRealAdmin(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const admin = "delete-admin-test"
	auth.SetAccountForTest(&auth.Account{ID: admin, Name: "Administrator", Admin: true})
	defer auth.RemoveAccountForTest(admin)
	a := &App{ID: "managed-delete-id", Slug: "managed-delete-test", Name: "Managed utility", AuthorID: auth.OperatorID, Public: true,
		Installation: &Installation{Managed: true, Catalog: defaultCatalogURL}}
	putDeleteTestApp(t, a)
	req := &DeleteRequest{Slug: a.Slug, ID: a.ID, Confirm: true}

	var read AppReadResponse
	if err := (Server{}).Read(service.WithAccount(context.Background(), admin), &AppReadRequest{Slug: a.Slug}, &read); err != nil || read.ID != a.ID {
		t.Fatalf("admin could not resolve managed identity: %q %v", read.ID, err)
	}
	var ordinaryRead AppReadResponse
	if err := (Server{}).Read(service.WithAccount(context.Background(), "ordinary-user"), &AppReadRequest{Slug: a.Slug}, &ordinaryRead); err != nil || ordinaryRead.ID != "" {
		t.Fatalf("managed deletion id leaked to ordinary account: %q %v", ordinaryRead.ID, err)
	}
	if err := (Server{}).Delete(service.WithAccount(context.Background(), "ordinary-user"), req, &DeleteResponse{}); err == nil {
		t.Fatal("ordinary account deleted managed app")
	}
	if err := (Server{}).Delete(service.WithAccount(context.Background(), admin), req, &DeleteResponse{}); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteRejectsCommerceAndRollsBackPersistenceFailure(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, a := range []*App{
		{ID: "paid-id", Slug: "paid-delete-test", AuthorID: "delete-commerce-owner", Cents: 100},
		{ID: "wallet-id", Slug: "wallet-delete-test", AuthorID: "x402:publisher"},
	} {
		putDeleteTestApp(t, a)
		if mayDeleteApp(a.AuthorID, a) {
			t.Fatalf("protected app was eligible: %s", a.Slug)
		}
	}
	paused := &App{ID: "paused-item-id", Slug: "paused-item-delete-test", AuthorID: "delete-commerce-owner"}
	putDeleteTestApp(t, paused)
	if err := data.SaveJSON(itemFile(paused), map[string]paidItem{"report": {Title: "Report", Price: 5, Paused: true}}); err != nil {
		t.Fatal(err)
	}
	if mayDeleteApp(paused.AuthorID, paused) {
		t.Fatal("paused saved commerce was eligible for deletion")
	}
	a := &App{ID: "rollback-id", Slug: "rollback-delete-test", AuthorID: "owner"}
	putDeleteTestApp(t, a)
	if err := deleteExactApp(a.Slug, a.ID, func() error { return errors.New("disk full") }); err == nil || GetApp(a.Slug) == nil {
		t.Fatal("failed persistence did not restore app")
	}
}

func TestDeleteEndpointContract(t *testing.T) {
	ep, ok := Spec.Endpoints["Delete"]
	if !ok || !ep.Writes || !ep.Destructive || ep.Needs != service.Caller || ep.AppPermission != "" || ep.Cost != "" {
		t.Fatalf("unsafe delete endpoint: %+v", ep)
	}
}
