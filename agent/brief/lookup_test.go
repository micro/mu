package brief

import (
	"strings"
	"testing"
	"time"
)

func BenchmarkLatestSavedEdition(b *testing.B) {
	before := entries
	defer func() { entries = before }()
	entries = []Entry{{Text: strings.Repeat("A saved edition. ", 100), Written: time.Now(), Day: today()}}
	for b.Loop() {
		if _, ok := Latest(); !ok {
			b.Fatal("no edition")
		}
	}
}
