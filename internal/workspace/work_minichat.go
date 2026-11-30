package workspace

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/attachment"
	"github.com/efuturetoday/nocturn/internal/chat"
	"github.com/efuturetoday/nocturn/internal/work"
)

// An item's mini-chat: a send-back to a waiting draft, otherwise the item's own conversation, made with
// the item as its context.

// SayWork is a message in an item's mini-chat. To a draft waiting for the owner it is a send-back
// with the text as the instruction (one mechanism, AnswerWork); to any other item it goes to the
// item's conversation, made on the first message: a run of the assigned agent, or a chat of the
// owner's. That first message carries the item — title, time, place, body, data, and in a chat its
// images — as its Context, the owner's words left as they were, and "About · " and the item's title
// as the label a surface shows in the context's place.
func (w *Workspace) SayWork(ctx context.Context, id string, in agentkit.Input) (work.Item, error) {
	it, ok := w.work.Get(id)
	if !ok {
		return work.Item{}, work.ErrNotFound
	}
	if it.AwaitsAnswer() {
		return w.AnswerWork(ctx, id, work.Answer{Action: work.SendBack, Instruction: in.Text})
	}
	if it.Chat != nil {
		if it.Chat.Run {
			w.chats.agent.Submit(it.Chat.ID, in)
		} else {
			w.chats.user.Submit(it.Chat.ID, in)
		}
		return it, nil
	}
	in.Context, in.ContextLabel = itemContext(it, w.work), "About · "+it.Title
	conv := &work.Link{ID: chat.NewID()}
	if name, ok := work.AgentOf(it.Assignee); ok {
		a, declared := w.snapshot().agents.Get(name)
		if !declared {
			return work.Item{}, fmt.Errorf("no agent %q", name)
		}
		conv.Run = true
		task := agentkit.Input{Text: in.Text, Context: in.Context, ContextLabel: in.ContextLabel}
		w.chats.agent.Fire(conv.ID, name, chat.Settings{Model: a.Model, Effort: a.Effort}, task)
	} else {
		in.Images = append(w.itemImages(it, len(in.Images)), in.Images...)
		w.chats.user.Submit(conv.ID, in)
	}
	return w.work.Update(id, work.Owner, func(it *work.Item) error { it.Chat = conv; return nil })
}

// itemImages is the item's images as a message carries them, as many as fit beside have.
func (w *Workspace) itemImages(it work.Item, have int) []agentkit.Image {
	if w.attachments == nil {
		return nil
	}
	room := w.attachments.Limits().PerMessage - have
	var out []agentkit.Image
	for _, a := range it.Attachments {
		if len(out) >= room || attachment.IsAudio(a.MIME) || attachment.IsDocument(a.MIME) {
			continue
		}
		if img, err := w.attachments.Use(a.Ref); err == nil {
			out = append(out, img)
		}
	}
	return out
}

// itemContext is an item as the first message of its conversation carries it for the model: data,
// the item's own words, never the owner's.
func itemContext(it work.Item, s *work.Store) string {
	var b strings.Builder
	fmt.Fprintf(&b, "<work-item id=%q type=%q>\n# %s\n", it.ID, it.Type, it.Title)
	if c, ok := s.Collection(it.Collection); ok {
		fmt.Fprintf(&b, "Collection: %s\n", c.Name)
	}
	if at := it.When(); !at.IsZero() {
		fmt.Fprintf(&b, "When: %s\n", at.Format(time.RFC3339))
	}
	if it.Place != "" {
		fmt.Fprintf(&b, "Place: %s\n", it.Place)
	}
	if it.Status != "" {
		fmt.Fprintf(&b, "Status: %s\n", it.Status)
	}
	if it.Body != "" {
		fmt.Fprintf(&b, "\n%s\n", it.Body)
	}
	if len(it.Data) > 0 {
		fmt.Fprintf(&b, "\nData: %s\n", it.Data)
	}
	for _, a := range it.Attachments {
		if attachment.IsDocument(a.MIME) {
			fmt.Fprintf(&b, "Attached document: %s (%s)\n", cmp.Or(a.Name, a.Ref), a.MIME)
		}
	}
	b.WriteString("</work-item>\nThis conversation is about the work item above; work_update with its id changes it.")
	return b.String()
}
