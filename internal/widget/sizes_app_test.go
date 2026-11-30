package widget_test

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/internal/widget"
)

// updateSizes rewrites the app's list of the views' sizes from the register:
//
//	go test ./internal/widget -run TestViewSizes -update-sizes
var updateSizes = flag.Bool("update-sizes", false, "rewrite mobile/src/app/core/protocol/view-sizes.ts from the register")

// The app's generated list of the views' sizes, relative to this package.
const appSizesFile = "../../mobile/src/app/core/protocol/view-sizes.ts"

// appSizesSource renders the TypeScript the app imports. The app checks its block registry against
// it (shared/blocks/registry.spec.ts), and the demo daemon refuses a size by it, so a view kind's
// sizes are declared once, here, and a registry line that says otherwise fails the app's tests.
func appSizesSource(k *widget.Kinds) string {
	var b strings.Builder
	b.WriteString("// Generated from the daemon's register of view kinds (internal/widget, Builtin: RegisterView).\n")
	b.WriteString("// Do not edit: go test ./internal/widget -run TestViewSizes -update-sizes\n")
	b.WriteString("import type { WidgetSize } from './nocturn-protocol';\n\n")
	b.WriteString("/** Each live view kind's sizes on Home, and the size a widget of it gets when nobody chose. */\n")
	b.WriteString("export const VIEW_SIZES: Readonly<Record<string, { sizes: readonly WidgetSize[]; size: WidgetSize }>> = {\n")
	for _, v := range k.Views.Kinds() {
		s, _ := k.SizesOf(v)
		quoted := make([]string, len(s.Allowed))
		for i, a := range s.Allowed {
			quoted[i] = "'" + string(a) + "'"
		}
		fmt.Fprintf(&b, "  %s: { sizes: [%s], size: '%s' },\n", v, strings.Join(quoted, ", "), s.Default)
	}
	b.WriteString("};\n")
	return b.String()
}

// TestViewSizes_AppListCurrent: the sizes the app offers and the demo accepts are the register's.
func TestViewSizes_AppListCurrent(t *testing.T) {
	want := appSizesSource(widget.Builtin())
	if *updateSizes {
		if err := os.WriteFile(appSizesFile, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(appSizesFile)
	if err != nil {
		t.Fatalf("reading the app's list of sizes: %v", err)
	}
	if string(got) != want {
		t.Fatalf("%s is out of date; run: go test ./internal/widget -run TestViewSizes -update-sizes", appSizesFile)
	}
}
