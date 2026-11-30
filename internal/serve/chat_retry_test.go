package serve

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/chat"
	"github.com/efuturetoday/nocturn/internal/work"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// brokenLLM fails every turn until fixed, then answers. Per call it keeps the model the turn asked
// for, how many owner messages it was sent and the images it was shown.
type brokenLLM struct {
	mu     sync.Mutex
	fixed  bool
	models []string
	users  []int
	images [][]string
}

func (l *brokenLLM) Next(ctx context.Context, conv []agentkit.Message, _ []agentkit.ToolSpec) (agentkit.Step, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	users := 0
	var images []string
	for _, m := range conv {
		if m.Role == agentkit.RoleUser {
			users++
		}
		_, shown := m.Shown()
		for _, img := range shown {
			images = append(images, img.Ref)
		}
	}
	l.models = append(l.models, agentkit.ModelFrom(ctx))
	l.users = append(l.users, users)
	l.images = append(l.images, images)
	if !l.fixed {
		return agentkit.Step{}, errors.New("openai: HTTP 404: model not found")
	}
	return agentkit.Step{Answer: "a cat"}, nil
}

func (l *brokenLLM) fix() {
	l.mu.Lock()
	l.fixed = true
	l.mu.Unlock()
}

// A last turn is retried on the wire (failed) or regenerated (good): refused while the chat's model cannot take its message,
// then, the model fixed with chat.configure, run once more on the same message and its picture —
// every device told with chat.retried before the turn streams, the owner's message kept once in the
// transcript and in what the model is sent.
func TestChatRetry_RunsTheFailedTurnOnceOnTheChatsModel(t *testing.T) {
	llm := &brokenLLM{}
	spaces, store := mediaWorkspace(t, llm)
	ref := keepImage(t, store, testPNG)
	c := connWith(spaces)
	devices, err := auth.New(t.TempDir() + "/devices.json")
	if err != nil {
		t.Fatal(err)
	}
	c.devices, c.can = devices, capabilitiesOf(auth.ClassApp)
	c.hub.add(c)
	w, _ := spaces.Get(workspace.DefaultWorkspace)
	attach(context.Background(), c.hub, w, nil, devices)
	id := chat.NewID()
	retry := map[string]any{"cmd": "chat.retry", "ws": "main", "kind": "user", "id": id}

	c.run(t, map[string]any{"cmd": "chat.submit", "ws": "main", "kind": "user", "id": id, "text": "what is it?", "images": []string{ref}, "model": "vision"})
	if end := next[ChatTurnEnd](t, c); end.ChatID != id || end.Err == "" {
		t.Fatalf("turn end = %+v, want the failure", end)
	}

	// The chat itself runs on the default model, which sees no pictures: nothing is dropped.
	c.run(t, retry)
	recvError(t, c, "chat.retry")
	c.run(t, map[string]any{"cmd": "chat.configure", "ws": "main", "kind": "user", "id": id, "model": "vision"})
	next[ChatConfigured](t, c)
	drain(c)

	llm.fix()
	c.run(t, retry)
	var order []string
	for len(order) == 0 || order[len(order)-1] != "chat.turnEnd" {
		switch m := recv(t, c).(type) {
		case ChatRetried:
			if m.ChatID != id {
				t.Fatalf("retried = %+v", m)
			}
			order = append(order, m.Type)
		case ChatTurnStart:
			order = append(order, m.Type)
		case ChatTurnEnd:
			if m.Err != "" {
				t.Fatalf("retried turn failed: %s", m.Err)
			}
			order = append(order, m.Type)
		case ErrorEvent:
			t.Fatalf("retry refused: %s", m.Text)
		}
	}
	if len(order) != 3 || order[0] != "chat.retried" || order[1] != "chat.turnStart" {
		t.Errorf("order = %v, want chat.retried before the turn starts", order)
	}

	llm.mu.Lock()
	last := len(llm.models) - 1
	model, users, images := llm.models[last], llm.users[last], llm.images[last]
	llm.mu.Unlock()
	if model != "vision" || users != 1 || len(images) != 1 || images[0] != ref {
		t.Errorf("retried turn asked %q with %d owner messages and images %v, want vision, one, the picture", model, users, images)
	}
	if !eventually(func() bool {
		msgs, _ := w.Chats().User().Transcript(id)
		return len(msgs) == 2 && msgs[0].Content == "what is it?" && len(msgs[0].Images) == 1 && msgs[1].Content == "a cat"
	}) {
		msgs, _ := w.Chats().User().Transcript(id)
		t.Fatalf("transcript = %+v, want the message once and the answer", msgs)
	}
	if !eventually(func() bool { l, _ := w.Chats().User().List(); return len(l) == 1 && l[0].Err == "" && l[0].Turns == 1 }) {
		l, _ := w.Chats().User().List()
		t.Errorf("list = %+v, want no error and one turn", l)
	}

	// A turn that went well is run again the same way: the answer is regenerated on the same message.
	drain(c)
	c.run(t, retry)
	if m := next[ChatRetried](t, c); m.ChatID != id {
		t.Fatalf("retried = %+v", m)
	}
	if end := next[ChatTurnEnd](t, c); end.Err != "" {
		t.Fatalf("regenerated turn failed: %s", end.Err)
	}
	if !eventually(func() bool {
		msgs, _ := w.Chats().User().Transcript(id)
		return len(msgs) == 2 && msgs[0].Content == "what is it?" && msgs[1].Content == "a cat"
	}) {
		msgs, _ := w.Chats().User().Transcript(id)
		t.Fatalf("transcript = %+v, want the message once and the answer once", msgs)
	}
}

// A retried message about a work item keeps the item as its context, apart from the owner's words.
func TestChatRetry_KeepsTheMessagesContext(t *testing.T) {
	llm := &brokenLLM{}
	spaces, _ := mediaWorkspace(t, llm)
	c := connWith(spaces)
	devices, err := auth.New(t.TempDir() + "/devices.json")
	if err != nil {
		t.Fatal(err)
	}
	c.devices, c.can = devices, capabilitiesOf(auth.ClassApp)
	w, _ := spaces.Get(workspace.DefaultWorkspace)
	it, err := w.Work().Create(work.Item{Title: "Shakshuka", Type: work.TypeTask, Status: work.StatusOpen, Assignee: work.Owner})
	if err != nil {
		t.Fatal(err)
	}
	it, err = w.SayWork(context.Background(), it.ID, agentkit.Input{Text: "for four?"})
	if err != nil {
		t.Fatal(err)
	}
	id := it.Chat.ID
	if !eventually(func() bool { l, _ := w.Chats().User().List(); return len(l) == 1 && l[0].Err != "" }) {
		t.Fatal("the first turn did not fail")
	}
	llm.fix()
	c.run(t, map[string]any{"cmd": "chat.retry", "ws": "main", "kind": "user", "id": id})
	if !eventually(func() bool {
		msgs, _ := w.Chats().User().Transcript(id)
		return len(msgs) == 2 && msgs[1].Content == "a cat"
	}) {
		t.Fatal("the retried turn did not land")
	}
	msgs, _ := w.Chats().User().Transcript(id)
	if own := msgs[0]; own.Content != "for four?" || !strings.Contains(own.Context, "# Shakshuka") || own.ContextLabel != "About · Shakshuka" {
		t.Errorf("retried message = %q, context %q, label %q; want the words and the item apart", own.Content, own.Context, own.ContextLabel)
	}
}

func TestChatRetry_Refusals(t *testing.T) {
	c := connWith(openWorkspace(t))
	for _, tc := range []struct {
		name, frame, want string
	}{
		{"bad json", `{nope`, "bad chat.retry"},
		{"no kind", `{"cmd":"chat.retry","ws":"main","id":"deadbeef"}`, "invalid kind"},
		{"bad id", `{"cmd":"chat.retry","ws":"main","kind":"user","id":"../x"}`, "bad chat id"},
		{"unknown workspace", `{"cmd":"chat.retry","ws":"ghost","kind":"user","id":"deadbeef"}`, "unknown workspace"},
		{"unknown chat", `{"cmd":"chat.retry","ws":"main","kind":"user","id":"deadbeef"}`, "no turn"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c.chat(context.Background(), "chat.retry", []byte(tc.frame))
			recvError(t, c, tc.want)
		})
	}
}
