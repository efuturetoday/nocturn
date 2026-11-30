package workspace

import (
	"context"
	"errors"
	"fmt"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/turnctx"
	"github.com/efuturetoday/nocturn/internal/work"
)

// The work tools' host side: the link and the attachments of the calling turn, answered by the
// workspace, never by the model.

// workHost is what the work tools ask of the workspace, which does not exist yet when they are built:
// it is set once Open has made it.
type workHost struct{ w *Workspace }

func (h *workHost) env(scanner *secret.Scanner) work.Env {
	e := work.Env{Scanner: scanner}
	e.Link = h.link
	e.Attach = h.attach
	e.Agent = func(name string) bool {
		if h.w == nil {
			return false
		}
		_, ok := h.w.snapshot().agents.Get(name)
		return ok
	}
	return e
}

// link is the conversation of the calling turn, with how many messages it holds now.
func (h *workHost) link(ctx context.Context) *work.Link {
	id := turnctx.ChatID(ctx)
	if id == "" || h.w == nil {
		return nil
	}
	run := h.w.chats.agentStore.OwnerOf(id) != ""
	msgs, _ := h.w.conversation(id, run)
	return &work.Link{ID: id, Run: run, Upto: len(msgs)}
}

// attach resolves refs the calling turn names: each must be an image or a recording a message of
// this conversation carries, and kept. A ref the model made up, or saw in another chat, is refused
// with what to do instead.
func (h *workHost) attach(ctx context.Context, refs []string) ([]work.Attachment, error) {
	if h.w == nil || h.w.attachments == nil {
		return nil, errors.New("attachments: this workspace keeps none")
	}
	id := turnctx.ChatID(ctx)
	if id == "" {
		return nil, errors.New("attachments: only a conversation's own images and voice notes can be attached")
	}
	msgs, err := h.w.conversation(id, h.w.chats.agentStore.OwnerOf(id) != "")
	if err != nil {
		return nil, err
	}
	held := map[string]work.Attachment{}
	for _, m := range msgs {
		for _, img := range m.Images {
			held[img.Ref] = work.Attachment{Ref: img.Ref, MIME: img.MIME}
		}
		if m.Audio != nil {
			held[m.Audio.Ref] = work.Attachment{Ref: m.Audio.Ref, MIME: m.Audio.MIME, DurationMs: m.Audio.DurationMs}
		}
	}
	out := make([]work.Attachment, 0, len(refs))
	for _, ref := range refs {
		a, ok := held[ref]
		if !ok {
			return nil, fmt.Errorf("attachment %q is not an image or voice note of this conversation; name a ref a message here carries", ref)
		}
		mime, err := h.w.attachments.Kind(ref)
		if err != nil {
			return nil, fmt.Errorf("attachment %q: %w", ref, err)
		}
		a.MIME = mime
		out = append(out, a)
	}
	return out, nil
}

// conversation is the transcript of a chat or a run, with the message of the turn in flight, which no
// transcript holds until the turn ends.
func (w *Workspace) conversation(id string, run bool) ([]agentkit.Message, error) {
	mgr := w.chats.user
	if run {
		mgr = w.chats.agent
	}
	msgs, err := mgr.Transcript(id)
	if err != nil {
		return nil, err
	}
	if in := mgr.Inflight(id); in.Running {
		msgs = append(msgs, agentkit.Message{Role: agentkit.RoleUser, Content: in.Input, Context: in.Context, ContextLabel: in.ContextLabel, Images: in.Images, Audio: in.Audio})
	}
	return msgs, nil
}
