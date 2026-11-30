package serve

import (
	"bufio"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/internal/attachment"
	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// Images and voice notes travel over HTTP, not the WebSocket. A photo is megabytes and the socket's
// frames are kilobytes of JSON read under a small limit; widening that limit for every frame to carry
// the odd picture, in base64 a third larger, would let any frame be that large. So a file is uploaded
// first, answered with its ref, and chat.submit names the ref.
//
//	POST /attachments/{ws}         the file as the body, any Content-Type → 201 view.Attachment
//	GET  /attachments/{ws}/{ref}   the file, its type from its bytes
//
// A recording uploaded with ?transcribe=1 — for a chat whose model hears no audio — is transcribed
// before the upload is answered, and the answer carries the transcript: the app shows the words at
// once, and chat.submit, naming the ref, is answered with the same words from the daemon's own memory
// (voiceNotes). Without it the recording is only kept, for a model that hears it (ADR-31). A daemon
// with neither a Transcriber nor a preset that hears audio refuses a recording before it keeps a byte
// of it; one asked to transcribe without a Transcriber refuses it the same way.
//
// Both take a paired device's bearer in the Authorization header and nowhere else. A bearer in a URL
// ends up in access logs, proxies, browser history and Referer headers, so ?token= — which the /ws
// handshake needs, because a browser WebSocket cannot set a header — is not read here. An app shows
// an image by fetching it with the header and handing the bytes to an <img> as a blob URL. Any paired
// device: whoever may submit to a chat may show it a picture.

// errNoAttachments is what a workspace without an attachment store answers.
var errNoAttachments = errors.New("this daemon keeps no images")

// handleUpload keeps one image or recording in a workspace. The body is cut one byte past the larger
// limit, so an oversized one is refused without being read to its end.
//
// direct says some preset hears audio, so a recording may be kept without being written down.
func handleUpload(w http.ResponseWriter, r *http.Request, spaces *workspace.Registry, devices *auth.Store, notes *voiceNotes, direct bool, log *slog.Logger) {
	store, ok := attachments(w, r, spaces, devices)
	if !ok {
		return
	}
	body := bufio.NewReaderSize(http.MaxBytesReader(w, r.Body, store.Limits().Largest()+1), 4096)
	transcribe := r.URL.Query().Get("transcribe") == "1"
	// A recording is refused here, by its first bytes, when nothing could hear it or write it down as
	// asked: kept, it would only wait to be swept.
	if head, _ := body.Peek(64); notes == nil && (transcribe || !direct) {
		if mime, err := attachment.Sniff(head); err == nil && attachment.IsAudio(mime) {
			http.Error(w, errVoiceNotesOff.Error(), http.StatusServiceUnavailable)
			return
		}
	}
	info, err := store.Put(body)
	var tooLarge *http.MaxBytesError
	switch {
	case errors.Is(err, attachment.ErrTooLarge), errors.As(err, &tooLarge):
		http.Error(w, attachment.ErrTooLarge.Error(), http.StatusRequestEntityTooLarge)
		return
	case errors.Is(err, attachment.ErrHEIC), errors.Is(err, attachment.ErrUnsupported):
		http.Error(w, err.Error(), http.StatusUnsupportedMediaType)
		return
	case err != nil:
		log.Error("keeping an attachment", "ws", r.PathValue("ws"), "err", err)
		http.Error(w, "could not keep the file", http.StatusInternalServerError)
		return
	}
	kept := view.AttachmentOf(info)
	if attachment.IsAudio(info.MIME) && transcribe {
		text, err := notes.transcript(r.Context(), r.PathValue("ws"), info.Ref, info.MIME, store.Load)
		switch {
		case errors.Is(err, errNothingHeard):
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		case err != nil:
			log.Warn("transcribing a voice note", "ws", r.PathValue("ws"), "err", err)
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		kept.Transcript = text
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(kept)
}

// handleDownload serves a kept image or recording. A ref names its bytes, so the answer never changes
// and may be cached for good — privately, since it is somebody's photo or voice — and the ref is its
// ETag.
func handleDownload(w http.ResponseWriter, r *http.Request, spaces *workspace.Registry, devices *auth.Store) {
	store, ok := attachments(w, r, spaces, devices)
	if !ok {
		return
	}
	f, mime, err := store.Open(r.PathValue("ref"))
	switch {
	case errors.Is(err, attachment.ErrInvalidRef), errors.Is(err, attachment.ErrNotFound):
		http.Error(w, "no such file", http.StatusNotFound)
		return
	case err != nil:
		http.Error(w, "could not read the file", http.StatusInternalServerError)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.Header().Set("ETag", `"`+r.PathValue("ref")+`"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", time.Time{}, f)
}

// headerBearer is the bearer of the Authorization header, "" without one. Unlike bearerOf it never
// reads the query string.
func headerBearer(r *http.Request) string {
	bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return ""
	}
	return bearer
}

// attachments authenticates the caller and resolves the workspace's attachment store, answering the
// request itself when either fails.
func attachments(w http.ResponseWriter, r *http.Request, spaces *workspace.Registry, devices *auth.Store) (*attachment.Store, bool) {
	if _, ok := devices.Lookup(headerBearer(r)); !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return nil, false
	}
	ws, ok := lookup(spaces, r.PathValue("ws"))
	if !ok {
		http.Error(w, "unknown workspace", http.StatusNotFound)
		return nil, false
	}
	store := ws.Attachments()
	if store == nil {
		http.Error(w, errNoAttachments.Error(), http.StatusNotFound)
		return nil, false
	}
	return store, true
}
