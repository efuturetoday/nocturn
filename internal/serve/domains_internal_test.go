package serve

import (
	"os"
	"regexp"
	"testing"
)

// Every command domain the companion app can send has a handler. The app compiles against the types
// generated from this package's commands, so a command declared here for a domain nobody dispatches
// would reach the daemon as "unknown domain" — this reads the generated file the app reads.
func TestDomains_CoverTheAppProtocol(t *testing.T) {
	src, err := os.ReadFile("../../mobile/src/app/core/protocol/generated/serve.ts")
	if err != nil {
		t.Fatalf("reading the app protocol: %v", err)
	}
	seen := map[string]bool{}
	for _, m := range regexp.MustCompile(`cmd: '([a-z]+)\.`).FindAllStringSubmatch(string(src), -1) {
		seen[m[1]] = true
	}
	if len(seen) == 0 {
		t.Fatal("found no commands in the app protocol; the pattern no longer matches it")
	}
	for domain := range seen {
		if _, ok := domains[domain]; !ok {
			t.Errorf("the app sends %q commands and no handler takes them", domain)
		}
	}
}
