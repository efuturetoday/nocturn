package voice

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
)

// fired reports whether the window has expired, without waiting for it.
func fired(s *silence) bool {
	select {
	case <-s.expired():
		return true
	default:
		return false
	}
}

func TestSilence(t *testing.T) {
	const window = 10 * time.Second
	type event struct {
		ev   agentkit.LiveEvent
		busy bool
	}
	var (
		reply    = event{ev: agentkit.LiveTurnDone{}}
		replyBut = event{ev: agentkit.LiveTurnDone{}, busy: true} // a tool is still working
	)
	tests := []struct {
		name   string
		window time.Duration
		events []event
		heard  bool // the device's detector picks up a voice after the events
		want   bool
	}{
		{name: "nothing happened", window: window},
		{name: "a finished reply starts it", window: window, events: []event{reply}, want: true},
		{name: "not while a tool is in flight", window: window, events: []event{replyBut}},
		{name: "a reply after the tool came back starts it", window: window, events: []event{replyBut, reply}, want: true},
		{name: "speech stops it", window: window, events: []event{reply, {ev: agentkit.LiveAudio{}}}},
		{name: "the person's words stop it", window: window, events: []event{reply, {ev: agentkit.LiveUserText{Text: "and"}}}},
		{name: "a tool call stops it", window: window, events: []event{reply, {ev: agentkit.LiveToolCall{ID: "c1"}}}},
		{name: "a voice on the device stops it", window: window, events: []event{reply}, heard: true},
		{name: "a busy reply leaves a stopped window stopped", window: window, events: []event{reply, {ev: agentkit.LiveToolCall{}}, replyBut}},
		{name: "a zero window never hangs up", events: []event{reply}},
		{name: "a negative window never hangs up", window: -time.Second, events: []event{reply}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := newSilence(tt.window)
				for _, e := range tt.events {
					s.after(e.ev, e.busy)
				}
				if tt.heard {
					s.stop()
				}
				time.Sleep(window + time.Second) // the bubble's clock: no real time passes
				if got := fired(s); got != tt.want {
					t.Errorf("expired = %v, want %v", got, tt.want)
				}
			})
		})
	}
}

// A window that expired unread must not cut the next one short: a fresh reply gets the whole window.
func TestSilence_ARestartGetsTheWholeWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const window = 10 * time.Second
		s := newSilence(window)
		s.after(agentkit.LiveTurnDone{}, false)
		time.Sleep(window + time.Second) // expired, and nobody read it

		s.after(agentkit.LiveTurnDone{}, false)
		time.Sleep(window / 2)
		if fired(s) {
			t.Fatal("expired halfway through a fresh window")
		}
		time.Sleep(window)
		if !fired(s) {
			t.Error("did not expire at the end of the fresh window")
		}
	})
}
