package userdb

import (
	"testing"
)

func TestRelocateCollectionsPreservesRecords(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	source, dest := "apps/legacy", "studio/requests"
	post, err := Create(source, "owner", "posts", map[string]interface{}{"title": "Useful app"}, true)
	if err != nil {
		t.Fatal(err)
	}
	reply, err := Create(source, "builder", "replies", map[string]interface{}{"post": post.ID, "text": "I'll build it"}, true)
	if err != nil {
		t.Fatal(err)
	}
	private, err := Create(source, "owner", "posts", map[string]interface{}{"title": "Private"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Create(dest, "new", "posts", map[string]interface{}{"title": "New"}, true); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = RelocateCollections(source, dest, "posts", "replies"); err != nil {
			t.Fatal(err)
		}
	}
	for _, v := range []struct {
		coll   string
		record *Record
	}{{"posts", post}, {"replies", reply}, {"posts", private}} {
		got, err := Get(dest, v.record.Owner, v.coll, v.record.ID)
		if err != nil || !jsonEqual(got, v.record) {
			t.Fatalf("record changed: %+v %+v %v", got, v.record, err)
		}
		if _, err = Get(source, v.record.Owner, v.coll, v.record.ID); err == nil {
			t.Fatal("source still active")
		}
	}
	if _, err = Get(dest, "stranger", "posts", private.ID); err == nil {
		t.Fatal("private record exposed")
	}
	if rows, err := List(dest, "", "posts", "public", nil, "", "", 200); err != nil || len(rows) != 2 {
		t.Fatalf("duplicates or missing data: %v %v", rows, err)
	}
}
