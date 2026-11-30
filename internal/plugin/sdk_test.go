package plugin_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/plugin"
	"github.com/efuturetoday/nocturn/internal/script"
)

// sdkDir is the plugin SDK beside the module root: the guest runtime's types and the template.
var sdkDir = filepath.Join("..", "..", "sdk")

// The SDK's types describe the runtime a plugin runs on: every tool the prelude calls by its name, and
// every helper it puts on nocturn, are declared, and no tool is named the dotted way the tools were
// once called.
func TestSDK_TypesDescribeTheRuntime(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(sdkDir, "nocturn.d.ts"))
	if err != nil {
		t.Fatal(err)
	}
	dts := string(raw)
	prelude := script.Prelude()

	for _, m := range regexp.MustCompile(`nocturn\.call\("([a-z_]+)"`).FindAllStringSubmatch(prelude, -1) {
		if !strings.Contains(dts, `call(tool: "`+m[1]+`"`) {
			t.Errorf("nocturn.d.ts does not declare nocturn.call(%q)", m[1])
		}
	}
	for _, m := range regexp.MustCompile(`g\.nocturn\.([A-Za-z]+) =`).FindAllStringSubmatch(prelude, -1) {
		if !regexp.MustCompile(`\b` + m[1] + `[(:]`).MatchString(dts) {
			t.Errorf("nocturn.d.ts does not declare nocturn.%s", m[1])
		}
	}
	if dotted := regexp.MustCompile("(tool: |call\\()\"[a-z]+\\.[a-z]+\"|`(http|file|dns)\\.[a-z]+`").FindAllString(dts, -1); len(dotted) > 0 {
		t.Errorf("nocturn.d.ts names tools the dotted way: %v", dotted)
	}
}

// The template is a plugin that loads and runs as it is: its code registers the tool its manifest
// declares and reaches the hosts the manifest names through the tool it uses.
func TestSDK_TemplateRuns(t *testing.T) {
	l, err := plugin.Load(filepath.Join(sdkDir, "_template"))
	if err != nil {
		t.Fatal(err)
	}
	var reached string
	httpRead, err := agentkit.NewTool("http_read", "desc", func(_ context.Context, args string) (string, error) {
		var a struct{ URL string }
		_ = json.Unmarshal([]byte(args), &a)
		reached = a.URL
		env, _ := json.Marshal(map[string]any{"status": 200, "statusText": "OK", "headers": map[string]string{}, "body": "Berlin: +7°C"})
		return string(env), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	p := plugin.New(l, toolset(t, httpRead))
	got, err := findTool(t, p, p.Name()+"_forecast").Call(gate.Open(t.Context()), `{"city":"Berlin"}`)
	if err != nil || !strings.Contains(got, "Berlin") {
		t.Fatalf("the template's tool answered %q, %v", got, err)
	}
	if hosts := l.Manifest.DeclaredHosts(); len(hosts) == 0 || !strings.Contains(reached, "://"+hosts[0]+"/") {
		t.Errorf("the template reached %q, not a host it declares (%v)", reached, hosts)
	}
	for _, f := range []string{"README.md", "plugin.ts"} {
		b, err := os.ReadFile(filepath.Join(sdkDir, "_template", f))
		if err != nil {
			t.Fatal(err)
		}
		if dotted := regexp.MustCompile("`(http|file|dns)\\.[a-z]+`|<plugin>\\.<tool>").FindAllString(string(b), -1); len(dotted) > 0 {
			t.Errorf("%s names tools the dotted way: %v", f, dotted)
		}
	}
}
