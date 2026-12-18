package userdb

import "testing"

func TestExportOwnerFindsDynamicNamespacesWithoutCrossingAccounts(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	want, err := Create("apps/planner", "export-owner", "items", map[string]any{"text": "mine"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Create("apps/planner", "someone-else", "items", map[string]any{"text": "theirs"}, false); err != nil {
		t.Fatal(err)
	}
	if _, err = Create("events", "export-owner", "events", map[string]any{"title": "Appointment"}, false); err != nil {
		t.Fatal(err)
	}

	got, err := ExportOwner("export-owner")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("collections = %#v", got)
	}
	for _, collection := range got {
		for _, record := range collection.Records {
			if record.Owner != "export-owner" {
				t.Fatalf("export leaked %#v", record)
			}
		}
	}
	if got[0].Namespace != "apps/planner" || got[0].Collection != "items" || len(got[0].Records) != 1 || got[0].Records[0].ID != want.ID {
		t.Fatalf("dynamic namespace = %#v", got[0])
	}
	if _, err = ExportOwner(""); err != ErrAuth {
		t.Fatalf("empty owner error = %v", err)
	}
}
