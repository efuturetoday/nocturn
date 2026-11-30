package workspace

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/permtree"
)

// askCounter is a person who answers every ask with yes, remembered as long as they are allowed to,
// and counts the asks and the ceilings they were offered.
type askCounter struct {
	mu       sync.Mutex
	asked    []gate.Action
	ceilings []gate.Recall
}

func (a *askCounter) Ask(_ context.Context, act gate.Action, ceiling gate.Recall, _ []gate.Grant) (bool, gate.Grant, gate.Recall, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.asked = append(a.asked, act)
	a.ceilings = append(a.ceilings, ceiling)
	return true, gate.Grant{Kind: act.Kind, Target: act.Target}, ceiling, nil
}

const remoteDevice = "dev-claude"

func openWithApprover(t *testing.T, dir string, appr gate.Approver) *Workspace {
	t.Helper()
	return openHost(t, dir, Host{LLM: llmStub{}, Approver: appr, Log: slog.New(slog.DiscardHandler),
		RemoteDevices: func() []string { return []string{remoteDevice} }})
}

func openHost(t *testing.T, dir string, h Host) *Workspace {
	t.Helper()
	w, err := Open(h, "test", dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(w.Close)
	return w
}

func expose(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, legacyRemoteFile), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func remoteNames(w *Workspace, device string) string {
	specs, _ := w.RemoteTools(device)
	var names []string
	for _, s := range specs {
		names = append(names, s.Name)
	}
	return strings.Join(names, ",")
}

// A remote device has nothing until the owner exposes something to it.
func TestRemote_NothingExposedByDefault(t *testing.T) {
	w := openWithApprover(t, t.TempDir(), &askCounter{})
	if _, ok := w.RemoteTools(remoteDevice); ok {
		t.Fatal("a remote device has tools nobody exposed")
	}
	if _, err := w.CallRemote(context.Background(), remoteDevice, "time_now", "{}"); !errors.Is(err, ErrNotExposed) {
		t.Fatalf("CallRemote = %v, want ErrNotExposed", err)
	}
}

// mcp-server.json is carried into every paired remote device's column, what it listed and the
// workspace has, as Ask; the file is moved aside, and opening again changes nothing.
func TestRemote_MigratesWhatWasListed(t *testing.T) {
	dir := t.TempDir()
	expose(t, dir, `{"tools": ["time_now", "file_read", "no_such_tool"]}`)
	w := openWithApprover(t, dir, &askCounter{})
	if got := remoteNames(w, remoteDevice); got != "file_read,time_now" {
		t.Fatalf("exposed %s, want file_read and time_now", got)
	}
	if _, ok := w.RemoteTools("another-device"); ok {
		t.Fatal("a device that was not paired at the migration got the listed tools")
	}
	// Not listed, so not callable — and the answer names what is.
	_, err := w.CallRemote(context.Background(), remoteDevice, "file_write", `{"path":"x","content":"y"}`)
	if err == nil || !strings.Contains(err.Error(), "available: file_read, time_now") {
		t.Fatalf("calling an unexposed tool = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, legacyRemoteFile)); !os.IsNotExist(err) {
		t.Fatalf("%s is still there: %v", legacyRemoteFile, err)
	}
	if _, err := os.Stat(filepath.Join(dir, legacyRemoteFile+migratedSuffix)); err != nil {
		t.Fatalf("the old file was not kept aside: %v", err)
	}
	before, err := readRules(filepath.Join(dir, permissionsFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range before {
		if r.Holder == permtree.Remote(remoteDevice) && r.Cell != permtree.Ask {
			t.Fatalf("migrated %+v, want Ask", r)
		}
	}
	w.Close()
	w = openWithApprover(t, dir, &askCounter{})
	after, err := readRules(filepath.Join(dir, permissionsFile))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("a second open changed the tree:\n%+v\n---\n%+v", before, after)
	}
	if got := remoteNames(w, remoteDevice); got != "file_read,time_now" {
		t.Fatalf("after reopening, exposed %s", got)
	}
}

// A process that does not know its devices leaves mcp-server.json for one that does, and exposes
// nothing from it meanwhile.
func TestRemote_MigrationWaitsForTheDevices(t *testing.T) {
	dir := t.TempDir()
	expose(t, dir, `{"tools": ["time_now"]}`)
	w := openHost(t, dir, Host{LLM: llmStub{}, Log: slog.New(slog.DiscardHandler)})
	if _, ok := w.RemoteTools(remoteDevice); ok {
		t.Fatal("tools exposed without a migration")
	}
	if _, err := os.Stat(filepath.Join(dir, legacyRemoteFile)); err != nil {
		t.Fatalf("the file was moved without being carried over: %v", err)
	}
}

// Every call of a remote device asks, and no answer is remembered: an answer never sets Allow in a
// remote device's column.
func TestRemote_AsksEveryTimeAndRemembersNothing(t *testing.T) {
	dir := t.TempDir()
	expose(t, dir, `{"tools": ["time_now"]}`)
	appr := &askCounter{}
	w := openWithApprover(t, dir, appr)
	for i := range 2 {
		if _, err := w.CallRemote(context.Background(), remoteDevice, "time_now", "{}"); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if len(appr.asked) != 2 {
		t.Fatalf("asked %d times, want every call", len(appr.asked))
	}
	for _, c := range appr.ceilings {
		if c != gate.RecallNever {
			t.Fatalf("a remote ask offered recall %v, want never", c)
		}
	}
	rules, err := readRules(filepath.Join(dir, permissionsFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rules {
		if r.Cell == permtree.Allow {
			t.Fatalf("a remote answer stored %+v", r)
		}
	}
}

// A chat's standing Allow does not reach a remote device: it still asks there.
func TestRemote_BorrowsNothingFromTheChat(t *testing.T) {
	dir := t.TempDir()
	expose(t, dir, `{"tools": ["http_read"]}`)
	w := openWithApprover(t, dir, &askCounter{})
	setRule(t, w, chatAllow("builtin/http_read", "*"))
	ctx := permtree.WithHolder(context.Background(), permtree.Remote(remoteDevice))
	got := w.perms.Decide(ctx, gate.Action{Tool: "http_read", Kind: "net", Target: "example.com"})
	if reflect.DeepEqual(got, gate.Allowed()) {
		t.Fatal("a remote device was allowed by the chat's rule")
	}
}

// With nobody to ask, a remote call is refused.
func TestRemote_NoApproverRefuses(t *testing.T) {
	dir := t.TempDir()
	expose(t, dir, `{"tools": ["time_now"]}`)
	w := openWithApprover(t, dir, nil)
	if _, err := w.CallRemote(context.Background(), remoteDevice, "time_now", "{}"); !errors.Is(err, gate.ErrDeniedUnattended) {
		t.Fatalf("CallRemote with no approver = %v, want ErrDeniedUnattended", err)
	}
}

// code_run is exposed only when its node is offered, and then over the exposed tools alone.
func TestRemote_CodeRunOnlyWhenOffered(t *testing.T) {
	dir := t.TempDir()
	expose(t, dir, `{"tools": ["time_now"]}`)
	w := openWithApprover(t, dir, &askCounter{})
	if got := remoteNames(w, remoteDevice); got != "time_now" {
		t.Fatalf("exposed %s, want time_now alone", got)
	}
	setRule(t, w, permtree.Rule{Node: "builtin/code_run", Holder: permtree.Remote(remoteDevice), Cell: permtree.Ask, Source: permtree.SourceOwner})
	if got := remoteNames(w, remoteDevice); got != "code_run,time_now" {
		t.Fatalf("exposed %s, want time_now and code_run", got)
	}
}

// An mcp-server.json that cannot be read exposes nothing and stays where it is.
func TestRemote_BadFileExposesNothing(t *testing.T) {
	dir := t.TempDir()
	expose(t, dir, `{"tools": [`)
	w := openWithApprover(t, dir, &askCounter{})
	if _, ok := w.RemoteTools(remoteDevice); ok {
		t.Fatal("an unparsable mcp-server.json exposed tools")
	}
	if _, err := os.Stat(filepath.Join(dir, legacyRemoteFile)); err != nil {
		t.Fatalf("an unreadable file was moved aside: %v", err)
	}
}
