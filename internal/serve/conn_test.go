package serve

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/models"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// testConn builds a connection wired only for the transport paths under test: a buffered out channel
// (mirroring newConn's cap 64), a discard logger, and an empty registry. Fields a given test needs
// (broker, spaces) are set by the test itself. A zero Registry resolves nothing, which is exactly
// what a test that never names a workspace wants.
func testConn() *conn {
	h := newHub(defaultHeartbeat)
	h.models = testModels()
	return &conn{
		spaces:  &workspace.Registry{},
		hub:     h,
		log:     slog.New(slog.DiscardHandler),
		session: make(chan any, sessionQueue),
		control: make(chan any, 64),
	}
}

// testModels is the presets the tests' daemon offers: a text model by default, one that sees, and
// one that hears.
func testModels() *models.Catalog {
	c, err := models.New(models.Settings{Default: "text", Presets: []models.Preset{
		{Name: "text", Label: "Text", Model: "text-1"},
		{Name: "vision", Label: "Vision", Model: "vision-1", Images: true, Effort: true},
		{Name: "omni", Label: "Omni", Model: "omni-1", Audio: true},
	}})
	if err != nil {
		panic(err)
	}
	return c
}

// recv takes one message off either JSON queue, failing if none arrives — the handlers push
// synchronously to the buffered channels, so no writer goroutine is needed.
func recv(t *testing.T, c *conn) any {
	t.Helper()
	select {
	case msg := <-c.session:
		return msg
	case msg := <-c.control:
		return msg
	case <-time.After(time.Second):
		t.Fatal("expected a message on out, got none")
		return nil
	}
}

// recvError takes one message and asserts it is an ErrorEvent carrying want as a substring.
func recvError(t *testing.T, c *conn, want string) {
	t.Helper()
	msg := recv(t, c)
	e, ok := msg.(ErrorEvent)
	if !ok {
		t.Fatalf("message = %T, want serve.ErrorEvent", msg)
	}
	if e.Type != "error" {
		t.Errorf("Error.Type = %q, want %q", e.Type, "error")
	}
	if !contains(e.Text, want) {
		t.Errorf("Error.Text = %q, want to contain %q", e.Text, want)
	}
}

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func TestErrText(t *testing.T) {
	if got := errText(nil); got != "" {
		t.Errorf("errText(nil) = %q, want empty", got)
	}
	if got := errText(context.Canceled); got != context.Canceled.Error() {
		t.Errorf("errText(err) = %q, want %q", got, context.Canceled.Error())
	}
}

func TestNewError(t *testing.T) {
	e := newError("boom")
	if e.Type != "error" || e.Text != "boom" {
		t.Errorf("newError = %+v, want {error boom}", e)
	}
}

func TestConn_Send_EnqueuesOnBufferedChannel(t *testing.T) {
	c := testConn()
	c.send(context.Background(), "hi")
	if got := recv(t, c); got != "hi" {
		t.Errorf("received %v, want hi", got)
	}
}

// send must never block forever: when the writer can't take the message and ctx is already done, it
// returns instead of parking the producer.
func TestConn_Send_RespectsCtxCancel(t *testing.T) {
	c := &conn{log: slog.New(slog.DiscardHandler), control: make(chan any)} // unbuffered: send would block
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	done := make(chan struct{})
	go func() {
		c.send(ctx, "dropped")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("send did not return on a cancelled ctx — it blocked")
	}
	select {
	case msg := <-c.control:
		t.Fatalf("nothing should have been enqueued on a cancelled ctx, got %v", msg)
	default:
	}
}

// trySend drops silently when the buffer is full rather than blocking the broadcaster.
func TestConn_TrySend_DropsWhenFull(t *testing.T) {
	c := &conn{control: make(chan any, 1)}
	c.trySend("first")  // fills the buffer
	c.trySend("second") // dropped, must not block
	if got := <-c.control; got != "first" {
		t.Errorf("kept %v, want first (second must be dropped)", got)
	}
	select {
	case msg := <-c.control:
		t.Fatalf("buffer should be empty after the one kept message, got %v", msg)
	default:
	}
}

func TestDispatch_UnknownDomain_Error(t *testing.T) {
	c := testConn()
	c.dispatch(context.Background(), []byte(`{"cmd":"bogus.action"}`))
	recvError(t, c, "unknown domain")
}

func TestDispatch_BadCommandJSON_Error(t *testing.T) {
	c := testConn()
	c.dispatch(context.Background(), []byte(`not json`))
	recvError(t, c, "bad command")
}

func TestConn_Workspace_UnknownReturnsError(t *testing.T) {
	c := testConn()
	w, ok := c.workspace(context.Background(), "nope")
	if ok || w != nil {
		t.Fatalf("workspace(unknown) = (%v, %v), want (nil, false)", w, ok)
	}
	recvError(t, c, "unknown workspace")
}

// wsPair returns the server side of a live WebSocket, as a conn with no writer running, and the
// client side that reads what it is sent.
func wsPair(t *testing.T, can capabilities) (*conn, *websocket.Conn) {
	t.Helper()
	accepted := make(chan *websocket.Conn, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		accepted <- ws
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)
	client, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { client.CloseNow() })
	ws := <-accepted
	t.Cleanup(func() { ws.CloseNow() })
	c := newConn(ws, &workspace.Registry{}, nil, nil, newHub(defaultHeartbeat), auth.Device{ID: "hallway", Name: "hallway"}, can, nil, nil,
		slog.New(slog.DiscardHandler))
	c.hub.add(c)
	return c, client
}

// A flood of broadcasts cannot take the room a device's own session needs: chat tokens fill the
// shared queue and are dropped there, and the state still arrives.
func TestHubAddress_SurvivesAFullBroadcastQueue(t *testing.T) {
	h := newHub(defaultHeartbeat)
	c := testConn()
	c.can, c.device = capabilitiesOf(auth.ClassApp), "phone"
	h.add(c)
	for len(c.control) < cap(c.control) {
		h.broadcast(ChatToken{Type: "chat.token"})
	}

	h.address("phone", streamSession, VoiceState{Type: "voice.state", State: "approval"})

	select {
	case got := <-c.session:
		if s, ok := got.(VoiceState); !ok || s.State != "approval" {
			t.Errorf("session queue holds %+v, want the approval state", got)
		}
	default:
		t.Fatal("the session's state was dropped behind the household's broadcasts")
	}
}

// What a device is told about its own session overtakes what is already queued for the household.
func TestWriter_TheSessionGoesFirst(t *testing.T) {
	c, client := wsPair(t, capabilitiesOf(auth.ClassApp))
	c.control <- ChatToken{Type: "chat.token"}
	c.session <- VoiceInterrupt{Type: "voice.interrupt"}
	go c.writer(t.Context())

	_, data, err := client.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "voice.interrupt") {
		t.Errorf("first message = %s, want the interrupt", data)
	}
}

// A device that does not take its own session's messages is disconnected, loudly, rather than shown
// a state that silently went missing.
func TestDeliver_AFullSessionQueueClosesTheConnection(t *testing.T) {
	c, client := wsPair(t, capabilitiesOf(auth.ClassAppliance))
	// No writer runs, so nothing drains: the queue fills exactly as behind a socket that has stopped.
	for range sessionQueue + 1 {
		c.hub.address("hallway", streamSession, VoiceState{Type: "voice.state", State: "listening"})
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, _, err := client.Read(ctx); err == nil || errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("the connection stayed open: %v", err)
	}
}
