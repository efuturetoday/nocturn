package voice

import (
	"slices"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
)

// render flattens messages to "role:text" so a table can state a transcript in one line.
func render(msgs []agentkit.Message) []string {
	out := make([]string, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, string(m.Role)+":"+m.Content)
	}
	return out
}

func TestTranscript(t *testing.T) {
	type step func(*transcript)
	user := func(s string) step { return func(tr *transcript) { tr.append(agentkit.RoleUser, s) } }
	model := func(s string) step { return func(tr *transcript) { tr.append(agentkit.RoleAssistant, s) } }
	turnDone := func(tr *transcript) { tr.commit() }
	bargeIn := func(tr *transcript) { tr.discardPartial() }

	tests := []struct {
		name  string
		seed  []agentkit.Message
		steps []step
		want  []string
	}{
		{
			name:  "deltas join into one message",
			steps: []step{user("what is "), user("the time")},
			want:  []string{"user:what is the time"},
		},
		{
			name:  "the first delta decides the order, not the last",
			steps: []step{user("hi"), model("hello"), user(" there")},
			want:  []string{"user:hi there", "assistant:hello"},
		},
		{
			name:  "the model may speak first",
			steps: []step{model("good morning"), user("morning")},
			want:  []string{"assistant:good morning", "user:morning"},
		},
		{
			name:  "blank text is no message",
			steps: []step{user("  "), model(" ok ")},
			want:  []string{"assistant:ok"},
		},
		{
			name:  "turns stay separate messages",
			steps: []step{user("a"), turnDone, user("b")},
			want:  []string{"user:a", "user:b"},
		},
		{
			name:  "a barge-in drops the half-spoken reply and keeps the question",
			steps: []step{user("what is the "), model("the weather is"), bargeIn, user("time")},
			want:  []string{"user:what is the time"},
		},
		{
			name:  "a barge-in cannot reach a reply already committed",
			steps: []step{model("done"), turnDone, bargeIn},
			want:  []string{"assistant:done"},
		},
		{
			name:  "the model speaks again after a barge-in",
			steps: []step{model("the weather"), bargeIn, user("no, the time"), model("noon")},
			want:  []string{"user:no, the time", "assistant:noon"},
		},
		{
			name:  "the seed comes first",
			seed:  []agentkit.Message{{Role: agentkit.RoleUser, Content: "earlier"}},
			steps: []step{user("hello")},
			want:  []string{"user:earlier", "user:hello"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tr := newTranscript(tt.seed)
			for _, s := range tt.steps {
				s(tr)
			}
			if got := render(tr.messages()); !slices.Equal(got, tt.want) {
				t.Errorf("messages = %q, want %q", got, tt.want)
			}
		})
	}
}

// commit reports only what it closed, which is what the observer is told at each turn.
func TestTranscript_CommitReportsOnlyTheTurn(t *testing.T) {
	tr := newTranscript([]agentkit.Message{{Role: agentkit.RoleUser, Content: "earlier"}})
	tr.append(agentkit.RoleUser, "hello")
	if got, want := render(tr.commit()), []string{"user:hello"}; !slices.Equal(got, want) {
		t.Errorf("commit = %q, want %q", got, want)
	}
	if got := tr.commit(); len(got) != 0 {
		t.Errorf("second commit = %q, want nothing", render(got))
	}
}

// The seed belongs to the caller. Appending into its spare capacity would rewrite a conversation
// the caller still holds.
func TestTranscript_LeavesTheSeedAlone(t *testing.T) {
	seed := make([]agentkit.Message, 1, 4)
	seed[0] = agentkit.Message{Role: agentkit.RoleUser, Content: "earlier"}
	tr := newTranscript(seed)
	tr.append(agentkit.RoleUser, "hello")
	tr.messages()
	if spare := seed[:2][1]; spare.Content != "" {
		t.Errorf("the seed's spare capacity was written: %+v", spare)
	}
}
