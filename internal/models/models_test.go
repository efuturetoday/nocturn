package models_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/models"
)

var fallback = models.Preset{Name: "default", Model: "env-model", Effort: true}

func write(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "models.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoad_WithoutAFileIsTheFallback(t *testing.T) {
	c, err := models.Load(filepath.Join(t.TempDir(), "absent.json"), fallback)
	if err != nil {
		t.Fatal(err)
	}
	p, ok := c.Get("")
	if !ok || p.Model != "env-model" || p.Label != "default" || p.Images {
		t.Fatalf("default preset = %+v, %v", p, ok)
	}
	if c.HistoryImages() != models.DefaultHistoryImages {
		t.Fatalf("history = %d", c.HistoryImages())
	}
}

func TestLoad_TheOwnersPresets(t *testing.T) {
	c, err := models.Load(write(t, `{
		"default": "standard",
		"historyImages": 0,
		"presets": [
			{"name": "quick", "label": "Quick", "model": "gpt-4.1-mini", "images": true},
			{"name": "standard", "label": "Standard", "model": "gpt-5-mini", "images": true, "effort": true},
			{"name": "deep", "model": "gpt-5", "effort": true, "audio": true}
		]}`), fallback)
	if err != nil {
		t.Fatal(err)
	}
	if c.Default() != "standard" || c.HistoryImages() != 0 || len(c.Presets()) != 3 {
		t.Fatalf("catalog = default %q history %d presets %d", c.Default(), c.HistoryImages(), len(c.Presets()))
	}
	if p, _ := c.Get("deep"); p.Label != "deep" {
		t.Fatalf("a preset without a label is shown as %q, want its name", p.Label)
	}
	if err := c.Check("quick", true); err != nil {
		t.Fatalf("quick takes images: %v", err)
	}
	if err := c.Check("deep", true); !errors.Is(err, agentkit.ErrNoImageInput) {
		t.Fatalf("deep with an image: %v, want ErrNoImageInput", err)
	}
	if err := c.Check("huge", false); !errors.Is(err, models.ErrUnknownPreset) {
		t.Fatalf("unknown preset: %v", err)
	}
	if !c.TakesAudio("deep") || c.TakesAudio("") || c.TakesAudio("huge") || !c.AnyAudio() {
		t.Fatal("audio: deep hears it, the default and an unknown preset do not")
	}
}

func TestLoad_RefusesWhatWouldFailLater(t *testing.T) {
	tests := map[string]string{
		"not json":       `{`,
		"no presets":     `{"default": "x", "presets": []}`,
		"bad name":       `{"default": "Quick", "presets": [{"name": "Quick", "model": "m"}]}`,
		"twice":          `{"default": "a", "presets": [{"name": "a", "model": "m"}, {"name": "a", "model": "n"}]}`,
		"no model":       `{"default": "a", "presets": [{"name": "a"}]}`,
		"no default":     `{"presets": [{"name": "a", "model": "m"}]}`,
		"absent default": `{"default": "b", "presets": [{"name": "a", "model": "m"}]}`,
		"negative":       `{"default": "a", "historyImages": -1, "presets": [{"name": "a", "model": "m"}]}`,
	}
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := models.Load(write(t, body), fallback); err == nil {
				t.Fatal("loaded")
			}
		})
	}
}

func TestParseEffort(t *testing.T) {
	for _, ok := range []string{"", "low", "medium", "high"} {
		if e, err := models.ParseEffort(ok); err != nil || string(e) != ok {
			t.Errorf("ParseEffort(%q) = %q, %v", ok, e, err)
		}
	}
	if _, err := models.ParseEffort("max"); err == nil {
		t.Error("ParseEffort(max) accepted")
	}
}

// named answers with its own name, so a test sees which client a turn reached.
type named string

func (n named) Next(context.Context, []agentkit.Message, []agentkit.ToolSpec) (agentkit.Step, error) {
	return agentkit.Step{Answer: string(n)}, nil
}

func TestRouter_HandsEachTurnToItsPreset(t *testing.T) {
	c, err := models.New(models.Settings{Default: "quick", Presets: []models.Preset{
		{Name: "quick", Model: "small"}, {Name: "deep", Model: "big"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	r := models.NewRouter(c, func(p models.Preset) agentkit.LLM { return named(p.Model) })
	ctx := context.Background()
	for _, tt := range []struct{ model, want string }{{"", "small"}, {"deep", "big"}} {
		got, err := agentkit.Once(ctx, r, "hi", agentkit.WithModel(tt.model))
		if err != nil || got != tt.want {
			t.Errorf("model %q answered %q, %v; want %q", tt.model, got, err, tt.want)
		}
	}
	if _, err := agentkit.Once(ctx, r, "hi", agentkit.WithModel("gone")); !errors.Is(err, models.ErrUnknownPreset) || !strings.Contains(err.Error(), `"gone"`) {
		t.Fatalf("unknown preset: %v", err)
	}
}

func TestLoad_TheImageModelIsNoChats(t *testing.T) {
	c, err := models.Load(write(t, `{
		"default": "standard",
		"imageModel": "draw",
		"presets": [
			{"name": "standard", "model": "gpt-5-mini", "images": true},
			{"name": "draw", "label": "Nano Banana", "model": "google/gemini-2.5-flash-image", "images": true, "pricePerImage": 0.039}
		]}`), fallback)
	if err != nil {
		t.Fatal(err)
	}
	img, ok := c.Image()
	if !ok || img.Model != "google/gemini-2.5-flash-image" || img.ImageAPI != models.ImagesInChat || img.PricePerImage != 0.039 {
		t.Fatalf("image model = %+v, %v; want the preset, asked in a chat completion by default", img, ok)
	}
	if len(c.Presets()) != 1 {
		t.Fatalf("presets %+v, want the chat preset alone", c.Presets())
	}
	if _, ok := c.Get("draw"); ok {
		t.Fatal("a chat may run on the image model")
	}
	if err := c.Check("draw", false); !errors.Is(err, models.ErrUnknownPreset) {
		t.Fatalf("Check(draw) = %v, want no such preset", err)
	}
}

func TestLoad_NoImageModelIsNoImageTools(t *testing.T) {
	c, err := models.Load(filepath.Join(t.TempDir(), "absent.json"), fallback)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Image(); ok {
		t.Fatal("the fallback has an image model")
	}
	var none *models.Catalog
	if _, ok := none.Image(); ok {
		t.Fatal("a nil catalog has an image model")
	}
}

func TestNew_RefusesAnImageModelThatWouldOnlyFailLater(t *testing.T) {
	chat := models.Preset{Name: "standard", Model: "m"}
	draw := models.Preset{Name: "draw", Model: "i"}
	for name, s := range map[string]models.Settings{
		"an image model nobody has": {Default: "standard", ImageModel: "draw", Presets: []models.Preset{chat}},
		"a default that draws":      {Default: "draw", ImageModel: "draw", Presets: []models.Preset{chat, draw}},
		"an image API on a chat":    {Default: "standard", Presets: []models.Preset{{Name: "standard", Model: "m", ImageAPI: models.ImagesInChat}}},
		"a price on a chat":         {Default: "standard", Presets: []models.Preset{{Name: "standard", Model: "m", PricePerImage: 0.1}}},
		"an image API nobody knows": {Default: "standard", ImageModel: "draw", Presets: []models.Preset{chat, {Name: "draw", Model: "i", ImageAPI: "guess"}}},
		"a negative price":          {Default: "standard", ImageModel: "draw", Presets: []models.Preset{chat, {Name: "draw", Model: "i", PricePerImage: -1}}},
	} {
		if _, err := models.New(s); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

func TestRouter_BuildsNoChatClientForTheImageModel(t *testing.T) {
	c, err := models.New(models.Settings{Default: "standard", ImageModel: "draw", Presets: []models.Preset{
		{Name: "standard", Model: "m"}, {Name: "draw", Model: "i"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var built []string
	models.NewRouter(c, func(p models.Preset) agentkit.LLM {
		built = append(built, p.Name)
		return nil
	})
	if strings.Join(built, ",") != "standard" {
		t.Fatalf("built clients for %v, want standard alone", built)
	}
}
