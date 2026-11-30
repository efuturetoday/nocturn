package serve

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/chat"
	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// eventually polls cond until it holds or a second has passed.
func eventually(cond func() bool) bool {
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if cond() {
			return true
		}
	}
	return cond()
}

// drain discards what a connection has been sent so far.
func drain(c *conn) {
	for {
		select {
		case <-c.control:
		default:
			return
		}
	}
}

// next takes the next message of type T off the connection, skipping others (activity broadcasts
// interleave with what a test is waiting for).
func next[T any](t *testing.T, c *conn) T {
	t.Helper()
	for range 50 {
		if m, ok := recv(t, c).(T); ok {
			return m
		}
	}
	t.Fatalf("no %T arrived", *new(T))
	panic("unreachable")
}

// A chat is renamed by the person, and every device's list takes the name from the activity broadcast.
func TestChatRename_NamesTheChatForEveryDevice(t *testing.T) {
	c := owner(t)
	ws, _ := c.workspace(context.Background(), "main")
	id := chat.NewID()
	ws.Chats().User().Submit(id, agentkit.Input{Text: "plan the week"})
	if !eventually(func() bool { m, _ := ws.Chats().User().List(); return len(m) == 1 && m[0].Turns == 1 }) {
		t.Fatal("the chat never finished its turn")
	}
	ws.Chats().OnUpdate(func(m chat.Meta) { c.trySend(chatActivity("main", m)) })
	drain(c)

	c.run(t, map[string]any{"cmd": "chat.rename", "ws": "main", "kind": "user", "id": id, "name": "  Week plan "})
	act := next[ChatActivity](t, c)
	if act.Chat.ID != id || act.Chat.Name != "Week plan" {
		t.Errorf("activity = %+v, want the trimmed name on the chat", act.Chat)
	}

	for _, name := range []string{"", "two\nlines"} {
		c.run(t, map[string]any{"cmd": "chat.rename", "ws": "main", "kind": "user", "id": id, "name": name})
		recvError(t, c, "name")
	}
}

// chat.delete removes the transcript and tells every device; one that is not there is not an error.
func TestChatDelete_RemovesAndBroadcasts(t *testing.T) {
	c := owner(t)
	ws, _ := c.workspace(context.Background(), "main")
	id := chat.NewID()
	ws.Chats().User().Submit(id, agentkit.Input{Text: "to be removed"})
	if !eventually(func() bool { m, _ := ws.Chats().User().List(); return len(m) == 1 && m[0].Turns == 1 }) {
		t.Fatal("the chat never finished its turn")
	}
	drain(c)
	for range 2 {
		c.run(t, map[string]any{"cmd": "chat.delete", "ws": "main", "kind": "user", "id": id})
		del := next[ChatDeleted](t, c)
		if del.Type != "chat.deleted" || del.Ws != "main" || del.Kind != "user" || del.ID != id {
			t.Fatalf("broadcast = %+v", del)
		}
	}
	if m, _ := ws.Chats().User().List(); len(m) != 0 {
		t.Errorf("chats left: %+v", m)
	}
}

func TestChatManage_Refusals(t *testing.T) {
	for _, cmd := range []string{"chat.rename", "chat.delete"} {
		t.Run(cmd, func(t *testing.T) {
			c := owner(t)
			good := map[string]any{"cmd": cmd, "ws": "main", "kind": "user", "id": chat.NewID(), "name": "x"}
			with := func(k string, v any) map[string]any {
				m := maps.Clone(good)
				m[k] = v
				return m
			}
			c.can = capabilitiesOf(auth.ClassAppliance)
			c.run(t, good)
			recvError(t, c, "may not")
			c.can = capabilitiesOf(auth.ClassApp)
			c.run(t, with("kind", ""))
			recvError(t, c, "kind")
			c.run(t, with("id", "../../etc"))
			recvError(t, c, "bad chat id")
			c.run(t, with("ws", "ghost"))
			recvError(t, c, "unknown workspace")
			c.chat(context.Background(), cmd, []byte(`{nope`))
			recvError(t, c, "bad "+cmd)
		})
	}
}

// helperAgent is a registry whose workspace declares an agent "helper" on a schedule, over the LLM.
func helperAgent(t *testing.T, llm agentkit.LLM, when string) *conn {
	t.Helper()
	root := t.TempDir()
	reg, err := workspace.NewRegistry(workspace.Host{LLM: llm, Log: discardLog()}, root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.Close)
	// Declared after the workspace was first opened, so what it asks for is a request and not carried
	// into the tree by the first open.
	dir := filepath.Join(root, "main", "agents", "helper")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	md := "---\nname: helper\ndescription: does things\nwhen: " + when + "\ntools:\n  - time_now\n  - dns_resolve\n---\nYou help.\n"
	if err := os.WriteFile(filepath.Join(dir, "agent.md"), []byte(md), 0o600); err != nil {
		t.Fatal(err)
	}
	w, _ := reg.Get("main")
	if err := w.Reload(); err != nil {
		t.Fatal(err)
	}
	c := connWith(reg)
	devices, err := auth.New(t.TempDir() + "/devices.json")
	if err != nil {
		t.Fatal(err)
	}
	c.devices, c.can = devices, capabilitiesOf(auth.ClassApp)
	c.hub.add(c)
	composeInbox(w, nil, devices)
	return c
}

func agentRow(t *testing.T, c *conn) view.Agent {
	t.Helper()
	c.run(t, map[string]any{"cmd": "agent.list", "ws": "main"})
	l := next[AgentList](t, c)
	for _, a := range l.Agents {
		if a.Name == "helper" {
			return a
		}
	}
	t.Fatalf("no agent helper in %+v", l.Agents)
	return view.Agent{}
}

// blocking is an LLM whose turns last until released, and end in the cancellation when stopped.
type blocking struct{ release chan struct{} }

func (b blocking) Next(ctx context.Context, _ []agentkit.Message, _ []agentkit.ToolSpec) (agentkit.Step, error) {
	select {
	case <-b.release:
		return agentkit.Step{Answer: "done"}, nil
	case <-ctx.Done():
		return agentkit.Step{}, ctx.Err()
	}
}

// The roster says when a scheduled agent fires next, and an agent on no schedule has none; an agent
// that never ran has no last run.
func TestAgentList_NextRunAndNoRunsYet(t *testing.T) {
	c := helperAgent(t, fakeLLM{}, "0 6 * * *")
	a := agentRow(t, c)
	if a.Next.IsZero() || a.Next.Hour() != 6 || a.Next.Minute() != 0 || !a.Next.After(time.Now()) {
		t.Errorf("next = %v, want the coming 06:00", a.Next)
	}
	if a.Running || a.Last != nil {
		t.Errorf("agent = %+v, want one that never ran", a)
	}
}

// A run in progress shows as running; agent.stop ends it, and the roster then says how it ended.
func TestAgentStop_EndsTheRunAndTheRosterSaysHow(t *testing.T) {
	c := helperAgent(t, blocking{release: make(chan struct{})}, "")
	if a := agentRow(t, c); !a.Next.IsZero() {
		t.Errorf("an agent without a schedule has next = %v", a.Next)
	}
	ws, _ := c.workspace(context.Background(), "main")
	runID, err := ws.FireAgent(context.Background(), "helper", agentkit.Input{Context: "go"})
	if err != nil {
		t.Fatal(err)
	}
	if !eventually(func() bool { return agentRow(t, c).Running }) {
		t.Fatal("the run never showed as running")
	}
	if got := agentRow(t, c); got.RunID != runID || got.Last != nil {
		t.Errorf("agent = %+v, want run %s in progress and no last run", got, runID)
	}

	// A stop that lands before the turn started is a no-op (as Cancel is), so repeat until it ends.
	if !eventually(func() bool {
		c.run(t, map[string]any{"cmd": "agent.stop", "ws": "main", "name": "helper"})
		a := agentRow(t, c)
		return !a.Running && a.Last != nil
	}) {
		t.Fatalf("the run did not stop: %+v", agentRow(t, c))
	}
	if a := agentRow(t, c); a.Last.ID != runID || a.Last.Err == "" {
		t.Errorf("last = %+v, want the stopped run with its cancellation", a.Last)
	}

	drain(c)
	c.run(t, map[string]any{"cmd": "agent.stop", "ws": "main", "name": "nobody"})
	recvError(t, c, "no agent")
}

// A finished run is an item of the inbox with the agent's name and how it ended; it is read when its
// chat is, and marking it read from the inbox reads the chat.
func TestInbox_AFinishedRunIsAnItemAndMarkingItReadsTheChat(t *testing.T) {
	c := helperAgent(t, fakeLLM{}, "")
	ws, _ := c.workspace(context.Background(), "main")
	runID, err := ws.FireAgent(context.Background(), "helper", agentkit.Input{Context: "go"})
	if err != nil {
		t.Fatal(err)
	}
	var item *view.InboxItem
	if !eventually(func() bool {
		c.run(t, map[string]any{"cmd": "notification.list", "ws": "main"})
		item = byID(next[NotificationList](t, c).Items, inboxRuns+":"+runID)
		return item != nil && item.Message == "ok"
	}) {
		t.Fatalf("the finished run never became an item: %+v", item)
	}
	if item.Kind != "run" || item.Detail != (view.RunDetail{Agent: "helper"}) || item.ChatID != runID || item.Read {
		t.Errorf("item = %+v", item)
	}

	c.run(t, map[string]any{"cmd": "notification.markRead", "ws": "main", "ids": []string{item.ID}})
	if !eventually(func() bool {
		c.run(t, map[string]any{"cmd": "notification.list", "ws": "main"})
		it := byID(next[NotificationList](t, c).Items, item.ID)
		return it != nil && it.Read
	}) {
		t.Error("the run is still unread after marking it read")
	}
}

// The request shows what the agent asks for with what accepting would give; accepting it (with the
// owner's own cell for one tool) gives it its column, and every device is told.
func TestAgentRequestAndAccept(t *testing.T) {
	c := helperAgent(t, fakeLLM{}, "")
	c.run(t, map[string]any{"cmd": "agent.request", "ws": "main", "name": "helper"})
	info := next[AgentRequestInfo](t, c)
	want := map[string]view.AgentRequestTool{}
	for _, tl := range info.Request.Tools {
		want[tl.Tool] = tl
	}
	if info.Type != "agent.request" || info.Request.Agent != "helper" || len(want) != 2 {
		t.Fatalf("request = %+v", info)
	}
	if tl := want["time_now"]; !tl.Requested || tl.Proposed != "allow" || tl.Has != "" || !tl.Pending {
		t.Errorf("time_now = %+v", tl)
	}
	if tl := want["dns_resolve"]; tl.Proposed != "ask" || !tl.Pending {
		t.Errorf("dns_resolve = %+v", tl)
	}

	c.run(t, map[string]any{"cmd": "agent.accept", "ws": "main", "name": "helper", "cells": map[string]string{"dns_resolve": "off"}})
	got := next[AgentRequestInfo](t, c)
	for _, tl := range got.Request.Tools {
		switch tl.Tool {
		case "time_now":
			if tl.Has != "allow" || tl.Pending {
				t.Errorf("time_now after accepting = %+v", tl)
			}
		case "dns_resolve":
			if tl.Has != "off" || tl.Pending {
				t.Errorf("dns_resolve after accepting = %+v, want the owner's off", tl)
			}
		}
	}
	if a := agentRow(t, c); len(a.Pending) != 0 {
		t.Errorf("pending after accepting = %v", a.Pending)
	}
}

func TestAgentAccept_Refusals(t *testing.T) {
	c := helperAgent(t, fakeLLM{}, "")
	for _, tt := range []struct {
		name string
		cmd  map[string]any
		want string
	}{
		{"a tool it did not ask for", map[string]any{"cmd": "agent.accept", "ws": "main", "name": "helper", "cells": map[string]string{"file_write": "allow"}}, "did not request"},
		{"a cell that is none", map[string]any{"cmd": "agent.accept", "ws": "main", "name": "helper", "cells": map[string]string{"time_now": "maybe"}}, "allow, ask or off"},
		{"no such agent", map[string]any{"cmd": "agent.accept", "ws": "main", "name": "nobody"}, "no agent"},
		{"no such agent to show", map[string]any{"cmd": "agent.request", "ws": "main", "name": "nobody"}, "no agent"},
	} {
		c.run(t, tt.cmd)
		recvError(t, c, tt.want)
	}
	if a := agentRow(t, c); len(a.Pending) == 0 {
		t.Error("a refused acceptance accepted something")
	}
	c.can = capabilitiesOf(auth.ClassAppliance)
	for _, cmd := range []string{"agent.request", "agent.accept"} {
		c.run(t, map[string]any{"cmd": cmd, "ws": "main", "name": "helper"})
		recvError(t, c, "may not")
	}
	c.can = capabilitiesOf(auth.ClassApp)
	c.agentCmd(context.Background(), "agent.stop", []byte(`{nope`))
	recvError(t, c, "bad agent.stop")
}
