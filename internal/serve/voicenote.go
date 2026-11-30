package serve

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Transcriber turns a recording into the words spoken in it, "" when nothing was said. It is the one
// thing voice notes need from outside the daemon: a chat completion with input audio on an
// OpenAI-compatible endpoint is one (agentkit/openai), Gemini's generateContent another
// (agentkit/gemini), and a daemon given none takes no voice notes (WithTranscriber).
type Transcriber interface {
	Transcribe(ctx context.Context, audio []byte, mime string) (string, error)
}

// transcribeTimeout bounds one transcription. A voice note is minutes at most and is transcribed in
// seconds; a provider that takes longer is not going to answer.
const transcribeTimeout = 90 * time.Second

// Kept transcripts: how long one waits for the message it was made for, and how many are kept at
// most. An upload is answered with its transcript and chat.submit follows within seconds, so this is
// a short memory between two requests, not a store.
const (
	transcriptTTL  = time.Hour
	transcriptsCap = 256
)

var (
	// errVoiceNotesOff is what a daemon given no Transcriber answers a recording with.
	errVoiceNotesOff = errors.New("voice notes are off on this server: it has no transcriber (NOCTURN_TRANSCRIBE) and no model that hears audio")
	// errNotHeard is a voice note for a model that hears no audio, on a daemon that cannot write it down.
	errNotHeard = errors.New("this model hears no audio, and the server has no transcriber (NOCTURN_TRANSCRIBE) to write the voice note down")
	// errNothingHeard is a recording in which the transcriber heard no words.
	errNothingHeard = errors.New("no words were heard in the recording")
)

// voiceNotes transcribes the recordings a daemon is sent and keeps each transcript for the submit that
// follows its upload. Nil is a daemon without voice notes; every method answers errVoiceNotesOff.
//
// The transcript is the daemon's own, never the client's: an upload is answered with it so the app
// can show it at once, and chat.submit names only the recording's ref, whose transcript is taken from
// here (or made again when this memory lost it).
type voiceNotes struct {
	t  Transcriber
	by string

	mu   sync.Mutex
	kept map[noteKey]keptTranscript
}

// noteKey names a recording in one workspace: the same bytes in two workspaces are two recordings.
type noteKey struct{ ws, ref string }

type keptTranscript struct {
	text string
	at   time.Time
}

// newVoiceNotes is voice notes transcribed by t, which by names to the owner; nil without t.
func newVoiceNotes(t Transcriber, by string) *voiceNotes {
	if t == nil {
		return nil
	}
	return &voiceNotes{t: t, by: by, kept: map[noteKey]keptTranscript{}}
}

// madeFor is the transcript made of the recording ref in workspace ws since its upload, "" when none
// was.
func (v *voiceNotes) madeFor(ws, ref string) string {
	if v == nil {
		return ""
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if t, ok := v.kept[noteKey{ws, ref}]; ok && time.Since(t.at) < transcriptTTL {
		return t.text
	}
	return ""
}

// transcript is the words of the recording kept as ref in workspace ws: the one kept since its
// upload, or what the transcriber hears in the bytes load returns. errNothingHeard when there are
// none.
func (v *voiceNotes) transcript(ctx context.Context, ws, ref, mime string, load func(context.Context, string) ([]byte, error)) (string, error) {
	if v == nil {
		return "", errVoiceNotesOff
	}
	key := noteKey{ws, ref}
	if text := v.madeFor(ws, ref); text != "" {
		return text, nil
	}
	audio, err := load(ctx, ref)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, transcribeTimeout)
	defer cancel()
	text, err := v.t.Transcribe(ctx, audio, mime)
	if err != nil {
		return "", fmt.Errorf("the recording could not be transcribed: %w", err)
	}
	if text == "" {
		return "", errNothingHeard
	}
	v.keep(key, text)
	return text, nil
}

// keep remembers a transcript, dropping the expired ones and, when full, the oldest.
func (v *voiceNotes) keep(key noteKey, text string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	now := time.Now()
	var oldest noteKey
	for k, t := range v.kept {
		if now.Sub(t.at) >= transcriptTTL {
			delete(v.kept, k)
			continue
		}
		if oldest == (noteKey{}) || t.at.Before(v.kept[oldest].at) {
			oldest = k
		}
	}
	if len(v.kept) >= transcriptsCap {
		delete(v.kept, oldest)
	}
	v.kept[key] = keptTranscript{text: text, at: now}
}
