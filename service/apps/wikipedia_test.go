package apps

import (
	"os/exec"
	"strings"
	"testing"
)

func TestWikipediaPublicBridge(t *testing.T) {
	bridge := appBridgeJS("wiki-explorer")
	if !strings.Contains(appShimJS, "wikipedia:function(q){return ask('wikipedia.search',{query:q})}") {
		t.Fatal("missing public SDK method")
	}
	public := strings.Index(bridge, "if(op==='wikipedia.search')")
	account := strings.Index(bridge, "var personal=")
	if public < 0 || account < public {
		t.Fatal("public lookup must not require account consent")
	}
	if !strings.Contains(bridge, "op==='sdk:fetch'") {
		t.Fatal("general fetch must retain account consent")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	if out, err := exec.Command(node, "static/wikipedia.test.cjs").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

func TestWikipediaParentCSP(t *testing.T) {
	original := "default-src 'self'; connect-src 'self'; object-src 'none'"
	got := wikipediaParentCSP(original)
	if got != "default-src 'self';connect-src 'self' https://en.wikipedia.org; object-src 'none'" {
		t.Fatalf("unexpected CSP: %s", got)
	}
	if !strings.Contains(sandboxCSP, "connect-src 'none'") || strings.Contains(sandboxCSP, "en.wikipedia.org") {
		t.Fatal("raw app must stay network-isolated")
	}
}
