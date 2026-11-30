package main

import (
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/internal/attachment"
	"github.com/efuturetoday/nocturn/internal/knowledge/embed"
	"github.com/efuturetoday/nocturn/internal/library"
	"github.com/efuturetoday/nocturn/internal/ssh"
)

// env is a getenv over a map.
func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoadConfig_Defaults(t *testing.T) {
	cfg, err := loadConfig(env(map[string]string{"OPENAI_API_KEY": "k"}))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.HasLLM() || cfg.Model != "auto" {
		t.Errorf("llm = %v, model = %q; want configured and auto", cfg.HasLLM(), cfg.Model)
	}
	if cfg.CatalogURL != library.DefaultURL {
		t.Errorf("catalog = %q, want the default", cfg.CatalogURL)
	}
	if cfg.SpeakerModel != "" || cfg.LiveKey != "" || cfg.LiveModel != "" {
		t.Errorf("optional features on by default: %+v", cfg)
	}
	if cfg.Embed.Model != embed.DefaultModel || cfg.Embed.Dims != embed.DefaultDims || cfg.Embed.APIKey != "k" {
		t.Errorf("embed = %+v", cfg.Embed)
	}
}

func TestLoadConfig_NoEndpointIsTheCallersCall(t *testing.T) {
	cfg, err := loadConfig(env(nil))
	if err != nil || cfg.HasLLM() {
		t.Fatalf("loadConfig with nothing set = %+v, %v; want no LLM and no error", cfg, err)
	}
}

func TestLoadConfig_Catalog(t *testing.T) {
	for raw, want := range map[string]string{
		"":                          library.DefaultURL,
		"off":                       "",
		"https://catalog.example/x": "https://catalog.example/x",
	} {
		cfg, err := loadConfig(env(map[string]string{"OPENAI_API_KEY": "k", "NOCTURN_CATALOG_URL": raw}))
		if err != nil || cfg.CatalogURL != want {
			t.Errorf("NOCTURN_CATALOG_URL=%q: catalog = %q, %v; want %q", raw, cfg.CatalogURL, err, want)
		}
	}
}

func TestLoadConfig_LiveNeedsBoth(t *testing.T) {
	for _, m := range []map[string]string{
		{"GEMINI_API_KEY": "g"},
		{"GEMINI_LIVE_MODEL": "m"},
	} {
		m["OPENAI_API_KEY"] = "k"
		if cfg, _ := loadConfig(env(m)); cfg.LiveKey != "" || cfg.LiveModel != "" {
			t.Errorf("%v: live on with half its settings", m)
		}
	}
	cfg, _ := loadConfig(env(map[string]string{"OPENAI_API_KEY": "k", "GEMINI_API_KEY": "g", "GEMINI_LIVE_MODEL": "m"}))
	if cfg.LiveKey != "g" || cfg.LiveModel != "m" {
		t.Errorf("live = %q/%q, want g/m", cfg.LiveKey, cfg.LiveModel)
	}
}

func TestEmbedConfig(t *testing.T) {
	// The endpoint and key fall back to the chat endpoint's; the model never does.
	cfg, err := embedConfig(env(map[string]string{"OPENAI_BASE_URL": "https://gw", "OPENAI_API_KEY": "k", "OPENAI_MODEL": "chat-model"}))
	if err != nil || cfg.BaseURL != "https://gw" || cfg.APIKey != "k" || cfg.Model != embed.DefaultModel {
		t.Fatalf("fallback = %+v, %v", cfg, err)
	}
	cfg, err = embedConfig(env(map[string]string{"OPENAI_BASE_URL": "https://gw", "NOCTURN_EMBED_BASE_URL": "https://emb", "NOCTURN_EMBED_MODEL": "e", "NOCTURN_EMBED_DIMS": "256"}))
	if err != nil || cfg.BaseURL != "https://emb" || cfg.Model != "e" || cfg.Dims != 256 {
		t.Fatalf("own settings = %+v, %v", cfg, err)
	}
	for _, bad := range []string{"0", "-3", "many"} {
		if _, err := embedConfig(env(map[string]string{"NOCTURN_EMBED_DIMS": bad})); err == nil {
			t.Errorf("NOCTURN_EMBED_DIMS=%q accepted", bad)
		}
	}
	// A typo in the dimensions fails the whole config, not just document search.
	if _, err := loadConfig(env(map[string]string{"OPENAI_API_KEY": "k", "NOCTURN_EMBED_DIMS": "x"})); err == nil {
		t.Error("loadConfig accepted bad dimensions")
	}
}

func TestLoadConfig_ModelsAndAttachments(t *testing.T) {
	cfg, err := loadConfig(env(map[string]string{"OPENAI_API_KEY": "k"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ModelsFile != dataRoot+"/models.json" {
		t.Errorf("models file = %q", cfg.ModelsFile)
	}
	if cfg.Attachments != (attachment.Limits{MaxBytes: attachment.DefaultMaxBytes, MaxAudioBytes: attachment.DefaultMaxAudioBytes, MaxFileBytes: attachment.DefaultMaxFileBytes, PerMessage: attachment.DefaultPerMessage}) {
		t.Errorf("attachments = %+v", cfg.Attachments)
	}

	cfg, err = loadConfig(env(map[string]string{
		"NOCTURN_MODELS": "/etc/nocturn/models.json", "NOCTURN_ATTACHMENT_MAX_BYTES": "2048", "NOCTURN_ATTACHMENTS_PER_MESSAGE": "1",
		"NOCTURN_AUDIO_MAX_BYTES": "4096", "NOCTURN_FILE_MAX_BYTES": "8192",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ModelsFile != "/etc/nocturn/models.json" || cfg.Attachments != (attachment.Limits{MaxBytes: 2048, MaxAudioBytes: 4096, MaxFileBytes: 8192, PerMessage: 1}) {
		t.Errorf("cfg = %q %+v", cfg.ModelsFile, cfg.Attachments)
	}

	for _, bad := range []map[string]string{
		{"NOCTURN_ATTACHMENT_MAX_BYTES": "10MB"},
		{"NOCTURN_ATTACHMENTS_PER_MESSAGE": "0"},
		{"NOCTURN_AUDIO_MAX_BYTES": "-1"},
	} {
		if _, err := loadConfig(env(bad)); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestLoadConfig_VoiceNotes(t *testing.T) {
	const or = "https://openrouter.ai/api/v1"
	for _, tt := range []struct {
		name string
		env  map[string]string
		want transcribeConfig
	}{
		{"off without anybody to write them down", map[string]string{}, transcribeConfig{}},
		{"gemini with its key", map[string]string{"GEMINI_API_KEY": "g"}, transcribeConfig{Provider: "gemini", Key: "g", Model: defaultTranscribeModel}},
		{"the chat endpoint once a model is named for it", map[string]string{"GEMINI_API_KEY": "g", "NOCTURN_TRANSCRIBE_MODEL": "vendor/omni"},
			transcribeConfig{Provider: "openai", BaseURL: or, Key: "k", Model: "vendor/omni"}},
		{"gemini by name, with a model of its own", map[string]string{"GEMINI_API_KEY": "g", "NOCTURN_TRANSCRIBE": "gemini", "NOCTURN_TRANSCRIBE_MODEL": "gemini-x"},
			transcribeConfig{Provider: "gemini", Key: "g", Model: "gemini-x"}},
		{"turned off", map[string]string{"GEMINI_API_KEY": "g", "NOCTURN_TRANSCRIBE_MODEL": "m", "NOCTURN_TRANSCRIBE": "off"}, transcribeConfig{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.env["OPENAI_API_KEY"], tt.env["OPENAI_BASE_URL"] = "k", or
			cfg, err := loadConfig(env(tt.env))
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Transcribe != tt.want {
				t.Fatalf("transcribe = %+v, want %+v", cfg.Transcribe, tt.want)
			}
		})
	}
	for _, bad := range []map[string]string{
		{"OPENAI_API_KEY": "k", "NOCTURN_TRANSCRIBE": "openai"}, // no model: none is guessed
		{"OPENAI_API_KEY": "k", "NOCTURN_TRANSCRIBE": "gemini"}, // no key
		{"OPENAI_API_KEY": "k", "NOCTURN_TRANSCRIBE": "whisper"},
	} {
		if _, err := loadConfig(env(bad)); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestLoadConfig_SSHLimits(t *testing.T) {
	cfg, err := loadConfig(env(map[string]string{"OPENAI_API_KEY": "k"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SSH != (ssh.Limits{Timeout: ssh.DefaultTimeout, MaxTimeout: ssh.DefaultMaxTimeout, MaxOutput: ssh.DefaultMaxOutput}) {
		t.Errorf("ssh = %+v", cfg.SSH)
	}
	cfg, err = loadConfig(env(map[string]string{"NOCTURN_SSH_TIMEOUT": "90s", "NOCTURN_SSH_MAX_TIMEOUT": "30m", "NOCTURN_SSH_MAX_OUTPUT": "1024"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SSH != (ssh.Limits{Timeout: 90 * time.Second, MaxTimeout: 30 * time.Minute, MaxOutput: 1024}) {
		t.Errorf("ssh = %+v", cfg.SSH)
	}
	for _, bad := range []map[string]string{
		{"NOCTURN_SSH_TIMEOUT": "60"},
		{"NOCTURN_SSH_TIMEOUT": "-1s"},
		{"NOCTURN_SSH_TIMEOUT": "20m"},
		{"NOCTURN_SSH_MAX_OUTPUT": "0"},
	} {
		if _, err := loadConfig(env(bad)); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}
