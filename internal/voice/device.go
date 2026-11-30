package voice

import (
	"context"
	"fmt"

	"github.com/efuturetoday/nocturn/agentkit"
)

// Device is the satellite end of a session: a microphone, a speaker, and the control signals a
// duplex conversation needs. A browser tab and an ESP32 implement the same handful of methods, which
// is why the PoC client is not throwaway work.
type Device interface {
	// Recv blocks for the next chunk of microphone PCM. It returns an error when the device
	// disconnects, which ends the session.
	Recv(ctx context.Context) ([]byte, error)
	// Play queues one chunk of model speech for the speaker.
	Play(pcm []byte) error
	// Interrupt tells the device to DROP whatever it has buffered but not yet played. Without it a
	// barge-in still lets the speaker finish answering a question the user already abandoned.
	Interrupt() error
	// Heard fires when the DEVICE's own voice detector picks up a voice — not when the model has
	// understood something. It is what tells a conversation that somebody is still there.
	//
	// It comes from the device because that is where the detector is, running on the echo-cancelled
	// microphone signal about 200 ms after a person starts. The model's transcript arrives later and
	// only for speech it made sense of, which is the wrong test for "is anyone still in the room".
	Heard() <-chan struct{}
	// Barged fires when the DEVICE stopped its own speaker because somebody talked over a reply. The
	// device has already dropped what it held; what is left to do is the same as when the model
	// reports an interruption — drop what is still on its way, and forget the reply that was cut.
	//
	// It is the device's to decide because it is the one in the room: its detector hears a voice over
	// the reply within a couple of hundred milliseconds, where the model notices only after a round
	// trip and its own turn-taking.
	Barged() <-chan struct{}
	// Waiting reports that the conversation is blocked on a human decision somewhere else — or that
	// it no longer is. It is called once when the first of a session's asks begins and once when the
	// last of them ends, never once per ask.
	//
	// Everything else a device shows it derives from what it observed itself, because a round trip is
	// slower than a person's sense of immediacy. This is the exception: an approval is happening on a
	// phone the device knows nothing about, and from where it stands the conversation merely stopped.
	Waiting(on bool) error
}

// Sink is the writing half of a device: where a session's speech and its one control signal go.
//
// A caller supplies only this, never a whole Device, because only the writing half is something it
// owns. The reading half belongs to the session — a standing connection outlives many conversations,
// so "the next chunk of microphone audio" means nothing without knowing which conversation is
// asking. The Manager therefore holds the microphone side itself and hands the driver a Device that
// joins the two.
type Sink interface {
	// Play queues one chunk of speech for the device.
	Play(pcm []byte) error
	// Interrupt tells the device to drop whatever it has buffered but not yet played.
	Interrupt() error
	// Waiting reports that the conversation is blocked on a human decision somewhere else — or that
	// it no longer is (once for the first ask, once when the last is answered: see Device).
	//
	// The device cannot work this out: an approval is happening on a phone it knows nothing about,
	// and from here the conversation merely goes quiet. Everything else a satellite shows it derives
	// from what it observed itself; this is the one state only the daemon can see.
	Waiting(on bool) error
}

// pump forwards microphone audio upstream until the device disconnects or ctx ends.
func pump(ctx context.Context, dev Device, sess agentkit.LiveSession) error {
	for {
		pcm, err := dev.Recv(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil // the session ended around us; not the device's fault
			}
			return fmt.Errorf("voice: device: %w", err)
		}
		if err := sess.SendAudio(ctx, pcm); err != nil {
			return fmt.Errorf("voice: uplink: %w", err)
		}
	}
}
