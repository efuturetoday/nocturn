package widget_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/internal/widget"
)

// A template's demo answer is drawn as its widget would draw that answer: through its own mapping and
// view. One it does not bring is no preview; one that leaves a value the mapping reads empty, or that
// is not an answer, is refused, so the shop never shows what the widget would not.
func TestTemplatePreview(t *testing.T) {
	k := widget.Builtin()
	tpl := fuelTemplate()
	if p, err := tpl.Preview(k, time.Now(), time.UTC); p != nil || err != nil {
		t.Fatalf("no demo: preview %+v, %v; want none", p, err)
	}

	tpl.Demo = json.RawMessage(`{"stations":[{"name":"Jet","price":1.699}]}`)
	p, err := tpl.Preview(k, time.Now(), time.UTC)
	if err != nil || p == nil || p.View != "stat" {
		t.Fatalf("preview = %+v, %v", p, err)
	}
	if m, ok := p.Model.(widget.StatModel); !ok || m.Value != 1.699 {
		t.Fatalf("model = %#v, want the stat of 1.699", p.Model)
	}

	for name, demo := range map[string]string{
		"a value it reads is missing": `{"stations":[]}`,
		"no answer at all":            `"sold out"`,
	} {
		tpl.Demo = json.RawMessage(demo)
		if _, err := tpl.Preview(k, time.Now(), time.UTC); err == nil || !strings.Contains(err.Error(), "demo") {
			t.Errorf("%s: err = %v, want the demo refused", name, err)
		}
	}
}
