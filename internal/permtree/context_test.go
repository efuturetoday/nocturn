package permtree_test

import (
	"context"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/internal/permtree"
)

func TestHolderOnContext(t *testing.T) {
	ctx := context.Background()
	if _, ok := permtree.HolderOf(ctx); ok {
		t.Fatal("a bare ctx has a holder")
	}
	ctx = permtree.WithHolder(ctx, permtree.InChat("c1"))
	if h, ok := permtree.HolderOf(ctx); !ok || h != permtree.InChat("c1") {
		t.Fatalf("HolderOf = %q, %v", h, ok)
	}
	// A sub-agent's work is its own: the later holder replaces the earlier one.
	if h, _ := permtree.HolderOf(permtree.WithHolder(ctx, permtree.Agent("scout"))); h != permtree.Agent("scout") {
		t.Fatalf("HolderOf after a second WithHolder = %q", h)
	}
	if _, ok := permtree.HolderOf(permtree.WithHolder(ctx, "")); ok {
		t.Fatal("an empty holder counts as one")
	}
	if _, ok := permtree.ExtensionOf(ctx); ok {
		t.Fatal("a ctx without an extension has one")
	}
	if e, ok := permtree.ExtensionOf(permtree.WithExtension(ctx, "weather")); !ok || e != permtree.Extension("weather") {
		t.Fatalf("ExtensionOf = %q, %v", e, ok)
	}
}

func TestOffersAgreesWithOffered(t *testing.T) {
	nodes := []permtree.Node{
		{ID: "builtin/http_read", Target: permtree.Host},
		{ID: "builtin/time_now"},
		{ID: "secret/nowhere"},
	}
	rules := []permtree.Rule{
		{Node: "builtin/http_read", Target: "*.example.com", Holder: permtree.Agent("scout"), Cell: permtree.Allow, Source: permtree.SourceOwner},
		{Node: "builtin/time_now", Holder: permtree.Agent("scout"), Cell: permtree.Allow, Source: permtree.MigratedFrom("tools:")},
	}
	tree, err := permtree.New(nodes, rules, nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, h := range []permtree.Holder{permtree.Agent("scout"), permtree.Chat, "bogus"} {
		offered := map[string]bool{}
		for _, n := range tree.Offered(h, now) {
			offered[n.ID] = true
		}
		for _, n := range append(nodes, permtree.Node{ID: "builtin/missing"}) {
			if got := tree.Offers(h, n.ID, now); got != offered[n.ID] {
				t.Errorf("Offers(%s, %s) = %v, Offered says %v", h, n.ID, got, offered[n.ID])
			}
		}
	}
	if !tree.Offers(permtree.Agent("scout"), "builtin/http_read", now) {
		t.Error("a tool with an allowed pattern is not offered")
	}
}

func TestMigratedFromIsAValidSource(t *testing.T) {
	if err := permtree.MigratedFrom("grants.json").Validate(); err != nil {
		t.Fatal(err)
	}
	if err := permtree.MigratedFrom("").Validate(); err == nil {
		t.Fatal("a migration from nothing is a source")
	}
}
