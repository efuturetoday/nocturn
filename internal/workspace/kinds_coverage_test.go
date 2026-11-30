package workspace

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"testing"
)

// updateKinds rewrites the app's list of gate Kinds from the register:
//
//	go test ./internal/workspace -run TestGateKinds -update-kinds
var updateKinds = flag.Bool("update-kinds", false, "rewrite mobile/src/app/core/protocol/gate-kinds.ts from the register")

// The app's generated list of Kinds, relative to this package.
const appKindsFile = "../../mobile/src/app/core/protocol/gate-kinds.ts"

// appKindsSource renders the TypeScript the app imports. The app checks its register of kind words
// against it (core/kinds/kinds.spec.ts), so a Kind registered here without words there fails the
// app's tests.
func appKindsSource(kinds []string) string {
	var b strings.Builder
	b.WriteString("// Generated from the daemon's register of gate Kinds (internal/workspace, gateKindSpecs).\n")
	b.WriteString("// Do not edit: go test ./internal/workspace -run TestGateKinds -update-kinds\n")
	b.WriteString("export const GATE_KINDS: readonly string[] = [\n")
	for _, k := range kinds {
		fmt.Fprintf(&b, "  '%s',\n", k)
	}
	b.WriteString("];\n")
	return b.String()
}

// TestGateKinds_AppListCurrent: the list the app checks its labels against is the register, so a new
// Kind cannot reach a phone as a raw key without a test failing somewhere.
func TestGateKinds_AppListCurrent(t *testing.T) {
	want := appKindsSource(workspaceKinds(t).Kinds())
	if *updateKinds {
		if err := os.WriteFile(appKindsFile, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(appKindsFile)
	if err != nil {
		t.Fatalf("reading the app's kind list: %v", err)
	}
	if string(got) != want {
		t.Fatalf("%s is out of date; run: go test ./internal/workspace -run TestGateKinds -update-kinds", appKindsFile)
	}
}
