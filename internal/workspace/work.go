package workspace

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/tools"
	"github.com/efuturetoday/nocturn/internal/work"
)

// This file is the workspace's half of work items (ADR-32): the store beside inbox.json, an item
// popping, what the system prompt says of items, and the refs items hold. Its parts are files of
// their own: the tools' host side (work_tools.go), parking and answering a draft (work_park.go) and
// an item's mini-chat (work_minichat.go).

const (
	// workFile is the work items, beside inbox.json and outside the mount.
	workFile = "work.json"
	// remindersFile is where reminders were kept before they became items; carried in once.
	remindersFile = "reminders.json"
	// defaultParkFor is how long a parked draft waits for the owner before it is dropped.
	defaultParkFor = 7 * 24 * time.Hour
)

// openWork reads the workspace's work items and carries the old reminders in. A file that cannot be
// read is not written over: the workspace runs on an empty store kept in memory, and the log says why.
func openWork(dir string, log *slog.Logger) *work.Store {
	s, err := work.Open(filepath.Join(dir, workFile), work.Builtins())
	if err != nil {
		log.Error("work items cannot be read: this run keeps its items in memory only", "err", err)
		return work.New(work.Builtins())
	}
	s.SetLogger(log)
	if n, err := s.MigrateReminders(filepath.Join(dir, remindersFile)); err != nil {
		log.Error("reminders not carried into work items", "err", err)
	} else if n > 0 {
		log.Info("reminders carried into work items", "items", n)
	}
	return s
}

// Work is the workspace's work items and collections.
func (w *Workspace) Work() *work.Store { return w.work }

// popped tells the owner an item's time came: a push, or the live connection, like any notice. Its
// text is scanned again, as a reminder's was; one that became a leak pops without it.
func (w *Workspace) popped(it work.Item) {
	n := tools.Notification{Kind: work.RemindKind, ItemID: it.ID, ChatID: itemChat(it), Title: it.Title, Message: it.Place}
	if err := w.sec.scanner.ScanEgress(it.Title, it.Place); err != nil {
		w.log.Warn("work item popped without its text — the egress scan flagged it", "id", it.ID)
		n.Title, n.Message = "A work item is due", ""
	}
	if err := w.notify.Notify(context.Background(), n); err != nil {
		w.log.Warn("work item popped but the notice was not delivered", "id", it.ID, "err", err)
	}
}

// itemChat is the conversation an item opens: its own, or the one it came from.
func itemChat(it work.Item) string {
	switch {
	case it.Chat != nil:
		return it.Chat.ID
	case it.Link != nil:
		return it.Link.ID
	}
	return ""
}

// workPrompt is what a holder's system prompt says about work items, when it has the tools: how an
// item must stand on its own, and, for an agent, the items assigned to it still to do.
func workPrompt(s *work.Store, has func(string) bool, h permtree.Holder) string {
	if s == nil || !has(work.ToolCreate) {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n<work-items>\nWork items are the owner's durable list: tasks, questions for them, reminders (items with a time), " +
		"and things kept in collections (recipes, notes, a shopping list). When you make one, the owner reads it later, on its own: " +
		"give it a self-contained title, and a body with who, what, where and when, the decision or question, the names, numbers, " +
		"ids and links from the conversation, and attach the conversation's images, voice notes and files that belong to it by ref. " +
		"It links back to this conversation by itself.")
	if name, ok := strings.CutPrefix(string(h), "agent:"); ok {
		var mine []string
		for _, it := range s.List() {
			if it.Assignee == string(h) && !it.Status.Closed() && it.Status != "" {
				mine = append(mine, fmt.Sprintf("- %s [%s] %s", it.ID, it.Status, it.Title))
			}
		}
		if len(mine) > 0 {
			fmt.Fprintf(&b, "\nItems assigned to you (%s), to pick up; mark each done with work_update:\n%s", name, strings.Join(mine[:min(len(mine), 10)], "\n"))
		}
	}
	b.WriteString("\n</work-items>")
	return b.String()
}

// usedRefs is every attachment ref a chat, a run, a work item or one of its revisions holds.
func (w *Workspace) usedRefs() (map[string]bool, error) {
	used, err := w.chats.attachmentRefs()
	if err != nil {
		return nil, err
	}
	held, err := w.work.Refs()
	if err != nil {
		return nil, err
	}
	for ref := range held {
		used[ref] = true
	}
	return used, nil
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
