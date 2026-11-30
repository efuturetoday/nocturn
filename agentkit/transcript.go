package agentkit

import "sync"

// transcript is a conversation's durable history and where it is kept. It holds only what is worth
// keeping: the user's inputs and what the turns produced, never the system prompt (that is put in
// front of it anew each turn). Without a store it lives in memory only.
type transcript struct {
	mu    sync.Mutex
	msgs  []Message
	store Store  // nil = in-memory only
	id    string // the key in store
	log   Logger
}

// openTranscript starts a transcript under id, loading what the store already holds for it. A load
// that fails is logged and the conversation starts empty: losing an old transcript is better than
// refusing to talk.
func openTranscript(store Store, id string, log Logger) *transcript {
	t := &transcript{store: store, id: id, log: log}
	if !t.persistent() {
		return t
	}
	msgs, err := store.Load(id)
	if err != nil {
		log.Warn("agentkit: load history failed", "id", id, "err", err)
		return t
	}
	t.msgs = msgs
	return t
}

func (t *transcript) persistent() bool { return t.store != nil && t.id != "" }

// append adds msgs to the end of the history.
func (t *transcript) append(msgs ...Message) {
	if len(msgs) == 0 {
		return
	}
	t.mu.Lock()
	t.msgs = append(t.msgs, msgs...)
	t.mu.Unlock()
}

// snapshot returns a copy of the history, safe to hand on while the transcript keeps growing.
func (t *transcript) snapshot() []Message {
	t.mu.Lock()
	defer t.mu.Unlock()
	cp := make([]Message, len(t.msgs))
	copy(cp, t.msgs)
	return cp
}

// persist saves the whole history to the store. A failed save is logged, not returned: the turn has
// already happened and its answer reached the consumer, so failing it now would help nobody.
func (t *transcript) persist() {
	if !t.persistent() {
		return
	}
	if err := t.store.Save(t.id, t.snapshot()); err != nil {
		t.log.Warn("agentkit: persist failed", "id", t.id, "err", err)
	}
}
