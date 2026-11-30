package main

import (
	"cmp"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/efuturetoday/nocturn/internal/attachment"
	"github.com/efuturetoday/nocturn/internal/knowledge/embed"
	"github.com/efuturetoday/nocturn/internal/library"
	"github.com/efuturetoday/nocturn/internal/show"
	"github.com/efuturetoday/nocturn/internal/ssh"
)

// appConfig is everything runApp reads from the environment, resolved and validated before anything
// opens, so a typo fails the start with its name instead of a feature quietly working less well.
// The vault passphrase and the push credentials are read where they are used (buildMaster,
// push.APNSFromEnv, push.FCMFromEnv): they are secrets not to be held longer than it takes to use them.
type appConfig struct {
	// The chat model: an OpenAI-compatible endpoint.
	BaseURL, APIKey, Model, Effort string
	// SpeakerModel is the path of the speaker-recognition checkpoint; "" = recognition off.
	SpeakerModel string
	// CatalogURL is where the library is fetched from; "" = no library.
	CatalogURL string
	// Embed is where documents are embedded; unconfigured = no document search.
	Embed embed.Config
	// LiveKey and LiveModel are the duplex speech model's; both or neither, else speech is off.
	LiveKey, LiveModel string
	// ModelsFile is the settings file of the model presets (internal/models); absent = one preset,
	// OPENAI_MODEL.
	ModelsFile string
	// Attachments is what one image, one recording and one message may hold.
	Attachments attachment.Limits
	// Show is how large a block the show tools put into a transcript may be.
	Show show.Limits
	// Transcribe is who turns a voice note into text; its Provider is "" when voice notes are off.
	Transcribe transcribeConfig
	// SSH bounds a command ssh_exec runs.
	SSH ssh.Limits
}

// transcribeConfig is the model voice notes are transcribed by, which the recording is sent to
// (ADR-31): Provider is transcribeOpenAI or transcribeGemini, "" when voice notes are off.
type transcribeConfig struct {
	Provider, BaseURL, Key, Model string
}

// The transcribers NOCTURN_TRANSCRIBE names.
const (
	transcribeOpenAI = "openai"
	transcribeGemini = "gemini"
	transcribeOff    = "off"
)

// defaultTranscribeModel is the Gemini model a voice note is transcribed by when
// NOCTURN_TRANSCRIBE_MODEL names none. Unlike the live model it may be defaulted: any current Gemini
// model takes audio in a generateContent request, and a retired id fails on the first note with its
// name, not subtly.
const defaultTranscribeModel = "gemini-3.5-flash"

// errNoEndpoint is the one setting the app cannot run without (HasLLM).
var errNoEndpoint = errors.New("set OPENAI_BASE_URL / OPENAI_API_KEY / OPENAI_MODEL (or a .env)")

// HasLLM reports whether a chat endpoint is configured. The app needs one; a command that only opens a
// workspace (indexing documents, enrolling a voice) runs without.
func (c appConfig) HasLLM() bool { return c.BaseURL != "" || c.APIKey != "" }

// loadConfig reads appConfig through getenv (os.Getenv, or a map in a test).
//
//	OPENAI_BASE_URL, OPENAI_API_KEY   the chat endpoint (HasLLM)
//	OPENAI_MODEL                      defaults to "auto"
//	OPENAI_REASONING_EFFORT           passed through
//	NOCTURN_SPEAKER_MODEL             speaker recognition, off when unset
//	NOCTURN_CATALOG_URL               the library; unset = library.DefaultURL, "off" = none
//	NOCTURN_EMBED_*                   see embedConfig
//	GEMINI_API_KEY, GEMINI_LIVE_MODEL speech, on only when both are set
//	NOCTURN_MODELS                    the model presets' file, default nocturn-data/models.json
//	NOCTURN_ATTACHMENT_MAX_BYTES      the largest image accepted, default attachment.DefaultMaxBytes
//	NOCTURN_ATTACHMENTS_PER_MESSAGE   images one message may carry, default attachment.DefaultPerMessage
//	NOCTURN_AUDIO_MAX_BYTES           the largest voice note accepted, default attachment.DefaultMaxAudioBytes
//	NOCTURN_FILE_MAX_BYTES            the largest document (PDF) accepted, default attachment.DefaultMaxFileBytes
//	NOCTURN_SHOW_MAX_BYTES            the largest block a show tool puts into a chat, default show.DefaultMaxBytes
//	NOCTURN_SHOW_MAX_ROWS             the most rows a shown table has, default show.DefaultMaxRows
//	NOCTURN_TRANSCRIBE                who writes voice notes down: openai, gemini or off (transcribeSettings)
//	NOCTURN_TRANSCRIBE_MODEL          the model that does, default defaultTranscribeModel for Gemini
//	NOCTURN_SSH_TIMEOUT               how long an ssh_exec command runs when the call names no timeout ("1m")
//	NOCTURN_SSH_MAX_TIMEOUT           the longest a call may name ("10m")
//	NOCTURN_SSH_MAX_OUTPUT            bytes of stdout and of stderr each that come back, default ssh.DefaultMaxOutput
func loadConfig(getenv func(string) string) (appConfig, error) {
	cfg := appConfig{
		BaseURL:      getenv("OPENAI_BASE_URL"),
		APIKey:       getenv("OPENAI_API_KEY"),
		Model:        cmp.Or(getenv("OPENAI_MODEL"), "auto"),
		Effort:       getenv("OPENAI_REASONING_EFFORT"),
		SpeakerModel: getenv("NOCTURN_SPEAKER_MODEL"),
		ModelsFile:   cmp.Or(getenv("NOCTURN_MODELS"), dataRoot+"/models.json"),
	}
	maxBytes, err := positive(getenv, "NOCTURN_ATTACHMENT_MAX_BYTES", attachment.DefaultMaxBytes)
	if err != nil {
		return appConfig{}, err
	}
	perMessage, err := positive(getenv, "NOCTURN_ATTACHMENTS_PER_MESSAGE", attachment.DefaultPerMessage)
	if err != nil {
		return appConfig{}, err
	}
	maxAudio, err := positive(getenv, "NOCTURN_AUDIO_MAX_BYTES", attachment.DefaultMaxAudioBytes)
	if err != nil {
		return appConfig{}, err
	}
	maxFile, err := positive(getenv, "NOCTURN_FILE_MAX_BYTES", attachment.DefaultMaxFileBytes)
	if err != nil {
		return appConfig{}, err
	}
	cfg.Attachments = attachment.Limits{MaxBytes: int64(maxBytes), MaxAudioBytes: int64(maxAudio), MaxFileBytes: int64(maxFile), PerMessage: perMessage}
	showBytes, err := positive(getenv, "NOCTURN_SHOW_MAX_BYTES", show.DefaultMaxBytes)
	if err != nil {
		return appConfig{}, err
	}
	showRows, err := positive(getenv, "NOCTURN_SHOW_MAX_ROWS", show.DefaultMaxRows)
	if err != nil {
		return appConfig{}, err
	}
	cfg.Show = show.Limits{MaxBytes: showBytes, MaxRows: showRows}
	transcribe, err := transcribeSettings(getenv)
	if err != nil {
		return appConfig{}, err
	}
	cfg.Transcribe = transcribe
	if cfg.SSH, err = sshLimits(getenv); err != nil {
		return appConfig{}, err
	}
	// The curated catalog is on by default, pointed at the one this project publishes: a library
	// that is empty until the user hosts a JSON file is a library nobody opens twice. Nothing is
	// fetched until a device asks for the list. catalogOff is what makes the default overridable: an
	// empty variable means "the default", so "no catalog" needs a word of its own.
	if url := cmp.Or(getenv("NOCTURN_CATALOG_URL"), library.DefaultURL); url != catalogOff {
		cfg.CatalogURL = url
	}
	embedCfg, err := embedConfig(getenv)
	if err != nil {
		return appConfig{}, err
	}
	cfg.Embed = embedCfg
	// The live model id is required rather than defaulted: live-capable ids churn and differ in what
	// they support, and one without asynchronous function calling stops the whole conversation on
	// every tool call. A stale built-in default would connect and behave subtly wrong.
	if key, model := getenv("GEMINI_API_KEY"), getenv("GEMINI_LIVE_MODEL"); key != "" && model != "" {
		cfg.LiveKey, cfg.LiveModel = key, model
	}
	return cfg, nil
}

// transcribeSettings resolves who transcribes voice notes, the recording going to them (ADR-31).
// NOCTURN_TRANSCRIBE names it: "openai" is the chat endpoint (OPENAI_BASE_URL, OPENAI_API_KEY) with
// the audio-input model NOCTURN_TRANSCRIBE_MODEL names, which has no default, since few models on
// any endpoint hear; "gemini" is Gemini's generateContent with GEMINI_API_KEY, defaultTranscribeModel
// unless named; "off" keeps every recording on this machine. Unset, a transcription model named for
// the chat endpoint chooses it, else a Gemini key chooses Gemini, else voice notes are off. A named
// transcriber without what it needs fails the start instead of hiding the microphone.
func transcribeSettings(getenv func(string) string) (transcribeConfig, error) {
	model := getenv("NOCTURN_TRANSCRIBE_MODEL")
	endpoint := getenv("OPENAI_BASE_URL") != "" || getenv("OPENAI_API_KEY") != ""
	gemini := getenv("GEMINI_API_KEY")
	choice := getenv("NOCTURN_TRANSCRIBE")
	if choice == "" {
		switch {
		case model != "" && endpoint:
			choice = transcribeOpenAI
		case gemini != "":
			choice = transcribeGemini
		default:
			choice = transcribeOff
		}
	}
	switch choice {
	case transcribeOff:
		return transcribeConfig{}, nil
	case transcribeOpenAI:
		if model == "" || !endpoint {
			return transcribeConfig{}, errors.New("NOCTURN_TRANSCRIBE=openai needs OPENAI_BASE_URL and an audio-input model in NOCTURN_TRANSCRIBE_MODEL")
		}
		return transcribeConfig{Provider: transcribeOpenAI, BaseURL: getenv("OPENAI_BASE_URL"), Key: getenv("OPENAI_API_KEY"), Model: model}, nil
	case transcribeGemini:
		if gemini == "" {
			return transcribeConfig{}, errors.New("NOCTURN_TRANSCRIBE=gemini needs GEMINI_API_KEY")
		}
		return transcribeConfig{Provider: transcribeGemini, Key: gemini, Model: cmp.Or(model, defaultTranscribeModel)}, nil
	default:
		return transcribeConfig{}, fmt.Errorf("NOCTURN_TRANSCRIBE=%q: want openai, gemini or off", choice)
	}
}

// positive reads a positive number from the variable name, def when it is unset. Anything else is
// refused, so a typo fails the start with its name instead of a limit nobody chose.
func positive(getenv func(string) string, name string, def int) (int, error) {
	raw := getenv(name)
	if raw == "" {
		return def, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%s=%q is not a positive number", name, raw)
	}
	return n, nil
}

// embedConfig resolves where to embed documents.
//
//	NOCTURN_EMBED_BASE_URL   endpoint          falls back to OPENAI_BASE_URL
//	NOCTURN_EMBED_API_KEY    key for it        falls back to OPENAI_API_KEY
//	NOCTURN_EMBED_MODEL      embedding model   defaults to embed.DefaultModel — NEVER OPENAI_MODEL
//	NOCTURN_EMBED_DIMS       vector length     defaults to embed.DefaultDims
//
// The endpoint and key fall back because one gateway usually serves both, and making somebody repeat
// two values to use a feature is how a feature goes unused. The MODEL deliberately does not:
// OPENAI_MODEL names a CHAT model, and a chat model id handed to /v1/embeddings gets "unknown
// embedding model" at best and something that answers meaninglessly at worst.
func embedConfig(getenv func(string) string) (embed.Config, error) {
	cfg := embed.Config{
		BaseURL: cmp.Or(getenv("NOCTURN_EMBED_BASE_URL"), getenv("OPENAI_BASE_URL")),
		APIKey:  cmp.Or(getenv("NOCTURN_EMBED_API_KEY"), getenv("OPENAI_API_KEY")),
		Model:   cmp.Or(getenv("NOCTURN_EMBED_MODEL"), embed.DefaultModel),
		Dims:    embed.DefaultDims,
	}
	if raw := getenv("NOCTURN_EMBED_DIMS"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			// Refused rather than defaulted: a typo would build the index at a length nobody chose, and
			// the only symptom is search that quietly works less well.
			return embed.Config{}, fmt.Errorf("NOCTURN_EMBED_DIMS=%q is not a positive number", raw)
		}
		cfg.Dims = n
	}
	return cfg, nil
}

// sshLimits reads what bounds an ssh_exec command. A timeout longer than the longest a call may name
// fails the start rather than being cut silently.
func sshLimits(getenv func(string) string) (ssh.Limits, error) {
	l := ssh.Limits{Timeout: ssh.DefaultTimeout, MaxTimeout: ssh.DefaultMaxTimeout}
	for _, d := range []struct {
		name string
		dst  *time.Duration
	}{{"NOCTURN_SSH_TIMEOUT", &l.Timeout}, {"NOCTURN_SSH_MAX_TIMEOUT", &l.MaxTimeout}} {
		name, dst := d.name, d.dst
		v := getenv(name)
		if v == "" {
			continue
		}
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return ssh.Limits{}, fmt.Errorf("%s=%q: want a duration such as 90s or 5m", name, v)
		}
		*dst = d
	}
	if l.Timeout > l.MaxTimeout {
		return ssh.Limits{}, fmt.Errorf("NOCTURN_SSH_TIMEOUT %s is longer than NOCTURN_SSH_MAX_TIMEOUT %s", l.Timeout, l.MaxTimeout)
	}
	out, err := positive(getenv, "NOCTURN_SSH_MAX_OUTPUT", ssh.DefaultMaxOutput)
	if err != nil {
		return ssh.Limits{}, err
	}
	l.MaxOutput = out
	return l, nil
}
