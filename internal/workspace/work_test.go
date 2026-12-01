package workspace_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/attachment"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/work"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// draftLLM is an agent drafting a file: its task makes it call file_write on notes/v1.txt; a send-back
// ("They ask:") makes it write notes/v2.txt instead; any other owner's answer, and the result of a
// call, it acknowledges by echoing. It records every user message it was sent.
type draftLLM struct {
	mu   sync.Mutex
	seen []string
}

func (l *draftLLM) Next(_ context.Context, conv []agentkit.Message, _ []agentkit.ToolSpec) (agentkit.Step, error) {
	last := conv[len(conv)-1]
	if last.Role == agentkit.RoleTool {
		return agentkit.Step{Answer: "tool said: " + last.Content}, nil
	}
	told, _ := last.Shown()
	l.mu.Lock()
	l.seen = append(l.seen, told)
	l.mu.Unlock()
	switch {
	case strings.Contains(told, "They ask:"):
		return agentkit.Step{ToolCalls: []agentkit.ToolCall{{ID: "c2", Tool: "file_write", Args: `{"path":"notes/v2.txt","content":"short"}`}}}, nil
	case strings.HasPrefix(told, "[work item"):
		return agentkit.Step{Answer: "noted"}, nil
	default:
		return agentkit.Step{ToolCalls: []agentkit.ToolCall{{ID: "c1", Tool: "file_write", Args: `{"path":"notes/v1.txt","content":"a long draft"}`}}}, nil
	}
}

func (l *draftLLM) told() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.seen)
}

// writeParkingAgent declares an agent whose file_write asks (a guarded agent's migrated cell) and
// whose asks park.
func writeParkingAgent(t *testing.T, dir, name string, park bool) {
	t.Helper()
	adir := filepath.Join(dir, "agents", name)
	if err := os.MkdirAll(adir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf("---\nname: %s\nautonomy: guarded\npark: %v\ntools:\n  - file_write\n---\nYou draft.\n", name, park)
	if err := os.WriteFile(filepath.Join(adir, "agent.md"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// parkedDraft fires the agent and waits for the draft it parks.
func parkedDraft(t *testing.T, w *workspace.Workspace, agent string) (work.Item, string) {
	t.Helper()
	run, err := w.FireAgent(t.Context(), agent, agentkit.Input{Context: "draft the note"})
	if err != nil {
		t.Fatal(err)
	}
	var d work.Item
	if !eventually(func() bool {
		for _, it := range w.Work().List() {
			if it.Type == work.TypeDraft && it.Status == work.StatusWaiting && it.ReplacedBy == "" && it.Replaces == "" {
				d = it
				return true
			}
		}
		return false
	}) {
		t.Fatal("no draft was parked")
	}
	return d, run
}

func runSaid(t *testing.T, w *workspace.Workspace, run, want string) {
	t.Helper()
	if !eventually(func() bool {
		msgs, _ := w.Chats().Agent().Transcript(run)
		return slices.ContainsFunc(msgs, func(m agentkit.Message) bool { text, _ := m.Shown(); return strings.Contains(text, want) })
	}) {
		msgs, _ := w.Chats().Agent().Transcript(run)
		t.Fatalf("the run never held %q: %+v", want, msgs)
	}
}

func TestParking_AnAgentsAskBecomesADraftAndTheRunGoesOn(t *testing.T) {
	dir := t.TempDir()
	writeParkingAgent(t, dir, "scribe", true)
	appr := &recordingApprover{approve: true}
	llm := &draftLLM{}
	w := openWSApprover(t, llm, dir, appr)

	d, run := parkedDraft(t, w, "scribe")
	if appr.wasAsked() {
		t.Fatal("a parked ask also waited in the broker")
	}
	c := d.Call
	if c == nil || c.Tool != "file_write" || c.Target != "notes/v1.txt" || c.Holder != "agent:scribe" || c.Run != run ||
		!strings.Contains(c.Args, "a long draft") || len(c.Schema) == 0 {
		t.Fatalf("call = %+v", c)
	}
	if d.Assignee != work.Owner || d.Call.Expires.IsZero() || d.Chat == nil || d.Chat.ID != run || !d.Chat.Run {
		t.Fatalf("draft = %+v", d)
	}
	// The run was not stopped: the call's result says it is parked, and the model answered after it.
	runSaid(t, w, run, "tool said: Not done yet")
	if _, err := os.Stat(filepath.Join(dir, "mnt", "notes", "v1.txt")); err == nil {
		t.Fatal("a parked call ran")
	}
	// Nothing was kept as an ended approval: the draft is the record.
	if n := len(w.InboxLog().List("approval")); n != 0 {
		t.Fatalf("the log kept %d approvals for a parked call", n)
	}

	// Approve as drafted: the call runs under the live tree, the owner's answer standing for the ask.
	got, err := w.AnswerWork(context.Background(), d.ID, work.Answer{Action: work.Approve})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != work.StatusDone || got.Call.Answer != work.Approve || got.Call.Err != "" {
		t.Fatalf("approved = %+v / %+v", got, got.Call)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "mnt", "notes", "v1.txt")); err != nil || string(data) != "a long draft" {
		t.Fatalf("the approved call did not write: %q, %v", data, err)
	}
	runSaid(t, w, run, "approved the call as you drafted it")
	if appr.wasAsked() {
		t.Fatal("the owner's approval asked the broker again")
	}
	if _, err := w.AnswerWork(context.Background(), d.ID, work.Answer{Action: work.Approve}); err == nil {
		t.Fatal("a draft was answered twice")
	}
}

func TestParking_ApproveEditedChecksTheEditedTargets(t *testing.T) {
	dir := t.TempDir()
	writeParkingAgent(t, dir, "scribe", true)
	w := openWSApprover(t, &draftLLM{}, dir, &recordingApprover{approve: true})
	if _, _, err := w.Permissions().SetRule(permtree.Agent("scribe"), "builtin/file_write", "private/*", permtree.Off, false); err != nil {
		t.Fatal(err)
	}

	// An edited target that is Off for the agent does not run, whatever the owner said.
	d, run := parkedDraft(t, w, "scribe")
	got, err := w.AnswerWork(context.Background(), d.ID, work.Answer{Action: work.ApproveEdited, Args: `{"path":"private/x.txt","content":"x"}`})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != work.StatusDropped || got.Call.Err == "" || !got.Call.Edited {
		t.Fatalf("an Off target ran: %+v / %+v", got, got.Call)
	}
	if _, err := os.Stat(filepath.Join(dir, "mnt", "private", "x.txt")); err == nil {
		t.Fatal("the edited call wrote where the tree says off")
	}
	runSaid(t, w, run, "did not run")

	// An edited target under an Ask cell is the owner's answer, once.
	d2, _ := parkedDraft(t, w, "scribe")
	got, err = w.AnswerWork(context.Background(), d2.ID, work.Answer{Action: work.ApproveEdited, Args: `{"path":"notes/edited.txt","content":"mine"}`})
	if err != nil || got.Status != work.StatusDone {
		t.Fatalf("edited = %+v, %v", got, err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "mnt", "notes", "edited.txt")); string(data) != "mine" {
		t.Fatalf("the edited call wrote %q", data)
	}
	if _, err := w.AnswerWork(context.Background(), d2.ID, work.Answer{Action: work.ApproveEdited, Args: "not json"}); err == nil {
		t.Fatal("edited arguments that are not an object were taken")
	}
}

func TestParking_SendBackResumesForANewDraftThatReplacesTheOld(t *testing.T) {
	dir := t.TempDir()
	writeParkingAgent(t, dir, "scribe", true)
	llm := &draftLLM{}
	w := openWSApprover(t, llm, dir, &recordingApprover{})

	d, run := parkedDraft(t, w, "scribe")
	// The mini-chat's message to a waiting draft is the send-back.
	got, err := w.SayWork(context.Background(), d.ID, agentkit.Input{Text: "shorter"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != work.StatusDropped || got.Call.Answer != work.SendBack {
		t.Fatalf("sent back = %+v", got)
	}
	var next work.Item
	if !eventually(func() bool {
		old, _ := w.Work().Get(d.ID)
		if old.ReplacedBy == "" {
			return false
		}
		next, _ = w.Work().Get(old.ReplacedBy)
		return next.ID != ""
	}) {
		t.Fatal("no new draft replaced the one sent back")
	}
	if next.Replaces != d.ID || next.Call.Target != "notes/v2.txt" || next.Status != work.StatusWaiting {
		t.Fatalf("new draft = %+v / %+v", next, next.Call)
	}
	if !slices.ContainsFunc(llm.told(), func(s string) bool { return strings.Contains(s, "The owner did not send this. They ask: shorter") }) {
		t.Fatalf("the run was told %q", llm.told())
	}

	// Reject: nothing runs and the run hears why.
	got, err = w.AnswerWork(context.Background(), next.ID, work.Answer{Action: work.Reject, Reason: "not now"})
	if err != nil || got.Status != work.StatusDropped {
		t.Fatalf("rejected = %+v, %v", got, err)
	}
	runSaid(t, w, run, "Refused by the owner: not now")
}

// funcLLM answers every step with its function of the conversation.
type funcLLM func(conv []agentkit.Message) agentkit.Step

func (f funcLLM) Next(_ context.Context, conv []agentkit.Message, _ []agentkit.ToolSpec) (agentkit.Step, error) {
	return f(conv), nil
}

// fetchLLM is an agent fetching one URL: its task makes it call http_read on url; it acknowledges
// the owner's answers and the call's result.
type fetchLLM struct{ url string }

func (l fetchLLM) Next(_ context.Context, conv []agentkit.Message, _ []agentkit.ToolSpec) (agentkit.Step, error) {
	last := conv[len(conv)-1]
	if told, _ := last.Shown(); last.Role == agentkit.RoleTool || strings.HasPrefix(told, "[work item") {
		return agentkit.Step{Answer: "noted"}, nil
	}
	return agentkit.Step{ToolCalls: []agentkit.ToolCall{{ID: "c1", Tool: "http_read", Args: fmt.Sprintf(`{"url":%q}`, l.url)}}}, nil
}

// The owner's approval answers what the draft showed them and nothing else: an approved fetch that
// is redirected to another host does not go there on it. The call parks again, as a new draft that
// shows both hosts and replaces the first; approving that one runs it.
func TestParking_ARedirectIsNotCoveredByTheApproval(t *testing.T) {
	var reached atomic.Bool
	there := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached.Store(true)
		_, _ = io.WriteString(w, "the other host")
	}))
	t.Cleanup(there.Close)
	thereURL := strings.Replace(there.URL, "127.0.0.1", "localhost", 1)
	here := httptest.NewServer(http.RedirectHandler(thereURL, http.StatusFound))
	t.Cleanup(here.Close)
	hereHost := strings.TrimPrefix(here.URL, "http://")
	thereHost := strings.TrimPrefix(thereURL, "http://")

	dir := t.TempDir()
	adir := filepath.Join(dir, "agents", "fetcher")
	if err := os.MkdirAll(adir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(adir, "agent.md"), []byte("---\nname: fetcher\nautonomy: guarded\npark: true\ntools:\n  - http_read\n---\nYou fetch.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	appr := &recordingApprover{approve: true}
	w := openWSApprover(t, fetchLLM{url: here.URL}, dir, appr)

	d, run := parkedDraft(t, w, "fetcher")
	if !slices.Equal(d.Call.Asks, []work.Ask{{Kind: "net", Target: hereHost}}) {
		t.Fatalf("asks = %+v", d.Call.Asks)
	}
	got, err := w.AnswerWork(context.Background(), d.ID, work.Answer{Action: work.Approve})
	if err != nil {
		t.Fatal(err)
	}
	if reached.Load() {
		t.Fatal("the approval of one host took the call to another")
	}
	if got.Status != work.StatusDropped || got.ReplacedBy == "" {
		t.Fatalf("approved = %+v / %+v", got, got.Call)
	}
	next, ok := w.Work().Get(got.ReplacedBy)
	if !ok || next.Replaces != d.ID || !next.AwaitsAnswer() ||
		!slices.Equal(next.Call.Asks, []work.Ask{{Kind: "net", Target: hereHost}, {Kind: "net", Target: thereHost}}) {
		t.Fatalf("parked again = %+v / %+v", next, next.Call)
	}
	runSaid(t, w, run, "parked for them again as work item "+next.ID)
	if appr.wasAsked() {
		t.Fatal("the redirect waited in the broker instead of parking")
	}

	got, err = w.AnswerWork(context.Background(), next.ID, work.Answer{Action: work.Approve})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != work.StatusDone || !reached.Load() || !strings.Contains(got.Call.Result, "the other host") {
		t.Fatalf("approved again = %+v / %+v", got, got.Call)
	}
}

// Approving a call that checks two targets answers both when the draft showed both: a move's source
// and destination are read from its arguments as the gate reads them.
func TestParking_TheDraftShowsEveryTargetOfTheCall(t *testing.T) {
	dir := t.TempDir()
	adir := filepath.Join(dir, "agents", "mover")
	if err := os.MkdirAll(adir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(adir, "agent.md"), []byte("---\nname: mover\nautonomy: guarded\npark: true\ntools:\n  - file_move\n---\nYou tidy.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "mnt", "inbox"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mnt", "inbox", "a.txt"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	llm := funcLLM(func(conv []agentkit.Message) agentkit.Step {
		last := conv[len(conv)-1]
		if told, _ := last.Shown(); last.Role == agentkit.RoleTool || strings.HasPrefix(told, "[work item") {
			return agentkit.Step{Answer: "noted"}
		}
		return agentkit.Step{ToolCalls: []agentkit.ToolCall{{ID: "c1", Tool: "file_move", Args: `{"from":"inbox/a.txt","to":"archive/a.txt"}`}}}
	})
	w := openWSApprover(t, llm, dir, &recordingApprover{})

	d, _ := parkedDraft(t, w, "mover")
	// The destination is checked first, so it is what parked the call; the source comes from the
	// arguments.
	if !slices.Equal(d.Call.Asks, []work.Ask{{Kind: "file", Target: "archive/a.txt"}, {Kind: "file", Target: "inbox/a.txt"}}) ||
		d.Title != "file_move · archive/a.txt · inbox/a.txt" {
		t.Fatalf("draft = %q / %+v", d.Title, d.Call.Asks)
	}
	got, err := w.AnswerWork(context.Background(), d.ID, work.Answer{Action: work.Approve})
	if err != nil || got.Status != work.StatusDone {
		t.Fatalf("approved = %+v / %+v, %v", got, got.Call, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "mnt", "archive", "a.txt")); err != nil {
		t.Fatal(err)
	}
}

// A draft past its time is refused when the answer comes late (after downtime, before its timer
// fired), and its run is told it was dropped, as a refused one is.
func TestParking_AnExpiredDraftTellsItsRun(t *testing.T) {
	dir := t.TempDir()
	writeParkingAgent(t, dir, "scribe", true)
	w := openWSApprover(t, &draftLLM{}, dir, &recordingApprover{approve: true})
	d, run := parkedDraft(t, w, "scribe")
	if _, err := w.Work().Update(d.ID, "", func(it *work.Item) error { it.Call.Expires = time.Now().Add(-time.Minute); return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := w.AnswerWork(context.Background(), d.ID, work.Answer{Action: work.Approve}); !errors.Is(err, work.ErrExpired) {
		t.Fatalf("a late answer = %v, want ErrExpired", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "mnt", "notes", "v1.txt")); err == nil {
		t.Fatal("an expired draft ran")
	}
	runSaid(t, w, run, "Nobody answered it in time")
}

// A draft whose answer was under way when the daemon stopped is dropped on the next open and its run
// told that the call may have run; it never waits again for a second answer.
func TestParking_ADraftInterruptedWhileAnsweredIsSettledOnOpen(t *testing.T) {
	dir := t.TempDir()
	writeParkingAgent(t, dir, "scribe", true)
	w := openWSApprover(t, &draftLLM{}, dir, &recordingApprover{approve: true})
	d, run := parkedDraft(t, w, "scribe")
	// What a crash between the claim and the result leaves on disk.
	if _, err := w.Work().Update(d.ID, work.Owner, func(it *work.Item) error {
		it.Status, it.Call.Answer = work.StatusInProgress, work.Approve
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	w.Close()

	again := openWSApprover(t, &draftLLM{}, dir, &recordingApprover{approve: true})
	got, _ := again.Work().Get(d.ID)
	if got.Status != work.StatusDropped || got.Call.Err != work.Interrupted {
		t.Fatalf("after the restart = %+v / %+v", got, got.Call)
	}
	runSaid(t, again, run, "it may or may not have run")
}

// An agent run by hand, and every chat, waits for its answer as before: only what parks parks.
func TestParking_AManualAgentWaitsInMemory(t *testing.T) {
	dir := t.TempDir()
	writeGuardedAgent(t, dir, "handy", []string{"file_write"})
	appr := &recordingApprover{approve: false}
	w := openWSApprover(t, &draftLLM{}, dir, appr)
	if _, err := w.FireAgent(t.Context(), "handy", agentkit.Input{Context: "draft"}); err != nil {
		t.Fatal(err)
	}
	if !eventually(appr.wasAsked) {
		t.Fatal("a manual agent's ask did not reach the approver")
	}
	if len(w.Work().List()) != 0 {
		t.Fatal("a manual agent's ask was parked")
	}
}

// photoLLM is the chat assistant asked to remember an appointment: it files a work item with the
// photo the owner sent, by its ref, and the details of the conversation.
type photoLLM struct{}

func (photoLLM) Next(_ context.Context, conv []agentkit.Message, _ []agentkit.ToolSpec) (agentkit.Step, error) {
	last := conv[len(conv)-1]
	if last.Role == agentkit.RoleTool {
		return agentkit.Step{Answer: "filed: " + last.Content}, nil
	}
	if len(last.Images) == 0 {
		return agentkit.Step{Answer: "ok"}, nil
	}
	args, _ := json.Marshal(map[string]any{
		"title":       "Dentist Dr. Weber, 4 Dec 09:30",
		"body":        "Appointment at Dr. Weber's practice. Bring the referral letter (photo attached).",
		"place":       "Hauptstr. 3",
		"remind_at":   "2099-12-04T08:00",
		"attachments": []string{last.Images[0].Ref},
	})
	return agentkit.Step{ToolCalls: []agentkit.ToolCall{{ID: "w1", Tool: work.ToolCreate, Args: string(args)}}}, nil
}

func openWithAttachments(t *testing.T, llm agentkit.LLM, dir string) *workspace.Workspace {
	t.Helper()
	h := workspace.Host{
		LLM: llm, Log: slog.New(slog.DiscardHandler),
		Attachments: attachment.Limits{MaxBytes: 1 << 20, MaxAudioBytes: 1 << 20, MaxFileBytes: 1 << 20, PerMessage: 4},
	}
	w, err := workspace.Open(h, "test", dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Close)
	return w
}

var jpeg = append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{1}, 64)...)

func TestWorkCreate_FromAChatCarriesThePhotoTheLinkAndTheBody(t *testing.T) {
	w := openWithAttachments(t, photoLLM{}, t.TempDir())
	info, err := w.Attachments().Put(bytes.NewReader(jpeg))
	if err != nil {
		t.Fatal(err)
	}
	img, err := w.Attachments().Use(info.Ref)
	if err != nil {
		t.Fatal(err)
	}
	w.Chats().User().Submit("c0ffee01", agentkit.Input{Text: "Dentist on the 4th at 9:30, Dr. Weber, Hauptstr. 3 — remind me, and keep the letter", Images: []agentkit.Image{img}})

	var it work.Item
	if !eventually(func() bool {
		items := w.Work().List()
		if len(items) == 0 {
			return false
		}
		it = items[0]
		return true
	}) {
		msgs, _ := w.Chats().User().Transcript("c0ffee01")
		t.Fatalf("no item was made: %+v", msgs)
	}
	if len(it.Attachments) != 1 || it.Attachments[0].Ref != info.Ref || it.Attachments[0].MIME != "image/jpeg" {
		t.Fatalf("attachments = %+v", it.Attachments)
	}
	if it.Link == nil || it.Link.ID != "c0ffee01" || it.Link.Run || it.Link.Upto < 1 {
		t.Fatalf("link = %+v", it.Link)
	}
	if !strings.Contains(it.Body, "referral letter") || it.Place != "Hauptstr. 3" || it.When().IsZero() || it.By != "chat:c0ffee01" {
		t.Fatalf("item = %+v", it)
	}
	// The item holds its photo: deleting the chat does not take it away.
	if err := w.Chats().User().Delete("c0ffee01"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Attachments().Load(context.Background(), info.Ref); err != nil {
		t.Fatalf("the item's photo went with its chat: %v", err)
	}
}

// echoLLM answers with the first user message it was sent and how many images that carried.
type echoLLM struct{}

func (echoLLM) Next(_ context.Context, conv []agentkit.Message, _ []agentkit.ToolSpec) (agentkit.Step, error) {
	for _, m := range conv {
		if m.Role == agentkit.RoleUser {
			text, _ := m.Shown()
			return agentkit.Step{Answer: fmt.Sprintf("images=%d %s", len(m.Images), text)}, nil
		}
	}
	return agentkit.Step{Answer: "?"}, nil
}

func TestSayWork_APoppedItemsMiniChatHasTheItemAsContext(t *testing.T) {
	w := openWithAttachments(t, echoLLM{}, t.TempDir())
	info, err := w.Attachments().Put(bytes.NewReader(jpeg))
	if err != nil {
		t.Fatal(err)
	}
	it, err := w.Work().Create(work.Item{
		Title: "Dentist Dr. Weber", Type: work.TypeTask, Status: work.StatusOpen, Assignee: work.Owner, Place: "Hauptstr. 3",
		Body: "Bring the referral letter.", Attachments: []work.Attachment{{Ref: info.Ref, MIME: "image/jpeg"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := w.SayWork(context.Background(), it.ID, agentkit.Input{Text: "what do I need to bring?"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Chat == nil || got.Chat.Run {
		t.Fatalf("chat = %+v", got.Chat)
	}
	if !eventually(func() bool {
		msgs, _ := w.Chats().User().Transcript(got.Chat.ID)
		return len(msgs) >= 2
	}) {
		t.Fatal("the mini-chat's turn did not land")
	}
	msgs, _ := w.Chats().User().Transcript(got.Chat.ID)
	answer := msgs[len(msgs)-1].Content
	for _, want := range []string{"images=1", "<work-item", "Dentist Dr. Weber", "Place: Hauptstr. 3", "Bring the referral letter.", "what do I need to bring?"} {
		if !strings.Contains(answer, want) {
			t.Errorf("the model was not sent %q: %s", want, answer)
		}
	}
	// The owner's words are kept as they said them; the item rides beside them, named by its title.
	own := msgs[0]
	if own.Content != "what do I need to bring?" || !strings.HasPrefix(own.Context, "<work-item") || own.ContextLabel != "About · Dentist Dr. Weber" {
		t.Errorf("the owner's message = %q, context %q, label %q; want their words alone and the item apart", own.Content, own.Context, own.ContextLabel)
	}
	// The next message goes on in the same conversation.
	again, err := w.SayWork(context.Background(), it.ID, agentkit.Input{Text: "and when?"})
	if err != nil || again.Chat.ID != got.Chat.ID {
		t.Fatalf("second message = %+v, %v", again.Chat, err)
	}
}

func TestSayWork_AnAgentsItemStartsItsRunWithTheItemApartFromTheWords(t *testing.T) {
	dir := t.TempDir()
	writeAgent(t, dir, "cook", nil)
	w := openWithAttachments(t, echoLLM{}, dir)
	it, err := w.Work().Create(work.Item{Title: "Shakshuka", Type: work.TypeTask, Status: work.StatusOpen, Assignee: "agent:cook"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := w.SayWork(context.Background(), it.ID, agentkit.Input{Text: "for four, please"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Chat == nil || !got.Chat.Run {
		t.Fatalf("chat = %+v, want a run of the agent", got.Chat)
	}
	var msgs []agentkit.Message
	if !eventually(func() bool {
		msgs, _ = w.Chats().Agent().Transcript(got.Chat.ID)
		return len(msgs) >= 2
	}) {
		t.Fatal("the run's turn did not land")
	}
	task := msgs[0]
	if task.Content != "for four, please" || !strings.Contains(task.Context, "# Shakshuka") || task.ContextLabel != "About · Shakshuka" {
		t.Errorf("the run's task = %q, context %q, label %q; want the words alone and the item apart", task.Content, task.Context, task.ContextLabel)
	}
	if answer := msgs[len(msgs)-1].Content; !strings.Contains(answer, "<work-item") || !strings.HasSuffix(answer, "\n\nfor four, please") {
		t.Errorf("the model was sent %q, want the item, a blank line, then the words", answer)
	}
}
