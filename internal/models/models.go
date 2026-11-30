// Package models is which models a chat may run on: the owner's named presets (Quick, Standard,
// Deep …), each mapping to a provider model id with what that model takes, read from a settings file,
// and the Router, the one agentkit.LLM every chat and agent runs on, which hands each turn to the
// client of the preset it asked for (agentkit.ModelFrom). One preset may instead be the image model
// (Settings.ImageModel): the one the image tools draw with, never a chat's.
//
// A preset is what a person picks and what an agent names; the provider's id is the owner's to change
// without touching a chat or an agent definition. Whether a preset takes images, audio and a reasoning
// effort is stated beside it rather than guessed from the id, because ids churn and a guess is wrong the day
// a provider renames something.
package models

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"

	"github.com/efuturetoday/nocturn/agentkit"
)

// DefaultHistoryImages is how many images of earlier messages a turn sends when the settings do not
// say: enough to go on talking about the last few pictures, few enough that a long chat with photos
// does not resend all of them on every turn.
const DefaultHistoryImages = 4

// Preset is one model a chat may run on, as the owner named it.
type Preset struct {
	// Name is what a chat's settings and an agent's model: line name it by ("quick").
	Name string `json:"name"`
	// Label is what a person is shown ("Quick"); the name when empty.
	Label string `json:"label,omitempty"`
	// Model is the provider's model id ("openai/gpt-5-mini").
	Model string `json:"model"`
	// Images says the model takes image input. Without it a picture is refused, never dropped.
	Images bool `json:"images,omitempty"`
	// Audio says the model hears audio input: a voice note goes to it as its recording, with no
	// transcript made. Without it a voice note is written down first, or refused when nothing can.
	Audio bool `json:"audio,omitempty"`
	// Effort says the model takes a reasoning effort. Without it an effort a chat has set is ignored,
	// and said to be (the chat view shows the preset's Effort beside the chat's).
	Effort bool `json:"effort,omitempty"`
	// ImageAPI is how the image model is asked for a picture, on the image model alone: ImagesInChat
	// (the default) or ImagesEndpoint, as the endpoint offers. On the image model, Images says it
	// takes pictures to change: whether the image tools can edit.
	ImageAPI ImageAPI `json:"imageApi,omitempty"`
	// PricePerImage is what one picture of the image model costs, in US dollars, as the owner states
	// it; an approval shows the estimate it makes. 0 says nothing about the price.
	PricePerImage float64 `json:"pricePerImage,omitempty"`
}

// ImageAPI is how an endpoint is asked for a picture, as agentkit/openai names the two.
type ImageAPI string

const (
	// ImagesInChat is a chat completion that answers with pictures (OpenRouter).
	ImagesInChat ImageAPI = "chat"
	// ImagesEndpoint is the Images API, /images/generations and /images/edits (OpenAI).
	ImagesEndpoint ImageAPI = "images"
)

// Settings is the settings file: the presets, the one a chat runs on when it names none, how many
// earlier images a turn sends, and the preset the image tools draw with.
type Settings struct {
	Default string `json:"default"`
	// HistoryImages is nil for DefaultHistoryImages; 0 sends only a turn's own images.
	HistoryImages *int `json:"historyImages,omitempty"`
	// ImageModel names the preset the image tools draw with; "" is no image tools. That preset is
	// no chat's: it is not listed for one, and neither a chat nor an agent may name it.
	ImageModel string   `json:"imageModel,omitempty"`
	Presets    []Preset `json:"presets"`
}

// namePattern is what a preset name may be: it is typed into agent frontmatter and sent on the wire.
var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// Catalog is the presets the daemon offers. It is read-only once built.
type Catalog struct {
	presets []Preset // the chats' presets
	image   *Preset  // the image model; nil = none
	def     string
	history int
}

// New builds a Catalog from settings, refusing what would only fail later: no preset, a name that is
// not one, two of the same name, a preset without a model id, a default that names none of them or
// the image model, an image model that names none of them, a chat preset that says how it makes
// pictures or what they cost, an image API nobody knows, a negative price, a negative history.
func New(s Settings) (*Catalog, error) {
	if len(s.Presets) == 0 {
		return nil, errors.New("models: no presets")
	}
	var presets []Preset
	var image *Preset
	seen := map[string]bool{}
	for _, p := range s.Presets {
		switch {
		case !namePattern.MatchString(p.Name):
			return nil, fmt.Errorf("models: preset name %q: lowercase letters, digits and dashes", p.Name)
		case seen[p.Name]:
			return nil, fmt.Errorf("models: preset %q is named twice", p.Name)
		case p.Model == "":
			return nil, fmt.Errorf("models: preset %q names no model", p.Name)
		}
		seen[p.Name] = true
		p.Label = cmp.Or(p.Label, p.Name)
		if p.Name != s.ImageModel {
			if p.ImageAPI != "" || p.PricePerImage != 0 {
				return nil, fmt.Errorf("models: preset %q says how it makes pictures, but it is not the imageModel", p.Name)
			}
			presets = append(presets, p)
			continue
		}
		p.ImageAPI = cmp.Or(p.ImageAPI, ImagesInChat)
		switch {
		case p.ImageAPI != ImagesInChat && p.ImageAPI != ImagesEndpoint:
			return nil, fmt.Errorf("models: preset %q: imageApi %q: want %q or %q", p.Name, p.ImageAPI, ImagesInChat, ImagesEndpoint)
		case p.PricePerImage < 0:
			return nil, fmt.Errorf("models: preset %q: pricePerImage %v is negative", p.Name, p.PricePerImage)
		}
		image = &p
	}
	if s.ImageModel != "" && image == nil {
		return nil, fmt.Errorf("models: imageModel %q is not one of the presets", s.ImageModel)
	}
	if s.Default == s.ImageModel && image != nil {
		return nil, fmt.Errorf("models: default %q is the imageModel, which no chat runs on", s.Default)
	}
	if !seen[s.Default] {
		return nil, fmt.Errorf("models: default %q is not one of the presets", s.Default)
	}
	history := DefaultHistoryImages
	if s.HistoryImages != nil {
		history = *s.HistoryImages
	}
	if history < 0 {
		return nil, fmt.Errorf("models: historyImages %d is negative", history)
	}
	return &Catalog{presets: presets, image: image, def: s.Default, history: history}, nil
}

// Load reads the settings file at path. A file that does not exist is the one preset fallback, the
// default — what a daemon configured by its environment alone runs on; a file that exists and does not
// parse is an error, since guessing past a typo would run every chat on a model nobody chose.
func Load(path string, fallback Preset) (*Catalog, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return New(Settings{Default: fallback.Name, Presets: []Preset{fallback}})
	}
	if err != nil {
		return nil, fmt.Errorf("models: %w", err)
	}
	var s Settings
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("models: %s: %w", path, err)
	}
	return New(s)
}

// Presets is every preset a chat may run on, in the order the settings list them: all but the image
// model.
func (c *Catalog) Presets() []Preset { return slices.Clone(c.presets) }

// Image is the preset the image tools draw with, and whether there is one. A nil Catalog has none.
func (c *Catalog) Image() (Preset, bool) {
	if c == nil || c.image == nil {
		return Preset{}, false
	}
	return *c.image, true
}

// Default is the name of the preset a chat that names none runs on.
func (c *Catalog) Default() string { return c.def }

// HistoryImages is how many images of earlier messages a turn sends (agentkit.WithMedia).
func (c *Catalog) HistoryImages() int { return c.history }

// Get returns the preset a chat named name runs on, the default for "". The image model is none.
func (c *Catalog) Get(name string) (Preset, bool) {
	name = cmp.Or(name, c.def)
	i := slices.IndexFunc(c.presets, func(p Preset) bool { return p.Name == name })
	if i < 0 {
		return Preset{}, false
	}
	return c.presets[i], true
}

// TakesAudio reports whether the preset named name ("" the default) hears audio input.
func (c *Catalog) TakesAudio(name string) bool {
	p, ok := c.Get(name)
	return ok && p.Audio
}

// AnyAudio reports whether some preset hears audio input: whether a voice note can reach a model
// without being written down. A nil Catalog has none.
func (c *Catalog) AnyAudio() bool {
	if c == nil {
		return false
	}
	return slices.ContainsFunc(c.presets, func(p Preset) bool { return p.Audio })
}

// ErrUnknownPreset is a model name no preset has.
var ErrUnknownPreset = errors.New("no such model preset")

// Check says whether a turn may be asked of the preset named name ("" the default) with images on its
// input: the preset must exist, and take images if there are any. It is the refusal a person sees
// before anything is sent; the Router and the client say the same again for any path that skipped it.
func (c *Catalog) Check(name string, images bool) error {
	p, ok := c.Get(name)
	if !ok {
		return fmt.Errorf("%w: %q", ErrUnknownPreset, name)
	}
	if images && !p.Images {
		return fmt.Errorf("model %s: %w", p.Label, agentkit.ErrNoImageInput)
	}
	return nil
}

// ParseEffort reads a reasoning effort as a person or a file writes it: "", low, medium or high. Any
// other word is refused rather than passed on to a provider that would reject it on every turn.
func ParseEffort(s string) (agentkit.Effort, error) {
	switch e := agentkit.Effort(s); e {
	case agentkit.EffortNone, agentkit.EffortLow, agentkit.EffortMedium, agentkit.EffortHigh:
		return e, nil
	}
	return "", fmt.Errorf("effort %q: want low, medium or high", s)
}

// Router is the LLM every chat runs on. Each turn names the preset it asked for on its ctx
// (agentkit.ModelFrom, set from the chat's settings or the submit's override), and the Router hands it
// to that preset's client; a turn that names none runs on the default.
type Router struct {
	catalog *Catalog
	clients map[string]agentkit.LLM
}

// NewRouter builds a client per preset with build — the composition root knows the provider and its
// options, this package only which preset is which.
func NewRouter(c *Catalog, build func(Preset) agentkit.LLM) *Router {
	clients := make(map[string]agentkit.LLM, len(c.presets))
	for _, p := range c.presets {
		clients[p.Name] = build(p)
	}
	return &Router{catalog: c, clients: clients}
}

// Next hands the turn to its preset's client. A name no preset has — an agent naming one the owner
// since removed — fails the turn with the name in the error, rather than quietly running on another.
func (r *Router) Next(ctx context.Context, conv []agentkit.Message, tools []agentkit.ToolSpec) (agentkit.Step, error) {
	name := cmp.Or(agentkit.ModelFrom(ctx), r.catalog.def)
	llm, ok := r.clients[name]
	if !ok {
		return agentkit.Step{}, fmt.Errorf("models: %w: %q", ErrUnknownPreset, name)
	}
	return llm.Next(ctx, conv, tools)
}

var _ agentkit.LLM = (*Router)(nil)
