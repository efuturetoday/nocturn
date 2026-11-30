package voice

import (
	"errors"
	"log/slog"
	"slices"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
)

// deviceBarged stands in a table of live events for the device reporting that it stopped its speaker
// over somebody talking (Device.Barged), which the driver's loop hands to bargeIn.
type deviceBarged struct{ agentkit.LiveEvent }

func TestConversationHandle(t *testing.T) {
	broken := errors.New("speaker unplugged")
	var (
		audio     = agentkit.LiveAudio{PCM: []byte{1}}
		bargeIn   = agentkit.LiveInterrupted{}
		turnDone  = agentkit.LiveTurnDone{}
		userSays  = func(s string) agentkit.LiveEvent { return agentkit.LiveUserText{Text: s} }
		modelSays = func(s string) agentkit.LiveEvent { return agentkit.LiveModelText{Text: s} }
	)
	tests := []struct {
		name   string
		devErr error
		events []agentkit.LiveEvent

		wantErr        string // the error that ends the session; empty: it carries on
		wantHungUp     bool
		wantPlayed     int
		wantInterrupts int
		wantSaid       []string
		wantAnswered   []string // id:result of what went back to the model
	}{
		{
			name:       "speech is played",
			events:     []agentkit.LiveEvent{audio, audio},
			wantPlayed: 2,
		},
		{
			name:       "a device that cannot play ends the session",
			devErr:     broken,
			events:     []agentkit.LiveEvent{audio},
			wantErr:    "voice: play: speaker unplugged",
			wantPlayed: 1,
		},
		{
			name:           "a barge-in flushes the device and drops the half-spoken reply",
			events:         []agentkit.LiveEvent{userSays("what is the "), modelSays("the weather"), bargeIn, userSays("time"), turnDone},
			wantInterrupts: 1,
			wantSaid:       []string{"user:what is the time"},
		},
		{
			name: "a reply the device cut short is dropped until the model ends it",
			events: []agentkit.LiveEvent{
				userSays("tell me a story"), modelSays("once upon"), audio, deviceBarged{},
				modelSays(" a time"), audio, audio, userSays(" no, the weather"), turnDone,
				modelSays("sunny"), audio, turnDone,
			},
			wantPlayed:     2,
			wantInterrupts: 1,
			wantSaid:       []string{"user:tell me a story no, the weather", "assistant:sunny"},
		},
		{
			name: "the model noticing the interruption too ends the cut",
			events: []agentkit.LiveEvent{
				modelSays("once"), audio, deviceBarged{}, audio, bargeIn, modelSays("yes?"), audio, turnDone,
			},
			wantPlayed:     2,
			wantInterrupts: 2,
			wantSaid:       []string{"assistant:yes?"},
		},
		{
			name: "talking over a reply already complete cuts nothing after it",
			events: []agentkit.LiveEvent{
				modelSays("done"), audio, turnDone, deviceBarged{}, userSays("and?"), modelSays("more"), audio, turnDone,
			},
			wantPlayed:     2,
			wantInterrupts: 1,
			wantSaid:       []string{"assistant:done", "user:and?", "assistant:more"},
		},
		{
			name:           "a device that cannot be interrupted ends the session",
			devErr:         broken,
			events:         []agentkit.LiveEvent{bargeIn},
			wantErr:        "voice: interrupt: speaker unplugged",
			wantInterrupts: 1,
		},
		{
			name:     "a finished turn is told to the observer in spoken order",
			events:   []agentkit.LiveEvent{userSays("hi"), modelSays("hello"), turnDone, modelSays("unfinished")},
			wantSaid: []string{"user:hi", "assistant:hello"},
		},
		{
			name:         "hang_up is answered and ends the session",
			events:       []agentkit.LiveEvent{agentkit.LiveToolCall{ID: "h1", Tool: hangUp}},
			wantHungUp:   true,
			wantAnswered: []string{"h1:ended"},
		},
		{
			name:         "any other call goes to the dispatcher", // which answers an unknown one
			events:       []agentkit.LiveEvent{agentkit.LiveToolCall{ID: "c1", Tool: "nope"}},
			wantAnswered: []string{"c1:"},
		},
		{
			name:   "withdrawing calls nobody runs is harmless",
			events: []agentkit.LiveEvent{agentkit.LiveCallsCancelled{IDs: []string{"x"}}},
		},
		{
			name:    "a provider error ends the session",
			events:  []agentkit.LiveEvent{agentkit.LiveError{Err: broken}},
			wantErr: "voice: session: speaker unplugged",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sess, dev, obs := &stubSession{}, &stubDevice{fail: tt.devErr}, &recorder{}
			log := slog.New(slog.DiscardHandler)
			c := &conversation{
				dev:      dev,
				sess:     sess,
				tr:       newTranscript(nil),
				calls:    &dispatcher{sess: sess, log: log},
				observer: obs,
				log:      log,
			}

			var err error
			for _, ev := range tt.events {
				if _, ok := ev.(deviceBarged); ok {
					err = c.bargeIn()
				} else {
					err = c.handle(t.Context(), ev)
				}
				if err != nil {
					break
				}
			}
			c.calls.wait()

			switch {
			case tt.wantHungUp:
				if !errors.Is(err, errHungUp) {
					t.Errorf("err = %v, want errHungUp", err)
				}
			case tt.wantErr == "" && err != nil:
				t.Errorf("err = %v, want the session to carry on", err)
			case tt.wantErr != "" && (err == nil || err.Error() != tt.wantErr):
				t.Errorf("err = %v, want %q", err, tt.wantErr)
			}
			if dev.played != tt.wantPlayed || dev.interrupts != tt.wantInterrupts {
				t.Errorf("played %d, interrupted %d; want %d, %d", dev.played, dev.interrupts, tt.wantPlayed, tt.wantInterrupts)
			}
			if !slices.Equal(obs.said, tt.wantSaid) {
				t.Errorf("observer heard %q, want %q", obs.said, tt.wantSaid)
			}
			var answered []string
			for _, r := range sess.results() {
				answered = append(answered, r.ID+":"+r.Result)
			}
			if !slices.Equal(answered, tt.wantAnswered) {
				t.Errorf("answered %q, want %q", answered, tt.wantAnswered)
			}
		})
	}
}
