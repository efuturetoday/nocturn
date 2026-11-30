package main

import (
	"bufio"
	"context"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit/gate"
)

// The command line offers the answers every surface offers (gate.Answers) under one key each: o, y
// and a on the exact target, numbers for the widenings, anything else refuses.
func TestStdinApprover_Keys(t *testing.T) {
	act := gate.Action{Kind: "net", Target: "api.example.com"}
	suggest := []gate.Grant{{Kind: "net", Target: "*.example.com"}}
	exact := gate.Grant{Kind: "net", Target: "api.example.com"}
	for _, tc := range []struct {
		in      string
		ceiling gate.Recall
		ok      bool
		grant   gate.Grant
		recall  gate.Recall
	}{
		{"o\n", gate.RecallAlways, true, exact, gate.RecallNever},
		{"y\n", gate.RecallAlways, true, exact, gate.RecallSession},
		{"A\n", gate.RecallAlways, true, exact, gate.RecallAlways},
		{"1\n", gate.RecallAlways, true, suggest[0], gate.RecallAlways},
		{"1\n", gate.RecallSession, true, suggest[0], gate.RecallSession},  // clamped, as on the phone
		{"a\n", gate.RecallSession, false, gate.Grant{}, gate.RecallNever}, // not offered under the ceiling
		{"y\n", gate.RecallNever, false, gate.Grant{}, gate.RecallNever},   // only "once" survives
		{"n\n", gate.RecallAlways, false, gate.Grant{}, gate.RecallNever},
		{"\n", gate.RecallAlways, false, gate.Grant{}, gate.RecallNever},
	} {
		s := &stdinApprover{in: bufio.NewReader(strings.NewReader(tc.in))}
		ok, g, r, err := s.Ask(context.Background(), act, tc.ceiling, suggest)
		if err != nil || ok != tc.ok || g != tc.grant || r != tc.recall {
			t.Errorf("%q under %v: %v %+v %v %v; want %v %+v %v", tc.in, tc.ceiling, ok, g, r, err, tc.ok, tc.grant, tc.recall)
		}
	}
}
