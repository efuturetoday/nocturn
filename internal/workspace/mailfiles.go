package workspace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/attachment"
	"github.com/efuturetoday/nocturn/internal/mail"
	"github.com/efuturetoday/nocturn/internal/tools"
	"github.com/efuturetoday/nocturn/internal/turnctx"
	"github.com/efuturetoday/nocturn/internal/work"
)

// This file is where a mail's attachments come from and where a received one is saved (mail.Files):
// the mount, read and written through an os.Root, and the kept files (internal/attachment). Every
// read of the mount is put to the gate as a read (tools.ReadKind, decided by file_read's node), every
// write as a file write; a kept file goes only when the conversation carries it or the owner
// approved the call that names it.

// mailFiles is the mailbox's mail.Files.
type mailFiles struct {
	mnt string
	ws  *Workspace // the workspace whose kept files may be attached; nil keeps none
}

var _ mail.Files = mailFiles{}

// Read reads a mount file for an attachment, once the gate decided the read as file_read's.
func (f mailFiles) Read(ctx context.Context, p string, limit int64) ([]byte, error) {
	if err := gate.Check(ctx, gate.Action{Kind: tools.ReadKind, Target: p}); err != nil {
		return nil, err
	}
	return readMount(f.mnt, p, limit)
}

// Kept reads a kept file for an attachment: one the conversation of the calling turn carries (an
// image or a recording of one of its messages, or one a tool made in it), or any the call names when
// the owner approved this very call, editing it or not, with the file in front of them.
func (f mailFiles) Kept(ctx context.Context, ref string, limit int64) ([]byte, error) {
	w := f.ws
	if w == nil || w.attachments == nil {
		return nil, errors.New("this workspace keeps no files")
	}
	if !w.mayAttach(ctx, ref) {
		return nil, fmt.Errorf("%s is not a file of this conversation; name a ref a message here carries", ref)
	}
	data, err := w.attachments.Load(ctx, ref)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return data[:limit+1], nil
	}
	return data, nil
}

// Save writes a received attachment into the mount, once the gate passed the path as a file write,
// and never over a file that exists.
func (f mailFiles) Save(ctx context.Context, p string, data []byte) error {
	if err := gate.Check(ctx, gate.Action{Kind: tools.FileKind, Target: p}); err != nil {
		return err
	}
	root, err := os.OpenRoot(f.mnt)
	if err != nil {
		return err
	}
	defer root.Close()
	if dir := path.Dir(p); dir != "." {
		if err := root.MkdirAll(filepath.FromSlash(dir), 0o700); err != nil {
			return err
		}
	}
	fh, err := root.OpenFile(filepath.FromSlash(p), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s exists already; name another path", p)
	}
	if err != nil {
		return err
	}
	if _, err := fh.Write(data); err != nil {
		_ = fh.Close()
		return err
	}
	return fh.Close()
}

// readMount reads a mount file through an os.Root, so neither ".." nor a link inside the mount that
// points out reaches anything beyond it, at most limit+1 bytes.
func readMount(mnt, p string, limit int64) ([]byte, error) {
	root, err := os.OpenRoot(mnt)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	fh, err := root.Open(filepath.FromSlash(p))
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	info, err := fh.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%q is not a file", p)
	}
	return io.ReadAll(io.LimitReader(fh, limit+1))
}

// mayAttach reports whether the calling turn may send the kept file ref: the owner approved this call
// (a draft, edited or not), or the turn's conversation carries it.
func (w *Workspace) mayAttach(ctx context.Context, ref string) bool {
	if a, ok := ownerAnswerOf(ctx); ok && a.tool != "" && a.tool == agentkit.CallingTool(ctx) {
		return true
	}
	if slices.ContainsFunc(agentkit.ConversationImages(ctx), func(img agentkit.Image) bool { return img.Ref == ref }) {
		return true
	}
	id := turnctx.ChatID(ctx)
	if id == "" {
		return false
	}
	msgs, err := w.conversation(id, w.chats.agentStore.OwnerOf(id) != "")
	if err != nil {
		return false
	}
	for _, m := range msgs {
		if slices.ContainsFunc(m.Images, func(img agentkit.Image) bool { return img.Ref == ref }) ||
			(m.Audio != nil && m.Audio.Ref == ref) {
			return true
		}
	}
	return false
}

// DescribeAttachments says what each attachment of a draft's call would be when sent, for the owner
// to see before they approve: the name it goes out under, its type by its bytes, its size, a kept
// picture to show it by, or why it cannot go. list is the attachments as the owner's editor holds
// them now. Only a draft that waits for its answer is described.
func (w *Workspace) DescribeAttachments(id string, list []mail.Attachment) ([]mail.Described, error) {
	it, ok := w.work.Get(id)
	if !ok {
		return nil, work.ErrNotFound
	}
	if !it.AwaitsAnswer() {
		return nil, errors.New("only a draft waiting for its answer has attachments to show")
	}
	out := make([]mail.Described, 0, len(list))
	left := int64(mail.MaxAttachmentBytes)
	for i, a := range list {
		d := w.describe(a)
		switch {
		case d.Problem != "":
		case i >= mail.MaxAttachments:
			d.Problem = fmt.Sprintf("a message carries at most %d files", mail.MaxAttachments)
		case d.Size > left:
			d.Problem = fmt.Sprintf("more than the %d MiB a message carries", mail.MaxAttachmentBytes>>20)
		default:
			left -= d.Size
		}
		out = append(out, d)
	}
	return out, nil
}

// describe reads one attachment as sending would, without the gate (the owner is looking, not the
// holder sending): the same name, the same type.
func (w *Workspace) describe(a mail.Attachment) mail.Described {
	var (
		data []byte
		err  error
	)
	ref := a.Ref
	switch {
	case a.Path != "" && a.Ref != "":
		err = errors.New("names a path and a ref")
	case a.Path != "":
		var p string
		if p, err = mail.CleanPath(a.Path); err == nil {
			data, err = readMount(w.mnt, p, mail.MaxAttachmentBytes)
		}
	case a.Ref != "" && w.attachments != nil:
		data, err = w.attachments.Load(context.Background(), a.Ref)
	default:
		err = errors.New("names no file")
	}
	name := mail.NameOf(a)
	if err != nil {
		return mail.Described{Name: mail.SafeName(name, ""), Problem: problemOf(err)}
	}
	kind := mail.DetectType(data, name)
	d := mail.Described{Name: mail.SafeName(name, kind), MIME: kind, Size: int64(len(data))}
	if strings.HasPrefix(kind, "image/") {
		if ref == "" && w.attachments != nil {
			// A workspace picture is kept by its content for the editor to show, as an upload is:
			// swept within the hour unless something holds it.
			if info, err := w.attachments.Put(bytes.NewReader(data)); err == nil {
				ref = info.Ref
			}
		}
		d.Preview = ref
	}
	return d
}

// problemOf is what a surface says of a file that cannot be read.
func problemOf(err error) string {
	switch {
	case errors.Is(err, os.ErrNotExist), errors.Is(err, attachment.ErrNotFound):
		return "not found"
	case errors.Is(err, attachment.ErrInvalidRef):
		return "not a kept file"
	}
	return err.Error()
}
