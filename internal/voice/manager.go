package voice

import (
	"context"
	"log/slog"
	"sync"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/speaker"
)

// Manager owns the live voice sessions of a workspace, at most one per device.
//
// It exists so that a connection does not. A device's connection to the daemon stands for as long as
// the device is switched on, and carries everything — chat, approvals, reminders — while a spoken
// exchange lasts a minute and happens many times over that connection's life. Hanging the session
// off the connection would have made those two lifetimes the same one, and would have given the
// connection state it deliberately does not have.
//
// Unlike chat sessions, a voice session is NOT server-owned past its device. A chat turn survives a
// disconnect because its answer is still worth having when the client returns; audio is worth
// nothing with nobody to play it to, and a live model bills for every second of it. So a session
// ends when its device goes away — which is a decision recorded here, not a consequence of where an
// object happened to hang.
//
// No context is stored (Go: don't put a ctx in a struct). Each session keeps its own cancel and the
// Manager tracks it; CloseAll is the single global stop.
type Manager struct {
	driver *Driver
	log    *slog.Logger

	mu     sync.Mutex
	active map[string]*session // by device id
	wg     sync.WaitGroup      // one per running session; CloseAll waits so none outlives shutdown
	closed bool
}

// Ended is called when a session finishes, with whatever was said. The Manager does not persist the
// transcript itself: where a spoken conversation belongs — a chat store, a log, nowhere — is the
// consumer's decision, the same way agentkit leaves persistence to its consumer.
type Ended func(deviceID string, transcript []agentkit.Message, err error)

// NewManager builds a Manager over the driver every session runs on.
func NewManager(d *Driver, log *slog.Logger) *Manager {
	return &Manager{driver: d, log: log.With("component", "voice"), active: map[string]*session{}}
}

// Start opens a conversation for deviceID over dev, seeded with conv, and returns once it is
// running. The session's calls run under ctx's values (turnctx.WithDevice, say, so an approval names
// the room) but not under its cancellation: see below. Starting one for a device that already has one replaces it: a wake word during a
// conversation means the person is addressing the assistant again, not that they want two.
//
// ended is called from the session's own goroutine when it finishes, however it finishes.
// who reports the current speaker, and is consulted rather than captured: recognition keeps running
// while the conversation does. Nil means no microphone identifies anybody, which is every caller
// without speaker profiles behind it.
func (m *Manager) Start(ctx context.Context, deviceID string, out Sink, conv []agentkit.Message, who func() speaker.Identity, ended Ended) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	if prev := m.active[deviceID]; prev != nil {
		m.mu.Unlock()
		m.log.Info("restarting voice session", "device", deviceID)
		m.stop(deviceID)
		m.mu.Lock()
		if m.closed {
			m.mu.Unlock()
			return
		}
	}

	// ctx's values, never its cancellation: the caller's is the context of the connection that asked,
	// and the session must not end with it. A device holds two connections while a
	// dropped one times out, and it says the wake word again on the new one during exactly that window
	// — so a session parented on a connection would be cancelled by the OTHER connection's teardown,
	// moments after it started and often while the provider was still setting it up. The lifetime here
	// is the Manager's to end, and Stop/CloseAll are the only two things that may end it.
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	s := newSession(cancel)
	dev := s.device(out)
	m.active[deviceID] = s
	m.wg.Add(1)
	m.mu.Unlock()

	m.log.Info("voice session started", "device", deviceID)
	go func() {
		defer m.wg.Done()
		defer close(s.done)
		transcript, err := m.driver.Run(ctx, dev, conv, who)
		cancel() // release the context even when Run returned on its own

		m.mu.Lock()
		// Only clear the entry if it is still ours: a restart may already have replaced it, and
		// deleting blindly would leave the newer session untracked and unstoppable.
		if m.active[deviceID] == s {
			delete(m.active, deviceID)
		}
		m.mu.Unlock()

		m.log.Info("voice session ended", "device", deviceID, "messages", len(transcript), "err", err)
		if ended != nil {
			ended(deviceID, transcript, err)
		}
	}()
}

// Stop ends the device's session and waits for it to unwind. It is a no-op for a device with none.
//
// Waiting matters: the driver cancels a pending tool call as it tears down, and returning before
// that has happened would let an approval still sitting on somebody's phone answer a call that no
// longer exists.
func (m *Manager) Stop(deviceID string) { m.stop(deviceID) }

func (m *Manager) stop(deviceID string) {
	m.mu.Lock()
	s := m.active[deviceID]
	delete(m.active, deviceID)
	m.mu.Unlock()
	if s == nil {
		return
	}
	s.cancel()
	<-s.done
}

// Feed hands one chunk of microphone audio to the device's running conversation, dropping it if
// there is none or the queue is full.
//
// Dropping rather than blocking is the same reasoning as everywhere else on this path: the caller is
// a connection's read loop, and a read loop that waits stops serving everything else the device
// sends. A dropped frame costs a click; a stalled read loop costs the connection.
func (m *Manager) Feed(deviceID string, pcm []byte) {
	s := m.session(deviceID)
	if s == nil {
		return // no conversation is listening; the device is streaming into nothing
	}
	if !s.feed(pcm) {
		m.log.Debug("microphone frame dropped", "device", deviceID)
	}
}

// Heard reports that the device's detector picked up a voice. Dropped if one is already pending:
// the consumer only ever resets a timer, and two resets are the same as one.
func (m *Manager) Heard(deviceID string) {
	if s := m.session(deviceID); s != nil {
		s.hear()
	}
}

// Barge reports that the device stopped its speaker because somebody talked over the reply. Dropped
// if one is already pending: two reports cut the same reply.
func (m *Manager) Barge(deviceID string) {
	if s := m.session(deviceID); s != nil {
		s.barge()
	}
}

// Active reports whether the device has a conversation running.
func (m *Manager) Active(deviceID string) bool { return m.session(deviceID) != nil }

// session is the device's running conversation, or nil.
func (m *Manager) session(deviceID string) *session {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.active[deviceID]
}

// CloseAll ends every session and waits. After it, Start is a no-op — a manager that accepted a new
// session during shutdown would hold the daemon open on a conversation nobody can hear.
func (m *Manager) CloseAll() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	sessions := make([]*session, 0, len(m.active))
	for id, s := range m.active {
		sessions = append(sessions, s)
		delete(m.active, id)
	}
	m.mu.Unlock()

	m.log.Info("closing all voice sessions", "count", len(sessions))
	for _, s := range sessions {
		s.cancel()
	}
	m.wg.Wait()
}
