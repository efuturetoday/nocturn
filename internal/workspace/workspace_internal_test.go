package workspace

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/kinds"
	"github.com/efuturetoday/nocturn/internal/knowledge/embed"
	"github.com/efuturetoday/nocturn/internal/memory"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/speaker"
)

// llmStub satisfies agentkit.LLM for AgentTool construction; it is never actually called here.
type llmStub struct{}

func (llmStub) Next(context.Context, []agentkit.Message, []agentkit.ToolSpec) (agentkit.Step, error) {
	return agentkit.Step{}, nil
}

// captureHandler records emitted slog records so a test can assert a warning fired.
type captureHandler struct {
	mu      sync.Mutex
	records []slog.Record
}

func (h *captureHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *captureHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	h.records = append(h.records, r.Clone())
	h.mu.Unlock()
	return nil
}
func (h *captureHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *captureHandler) WithGroup(string) slog.Handler      { return h }

func (h *captureHandler) sawLevel(l slog.Level) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, r := range h.records {
		if r.Level == l {
			return true
		}
	}
	return false
}

func mustTool(t *testing.T, name string) agentkit.Tool {
	t.Helper()
	tool, err := agentkit.NewTool(name, "test tool", func(context.Context, string) (string, error) { return "", nil })
	if err != nil {
		t.Fatalf("NewTool %q: %v", name, err)
	}
	return tool
}

// TestResolvePersona_PersonaMdOverride_ElseDefault: a non-empty PERSONA.md becomes the system prompt;
// its absence or emptiness falls back to the built-in default.
//
// NOTE (discrepancy vs plan name "LayeredElseDefault"): resolvePersona does not LAYER the override
// over the default — a present, non-empty PERSONA.md REPLACES the default entirely. These assert the
// actual replace-else-default behavior.
func TestResolvePersona_PersonaMdOverride_ElseDefault(t *testing.T) {
	log := slog.New(slog.DiscardHandler)

	t.Run("no PERSONA.md uses default", func(t *testing.T) {
		if got := resolvePersona(t.TempDir(), log); !reflect.DeepEqual(got, defaultPersona) {
			t.Errorf("resolvePersona = %q, want default", got)
		}
	})

	t.Run("override replaces default", func(t *testing.T) {
		dir := t.TempDir()
		const persona = "You are Vega, an astronomy tutor."
		if err := os.WriteFile(filepath.Join(dir, "PERSONA.md"), []byte("  "+persona+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := resolvePersona(dir, log); !reflect.DeepEqual(got, persona) {
			t.Errorf("resolvePersona = %q, want the (trimmed) override %q", got, persona)
		}
	})

	t.Run("empty PERSONA.md uses default", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "PERSONA.md"), []byte("   \n\t"), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := resolvePersona(dir, log); !reflect.DeepEqual(got, defaultPersona) {
			t.Errorf("resolvePersona = %q, want default for an empty override", got)
		}
	})
}

// TestResolvePersona_ReadError_WarnsAndDefaults: a real read error on PERSONA.md (here: it is a
// directory) must NOT silently swap identity — it warns and returns the default.
func TestResolvePersona_ReadError_WarnsAndDefaults(t *testing.T) {
	dir := t.TempDir()
	// A directory named PERSONA.md makes os.ReadFile fail with something other than ErrNotExist.
	if err := os.Mkdir(filepath.Join(dir, "PERSONA.md"), 0o700); err != nil {
		t.Fatal(err)
	}
	h := &captureHandler{}
	got := resolvePersona(dir, slog.New(h))
	if got != defaultPersona {
		t.Errorf("resolvePersona = %q, want default on read error (identity must not be swapped)", got)
	}
	if !h.sawLevel(slog.LevelWarn) {
		t.Error("a read error on PERSONA.md must surface a warning, not pass silently")
	}
}

// workspaceKinds is the register Open builds, for tests of the policies without a workspace.
func workspaceKinds(t *testing.T) *kinds.Registry {
	t.Helper()
	r, err := kinds.New(gateKindSpecs()...)
	if err != nil {
		t.Fatalf("the workspace's own Kinds do not register: %v", err)
	}
	return r
}

// writePlugin lays down a valid JS plugin (plugin.json + plugin.js) under root/extensions/<name>.
func writePlugin(t *testing.T, root, name, tool string, creds []secret.Binding) {
	t.Helper()
	pdir := filepath.Join(root, extension.Dir, name)
	if err := os.MkdirAll(pdir, 0o700); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	fmt.Fprintf(&b, `{"name":"%s","version":"1.0.0",`, name)
	fmt.Fprintf(&b, `"tools":[{"name":"%s","description":"x","parameters":{"type":"object"}}]`, tool)
	if len(creds) > 0 {
		b.WriteString(`,"credentials":[`)
		for i, c := range creds {
			if i > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, `{"name":"%s","host":"%s","header":"%s","prefix":"%s"}`, c.Secret, c.Host, c.Header, c.Prefix)
		}
		b.WriteString(`]`)
	}
	b.WriteString(`}`)
	if err := os.WriteFile(filepath.Join(pdir, "plugin.json"), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pdir, "plugin.js"), []byte("globalThis.plugin = {tools:{}};\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestInstallPlugins_NameCollision_Refused: a plugin tool whose namespaced name collides with an
// existing tool is refused fail-closed, not silently overwritten.
func TestInstallPlugins_NameCollision_Refused(t *testing.T) {
	dir := t.TempDir()
	writePlugin(t, dir, "dup", "greet", nil) // exposes tool "dup_greet"

	base, err := agentkit.NewToolSet()
	if err != nil {
		t.Fatal(err)
	}
	// Pre-seed the workspace toolset with the name the plugin will try to claim.
	toolset, err := agentkit.NewToolSet(mustTool(t, "dup_greet"))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := (pass{dir: dir}).installPlugins(base, toolset, agentkit.ToolSet{}, newLayerBuilder(workspaceKinds(t)), map[string][]TargetProposal{}); err == nil {
		t.Fatal("installPlugins must refuse a plugin tool that collides with an existing tool")
	}
}

// TestBindExtensions_BindsPluginCredentialsUnderOwner: a plugin's declared credential is bound on the
// injector under the plugin's owner — so it rides the plugin's own calls but not a bare model call.
// It goes through bindExtensions, the one registration path every kind takes.
func TestBindExtensions_BindsPluginCredentialsUnderOwner(t *testing.T) {
	dir := t.TempDir()
	cred := secret.Binding{Secret: "mytoken", Host: "api.example.com", Header: "Authorization", Prefix: "Bearer "}
	writePlugin(t, dir, "creds", "noop", []secret.Binding{cred})

	store := secret.NewStore()
	// The credential is bound under the owner+host-bound key, so the stored value must live there
	// too (not under the bare credential name).
	store.Set("ext:creds@api.example.com/mytoken", []byte("s3cr3t"))
	inj := secret.NewInjector(store)

	base, err := agentkit.NewToolSet()
	if err != nil {
		t.Fatal(err)
	}
	toolset, err := agentkit.NewToolSet()
	if err != nil {
		t.Fatal(err)
	}
	p := pass{dir: dir, injector: inj}
	plugins, err := p.installPlugins(base, toolset, agentkit.ToolSet{}, newLayerBuilder(workspaceKinds(t)), map[string][]TargetProposal{})
	if err != nil || len(plugins) != 1 {
		t.Fatalf("installPlugins = %v, %v; want one plugin, nil", plugins, err)
	}
	if owners := p.bindExtensions(discoverExtensions(filepath.Join(dir, extension.Dir), nil, nil)); len(owners) != 1 {
		t.Fatalf("bindExtensions bound %v, want the one owner", owners)
	}

	// As the plugin owner, the credential is injected at the bound host.
	owned := &secret.Request{Method: "GET", URL: "https://api.example.com/x"}
	names, err := inj.InjectMatching(secret.WithOwner(context.Background(), "ext:creds"), owned, "api.example.com")
	if err != nil {
		t.Fatalf("InjectMatching (owner): %v", err)
	}
	if got := owned.Headers["Authorization"]; !reflect.DeepEqual(got, "Bearer s3cr3t") {
		t.Errorf("owner request Authorization = %q, want %q; injected=%v", got, "Bearer s3cr3t", names)
	}

	// A bare model call (no owner) must NOT pick up the plugin's owner-scoped credential.
	bare := &secret.Request{Method: "GET", URL: "https://api.example.com/x"}
	if _, err := inj.InjectMatching(context.Background(), bare, "api.example.com"); err != nil {
		t.Fatalf("InjectMatching (no owner): %v", err)
	}
	if _, ok := bare.Headers["Authorization"]; ok {
		t.Error("plugin credential leaked onto an unowned call — it must stay owner-scoped")
	}
}

// memoryWith lays one note into a fresh memory folder and returns a Store over it. summary empty
// means an empty memory.
func memoryWith(t *testing.T, note, summary string) *memory.Store {
	t.Helper()
	dir := t.TempDir()
	if summary != "" {
		if err := os.WriteFile(filepath.Join(dir, note), []byte("---\ndescription: "+summary+"\n---\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return memory.New(dir, nil)
}

// offering is a cage of stub tools by these names, for composePrompt.
func offering(t *testing.T, names ...string) agentkit.ToolSet {
	t.Helper()
	tools := make([]agentkit.Tool, 0, len(names))
	for _, n := range names {
		tools = append(tools, stubTool(t, n))
	}
	set, err := agentkit.NewToolSet(tools...)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

// TestComposePrompt_FoldsMemoryIntoTheBase: the live index rides along with the persona, so the
// model knows its user without spending a tool call.
func TestComposePrompt_FoldsMemoryIntoTheBase(t *testing.T) {
	mem := memoryWith(t, "lina.md", "daughter, 7 years old")

	got := composePrompt("PERSONA", mem, offering(t, "memory_read", "memory_write"))
	if !strings.HasPrefix(got, "PERSONA") {
		t.Fatalf("prompt does not start with the base identity: %q", got)
	}
	if !strings.Contains(got, "<memory") || !strings.Contains(got, "lina.md — daughter, 7 years old") {
		t.Fatalf("prompt is missing the memory block: %q", got)
	}
}

// TestComposePrompt_OmittedWhenNothingToSay: a fresh workspace must cost zero prompt tokens, and a
// runner whose cage has no memory tool must not be handed the user's notes.
func TestComposePrompt_OmittedWhenNothingToSay(t *testing.T) {
	filled := memoryWith(t, "lina.md", "daughter, 7 years old")

	for _, tc := range []struct {
		name string
		mem  *memory.Store
		has  agentkit.ToolSet
	}{
		{"empty memory", memoryWith(t, "lina.md", ""), offering(t, "memory_read", "memory_write")},
		{"no memory tool in the cage", filled, offering(t, "file_read")},
		{"no store at all", nil, offering(t, "memory_read")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := composePrompt("PERSONA", tc.mem, tc.has); !reflect.DeepEqual(got, "PERSONA") {
				t.Fatalf("prompt = %q, want the bare base", got)
			}
		})
	}
}

// TestComposePrompt_ReadOnlyCageStillSeesTheIndex: memory_read alone is enough to be shown the
// notes — an agent that may consult but not amend them is a legitimate configuration.
func TestComposePrompt_ReadOnlyCageStillSeesTheIndex(t *testing.T) {
	mem := memoryWith(t, "coding.md", "Go, no comments")
	if got := composePrompt("A", mem, offering(t, "memory_read")); !strings.Contains(got, "coding.md — Go, no comments") {
		t.Fatalf("read-only cage got no memory block: %q", got)
	}
}

// whoami exists only where recognition does. Without a model loaded it could answer nothing but
// "unknown" for the life of the process, and a tool that is structurally incapable of a result
// costs a slot in every prompt while inviting a question whose answer is always no.
func TestOpen_WhoAmIOnlyWithASpeakerModel(t *testing.T) {
	has := func(t *testing.T, h Host) bool {
		t.Helper()
		w, err := Open(h, "test", t.TempDir())
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		t.Cleanup(w.Close)
		_, ok := w.snapshot().tools["whoami"]
		return ok
	}

	quiet := slog.New(slog.DiscardHandler)
	if has(t, Host{LLM: llmStub{}, Log: quiet}) {
		t.Error("whoami is registered with no speaker model — the terminal chat has no microphone at all")
	}
	// A non-nil embedder is the whole signal; Open never calls it.
	if !has(t, Host{LLM: llmStub{}, Speaker: &speaker.Embedder{}, Log: quiet}) {
		t.Error("whoami is missing although a speaker model is loaded")
	}
}

// knowledge_search exists only where an embedder does, the same rule as whoami and for the same
// reason: a tool that fails on every call is worse than a missing one.
func TestOpen_KnowledgeSearchOnlyWithAnEmbedder(t *testing.T) {
	has := func(t *testing.T, h Host) bool {
		t.Helper()
		w, err := Open(h, "test", t.TempDir())
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		t.Cleanup(w.Close)
		_, ok := w.snapshot().tools["knowledge_search"]
		return ok
	}

	quiet := slog.New(slog.DiscardHandler)
	if has(t, Host{LLM: llmStub{}, Log: quiet}) {
		t.Error("knowledge_search is registered with no embedding endpoint configured")
	}
	if !has(t, Host{LLM: llmStub{}, Embed: embed.Config{BaseURL: "https://gateway.example"}, Log: quiet}) {
		t.Error("knowledge_search is missing although an endpoint is configured")
	}
}

// The corpus is INSIDE the mount because documents are data; the index is outside it because it is
// host state the model must not be able to rewrite.
func TestOpen_KnowledgeCorpusIsInTheMountAndTheIndexIsNot(t *testing.T) {
	dir := t.TempDir()
	w, err := Open(Host{
		LLM:   llmStub{},
		Embed: embed.Config{BaseURL: "https://gateway.example"},
		Log:   slog.New(slog.DiscardHandler),
	}, "test", dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(w.Close)

	k := w.Knowledge()
	if k == nil {
		t.Fatal("no knowledge store")
	}
	if want := filepath.Join(dir, "mnt", "knowledge"); k.Dir() != want {
		t.Errorf("corpus at %s, want %s — inside the mount", k.Dir(), want)
	}
	if want := filepath.Join(dir, "knowledge.idx.json"); k.IndexPath() != want {
		t.Errorf("index at %s, want %s — outside the mount", k.IndexPath(), want)
	}
	// Stated as a property rather than as two paths: no file tool may reach the index.
	if strings.HasPrefix(k.IndexPath(), filepath.Join(dir, "mnt")+string(filepath.Separator)) {
		t.Error("the index is inside the mount, where a file tool could rewrite it")
	}
}

// stubTool is a base tool that exists to be caged: it has a name and does nothing.
func stubTool(t *testing.T, name string) agentkit.Tool {
	t.Helper()
	tool, err := agentkit.NewTool(name, "stub", func(context.Context, string) (string, error) {
		return "ok", nil
	})
	if err != nil {
		t.Fatalf("stub %s: %v", name, err)
	}
	return tool
}
