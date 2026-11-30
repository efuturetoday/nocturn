package voice

import (
	"context"
	"sync"
)

// inflight holds one cancel per running tool call, so the provider withdrawing a call can stop the
// work it started. Written by the event loop, which registers each call as it dispatches it and
// withdraws, and by each call's own goroutine, which releases itself. The zero value is empty and
// ready.
type inflight struct {
	mu      sync.Mutex
	cancels map[string]context.CancelFunc
}

// running is how many calls are in flight. The silence timer needs to ask, and a WaitGroup can only
// be waited on: a reply that finished while a tool is still working is not the end of anything.
func (f *inflight) running() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.cancels)
}

// start registers a call and returns the ctx its work runs under.
func (f *inflight) start(ctx context.Context, id string) context.Context {
	ctx, cancel := context.WithCancel(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cancels == nil {
		f.cancels = map[string]context.CancelFunc{}
	}
	f.cancels[id] = cancel
	return ctx
}

// finish releases a call's registration, cancelling it so the context is never leaked.
func (f *inflight) finish(id string) {
	f.mu.Lock()
	cancel := f.cancels[id]
	delete(f.cancels, id)
	f.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// cancel stops the named calls and reports which were actually running.
func (f *inflight) cancel(ids []string) []string {
	f.mu.Lock()
	var hit []string
	for _, id := range ids {
		if cancel, ok := f.cancels[id]; ok {
			delete(f.cancels, id)
			hit = append(hit, id)
			defer cancel()
		}
	}
	f.mu.Unlock()
	return hit
}
