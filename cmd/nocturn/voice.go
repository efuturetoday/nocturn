package main

import (
	"bufio"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/agentkit/gemini"
	"github.com/efuturetoday/nocturn/agentkit/openai"
	"github.com/efuturetoday/nocturn/internal/voice"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// The voice PoC harness: a browser microphone in, Gemini Live in the middle, the workspace's caged
// tools on the side. It exists to answer the questions that only show up in a real conversation —
// how a gated tool feels mid-sentence, whether the read-only cage is enough, what the round trip
// through this daemon actually costs in latency — before any firmware exists.
//
// It is deliberately NOT part of `serve`: no pairing, no bearer, no device registry, no hub. That
// is safe for exactly one reason, and the reason is the bind address below.

//go:embed voice.html
var voicePage []byte

// loopback is the only address this harness may listen on, and it is not configurable.
//
// The endpoint has no authentication, and the session it opens can read files and fetch URLs
// through the voice cage. On 0.0.0.0 that is unauthenticated read access to the workspace for
// anyone on the network, plus spend on the API key. Loopback is also what the browser needs
// anyway: getUserMedia requires a secure context, and http://127.0.0.1 qualifies where a LAN IP
// does not.
//
// When a real satellite arrives it is on the network, and then this endpoint needs a bearer AND a
// device class that cannot answer approvals: hitl's broker takes the FIRST answer, so a screenless
// device able to approve would outrace the phone it exists to defer to. Do not make this a flag.
const loopback = "127.0.0.1"

// wsReadLimit bounds one frame. Gemini's audio arrives base64'd inside JSON, which blows past
// coder/websocket's 32 KiB default and would close the connection mid-sentence.
const wsReadLimit = 4 << 20

// cmdVoice runs the harness. It returns a Unix exit code.
func cmdVoice(port int, wsName string) int {
	apiKey := os.Getenv("GEMINI_API_KEY")
	model := os.Getenv("GEMINI_LIVE_MODEL")
	if apiKey == "" || model == "" {
		fmt.Fprintln(os.Stderr, "set GEMINI_API_KEY and GEMINI_LIVE_MODEL (or a .env)")
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	log := newLogger(os.Stderr, slog.LevelInfo)
	ws, err := openWorkspace(wsName, log)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nocturn voice:", err)
		return 1
	}
	defer ws.Close()

	live := gemini.New(dialGemini, apiKey, model, gemini.WithLogger(agentkit.SlogLogger(log)))
	driver := ws.Voice(live, approvalExperiment(log)...)

	addr := fmt.Sprintf("%s:%d", loopback, port)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /voice", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(voicePage)
	})
	mux.HandleFunc("/voice/ws", func(w http.ResponseWriter, r *http.Request) {
		serveVoiceSocket(w, r, driver, log)
	})

	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()

	log.Info("voice harness listening — loopback only, no auth",
		"url", "http://"+addr+"/voice", "ws", ws.Name(), "tools", ws.VoiceTools())
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(os.Stderr, "nocturn voice:", err)
		return 1
	}
	return 0
}

// approvalExperiment wires the harness's one measurement knob, off unless asked for. What asks is
// the voice column of the permission tree (the network tools, by default); this says who answers:
//
//	NOCTURN_VOICE_APPROVE=terminal   answer each ask on this terminal
//	NOCTURN_VOICE_APPROVE=8s         auto-approve after a fixed delay
//
// Unset, nobody answers and an ask is refused. The delay variant is the more useful instrument of
// the two: it reproduces a human's latency on a second device without needing you to type while you
// are mid-sentence, and it repeats exactly, so two runs are comparable. The terminal variant is the
// honest one — you find out whether you can actually answer a prompt while a speaker is waiting on
// you.
func approvalExperiment(log *slog.Logger) []workspace.VoiceOption {
	mode := os.Getenv("NOCTURN_VOICE_APPROVE")
	if mode == "" {
		return nil
	}
	var approver gate.Approver = &stdinApprover{in: bufio.NewReader(os.Stdin)}
	if d, err := time.ParseDuration(mode); err == nil && d >= 0 {
		approver = delayedApprover{after: d, log: log}
	} else if mode != "terminal" {
		log.Warn("unknown NOCTURN_VOICE_APPROVE, using the terminal", "value", mode)
	}
	log.Warn("approval experiment armed — the voice column's asks are answered here", "approve", mode)
	return []workspace.VoiceOption{workspace.VoiceApprover(approver)}
}

// stdinApprover asks for approval by printing a line and reading the answer from stdin. It belongs
// to this harness alone: the chat is a full-screen UI that owns the terminal and asks in a modal, so
// a prompt written straight to stdout only makes sense here, where the loopback page is the UI and
// the terminal is otherwise idle.
type stdinApprover struct {
	in *bufio.Reader
}

var _ gate.Approver = (*stdinApprover)(nil)

func (s *stdinApprover) Ask(_ context.Context, a gate.Action, ceiling gate.Recall, suggest []gate.Grant) (bool, gate.Grant, gate.Recall, error) {
	// The same answers the phone and the terminal offer (gate.Answers): "o=once" survives every
	// ceiling, which is what keeps a capped action approvable at all.
	answers := gate.Answers(a, ceiling, suggest)
	keys := map[string]gate.Answer{}
	fmt.Print("\n  [approve] " + a.Kind)
	if a.Target != "" {
		fmt.Print(" → " + a.Target)
	}
	fmt.Print(" ? [")
	widenings := 0
	for i, ans := range answers {
		if i > 0 {
			fmt.Print(" / ")
		}
		key := map[string]string{"once": "o", "session": "y", "always": "a"}[ans.Name]
		if ans.Widens {
			widenings++
			key = strconv.Itoa(widenings)
			fmt.Printf("%s=%s %s", key, ans.Recall, ans.Grant.Target)
		} else {
			fmt.Printf("%s=%s", key, ans.Name)
		}
		keys[key] = ans
	}
	fmt.Print(" / N] ")

	line, _ := s.in.ReadString('\n')
	if ans, ok := keys[strings.ToLower(strings.TrimSpace(line))]; ok {
		return true, ans.Grant, ans.Recall, nil
	}
	return false, gate.Grant{}, gate.RecallNever, nil
}

// delayedApprover stands in for a human on a second device: it waits, then says yes.
//
// It approves unconditionally, which is why it may only ever exist behind the harness's experiment
// flag. What it measures is the WAIT — the silence in the conversation, what the model does with
// it, whether the user talks over it — not the decision.
type delayedApprover struct {
	after time.Duration
	log   *slog.Logger
}

var _ gate.Approver = delayedApprover{}

func (d delayedApprover) Ask(ctx context.Context, a gate.Action, _ gate.Recall, _ []gate.Grant) (bool, gate.Grant, gate.Recall, error) {
	d.log.Info("simulated approval pending", "kind", a.Kind, "target", a.Target, "after", d.after)
	select {
	case <-time.After(d.after):
		d.log.Info("simulated approval granted", "kind", a.Kind, "target", a.Target)
		// RecallNever: the next identical call must ask again, or the experiment measures one wait
		// and then silently stops measuring.
		return true, gate.Grant{Kind: a.Kind, Target: a.Target}, gate.RecallNever, nil
	case <-ctx.Done():
		return false, gate.Grant{}, gate.RecallNever, ctx.Err()
	}
}

// openWorkspace assembles the named workspace for the harness. The LLM endpoint is optional here:
// the voice cage holds no sub-agent tool, so nothing in a spoken session reaches a text model.
func openWorkspace(name string, log *slog.Logger) (*workspace.Workspace, error) {
	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		return nil, err
	}
	var llm agentkit.LLM
	if cfg.HasLLM() {
		llm = openai.New(cfg.BaseURL, cfg.APIKey, cfg.Model)
	}
	// The embedding config travels too, or a command that opens a workspace this way would find no
	// document store and report the feature as unconfigured when it is not.
	return workspace.Open(
		workspace.Host{LLM: llm, Embed: cfg.Embed, Log: log},
		name,
		filepath.Join(wsRoot, name),
	)
}

// serveVoiceSocket upgrades one browser connection and runs a session on it.
func serveVoiceSocket(w http.ResponseWriter, r *http.Request, driver *voice.Driver, log *slog.Logger) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: []string{"localhost*", "127.0.0.1*"}})
	if err != nil {
		log.Warn("voice: upgrade failed", "err", err)
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(wsReadLimit)

	log.Info("voice session opened")
	// Nothing is seeded: the harness starts a fresh conversation each time, so a measurement is
	// never coloured by whatever the last one talked about.
	// No speaker: the microphone here is a browser tab, and nothing has enrolled whoever is at it.
	msgs, err := driver.Run(r.Context(), &browserDevice{conn: conn, ctx: r.Context()}, nil, nil)
	if err != nil {
		log.Warn("voice session ended", "err", err)
	}
	log.Info("voice session closed", "messages", len(msgs))
	for _, m := range msgs {
		log.Info("transcript", "role", m.Role, "text", m.Content)
	}
}

// browserDevice is the satellite end over a browser WebSocket: binary frames carry PCM in both
// directions, text frames carry the one control signal.
//
// Play and Interrupt are called only from the driver's event loop — a single goroutine — which is
// what makes them safe without a write mutex (coder/websocket forbids concurrent writes). Recv runs
// on the driver's separate microphone pump, and reading concurrently with writing is allowed.
// Heard and Barged are never signalled: the browser client has no voice detector of its own, so a
// session there is bounded by its budget and by the tab closing, and an interruption is the model's
// to notice. Returning a nil channel is the correct "never" — a receive on it blocks forever, which is
// exactly what a device with nothing to report means.
func (b *browserDevice) Heard() <-chan struct{} { return nil }

func (b *browserDevice) Barged() <-chan struct{} { return nil }

type browserDevice struct {
	conn *websocket.Conn
	ctx  context.Context
}

var (
	_ voice.Device = (*browserDevice)(nil)
	_ voice.Sink   = (*browserDevice)(nil)
)

// Recv returns the next microphone chunk, skipping the text frames the page may send.
func (d *browserDevice) Recv(ctx context.Context) ([]byte, error) {
	for {
		typ, data, err := d.conn.Read(ctx)
		if err != nil {
			return nil, err
		}
		if typ == websocket.MessageBinary {
			return data, nil
		}
	}
}

// Play forwards model speech verbatim. No resampling: Gemini emits 24 kHz and the page opens its
// output AudioContext at exactly that rate. A fixed-rate satellite is where resampling belongs.
func (d *browserDevice) Play(pcm []byte) error {
	return d.conn.Write(d.ctx, websocket.MessageBinary, pcm)
}

// Waiting has nothing to show: the harness is a browser tab with no ring and no second device to
// approve on, so a pending approval is simply a pause.
func (d *browserDevice) Waiting(bool) error { return nil }

// Interrupt tells the page to drop everything it has queued but not yet played.
func (d *browserDevice) Interrupt() error {
	return d.conn.Write(d.ctx, websocket.MessageText, []byte(`{"type":"interrupt"}`))
}

// dialGemini is the coder/websocket-backed Transport the adapter dials through. It lives here, at
// the composition root, so internal/voice stays provider-blind and agentkit/gemini stays free of
// third-party dependencies.
func dialGemini(ctx context.Context, url string) (gemini.Transport, error) {
	conn, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		return nil, err
	}
	conn.SetReadLimit(wsReadLimit)
	return &geminiSocket{conn: conn}, nil
}

type geminiSocket struct{ conn *websocket.Conn }

func (g *geminiSocket) Send(ctx context.Context, frame []byte) error {
	return g.conn.Write(ctx, websocket.MessageText, frame)
}

func (g *geminiSocket) Recv(ctx context.Context) ([]byte, error) {
	_, data, err := g.conn.Read(ctx)
	return data, err
}

func (g *geminiSocket) Close() error { return g.conn.CloseNow() }
