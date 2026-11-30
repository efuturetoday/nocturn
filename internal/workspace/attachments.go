package workspace

import (
	"context"
	"time"

	"github.com/efuturetoday/nocturn/internal/attachment"
)

// Attachments is the images, voice recordings and documents people sent into this workspace's chats
// and work items, or nil
// when this process keeps none (Host.Attachments).
func (w *Workspace) Attachments() *attachment.Store { return w.attachments }

// releaseAttachments deletes the files a deleted chat carried that no other chat and no work item
// holds. Best-effort: a file left behind is swept the next time the workspace opens, while one deleted
// that a chat still held would be a hole in a transcript, so when the chats cannot all be read nothing
// is deleted.
func (w *Workspace) releaseAttachments(refs []string) {
	if w.attachments == nil {
		return
	}
	used, err := w.usedRefs()
	if err != nil {
		w.log.Warn("attachments: not released, the chats could not be read", "err", err)
		return
	}
	n, err := w.attachments.Release(refs, used)
	if err != nil {
		w.log.Warn("attachments: releasing failed", "err", err)
	}
	if n > 0 {
		w.log.Info("attachments released with their chat", "deleted", n)
	}
}

// sweepAttachments deletes the files no chat holds whose grace has run out: uploads never sent, and
// what a release missed.
func (w *Workspace) sweepAttachments() {
	if w.attachments == nil {
		return
	}
	used, err := w.usedRefs()
	if err != nil {
		w.log.Warn("attachments: not swept, the chats could not be read", "err", err)
		return
	}
	n, err := w.attachments.Sweep(used)
	if err != nil {
		w.log.Warn("attachments: sweeping failed", "err", err)
	}
	if n > 0 {
		w.log.Info("attachments swept", "deleted", n)
	}
}

// sweepInterval is how often a running workspace sweeps its attachments, so what a release spared does not
// wait for the next start.
const sweepInterval = time.Hour

// sweepLoop sweeps every sweepInterval until ctx ends.
func (w *Workspace) sweepLoop(ctx context.Context) {
	t := time.NewTicker(sweepInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			w.sweepAttachments()
		}
	}
}
