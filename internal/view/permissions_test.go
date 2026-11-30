package view_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/view"
)

func TestPermissionColumns(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	nodes := []permtree.Node{
		{ID: "builtin/file_read"},
		{ID: "builtin/file_write", Target: permtree.Path},
		{ID: "mcp/s/deploy"},
	}
	rules := []permtree.Rule{
		{Node: "builtin/file_write", Target: "notes/*", Holder: permtree.Agent("a"), Cell: permtree.Allow, Source: permtree.SourceOwner},
		{Node: "mcp/s", Holder: permtree.Agent("a"), Cell: permtree.Ask, Source: permtree.SourceOwner},
		{Node: "builtin/file_read", Holder: permtree.Chat, Cell: permtree.Ask, Locked: true, Source: permtree.SourceOwner},
		{Node: "builtin/file_read", Holder: permtree.InChat("c1"), Cell: permtree.Allow, Until: now.Add(time.Hour), Source: permtree.AnsweredIn("c1")},
	}
	tree, err := permtree.New(nodes, rules, nil)
	if err != nil {
		t.Fatal(err)
	}
	v := tree.View([]permtree.Holder{permtree.Chat, permtree.Agent("a")}, now)

	cols := view.PermissionColumns(v, false)
	chat, ag := cols[0], cols[1]
	if len(chat.Rows) != 1 || chat.Rows[0].Node != "builtin/file_read" || chat.Rows[0].Cell != "ask" {
		t.Fatalf("chat rows = %+v", chat.Rows)
	}
	for _, want := range []string{"set by owner", "timed until", "in chat c1", "locked"} {
		if !strings.Contains(chat.Rows[0].Where, want) {
			t.Errorf("chat where %q lacks %q", chat.Rows[0].Where, want)
		}
	}
	var got []string
	for _, r := range ag.Rows {
		got = append(got, r.Node+"|"+r.Target+"|"+r.Cell+"|"+r.Where)
	}
	want := []string{
		"builtin/file_write|notes/*|allow|set by owner",
		"mcp/s|" + "|ask|set by owner", // the group the owner put a rule on
		"mcp/s/deploy||ask|inherited from mcp/s",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("agent rows:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if all := view.PermissionColumns(v, true)[1]; len(all.Rows) <= len(ag.Rows) || all.Off == 0 {
		t.Errorf("all = %+v", all)
	}
}

// The tree's wire names each column's kind from permtree's register, and every kind there is one the
// generated union (and so the app's registry) has: a kind added in permtree and not here fails.
func TestPermissionTreeOf_SendsEachHoldersKind(t *testing.T) {
	declared := []view.HolderKind{
		view.HolderKindChat, view.HolderKindVoice, view.HolderKindAgent, view.HolderKindRemote,
		view.HolderKindExtension, view.HolderKindWidget, view.HolderKindWatch,
	}
	for _, k := range permtree.HolderKinds() {
		if !slices.Contains(declared, view.HolderKind(k)) {
			t.Errorf("permtree's holder kind %q has no view.HolderKind", k)
		}
	}
	tree, err := permtree.New([]permtree.Node{{ID: "builtin/notify"}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	holders := []permtree.Holder{permtree.Chat, permtree.Agent("backup"), permtree.Widget("fuel-prices/cheapest"), permtree.Watch("parcel"), permtree.Extension("weather")}
	got := view.PermissionTreeOf(tree.View(holders, time.Now())).Holders
	want := []view.PermissionHolder{
		{ID: "chat", Kind: view.HolderKindChat},
		{ID: "agent:backup", Kind: view.HolderKindAgent},
		{ID: "widget:fuel-prices/cheapest", Kind: view.HolderKindWidget},
		{ID: "watch:parcel", Kind: view.HolderKindWatch},
		{ID: "ext:weather", Kind: view.HolderKindExtension},
	}
	if !slices.Equal(got, want) {
		t.Errorf("holders = %+v, want %+v", got, want)
	}
}
