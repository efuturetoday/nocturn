package voice

import (
	"context"
	"errors"

	"github.com/efuturetoday/nocturn/agentkit"
)

// errSessionOver ends a session's Recv without implying the device went away. The driver treats a
// Recv error as the end of the conversation, which is exactly right here — and the connection
// underneath is untouched, ready for the next wake word.
var errSessionOver = errors.New("voice: session ended")

// session is one running conversation: the handle that stops it, and the microphone queue the
// connection feeds.
type session struct {
	cancel context.CancelFunc
	done   chan struct{}
	mic    chan []byte
	// The device's own detector reporting a voice. Depth one and never blocking: what matters is
	// THAT someone spoke, not how many times, and the only consumer resets a timer on it.
	heard chan struct{}
	// The device's report that it stopped its speaker over a person talking. Depth one, like heard:
	// a second barge before the first is handled cuts the same reply.
	barged chan struct{}
}

func newSession(cancel context.CancelFunc) *session {
	return &session{
		cancel: cancel,
		done:   make(chan struct{}),
		// A second or so of speech. Deeper only hides a link that cannot keep up, and stale
		// microphone audio is worth less than knowing the link is congested.
		mic:    make(chan []byte, 48),
		heard:  make(chan struct{}, 1),
		barged: make(chan struct{}, 1),
	}
}

// feed queues one chunk of microphone audio, and reports false if the queue was full and the chunk
// was dropped.
func (s *session) feed(pcm []byte) bool {
	select {
	case s.mic <- pcm:
		return true
	default:
		return false
	}
}

// hear reports a voice on the device, and is dropped if one is already pending (see Manager.Heard).
func (s *session) hear() {
	select {
	case s.heard <- struct{}{}:
	default:
	}
}

// barge reports that the device cut a reply short, dropped if one is already pending
// (see Manager.Barge).
func (s *session) barge() {
	select {
	case s.barged <- struct{}{}:
	default:
	}
}

// device is the Device the driver sees for this session, writing to out.
func (s *session) device(out Sink) Device {
	return &deviceView{Sink: out, mic: s.mic, heard: s.heard, barged: s.barged, done: s.done}
}

// deviceView is the Device the driver sees: a caller's Sink for writing, this session's queue for
// reading. It exists for exactly one conversation, while the connection behind the Sink stands for
// as long as the device is switched on.
type deviceView struct {
	Sink
	mic    chan []byte
	heard  chan struct{}
	barged chan struct{}
	done   chan struct{}
}

var _ Observer = (*deviceView)(nil)

// Said and ToolRan pass what the session did on to the caller's Sink when it is an Observer too, so
// the Device the driver sees is one only then.
func (d *deviceView) Said(role agentkit.Role, text string) {
	if o, ok := d.Sink.(Observer); ok {
		o.Said(role, text)
	}
}

func (d *deviceView) ToolRan(name, args, result string, err error) {
	if o, ok := d.Sink.(Observer); ok {
		o.ToolRan(name, args, result, err)
	}
}

// Heard is the device's own voice detector, not the model's transcript.
//
// It arrives from the board within about 200 ms of someone starting to speak, against the model's
// transcript which only appears once something has been UNDERSTOOD. For deciding whether anyone is
// still there, the difference is the whole point.
func (d *deviceView) Heard() <-chan struct{} { return d.heard }

// Barged is the device having stopped its speaker over somebody talking.
func (d *deviceView) Barged() <-chan struct{} { return d.barged }

// Recv returns the next microphone chunk, or ends the session.
//
// A closed session reports errSessionOver rather than blocking: the driver's pump would otherwise
// sit on a queue nobody fills, and Run would only unwind when its budget expired.
func (d *deviceView) Recv(ctx context.Context) ([]byte, error) {
	select {
	case pcm := <-d.mic:
		return pcm, nil
	case <-d.done:
		return nil, errSessionOver
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
