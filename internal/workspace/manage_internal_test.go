package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/mcp"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/secret"
)

// hasChatRule reports whether the workspace stores a chat rule at node and target.
func hasChatRule(w *Workspace, node, target string) bool {
	for _, r := range w.perms.ChatRules() {
		if r.Node == node && r.Target == target {
			return true
		}
	}
	return false
}

// setRule stores r, failing the test if it cannot.
func setRule(t *testing.T, w *Workspace, r permtree.Rule) {
	t.Helper()
	if err := w.perms.set(r); err != nil {
		t.Fatalf("set %+v: %v", r, err)
	}
}

func chatAllow(node, target string) permtree.Rule {
	return permtree.Rule{Node: node, Target: target, Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner}
}

// Removing a plugin removes its folder, every rule on its tools and its own code's column, and the
// remembered network answer of every host its manifest declares a credential for — and only those.
func TestRemovePlugin_RevokesItsHosts(t *testing.T) {
	dir := t.TempDir()
	writePlugin(t, dir, "gmail", "search", []secret.Binding{{Secret: "account", Host: "gmail.googleapis.com", Header: "Authorization", Prefix: "Bearer "}})
	w := openForReload(t, dir)
	setRule(t, w, chatAllow("builtin/http_read", "gmail.googleapis.com"))
	setRule(t, w, chatAllow("builtin/http_read", "other.example"))
	setRule(t, w, permtree.Rule{Node: "plugin/gmail/search", Holder: permtree.Chat, Cell: permtree.Off, Source: permtree.SourceOwner})
	setRule(t, w, permtree.Rule{Node: "builtin/http_write", Holder: permtree.Extension("gmail"), Cell: permtree.Off, Source: permtree.SourceOwner})

	if err := w.ext.RemovePlugin("gmail"); err != nil {
		t.Fatalf("RemovePlugin: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, extension.Dir, "gmail")); !os.IsNotExist(err) {
		t.Fatalf("the plugin folder survived: %v", err)
	}
	if hasChatRule(w, "builtin/http_read", "gmail.googleapis.com") {
		t.Error("the removed plugin's host answer survived")
	}
	if !hasChatRule(w, "builtin/http_read", "other.example") {
		t.Error("an unrelated answer was revoked")
	}
	if hasChatRule(w, "plugin/gmail/search", "") {
		t.Error("a rule on the removed plugin's tool survived")
	}
	rules, err := readRules(filepath.Join(dir, permissionsFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rules {
		if r.Holder == permtree.Extension("gmail") {
			t.Errorf("the removed plugin's own column survived: %+v", r)
		}
	}
}

// Removing an MCP server drops the rules on its tools and the answer of its host, read from the
// declaration on disk.
func TestRemoveMCPServer_RevokesItsHost(t *testing.T) {
	dir := t.TempDir()
	w := openForReload(t, dir)
	if err := w.ext.AddMCPServer(mcp.Server{Name: "acme", URL: "https://mcp.acme.example/mcp"}); err != nil {
		t.Fatalf("AddMCPServer: %v", err)
	}
	setRule(t, w, chatAllow("builtin/http_read", "mcp.acme.example"))
	setRule(t, w, chatAllow("mcp/acme/deploy", ""))
	setRule(t, w, chatAllow("mcp/acmewhatever/deploy", ""))

	if err := w.ext.RemoveMCPServer("acme"); err != nil {
		t.Fatalf("RemoveMCPServer: %v", err)
	}
	if hasChatRule(w, "builtin/http_read", "mcp.acme.example") {
		t.Error("the removed server's host answer survived")
	}
	if hasChatRule(w, "mcp/acme/deploy", "") {
		t.Error("a rule on the removed server's tool survived")
	}
	if !hasChatRule(w, "mcp/acmewhatever/deploy", "") {
		t.Error("a rule of another server whose name starts the same was dropped")
	}
	if err := w.ext.RemoveMCPServer("acme"); err == nil {
		t.Error("removing a server that is gone succeeded")
	}
}

// Install writes one folder per package and refuses to overwrite one that exists.
func TestInstall_OneFolderNoOverwrite(t *testing.T) {
	dir := t.TempDir()
	w := openForReload(t, dir)
	pkg := extension.Package{Name: "notes", Skill: "---\nname: notes\ndescription: take notes\n---\n\nTake notes.\n"}
	if err := w.ext.Install(pkg); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, extension.Dir, "notes", "SKILL.md")); err != nil {
		t.Fatalf("the skill was not written: %v", err)
	}
	if err := w.ext.Install(pkg); err == nil {
		t.Fatal("a second install over the same folder succeeded")
	}
	skills, err := w.ext.Skills()
	if err != nil || len(skills) != 1 || skills[0].Name != "notes" {
		t.Fatalf("Skills = %+v, %v", skills, err)
	}
	if err := w.ext.SetSkillEnabled("notes", false); err != nil {
		t.Fatalf("SetSkillEnabled: %v", err)
	}
	if body, err := w.ext.SkillBody("notes"); err != nil || body == "" {
		t.Fatalf("SkillBody = %q, %v", body, err)
	}
	if err := w.ext.RemoveSkill("notes"); err != nil {
		t.Fatalf("RemoveSkill: %v", err)
	}
}
