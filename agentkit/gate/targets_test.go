package gate_test

import (
	"context"
	"slices"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
)

// A tool that declares its target arguments says so, and calls as it did.
func TestWithTargets_DeclaresAndCalls(t *testing.T) {
	tool, err := agentkit.NewTool("fetch", "fetch a url", func(context.Context, string) (string, error) { return "ok", nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := tool.(gate.Targeted); ok {
		t.Fatal("a plain tool declares targets")
	}
	wrapped := gate.WithTargets(tool, "/url")
	tg, ok := wrapped.(gate.Targeted)
	if !ok || !slices.Equal(tg.TargetArgs(), []string{"/url"}) || wrapped.Spec().Name != "fetch" {
		t.Fatalf("declared %v, %v", ok, wrapped.Spec())
	}
	if out, err := wrapped.Call(context.Background(), `{}`); err != nil || out != "ok" {
		t.Fatalf("call = %q, %v", out, err)
	}
}

// A tool declares that it only reads in either order with its targets, and both declarations hold.
func TestWithReadOnly_ComposesWithTargets(t *testing.T) {
	tool, err := agentkit.NewTool("fetch", "fetch a url", func(context.Context, string) (string, error) { return "ok", nil })
	if err != nil {
		t.Fatal(err)
	}
	if gate.IsReadOnly(tool) {
		t.Fatal("a plain tool claims to only read")
	}
	if gate.IsReadOnly(gate.WithTargets(tool, "/url")) {
		t.Fatal("declaring targets declared read-only")
	}
	for name, wrapped := range map[string]agentkit.Tool{
		"targets first":   gate.WithReadOnly(gate.WithTargets(tool, "/url")),
		"read-only first": gate.WithTargets(gate.WithReadOnly(tool), "/url"),
	} {
		tg, ok := wrapped.(gate.Targeted)
		if !gate.IsReadOnly(wrapped) || !ok || !slices.Equal(tg.TargetArgs(), []string{"/url"}) {
			t.Errorf("%s: read-only %v, targets %v", name, gate.IsReadOnly(wrapped), ok)
		}
		if out, err := wrapped.Call(context.Background(), `{}`); err != nil || out != "ok" {
			t.Errorf("%s: call = %q, %v", name, out, err)
		}
	}
	if _, ok := gate.WithReadOnly(tool).(gate.Targeted); ok {
		t.Error("a read-only tool without targets declares targets")
	}
}
