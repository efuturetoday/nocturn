package voice

import (
	"context"
	"errors"
	"testing"
)

// The queue drops rather than blocks once it is full: its writer is a connection's read loop.
func TestSession_FeedDropsWhenFull(t *testing.T) {
	s := newSession(func() {})
	for i := range cap(s.mic) {
		if !s.feed([]byte{byte(i)}) {
			t.Fatalf("chunk %d dropped with room in the queue", i)
		}
	}
	if s.feed([]byte{0xFF}) {
		t.Error("a chunk was queued past the queue's depth")
	}
	if got := <-s.mic; got[0] != 0 {
		t.Errorf("first chunk out = %v, want the first one in", got)
	}
}

func TestSession_HearCollapsesRepeats(t *testing.T) {
	s := newSession(func() {})
	for range 3 {
		s.hear()
	}
	if got := len(s.heard); got != 1 {
		t.Errorf("pending voices = %d, want 1", got)
	}
}

func TestDeviceView_Recv(t *testing.T) {
	tests := []struct {
		name    string
		queued  []byte
		over    bool // the session has ended
		stopped bool // the caller's ctx is cancelled
		want    []byte
		wantErr error
	}{
		{name: "a queued chunk is handed over", queued: []byte{0x11}, want: []byte{0x11}},
		{name: "an ended session says so", over: true, wantErr: errSessionOver},
		{name: "a cancelled caller is told why", stopped: true, wantErr: context.Canceled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newSession(func() {})
			dev := s.device(&stubDevice{})
			if tt.queued != nil {
				s.feed(tt.queued)
			}
			if tt.over {
				close(s.done)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tt.stopped {
				cancel()
			}
			got, err := dev.Recv(ctx)
			if !errors.Is(err, tt.wantErr) || string(got) != string(tt.want) {
				t.Errorf("Recv = %v, %v; want %v, %v", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

// The view plays through the caller's Sink and reports the session's own detector.
func TestDeviceView_JoinsTheSinkAndTheSession(t *testing.T) {
	s, out := newSession(func() {}), &stubDevice{}
	dev := s.device(out)
	if err := dev.Play([]byte{1}); err != nil || out.played != 1 {
		t.Errorf("Play reached the sink %d times (err %v), want once", out.played, err)
	}
	s.hear()
	select {
	case <-dev.Heard():
	default:
		t.Error("a voice heard by the session did not reach the view")
	}
}

func TestSession_BargeCollapsesRepeats(t *testing.T) {
	s := newSession(func() {})
	for range 3 {
		s.barge()
	}
	if got := len(s.barged); got != 1 {
		t.Errorf("pending barges = %d, want 1", got)
	}
}
