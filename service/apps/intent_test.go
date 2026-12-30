package apps

import "testing"

func TestAppIntents(t *testing.T) {
	for query, slug := range map[string]string{"resize this photo": "image-resizer", "make this image smaller": "image-resizer", "turn photos into a PDF": "photos-to-pdf", "remove the last ten seconds of this recording": "audio-trimmer", "convert csv to json": "csv-to-json"} {
		a := &App{Slug: slug}
		if intentScore(a, query) != 0 {
			t.Fatal("unmanaged app matched")
		}
		a.Installation = &Installation{Managed: true, Catalog: defaultCatalogURL, Slug: slug}
		if intentScore(a, query) == 0 {
			t.Errorf("missing %s for %q", slug, query)
		}
	}
}
