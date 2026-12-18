package files

import (
	"fmt"
	"testing"
)

func TestExportVisitsFilesBeyondNormalListLimit(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "file-export-owner"
	for i := 0; i < 201; i++ {
		if _, err := create(owner, fmt.Sprintf("%03d.txt", i), "text/plain", []byte(fmt.Sprintf("content-%03d", i))); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(List(owner)); got != 200 {
		t.Fatalf("normal list = %d, want capped 200", got)
	}
	seen := map[string]string{}
	index, err := Export(owner, func(file *File, content []byte) error {
		seen[file.Name] = string(content)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(index) != 201 || len(seen) != 201 || seen["200.txt"] != "content-200" {
		t.Fatalf("exported index=%d contents=%d last=%q", len(index), len(seen), seen["200.txt"])
	}
}
