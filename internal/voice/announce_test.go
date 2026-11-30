package voice

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
)

// approverFunc answers an ask with whatever the test decides.
type approverFunc func(ctx context.Context, act gate.Action) (bool, error)

func (f approverFunc) Ask(ctx context.Context, act gate.Action, _ gate.Recall, _ []gate.Grant) (bool, gate.Grant, gate.Recall, error) {
	ok, err := f(ctx, act)
	return ok, gate.Grant{Kind: act.Kind, Target: act.Target}, gate.RecallNever, err
}

func TestAnnouncing_WithoutAnApproverIsNone(t *testing.T) {
	if a := announcing(nil, &stubSession{}, &stubDevice{}, slog.New(slog.DiscardHandler)); a != nil {
		t.Errorf("announcing(nil) = %v, want nil: an unattended session has nobody to wait for", a)
	}
}

func TestAnnouncingApprover(t *testing.T) {
	call := agentkit.LiveToolCall{ID: "c1", Tool: "http_read"}
	broken := errors.New("link down")
	tests := []struct {
		name     string
		inCall   bool // the ask comes from a live tool call
		act      gate.Action
		sendErr  error // the announcement to the model fails
		showErr  error // the device cannot show the wait
		wantNote string
		wantShow []bool
	}{
		{
			name:     "a call's ask is announced and shown",
			inCall:   true,
			act:      gate.Action{Kind: "net", Target: "example.org"},
			wantNote: "net example.org",
			wantShow: []bool{true, false},
		},
		{
			name:     "an ask without a target names only its kind",
			inCall:   true,
			act:      gate.Action{Kind: "http_read"},
			wantNote: ": http_read.",
			wantShow: []bool{true, false},
		},
		{
			name:     "an ask outside a call announces nothing",
			act:      gate.Action{Kind: "net", Target: "example.org"},
			wantShow: nil,
		},
		{
			name:     "a failed announcement does not stop the approval",
			inCall:   true,
			act:      gate.Action{Kind: "net", Target: "example.org"},
			sendErr:  broken,
			wantNote: "net example.org",
			wantShow: []bool{true, false},
		},
		{
			name:     "a device that cannot show the wait does not stop the approval",
			inCall:   true,
			act:      gate.Action{Kind: "net", Target: "example.org"},
			showErr:  broken,
			wantNote: "net example.org",
			wantShow: []bool{true, false},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sess, dev := &stubSession{fail: tt.sendErr}, &stubDevice{fail: tt.showErr}
			var shownDuring []bool
			inner := approverFunc(func(context.Context, gate.Action) (bool, error) {
				shownDuring = dev.shown() // what the device showed while the human decided
				return true, nil
			})
			ctx := t.Context()
			if tt.inCall {
				ctx = withCall(ctx, call)
			}

			ok, _, _, err := announcing(inner, sess, dev, slog.New(slog.DiscardHandler)).Ask(ctx, tt.act, gate.RecallNever, nil)
			if !ok || err != nil {
				t.Fatalf("Ask = %v, %v; want the inner approver's yes", ok, err)
			}

			notes := sess.results()
			switch {
			case tt.wantNote == "" && len(notes) != 0:
				t.Errorf("announced %+v, want nothing", notes)
			case tt.wantNote != "":
				if len(notes) != 1 {
					t.Fatalf("announced %d results, want one", len(notes))
				}
				n := notes[0]
				if n.ID != call.ID || n.Tool != call.Tool || !n.Pending || !strings.Contains(n.Result, tt.wantNote) {
					t.Errorf("note = %+v, want a pending answer to %s naming %q", n, call.ID, tt.wantNote)
				}
			}
			if got := dev.shown(); !slices.Equal(got, tt.wantShow) {
				t.Errorf("device shown %v, want %v", got, tt.wantShow)
			}
			if tt.wantShow != nil && !slices.Equal(shownDuring, []bool{true}) {
				t.Errorf("device showed %v while the human decided, want the wait on", shownDuring)
			}
		})
	}
}

// A session's calls run concurrently, so two asks can be out at once. The device is told the wait
// began with the first and ended with the last: answering one of two leaves the session waiting on
// a person, and saying otherwise would tell the room nothing is pending while something is.
func TestAnnouncingApprover_OverlappingAsksAreOneWait(t *testing.T) {
	dev := &stubDevice{}
	asked := make(chan struct{}, 2)
	release := map[string]chan struct{}{"a.example": make(chan struct{}), "b.example": make(chan struct{})}
	inner := approverFunc(func(_ context.Context, act gate.Action) (bool, error) {
		asked <- struct{}{}
		<-release[act.Target]
		return true, nil
	})
	a := announcing(inner, &stubSession{}, dev, slog.New(slog.DiscardHandler))

	done := make(chan struct{}, 2)
	for target := range release {
		go func() {
			ctx := withCall(t.Context(), agentkit.LiveToolCall{ID: target, Tool: "http_read"})
			_, _, _, _ = a.Ask(ctx, gate.Action{Kind: "net", Target: target}, gate.RecallNever, nil)
			done <- struct{}{}
		}()
	}
	<-asked
	<-asked

	close(release["a.example"])
	<-done
	if got := dev.shown(); !slices.Equal(got, []bool{true}) {
		t.Fatalf("with one ask still out the device was shown %v, want the wait on", got)
	}
	close(release["b.example"])
	<-done
	if got := dev.shown(); !slices.Equal(got, []bool{true, false}) {
		t.Errorf("device shown %v, want one wait, begun and ended", got)
	}
}
