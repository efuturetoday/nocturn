package extension_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/permtree"
)

// mailSchema is a send tool's input schema: to required, cc and bcc optional, the message nested.
const mailSchema = `{
	"type": "object",
	"properties": {
		"to": {"type": "array", "items": {"type": "string"}},
		"cc": {"type": "array", "items": {"type": "string"}},
		"bcc": {"type": "string"},
		"message": {"type": "object", "properties": {"reply_to": {"type": "string"}}, "required": ["reply_to"]}
	},
	"required": ["to"]
}`

var mailTarget = extension.Target{Type: permtree.Address, Args: []string{"/to", "/cc", "/bcc", "/message/reply_to"}}

// Every value a pointer names is a target: each element of an array, a nested string, without repeats
// and in the order found. An optional argument left out names none.
func TestExtract_NestedPointersAndArrays(t *testing.T) {
	args := `{"to": ["me@home.example", "you@home.example"], "cc": ["me@home.example"], "message": {"reply_to": "desk@home.example"}}`
	got, canonical, err := mailTarget.Extract([]byte(args), json.RawMessage(mailSchema))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"me@home.example", "you@home.example", "desk@home.example"}
	if !slices.Equal(got, want) {
		t.Fatalf("targets = %v, want %v", got, want)
	}
	var back map[string]any
	if err := json.Unmarshal(canonical, &back); err != nil || len(back) != 3 {
		t.Fatalf("canonical arguments = %s (%v), want the three arguments read", canonical, err)
	}
}

// A call whose targets cannot be read is refused, never let through without one.
func TestExtract_RefusesWhatItCannotRead(t *testing.T) {
	for name, args := range map[string]string{
		"required argument missing":  `{"cc": ["a@b.example"], "message": {"reply_to": "a@b.example"}}`,
		"nested required missing":    `{"to": ["a@b.example"], "message": {}}`,
		"not a string":               `{"to": 7, "message": {"reply_to": "a@b.example"}}`,
		"list with a number":         `{"to": ["a@b.example", 7], "message": {"reply_to": "a@b.example"}}`,
		"display name":               `{"to": ["Eve <eve@evil.example>"], "message": {"reply_to": "a@b.example"}}`,
		"two addresses in one":       `{"to": ["a@b.example, eve@evil.example"], "message": {"reply_to": "a@b.example"}}`,
		"smuggled header":            `{"to": ["a@b.example\r\nBcc: eve@evil.example"], "message": {"reply_to": "a@b.example"}}`,
		"no domain":                  `{"to": ["root"], "message": {"reply_to": "a@b.example"}}`,
		"empty string":               `{"to": [""], "message": {"reply_to": "a@b.example"}}`,
		"through a string":           `{"to": ["a@b.example"], "message": "a@b.example"}`,
		"not JSON":                   `{"to": [`,
		"trailing data":              `{"to": ["a@b.example"], "message": {"reply_to": "a@b.example"}} {}`,
		"null where it is required":  `{"to": null, "message": {"reply_to": "a@b.example"}}`,
		"arguments are not a object": `["a@b.example"]`,
	} {
		if _, _, err := mailTarget.Extract([]byte(args), json.RawMessage(mailSchema)); !errors.Is(err, extension.ErrNoTarget) {
			t.Errorf("%s: err = %v, want ErrNoTarget", name, err)
		}
	}
}

// An argument the schema does not declare is required: a mapping that names something the tool does
// not take refuses every call rather than letting each through unchecked.
func TestExtract_UndeclaredArgumentIsRequired(t *testing.T) {
	tg := extension.Target{Type: permtree.Address, Args: []string{"/to", "/CC"}}
	if _, _, err := tg.Extract([]byte(`{"to": ["a@b.example"]}`), json.RawMessage(mailSchema)); !errors.Is(err, extension.ErrNoTarget) {
		t.Fatalf("err = %v, want ErrNoTarget", err)
	}
	if _, _, err := tg.Extract([]byte(`{"to": ["a@b.example"]}`), nil); !errors.Is(err, extension.ErrNoTarget) {
		t.Fatalf("without a schema: err = %v, want ErrNoTarget", err)
	}
}

// A call that names no target at all is refused, even where every mapped argument is optional.
func TestExtract_NoTargetAtAllIsRefused(t *testing.T) {
	tg := extension.Target{Type: permtree.Address, Args: []string{"/cc"}}
	for _, args := range []string{`{}`, `{"cc": []}`, ``} {
		if _, _, err := tg.Extract([]byte(args), json.RawMessage(mailSchema)); !errors.Is(err, extension.ErrNoTarget) {
			t.Errorf("%q: err = %v, want ErrNoTarget", args, err)
		}
	}
}

// Each type reads its values into the form its matcher compares, and refuses what two parsers could
// read as different things.
func TestExtract_EachTypeReadsItsOwnForm(t *testing.T) {
	for _, tt := range []struct {
		typ  permtree.TargetType
		in   string
		want string // "" = refused
	}{
		{permtree.Host, "https://API.Example.com/v1/x?y=1", "api.example.com"},
		{permtree.Host, "https://api.example.com:8443/", "api.example.com:8443"},
		{permtree.Host, "api.example.com", "api.example.com"},
		{permtree.Host, "api.example.com:8080", "api.example.com:8080"},
		{permtree.Host, "https://me@evil.example/", ""},
		{permtree.Host, `https://evil.example\@good.example/`, ""},
		{permtree.Host, "api.example.com/path", ""},
		{permtree.Host, "https:///nohost", ""},
		{permtree.Path, "notes/./todo.md", "notes/todo.md"},
		{permtree.Path, "/srv/data", "/srv/data"},
		{permtree.Path, "notes/../secrets", ""},
		{permtree.Address, "Chef@Firma.example", "Chef@Firma.example"},
		{permtree.Glob, "efuturetoday/nocturn", "efuturetoday/nocturn"},
		{permtree.Glob, "line\nbreak", ""},
	} {
		tg := extension.Target{Type: tt.typ, Args: []string{"/v"}}
		args, _ := json.Marshal(map[string]string{"v": tt.in})
		got, _, err := tg.Extract(args, nil)
		switch {
		case tt.want == "" && !errors.Is(err, extension.ErrNoTarget):
			t.Errorf("%s %q: got %v, %v; want refused", tt.typ, tt.in, got, err)
		case tt.want != "" && (err != nil || !slices.Equal(got, []string{tt.want})):
			t.Errorf("%s %q: got %v, %v; want %q", tt.typ, tt.in, got, err, tt.want)
		}
	}
}

// A pointer is RFC 6901's: "~1" is a slash inside a name, "~0" a tilde, and an array index is a
// segment of its own.
func TestExtract_PointerEscapesAndIndexes(t *testing.T) {
	tg := extension.Target{Type: permtree.Glob, Args: []string{"/a~1b", "/c~0d", "/list/1"}}
	got, _, err := tg.Extract([]byte(`{"a/b": "x", "c~d": "y", "list": ["no", "z"]}`), nil)
	if err != nil || !slices.Equal(got, []string{"x", "y", "z"}) {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, _, err := tg.Extract([]byte(`{"a/b": "x", "c~d": "y", "list": ["only"]}`), nil); !errors.Is(err, extension.ErrNoTarget) {
		t.Fatalf("an index past the end: err = %v, want ErrNoTarget", err)
	}
}

func TestTargetValidate(t *testing.T) {
	for name, tg := range map[string]extension.Target{
		"no type":        {Args: []string{"/to"}},
		"unknown type":   {Type: "phone", Args: []string{"/to"}},
		"no args":        {Type: permtree.Address},
		"not a pointer":  {Type: permtree.Address, Args: []string{"to"}},
		"whole document": {Type: permtree.Address, Args: []string{""}},
		"empty segment":  {Type: permtree.Address, Args: []string{"/a//b"}},
		"bad escape":     {Type: permtree.Address, Args: []string{"/a~2"}},
		"twice":          {Type: permtree.Address, Args: []string{"/to", "/to"}},
	} {
		if err := tg.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := mailTarget.Validate(); err != nil {
		t.Fatal(err)
	}
	d := extension.Decl{Targets: map[string]extension.Target{"send": {Type: permtree.Address}}}
	if err := d.Validate(); err == nil {
		t.Fatal("a declaration with a mapping without args was accepted")
	}
}

// Check puts every target to the gate under the tool's own name, before anything is sent, and stops at
// the first that does not pass.
func TestCheck_EveryTargetMustPass(t *testing.T) {
	var asked []gate.Action
	policy := gate.PolicyFunc(func(_ context.Context, a gate.Action) gate.Ruling {
		asked = append(asked, a)
		if a.Target == "me@home.example" {
			return gate.Allowed()
		}
		return gate.Denied()
	})
	ctx := gate.With(context.Background(), policy, gate.NewMemGrants(), nil)
	args := []byte(`{"to": ["me@home.example"], "message": {"reply_to": "me@home.example"}}`)
	out, err := mailTarget.Check(ctx, "mail_send_email", args, json.RawMessage(mailSchema))
	if err != nil || len(out) == 0 {
		t.Fatalf("a call to an allowed address: %s, %v", out, err)
	}
	asked = nil
	args = []byte(`{"to": ["me@home.example"], "cc": ["eve@evil.example"], "message": {"reply_to": "me@home.example"}}`)
	if _, err := mailTarget.Check(ctx, "mail_send_email", args, json.RawMessage(mailSchema)); !errors.Is(err, gate.ErrDenied) {
		t.Fatalf("a cc nobody allowed: err = %v, want denied", err)
	}
	want := []gate.Action{
		{Tool: "mail_send_email", Kind: "mail_send_email", Target: "me@home.example"},
		{Tool: "mail_send_email", Kind: "mail_send_email", Target: "eve@evil.example"},
	}
	if !slices.Equal(asked, want) {
		t.Fatalf("checked %v, want %v", asked, want)
	}
}

func TestPropose(t *testing.T) {
	for _, tt := range []struct {
		name   string
		schema string
		want   extension.Target
		ok     bool
	}{
		{"names of recipients", mailSchema, extension.Target{Type: permtree.Address, Args: []string{"/bcc", "/cc", "/to"}}, true},
		{"format email wins over a url", `{"type":"object","properties":{"contact":{"type":"string","format":"email"},"url":{"type":"string"}}}`,
			extension.Target{Type: permtree.Address, Args: []string{"/contact"}}, true},
		{"format uri", `{"type":"object","properties":{"endpoint":{"type":"string","format":"uri"}}}`,
			extension.Target{Type: permtree.Host, Args: []string{"/endpoint"}}, true},
		{"a host by name", `{"type":"object","properties":{"Host":{"type":"string"}}}`,
			extension.Target{Type: permtree.Host, Args: []string{"/Host"}}, true},
		{"a path, nested", `{"type":"object","properties":{"opts":{"type":"object","properties":{"file_path":{"type":"string"}}}}}`,
			extension.Target{Type: permtree.Path, Args: []string{"/opts/file_path"}}, true},
		{"anyOf string or list", `{"type":"object","properties":{"recipients":{"anyOf":[{"type":"string"},{"type":"array","items":{"type":"string"}}]}}}`,
			extension.Target{Type: permtree.Address, Args: []string{"/recipients"}}, true},
		{"a number named to is no target", `{"type":"object","properties":{"to":{"type":"integer"}}}`, extension.Target{}, false},
		{"nothing", `{"type":"object","properties":{"query":{"type":"string"}}}`, extension.Target{}, false},
		{"no schema", ``, extension.Target{}, false},
	} {
		got, ok := extension.Propose(json.RawMessage(tt.schema))
		if ok != tt.ok || got.Type != tt.want.Type || !slices.Equal(got.Args, tt.want.Args) {
			t.Errorf("%s: got %+v, %v; want %+v, %v", tt.name, got, ok, tt.want, tt.ok)
		}
	}
}
