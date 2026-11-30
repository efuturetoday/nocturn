package hitl_test

import (
	"context"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/hitl"
)

func TestOutcomeOf(t *testing.T) {
	for _, tt := range []struct {
		ok       bool
		recall   gate.Recall
		err      error
		want     hitl.Outcome
		answered bool
	}{
		{true, gate.RecallNever, nil, hitl.Once, true},
		{true, gate.RecallSession, nil, hitl.Timed, true},
		{true, gate.RecallAlways, nil, hitl.Always, true},
		{false, gate.RecallNever, nil, hitl.Denied, true},
		{false, gate.RecallNever, hitl.ErrApprovalTimeout, hitl.Expired, false},
		{false, gate.RecallNever, context.Canceled, hitl.Cancelled, false},
	} {
		got := hitl.OutcomeOf(tt.ok, tt.recall, tt.err)
		if got != tt.want || got.Answered() != tt.answered {
			t.Errorf("OutcomeOf(%v, %v, %v) = %s (answered %v), want %s (%v)", tt.ok, tt.recall, tt.err, got, got.Answered(), tt.want, tt.answered)
		}
	}
}

// A record says what was asked and how it ended; only a remembered yes names what it remembered.
func TestRecordOf(t *testing.T) {
	d := hitl.Detail{Ws: "main", Holder: "agent:backup", Secret: "s"}
	act := gate.Action{Tool: "http_write", Kind: "net", Target: "api.example.com"}
	wide := gate.Grant{Kind: "net", Target: "*.example.com"}
	r := hitl.RecordOf(d, act, "url=x", true, wide, gate.RecallAlways, nil)
	if r != (hitl.Record{Holder: "agent:backup", Tool: "http_write", Kind: "net", Target: "api.example.com", Secret: "s", Args: "url=x",
		Outcome: hitl.Always, Remembered: "*.example.com"}) {
		t.Errorf("record = %+v", r)
	}
	if r := hitl.RecordOf(d, act, "", true, wide, gate.RecallNever, nil); r.Outcome != hitl.Once || r.Remembered != "" {
		t.Errorf("once = %+v, want nothing remembered", r)
	}
	if r := hitl.RecordOf(d, act, "", false, gate.Grant{}, gate.RecallNever, nil); r.Outcome != hitl.Denied || r.Remembered != "" {
		t.Errorf("no = %+v", r)
	}
}
