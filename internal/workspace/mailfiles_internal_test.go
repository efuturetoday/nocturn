package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/mail"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/tools"
)

// attachRead is the check a mail's attachment puts to the gate for a workspace file.
var attachRead = gate.Action{Tool: mail.SendTool, Kind: tools.ReadKind, Target: "knowledge/rechnung.pdf"}

// A mail's attachment read from the workspace is decided as file_read is, for the holder sending:
// a chat reads, an agent without file_read does not, one the owner gave file_read does, and an Ask
// on file_read asks without anything to remember. A check without a path is refused.
func TestPolicy_AnAttachmentIsDecidedAsARead(t *testing.T) {
	p := testPerms(t, t.TempDir(), func(b *layerBuilder) { b.subAgent("scout") })
	if got := ruling(t, p, permtree.InChat("c1"), attachRead); got != "allow" {
		t.Errorf("a chat's attachment = %s, want allow (file_read is the chat's)", got)
	}
	agent := permtree.Agent("scout")
	if got := ruling(t, p, agent, attachRead); got != "deny" {
		t.Errorf("an agent without file_read = %s, want deny", got)
	}
	if got := ruling(t, p, permtree.Voice, attachRead); got != "allow" {
		t.Errorf("voice, which has file_read = %s, want allow", got)
	}
	if err := p.set(acceptedRule(workspaceKinds(t), "scout", tools.ReadTool, permtree.SourceOwner)); err != nil {
		t.Fatal(err)
	}
	if got := ruling(t, p, agent, attachRead); got != "allow" {
		t.Errorf("an agent given file_read = %s, want allow", got)
	}
	// The owner turns file_read to Off in a chat: no other tool reads the workspace for it either.
	if _, _, err := p.SetRule(permtree.Chat, permtree.GroupBuiltin+"/"+tools.ReadTool, "", permtree.Off, false); err != nil {
		t.Fatal(err)
	}
	if got := ruling(t, p, permtree.InChat("c1"), attachRead); got != "deny" {
		t.Errorf("a chat whose file_read is off = %s, want deny", got)
	}
	if _, _, err := p.SetRule(permtree.Chat, permtree.GroupBuiltin+"/"+tools.ReadTool, "", permtree.Ask, false); err != nil {
		t.Fatal(err)
	}
	appr := &answerer{recall: gate.RecallAlways}
	if err := check(p, permtree.InChat("c1"), appr, attachRead); err != nil {
		t.Fatal(err)
	}
	if appr.count() != 1 || appr.ceilings[0] != gate.RecallNever {
		t.Errorf("asked %d times with ceilings %v, want once, never remembered", appr.count(), appr.ceilings)
	}
	noPath := attachRead
	noPath.Target = ""
	if got := ruling(t, p, permtree.InChat("c1"), noPath); got != "deny" {
		t.Errorf("a read check without a path = %s, want deny", got)
	}
}

// Saving a mail's attachment is a file write at its path: it asks in a chat, and an agent has none.
func TestPolicy_SavingAnAttachmentIsAWrite(t *testing.T) {
	p := testPerms(t, t.TempDir(), func(b *layerBuilder) { b.subAgent("scout") })
	save := gate.Action{Tool: mail.AttachmentSaveTool, Kind: tools.FileKind, Target: "mail/rechnung.pdf"}
	if got := ruling(t, p, permtree.InChat("c1"), save); got != "ask" {
		t.Errorf("a chat's save = %s, want ask", got)
	}
	if got := ruling(t, p, permtree.Agent("scout"), save); got != "deny" {
		t.Errorf("an agent's save = %s, want deny", got)
	}
	if err := p.set(chatAllow("builtin/"+mail.AttachmentSaveTool, "mail/*")); err != nil {
		t.Fatal(err)
	}
	if got := ruling(t, p, permtree.InChat("c1"), save); got != "allow" {
		t.Errorf("a save under an allowed folder = %s, want allow", got)
	}
	save.Target = "notes/x.md"
	if got := ruling(t, p, permtree.InChat("c1"), save); got != "ask" {
		t.Errorf("a save beside the allowed folder = %s, want ask", got)
	}
}

// filesCtx is the ctx a call of tool by holder h runs with under p, with a person who answers yes:
// taken from inside a real call, so it names the calling tool as every check in it does.
func filesCtx(p *Permissions, h permtree.Holder, tool string) context.Context {
	ctx := gate.With(permtree.WithHolder(context.Background(), h), p, p, &answerer{recall: gate.RecallNever})
	var inside context.Context
	t, err := agentkit.NewTool(tool, "", func(ctx context.Context, _ string) (string, error) {
		inside = ctx
		return "", nil
	})
	if err != nil {
		panic(err)
	}
	if _, err := (agentkit.ToolSet{tool: t}).Call(ctx, tool, "{}"); err != nil && inside == nil {
		// The name check refused the tool for h: its in-call checks are then refused as well, which
		// is what the tests of such a holder look for. Run them on the outer ctx with the tool named.
		return ctx
	}
	return inside
}

// The mount is read through an os.Root: a link inside it that points out is refused by the kernel,
// and the gate decides before anything is read.
func TestMailFiles_ReadStaysInTheMount(t *testing.T) {
	dir := t.TempDir()
	mnt := filepath.Join(dir, "mnt")
	if err := os.MkdirAll(filepath.Join(mnt, "knowledge"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mnt, "knowledge", "rechnung.pdf"), []byte("%PDF-1.4"), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(dir, "secrets.enc")
	if err := os.WriteFile(outside, []byte("vault"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(mnt, "link.enc")); err != nil {
		t.Fatal(err)
	}
	p := testPerms(t, t.TempDir(), func(b *layerBuilder) { b.subAgent("scout") })
	f := mailFiles{mnt: mnt}
	chat := filesCtx(p, permtree.InChat("c1"), mail.SendTool)

	if got, err := f.Read(chat, "knowledge/rechnung.pdf", 100); err != nil || string(got) != "%PDF-1.4" {
		t.Errorf("a mount file: %q, %v", got, err)
	}
	if _, err := f.Read(chat, "link.enc", 100); err == nil {
		t.Error("a link out of the mount was read")
	}
	if _, err := f.Read(chat, "../secrets.enc", 100); err == nil {
		t.Error("a path out of the mount was read")
	}
	if _, err := f.Read(filesCtx(p, permtree.Agent("scout"), mail.SendTool), "knowledge/rechnung.pdf", 100); !errors.Is(err, gate.ErrDenied) {
		t.Errorf("an agent without file_read read the mount: %v", err)
	}
	if got, err := f.Read(chat, "knowledge/rechnung.pdf", 3); err != nil || len(got) != 4 {
		t.Errorf("a read is cut one byte past its limit: %q, %v", got, err)
	}
}

// Saving writes into the mount after the gate passed the path, and never over a file.
func TestMailFiles_SaveIsAGatedWriteThatOverwritesNothing(t *testing.T) {
	mnt := t.TempDir()
	p := testPerms(t, t.TempDir(), func(b *layerBuilder) { b.subAgent("scout") })
	f := mailFiles{mnt: mnt}
	if err := p.set(chatAllow("builtin/"+mail.AttachmentSaveTool, "*")); err != nil {
		t.Fatal(err)
	}
	chat := filesCtx(p, permtree.InChat("c1"), mail.AttachmentSaveTool)
	if err := f.Save(chat, "mail/rechnung.pdf", []byte("%PDF")); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(mnt, "mail", "rechnung.pdf")); string(got) != "%PDF" {
		t.Errorf("saved %q", got)
	}
	if err := f.Save(chat, "mail/rechnung.pdf", []byte("other")); err == nil || !strings.Contains(err.Error(), "exists") {
		t.Errorf("a second save: %v", err)
	}
	if err := f.Save(filesCtx(p, permtree.Agent("scout"), mail.AttachmentSaveTool), "mail/x.pdf", []byte("x")); !errors.Is(err, gate.ErrDenied) {
		t.Errorf("an agent without the tool saved: %v", err)
	}
	if _, err := os.Stat(filepath.Join(mnt, "mail", "x.pdf")); !errors.Is(err, os.ErrNotExist) {
		t.Error("a refused save wrote anyway")
	}
}

// A kept file goes with a mail only when the conversation carries it or the owner approved this very
// call: a ref the model saw elsewhere, or one an approval of another tool covers, does not.
func TestMayAttach_TheConversationOrTheOwner(t *testing.T) {
	w := &Workspace{}
	p := testPerms(t, t.TempDir(), nil)
	ref := strings.Repeat("ab", 32)
	send := filesCtx(p, permtree.InChat("c1"), mail.SendTool)
	if w.mayAttach(send, ref) {
		t.Error("a ref no conversation carries was attached")
	}
	if !w.mayAttach(withOwnerAnswer(send, ownerAnswer{draft: "d1", tool: mail.SendTool}), ref) {
		t.Error("the owner's approved draft could not send what it names")
	}
	other := filesCtx(p, permtree.InChat("c1"), "file_write")
	if w.mayAttach(withOwnerAnswer(other, ownerAnswer{draft: "d1", tool: mail.SendTool}), ref) {
		t.Error("an approval of mail_send covered another tool's call")
	}
}
