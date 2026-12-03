package apps

import (
	_ "embed"
	"strings"
)

//go:embed static/wikipedia.js
var appWikipediaJS string

// Only the trusted app parent may connect to the fixed public provider.
// The untrusted raw document keeps sandboxCSP (connect-src 'none').
func wikipediaParentCSP(policy string) string {
	directives := strings.Split(policy, ";")
	for i, directive := range directives {
		fields := strings.Fields(directive)
		if len(fields) > 0 && fields[0] == "connect-src" {
			allowed := []string{"connect-src"}
			for _, source := range fields[1:] {
				if source != "'none'" {
					allowed = append(allowed, source)
				}
			}
			allowed = append(allowed, "https://en.wikipedia.org")
			directives[i] = strings.Join(allowed, " ")
			return strings.Join(directives, ";")
		}
	}
	return policy + "; connect-src 'self' https://en.wikipedia.org"
}
