package voice

import (
	"strings"

	"github.com/efuturetoday/nocturn/agentkit"
)

// transcript accumulates the provider's streamed transcription into whole messages. Deltas arrive
// mid-word, so text is joined and only committed at a turn boundary.
type transcript struct {
	done    []agentkit.Message
	partial map[agentkit.Role]*strings.Builder
	order   []agentkit.Role
}

func newTranscript(seed []agentkit.Message) *transcript {
	return &transcript{
		done:    append([]agentkit.Message(nil), seed...),
		partial: map[agentkit.Role]*strings.Builder{},
	}
}

func (t *transcript) append(role agentkit.Role, text string) {
	b, ok := t.partial[role]
	if !ok {
		b = &strings.Builder{}
		t.partial[role] = b
		t.order = append(t.order, role)
	}
	b.WriteString(text)
}

// commit closes the open messages in the order their first delta arrived — the user spoke before
// the model answered, and a transcript that lost that order would read backwards.
func (t *transcript) commit() []agentkit.Message {
	var out []agentkit.Message
	for _, role := range t.order {
		if text := strings.TrimSpace(t.partial[role].String()); text != "" {
			out = append(out, agentkit.Message{Role: role, Content: text})
		}
	}
	t.done = append(t.done, out...)
	t.partial = map[agentkit.Role]*strings.Builder{}
	t.order = nil
	return out
}

// discardPartial drops the half-spoken model reply on a barge-in while KEEPING what the user said —
// the interruption cut the answer, not the question.
func (t *transcript) discardPartial() {
	delete(t.partial, agentkit.RoleAssistant)
	for i, r := range t.order {
		if r == agentkit.RoleAssistant {
			t.order = append(t.order[:i], t.order[i+1:]...)
			break
		}
	}
}

// messages closes whatever is still open and returns the whole transcript, seed included. A session
// can end mid-turn, and what was said before the end is still worth keeping.
func (t *transcript) messages() []agentkit.Message {
	t.commit()
	return t.done
}
