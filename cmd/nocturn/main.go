// Command nocturn is a terminal chat driven by agentkit Sessions, their tools gated by
// agentkit/gate with human approval on the terminal, and conversations persisted and
// multiplexed by internal/chat — all composed per workspace by internal/workspace.
//
// Reads OPENAI_BASE_URL / OPENAI_API_KEY / OPENAI_MODEL (loads .env).
// Run: go run ./cmd/nocturn
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"time"

	"github.com/joho/godotenv"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/agentkit/gemini"
	"github.com/efuturetoday/nocturn/agentkit/openai"
	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/devicepush"
	"github.com/efuturetoday/nocturn/internal/hitl"
	"github.com/efuturetoday/nocturn/internal/imagegen"
	"github.com/efuturetoday/nocturn/internal/library"
	"github.com/efuturetoday/nocturn/internal/models"
	"github.com/efuturetoday/nocturn/internal/push"
	"github.com/efuturetoday/nocturn/internal/serve"
	"github.com/efuturetoday/nocturn/internal/speaker"
	"github.com/efuturetoday/nocturn/internal/tools"
	"github.com/efuturetoday/nocturn/internal/tui"
	"github.com/efuturetoday/nocturn/internal/tui/logring"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// The transcribers are agentkit's, which cannot import the port in serve they play.
var (
	_ serve.Transcriber = (*openai.Transcriber)(nil)
	_ serve.Transcriber = (*gemini.Transcriber)(nil)
)

// dataRoot is everything nocturn persists outside a workspace: the workspaces themselves, the device
// registry, the terminal UI's log.
const (
	dataRoot   = "./nocturn-data"
	wsRoot     = dataRoot + "/workspaces"
	devicePath = dataRoot + "/devices.json"
)

// catalogOff is the NOCTURN_CATALOG_URL value that switches the library off entirely. A word, because
// the empty value is now "use the default" and a person who wants no catalog has to be able to say so.
const catalogOff = "off"

func main() {
	_ = godotenv.Load()
	os.Exit(dispatch(os.Args[1:]))
}

// runApp opens every workspace and runs either the interactive terminal assistant (serveAddr == "")
// or the out-of-band WebSocket daemon (serveAddr set). It returns a Unix exit code. Only this path
// needs the LLM endpoint — the light commands (auth, secret, ls) do not.
//
// serveOpts configure the daemon and are ignored by the terminal path, which has no socket to serve.
func runApp(serveAddr string, serveOpts ...serve.Option) int {
	cfg, err := loadConfig(os.Getenv)
	if err == nil && !cfg.HasLLM() {
		err = errNoEndpoint
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "nocturn:", err)
		return 1
	}
	model := cfg.Model

	// The daemon dies on SIGINT. The chat does not: it clears the terminal's ISIG, so Ctrl+C arrives
	// there as a keystroke that cancels the running TURN, and go-tui handles a real SIGINT itself by
	// stopping its loop. Deriving the app context from the signal here would cancel every session
	// mid-turn behind the UI's back.
	ctx := context.Background()
	if serveAddr != "" {
		var stop context.CancelFunc
		ctx, stop = signal.NotifyContext(ctx, os.Interrupt)
		defer stop()
	}

	// Where the diagnostics go is decided by who is watching, and the two answers share no terminal.
	// The daemon writes to stderr, the operator's window into a running backend: tint-tinted on a
	// TTY, JSON when piped. The terminal UI owns the screen, so its diagnostics go to a file and
	// nothing is printed at all — which is what lets the level be INFO rather than the WARN a shared
	// terminal used to force. NOCTURN_LOG still wins either way.
	var logger *slog.Logger
	var ring *logring.Ring
	if serveAddr != "" {
		logger = newLogger(os.Stderr, slog.LevelInfo)
	} else {
		f, err := logFile(dataRoot)
		if err != nil {
			fmt.Fprintln(os.Stderr, "nocturn: log file:", err)
			return 1
		}
		// Discarded deliberately: this runs as the process leaves, the screen is already gone, and
		// the only place a complaint could go is the file that failed to close.
		defer func() { _ = f.Close() }()
		ring = logring.New(2000) // what Ctrl+L shows; the file is the full record
		logger = newLogger(f, slog.LevelInfo, ring)
	}

	catalog, err := models.Load(cfg.ModelsFile, models.Preset{Name: "default", Label: "Default", Model: model, Effort: true})
	if err != nil {
		logger.Error("model presets", "file", cfg.ModelsFile, "err", err)
		return 1
	}
	def, _ := catalog.Get("")
	model = def.Model // what a chat that names no preset runs on, for the start line and the terminal
	llm := models.NewRouter(catalog, func(p models.Preset) agentkit.LLM { return chatClient(cfg, p, logger) })

	// The terminal asks in a modal on the screen it owns; the daemon routes approvals out of band to
	// a connected device via the hitl broker, and wakes a backgrounded device with a push (APNs) when
	// none is attached. Both are gate.Approver — the runtime cannot tell them apart.
	var approver gate.Approver
	var broker *hitl.Broker
	var devices *auth.Store
	var embedder *speaker.Embedder
	var notifier tools.Notifier
	var ui tui.Deps
	if serveAddr == "" {
		ui = tui.Deps{
			Feed:     tui.NewFeed(),
			Approver: tui.NewApprover(),
			Ring:     ring,
			Model:    model,
		}
		approver = ui.Approver
		notifier = tui.NewNotifier(ui.Feed) // a proactive notify becomes a notice in the transcript
	} else {
		devices, err = auth.New(devicePath)
		if err != nil {
			logger.Error("device store", "err", err)
			return 1
		}
		ensureCLICredential(devices, logger)

		// One embedder for the daemon: the checkpoint is tens of megabytes and immutable once parsed,
		// so a second copy per workspace would buy nothing. Absent when unconfigured, and absence is
		// the whole handling — recognition then reports an unknown speaker and everything else runs as
		// it did before.
		if path := cfg.SpeakerModel; path != "" {
			embedder, err = speaker.Open(path)
			if err != nil {
				logger.Error("speaker model", "path", path, "err", err)
				return 1
			}
			logger.Info("speaker recognition enabled", "model", path)
		} else {
			// Absence is a statement, and it belongs in the log as much as its opposite: otherwise an
			// assistant that never mentions who is speaking reads as broken rather than as unconfigured.
			logger.Info("speaker recognition off — set NOCTURN_SPEAKER_MODEL to enable it; " +
				"the whoami tool is not registered until then")
		}
		pushLog := logger.With("component", "push")
		senders := pushSenders(devices, pushLog) // empty when no provider is configured
		broker = hitl.NewBroker(devicepush.NewWaker(devices, senders, pushLog), logger)
		approver = broker
		notifier = devicepush.NewNotifier(devices, senders, pushLog)
	}
	master := buildMaster(logger)
	// Proactive messages route by device presence, the same signal that routes approvals. The broker
	// holds it; nil in terminal mode (no daemon), where every notification takes the print path.
	// AnyActive is nil-tolerant, so this needs no guard: in terminal mode there is no broker and it
	// reports nobody in the foreground, which is exactly right — every notification takes the print
	// path.
	active := broker.AnyActive
	embedCfg := cfg.Embed
	if embedCfg.Configured() {
		logger.Info("document search enabled", "model", embedCfg.Model, "dims", embedCfg.Dims)
	}

	// Speech and document search are both opt-in per process. Without a live model, a device asking
	// for a spoken session is told so rather than left waiting for audio that cannot come; without an
	// embedding endpoint, knowledge_search does not exist rather than failing on every call.
	host := workspace.Host{
		LLM: llm, Live: liveModel(cfg, logger), Approver: approver, Master: master,
		Notifier: notifier, Active: active, Speaker: embedder, Embed: embedCfg,
		Attachments: cfg.Attachments, HistoryImages: catalog.HistoryImages(), SSH: cfg.SSH, Show: cfg.Show, Log: logger,
	}
	if host.Painter, host.ImageModel, err = imageModel(cfg, catalog, logger); err != nil {
		logger.Error("image model", "file", cfg.ModelsFile, "err", err)
		return 1
	}
	if devices != nil {
		host.RemoteDevices = serve.RemoteAgents(devices)
	}

	// The terminal takes the screen BEFORE any of this runs — opening a workspace does vault work
	// and MCP handshakes over the network, and a second of a live terminal nobody owns is a second
	// of the user's keystrokes being echoed by the shell and lost.
	if serveAddr == "" {
		return runTUI(ctx, ui, host, model)
	}

	spaces, err := workspace.NewRegistry(host, wsRoot)
	if err != nil {
		logger.Error("open workspaces", "err", err)
		return 1
	}
	if serveAddr != "" {
		logger.Info("nocturn daemon starting", "addr", serveAddr, "workspaces", spaces.Len(), "model", model)
		// serve.Serve wires each workspace's chat subscriptions and only then starts its agent
		// schedulers, so a scheduled firing can never race the subscription wiring.
		// Keep the command line's own credential true after the registry is edited from a phone or a
		// browser. Forgetting that row is a legitimate thing to want — it is how a leaked cli-bearer is
		// revoked — but without this it would also disable `nocturn pair` until the next restart, which
		// is the least convenient moment to discover a restart is needed. The daemon stays the only
		// writer of that file; ensureCLICredential is idempotent, so this costs a lookup when nothing
		// relevant changed.
		serveOpts = append(serveOpts, serve.OnDevicesChanged(func() {
			ensureCLICredential(devices, logger)
		}))
		// The curated catalog (loadConfig decides whether there is one). Nothing is fetched here — the
		// first request leaves the machine when a device asks for the list — so a daemon whose owner
		// never opens the library still talks to nobody about it.
		// Prometheus' view of the daemon, behind a token of its own: it names installed MCP servers.
		// Read here, where it is used, like the other credentials.
		if token := os.Getenv("NOCTURN_METRICS_TOKEN"); token != "" {
			serveOpts = append(serveOpts, serve.WithMetrics(token))
			logger.Info("metrics enabled", "path", "/metrics")
		}
		if url := cfg.CatalogURL; url != "" {
			serveOpts = append(serveOpts, serve.WithLibrary(
				library.New(library.Source{URL: url}, dataRoot, logger),
			))
			logger.Info("library enabled", "catalog", url)
		}
		if opt := voiceNotes(cfg, logger); opt != nil {
			serveOpts = append(serveOpts, opt)
		}
		if err := serve.Serve(ctx, serveAddr, spaces, devices, broker, embedder, catalog, logger, serveOpts...); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("serve", "err", err)
			return 1
		}
		return 0
	}
	return 0
}

// runTUI draws the terminal chat, opening the workspaces behind the first frame. The order inside
// the opener is load-bearing: the UI's sinks must be registered before any session can open,
// because the chat manager snapshots its event sink when a session's pump starts — an agent firing
// first would stream into nothing.
func runTUI(ctx context.Context, ui tui.Deps, host workspace.Host, model string) int {
	err := tui.Run(ctx, ui, func(ctx context.Context) (tui.Workspace, error) {
		spaces, err := workspace.NewRegistry(host, wsRoot)
		if err != nil {
			return nil, err
		}
		ws, ok := spaces.Get(workspace.DefaultWorkspace)
		if !ok {
			return nil, fmt.Errorf("workspace %q is missing", workspace.DefaultWorkspace)
		}
		ui.Feed.Attach(ws)
		for _, space := range spaces.Snapshot() {
			go space.StartAgents(ctx)
		}
		host.Log.Info("nocturn chat starting", "workspaces", spaces.Len(), "model", model)
		return ws, nil
	})
	if err == nil {
		return 0
	}
	fmt.Fprintln(os.Stderr, "nocturn:", err)
	if errors.Is(err, tui.ErrNoTerminal) {
		fmt.Fprintln(os.Stderr, "run `nocturn serve` for the daemon")
		return 2
	}
	return 1
}

// chatClient is the client one model preset runs on: the OpenAI-compatible endpoint with the preset's
// model id, told what that model takes.
func chatClient(cfg appConfig, p models.Preset, log *slog.Logger) agentkit.LLM {
	opts := []openai.Option{
		openai.WithEffort(agentkit.Effort(cfg.Effort)),
		openai.WithLogger(agentkit.SlogLogger(log)),
	}
	if p.Images {
		opts = append(opts, openai.WithImages())
	}
	if p.Audio {
		opts = append(opts, openai.WithAudio())
	}
	if !p.Effort {
		opts = append(opts, openai.WithoutEffort())
	}
	return openai.New(cfg.BaseURL, cfg.APIKey, p.Model, opts...)
}

// paintTimeout bounds one request for pictures: a picture takes seconds to a minute, a provider that
// takes longer is not going to answer.
const paintTimeout = 3 * time.Minute

// imageModel is the painter the image tools draw with and the model as the owner named it, or a nil
// painter when the owner named no image model (models.Settings.ImageModel). The model is asked on the
// endpoint the chats use, by the API its preset names; the log says where descriptions go.
func imageModel(cfg appConfig, catalog *models.Catalog, log *slog.Logger) (imagegen.Painter, imagegen.Model, error) {
	p, ok := catalog.Image()
	if !ok {
		log.Info("image tools off — no imageModel in the model presets")
		return nil, imagegen.Model{}, nil
	}
	client, err := openai.NewImageClient(cfg.BaseURL, cfg.APIKey, p.Model, openai.ImageAPI(p.ImageAPI),
		openai.WithImageHTTPClient(&http.Client{Timeout: paintTimeout}))
	if err != nil {
		return nil, imagegen.Model{}, err
	}
	log.Info("image tools enabled: descriptions and pictures to change are sent to the image model when a person allows it",
		"to", hostOf(cfg.BaseURL), "model", p.Model, "api", p.ImageAPI, "edits", p.Images)
	paint := imagegen.PainterFunc(func(ctx context.Context, r imagegen.Request) (imagegen.Result, error) {
		res, err := client.Make(ctx, openai.ImageRequest{
			Prompt: r.Prompt, Shape: openai.Shape(r.Shape), N: r.N, Inputs: r.Inputs, Mask: r.Mask,
		})
		if err != nil {
			return imagegen.Result{}, err
		}
		return imagegen.Result{Images: res.Images, Text: res.Text, Cost: res.Cost, Costed: res.Costed}, nil
	})
	return paint, imagegen.Model{Label: p.Label, ID: p.Model, Edits: p.Images, Price: p.PricePerImage}, nil
}

// liveModel builds the duplex speech model, or nil when it is not configured (loadConfig).
func liveModel(cfg appConfig, log *slog.Logger) agentkit.LiveLLM {
	if cfg.LiveKey == "" || cfg.LiveModel == "" {
		return nil
	}
	log.Info("voice enabled", "model", cfg.LiveModel)
	return gemini.New(dialGemini, cfg.LiveKey, cfg.LiveModel, gemini.WithLogger(agentkit.SlogLogger(log)))
}

// transcribeTimeout bounds one request to the transcription model, under the daemon's own bound per
// note: a backstop for a connection that stalls without failing.
const transcribeTimeout = 2 * time.Minute

// voiceNotes is the option that has voice notes transcribed, or nil when they are off (loadConfig).
// The recording leaves this machine for whoever transcribes it, a destination of its own, so the log
// says where either way, and the app is told by name (ADR-31).
func voiceNotes(cfg appConfig, log *slog.Logger) serve.Option {
	t := cfg.Transcribe
	client := &http.Client{Timeout: transcribeTimeout}
	switch t.Provider {
	case transcribeOpenAI:
		by := hostOf(t.BaseURL) + " (" + t.Model + ")"
		log.Info("voice notes enabled: recordings are sent for transcription", "to", hostOf(t.BaseURL), "model", t.Model)
		return serve.WithTranscriber(openai.NewTranscriber(t.BaseURL, t.Key, t.Model, openai.WithHTTPClient(client)), by)
	case transcribeGemini:
		log.Info("voice notes enabled: recordings are sent for transcription", "to", "Google Gemini", "model", t.Model)
		return serve.WithTranscriber(gemini.NewTranscriber(t.Key, t.Model, gemini.WithHTTPClient(client)), "Google Gemini ("+t.Model+")")
	default:
		log.Info("voice notes off — no recording leaves this machine; NOCTURN_TRANSCRIBE names who writes them down")
		return nil
	}
}

// hostOf is the host of an endpoint's URL, what the owner is told a recording goes to; the URL itself
// when it has none.
func hostOf(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return u.Host
	}
	return raw
}

// pushSenders builds a sender per platform from the environment: APNs (NOCTURN_APNS_*) for iOS, FCM
// (NOCTURN_FCM_CREDENTIALS) for Android. One that is unset or fails to load is left out with a log
// line, so the daemon runs and the other platform is still reached. A token a provider reports as
// permanently invalid is dropped from its device, so it is not pushed to again.
func pushSenders(devices *auth.Store, log *slog.Logger) devicepush.Senders {
	dropped := func(provider string) func(string) {
		return func(token string) {
			if devices.DropPushToken(token) {
				log.Info("dropped a push token the provider no longer accepts", "provider", provider)
			}
		}
	}
	senders := devicepush.Senders{}
	if apns, err := push.APNSFromEnv(dropped("apns")); err != nil {
		log.Warn("apns push disabled", "err", err)
	} else if apns != nil {
		senders[devicepush.IOS] = apns
		log.Info("apns push enabled")
	}
	if fcm, err := push.FCMFromEnv(dropped("fcm")); err != nil {
		log.Warn("fcm push disabled", "err", err)
	} else if fcm != nil {
		senders[devicepush.Android] = fcm
		log.Info("fcm push enabled")
	}
	return senders
}
