package workspace

import (
	"context"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/speaker"
	"github.com/efuturetoday/nocturn/internal/voice"
)

// voiceRider is appended to the workspace persona for spoken sessions. A persona written for a
// screen does not survive contact with a speaker: there is no formatting, no scrollback, and no
// visible spinner telling the user that something is happening.
//
// The waiting instruction is the load-bearing one. Declaring tools non-blocking lets the model keep
// talking while a call is outstanding — but it only MAY, it does not have to, and with nothing else
// pending it simply goes quiet. Silence during an approval is the failure mode that teaches people
// to grant permanently just to make it stop, so the model is told to fill it and to name what it is
// waiting on.
const voiceRider = `
You are speaking out loud, not writing. Keep replies short and plain — no lists, no markdown, no
formatting of any kind. Say numbers, dates and units the way a person would say them.

A line starting with "[system]" is not the person speaking. It is a fact about what is happening
right now that you could not otherwise know. Use it, but never read it out verbatim.

When something you asked for has not come back yet, mention it ONCE, briefly, and then let it go.
Do not guess why it is taking time — if there is a reason you need to pass on, a [system] line will
tell you. Do not repeat that you are still waiting; the person heard you the first time. Carry on
with whatever they want to talk about, and report the outcome when it arrives.

If something is refused, say so plainly and offer what you can still do.`

// addressing tells the model what it may assume about who is speaking.
//
// Two different sentences rather than one with a hole in it: an unrecognised speaker is a state the
// model has to handle, not a missing value to work around, and saying so plainly is what stops it
// addressing whoever it saw last.
func addressing(speaker string) string {
	if speaker == "" {
		return "\n\nYou do not know who is speaking. Do not guess, and do not assume it is whoever " +
			"you spoke to last. If it matters — anything personal, anything addressed to someone — ask, " +
			"or call whoami, which may know by now."
	}
	return "\n\nThe person speaking is " + speaker + ", recognised by voice. Call whoami if you need " +
		"to check whether that still holds; an empty name there means it no longer does."
}

// VoiceOption configures how a voice session is composed.
type VoiceOption func(*voiceConfig)

type voiceConfig struct {
	approver gate.Approver
	driver   []voice.Option
}

// VoiceApprover routes a voice session's asks to a human, on the phone and never remembered. The
// default is none, which is the unattended posture a screenless satellite runs in: an Ask then fails
// closed. What asks is the voice column of the permission tree.
func VoiceApprover(a gate.Approver) VoiceOption {
	return func(c *voiceConfig) { c.approver = a }
}

// VoiceDriver passes options through to the driver (budget, observer, …).
func VoiceDriver(opts ...voice.Option) VoiceOption {
	return func(c *voiceConfig) { c.driver = append(c.driver, opts...) }
}

// Voice builds a driver for a spoken session over live: its tools are what the voice column of the
// permission tree offers when the session opens, every call is decided in that column, and an answer
// to one of its asks is never remembered. It shares this workspace's persona, so a voice
// conversation is the same assistant the terminal and the app talk to — reachable through a
// narrower door.
//
// The cage is built per session, as an agent's is per run: an edit of the voice column, or a reload
// that brings a tool in or takes one away, holds from the next wake word without a restart, and
// VoiceTools reports what that session will have. A session already talking keeps the tools it
// opened with — a live session declares them once — while every call it makes is still decided in
// the column as it stands now.
func (w *Workspace) Voice(live agentkit.LiveLLM, opts ...VoiceOption) *voice.Driver {
	var cfg voiceConfig
	for _, o := range opts {
		o(&cfg)
	}
	cage := func() agentkit.ToolSet {
		c, err := w.cage(permtree.Voice)
		if err != nil {
			w.log.Error("voice cage", "err", err)
			return agentkit.ToolSet{}
		}
		return c
	}
	persona := resolvePersona(w.dir, w.log) + "\n" + voiceRider
	driver := append([]voice.Option{
		// Built per session, so a spoken conversation sees the notes the assistant has written since
		// the daemon started — the same picture a typed one gets, which it did not have before.
		voice.WithSystemFunc(func(speaker string, tools agentkit.ToolSet) string {
			return composePrompt(persona+addressing(speaker), w.mem, tools)
		}),
		voice.WithLogger(w.log.With("component", "voice")),
		// The same leak scan every typed session's tool results pass (runtime.WithResultFilter).
		voice.WithResultFilter(w.sec.scanner.RedactResult),
		voice.WithToolContext(func(ctx context.Context) context.Context { return permtree.WithHolder(ctx, permtree.Voice) }),
	}, cfg.driver...)
	return voice.New(live, cage, w.perms, w.perms, cfg.approver, driver...)
}

// startVoice builds this workspace's voice session manager. Nil host LLM means the process was not
// configured for speech, and then there is nothing to manage — a satellite connecting to it gets
// told so rather than opening a session that cannot talk. Its asks go to the same devices
// everything else's do.
func (w *Workspace) startVoice(live agentkit.LiveLLM, approver gate.Approver) {
	if live == nil {
		return
	}
	w.voice = voice.NewManager(w.Voice(live, VoiceApprover(approver)), w.log)
}

// VoiceSessions returns the manager for spoken sessions, or nil when this process has no live model
// configured. Callers check for nil rather than being handed a manager that cannot start anything.
func (w *Workspace) VoiceSessions() *voice.Manager { return w.voice }

// VoiceTools reports the tools a spoken session is offered, sorted, so a caller can show the user
// what it is actually able to do. An always-on microphone should not have to be taken on trust.
func (w *Workspace) VoiceTools() []string {
	caged, err := w.cage(permtree.Voice)
	if err != nil {
		return nil
	}
	return toolNames(caged)
}

// Voices are the enrolled speakers of this workspace, used to tell who is talking to a satellite.
// Never nil: a workspace where nobody has enrolled is an empty set, not a missing one.
func (w *Workspace) Voices() *speaker.Profiles { return w.voices }
