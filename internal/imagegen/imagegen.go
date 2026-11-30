// Package imagegen is the image tools: image_generate makes pictures from a description, image_edit
// makes one from a picture of the conversation and a description, both with the owner's image model
// (models.Settings.ImageModel) behind the Painter port.
//
// A picture made is kept like one a person sent: in the workspace's attachment store, by the SHA-256
// of its bytes, sniffed and size-limited there (attachment.Store.Put), and attached to the call's
// result (agentkit.AttachImages), so it is in the transcript by reference, shown under the answer,
// released with the chat, and sent to the chat's model on later turns within the images budget.
// image_edit takes only a picture of this conversation (agentkit.ConversationImages): the newest when
// none is named, otherwise the one whose ref starts with what the model wrote.
//
// Both tools cost money and send the description, and image_edit a picture, to the image model's
// provider. So both check Kind with the model's provider id as the target (an "always" answer covers
// that model and no other), ask in a chat by default (Spec), and say what the call is estimated to
// cost from the owner's price before they ask (hitl.WithCost). The description is model output
// leaving the workspace: it passes the egress scanner first. A picture the provider only links to is
// never fetched (agentkit/openai).
package imagegen

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/attachment"
	"github.com/efuturetoday/nocturn/internal/hitl"
	"github.com/efuturetoday/nocturn/internal/kinds"
	"github.com/efuturetoday/nocturn/internal/secret"
)

// Kind is the gate Kind of both image tools. Its target is the image model's provider id.
const Kind = "image"

// Spec registers Kind: a picture costs money and sends a description to a provider, so a watched
// chat is asked as an unwatched run is, and a spoken session may not make one at all. The target is
// matched as a glob: an answer is remembered for the one model it was given for.
var Spec = kinds.Spec{Kind: Kind, Attended: kinds.Ask, Unattended: kinds.Ask, Voice: false, Target: "glob"}

// The tools' names.
const (
	GenerateTool = "image_generate"
	EditTool     = "image_edit"
)

// The shapes a picture may be asked in.
const (
	ShapeSquare    = "square"
	ShapeLandscape = "landscape"
	ShapePortrait  = "portrait"
)

// MaxImages is the most pictures one call makes; a message carries no more than the attachment
// store's PerMessage either.
const MaxImages = 4

// maxPrompt is the longest description taken, in characters: a paragraph a person could read in an
// approval, not a document.
const maxPrompt = 4000

// minRef is the shortest beginning of a ref that names a picture.
const minRef = 8

// Request is what the Painter is asked: a description, the shape and the number of pictures, and for
// an edit the pictures to change (with their Data) and where (Mask).
type Request struct {
	Prompt string
	Shape  string // ShapeSquare, ShapeLandscape, ShapePortrait; "" is the input's own, or square
	N      int
	Inputs []agentkit.Image
	Mask   *agentkit.Image
}

// Result is what the Painter made: the pictures with their bytes, what the model said beside them,
// and what the provider said it cost (Costed).
type Result struct {
	Images []agentkit.Image
	Text   string
	Cost   float64
	Costed bool
}

// Painter makes pictures. agentkit/openai's ImageClient is one, adapted at the composition root.
type Painter interface {
	Paint(ctx context.Context, r Request) (Result, error)
}

// PainterFunc is a Painter as a function.
type PainterFunc func(ctx context.Context, r Request) (Result, error)

// Paint implements Painter.
func (f PainterFunc) Paint(ctx context.Context, r Request) (Result, error) { return f(ctx, r) }

// Model is the image model as the owner named it.
type Model struct {
	Label string  // what a person is shown ("Nano Banana")
	ID    string  // the provider's id, the gate's target
	Edits bool    // it takes pictures to change: image_edit exists
	Price float64 // one picture, in US dollars, as the owner states it; 0 says nothing
}

// Config is what the tools are built over. Every field but Log is required.
type Config struct {
	Painter Painter
	Model   Model
	Store   *attachment.Store
	Scanner *secret.Scanner
	Log     *slog.Logger
}

// Tools builds image_generate, and image_edit when the model edits.
func Tools(c Config) ([]agentkit.Tool, error) {
	switch {
	case c.Painter == nil:
		return nil, errors.New("imagegen: no painter")
	case c.Store == nil:
		return nil, errors.New("imagegen: no attachment store to keep the pictures in")
	case c.Model.ID == "":
		return nil, errors.New("imagegen: no image model")
	}
	if c.Log == nil {
		c.Log = slog.New(slog.DiscardHandler)
	}
	t := &painting{Config: c, most: min(MaxImages, c.Store.Limits().PerMessage)}
	generate, err := agentkit.NewTool(GenerateTool,
		fmt.Sprintf("Make pictures from a description with the image model %s. Each picture costs money and the person is asked first. "+
			"The pictures are shown to the person with your answer: do not link or describe them as files. "+
			"Returns the ref of each picture, by which image_edit changes it.", c.Model.Label),
		t.generate,
		agentkit.WithSchema(agentkit.Object(
			agentkit.Prop("prompt", agentkit.String("What the picture shows, in detail: subject, style, light, composition")),
			agentkit.Prop("size", agentkit.String("The picture's shape").WithEnum(ShapeSquare, ShapeLandscape, ShapePortrait)),
			agentkit.Prop("n", agentkit.Integer(fmt.Sprintf("How many pictures, 1 to %d; 1 when left out", t.most))),
		).Require("prompt")),
	)
	if err != nil {
		return nil, err
	}
	if !c.Model.Edits {
		return []agentkit.Tool{generate}, nil
	}
	edit, err := agentkit.NewTool(EditTool,
		fmt.Sprintf("Change a picture of this conversation with the image model %s: one the person sent or one image_generate or image_edit made. "+
			"It costs money and the person is asked first. The new picture is shown to the person with your answer. "+
			"Returns its ref.", c.Model.Label),
		t.edit,
		agentkit.WithSchema(agentkit.Object(
			agentkit.Prop("image", agentkit.String("The ref of the picture to change, or its first 8 characters or more; the newest picture of the conversation when left out")),
			agentkit.Prop("prompt", agentkit.String("What to change, and what to keep")),
			agentkit.Prop("mask", agentkit.String("The ref of a picture of this conversation whose transparent pixels are where to change it; anywhere when left out")),
		).Require("prompt")),
	)
	if err != nil {
		return nil, err
	}
	return []agentkit.Tool{generate, edit}, nil
}

type painting struct {
	Config
	most int // the most pictures one call makes
}

func (t *painting) generate(ctx context.Context, args string) (string, error) {
	var a struct {
		Prompt string `json:"prompt"`
		Size   string `json:"size"`
		N      *int   `json:"n"`
	}
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	prompt, err := checkPrompt(a.Prompt)
	if err != nil {
		return "", err
	}
	switch a.Size {
	case "", ShapeSquare, ShapeLandscape, ShapePortrait:
	default:
		return "", fmt.Errorf("size %q: want square, landscape or portrait", a.Size)
	}
	n := 1
	if a.N != nil {
		n = *a.N
	}
	if n < 1 || n > t.most {
		return "", fmt.Errorf("n %d: ask for 1 to %d pictures", n, t.most)
	}
	return t.paint(ctx, Request{Prompt: prompt, Shape: a.Size, N: n})
}

func (t *painting) edit(ctx context.Context, args string) (string, error) {
	var a struct {
		Image  string `json:"image"`
		Prompt string `json:"prompt"`
		Mask   string `json:"mask"`
	}
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	prompt, err := checkPrompt(a.Prompt)
	if err != nil {
		return "", err
	}
	in, err := t.picture(ctx, a.Image, true)
	if err != nil {
		return "", err
	}
	r := Request{Prompt: prompt, N: 1, Inputs: []agentkit.Image{in}}
	if a.Mask != "" {
		mask, err := t.picture(ctx, a.Mask, false)
		if err != nil {
			return "", fmt.Errorf("mask: %w", err)
		}
		r.Mask = &mask
	}
	return t.paint(ctx, r)
}

// checkPrompt is a description as it is sent: trimmed, not empty, not longer than maxPrompt.
func checkPrompt(p string) (string, error) {
	p = strings.TrimSpace(p)
	switch {
	case p == "":
		return "", errors.New("missing required field: prompt")
	case utf8.RuneCountInString(p) > maxPrompt:
		return "", fmt.Errorf("prompt: at most %d characters", maxPrompt)
	}
	return p, nil
}

// picture is the picture of this conversation named by the beginning of its ref, with its bytes:
// the newest when name is "" and newest is allowed.
func (t *painting) picture(ctx context.Context, name string, newest bool) (agentkit.Image, error) {
	ref, err := pick(agentkit.ConversationImages(ctx), name, newest)
	if err != nil {
		return agentkit.Image{}, err
	}
	img, err := t.Store.Use(ref)
	if err != nil {
		return agentkit.Image{}, fmt.Errorf("picture %s: %w", short(ref), err)
	}
	if img.Data, err = t.Store.Load(ctx, ref); err != nil {
		return agentkit.Image{}, fmt.Errorf("picture %s: %w", short(ref), err)
	}
	return img, nil
}

// pick chooses among a conversation's images, newest first, the one name names.
func pick(images []agentkit.Image, name string, newest bool) (string, error) {
	if len(images) == 0 {
		return "", errors.New("this conversation has no picture to change")
	}
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		if !newest {
			return "", errors.New("name the picture by its ref")
		}
		return images[0].Ref, nil
	}
	if len(name) < minRef {
		return "", fmt.Errorf("%q: name a picture by its ref, at least %d characters of it", name, minRef)
	}
	var found []string
	for _, img := range images {
		if strings.HasPrefix(img.Ref, name) && !slices.Contains(found, img.Ref) {
			found = append(found, img.Ref)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return "", fmt.Errorf("no picture %q in this conversation; its pictures, newest first: %s", name, listed(images))
	default:
		return "", fmt.Errorf("%q names %d pictures of this conversation; give more of the ref", name, len(found))
	}
}

// listed is a conversation's pictures as a model reads them in a refusal: a few short refs.
func listed(images []agentkit.Image) string {
	var refs []string
	for _, img := range images {
		if s := short(img.Ref); !slices.Contains(refs, s) {
			refs = append(refs, s)
		}
		if len(refs) == 6 {
			break
		}
	}
	return strings.Join(refs, ", ")
}

// short is the beginning of a ref, as a log line or a refusal names a picture.
func short(ref string) string {
	if len(ref) > 12 {
		return ref[:12]
	}
	return ref
}

// errRefused is what the model is told when the description may not leave: generic, so it does not
// learn which of its words is a stored secret.
var errRefused = errors.New("refused before anything was sent")

// result is what a call answers the model with.
type result struct {
	Images  []made   `json:"images"`
	Model   string   `json:"model"`
	Cost    *float64 `json:"cost,omitempty"` // US dollars, as the provider reported
	Said    string   `json:"said,omitempty"` // what the image model said beside the pictures
	Dropped int      `json:"dropped,omitempty"`
	Note    string   `json:"note"`
}

type made struct {
	Ref  string `json:"ref"`
	MIME string `json:"mime"`
}

// paint asks the image model, after the egress scan and the gate, keeps what it made and attaches it
// to the call.
func (t *painting) paint(ctx context.Context, r Request) (string, error) {
	// Nothing would keep a picture made here (a call from outside a turn): refuse before paying.
	if !agentkit.CanAttachImages(ctx) {
		return "", errors.New("pictures can only be made in a conversation, which keeps them")
	}
	if err := t.Scanner.ScanEgress(r.Prompt); err != nil {
		t.Log.WarnContext(ctx, "image: the description was refused by the egress scan", "tool", agentkit.CallingTool(ctx))
		return "", errRefused
	}
	if t.Model.Price > 0 {
		ctx = hitl.WithCost(ctx, t.Model.Price*float64(r.N))
	}
	if err := gate.Check(ctx, gate.Action{Kind: Kind, Target: t.Model.ID}); err != nil {
		return "", err
	}
	res, err := t.Painter.Paint(ctx, r)
	if err != nil {
		return "", fmt.Errorf("image model %s: %w", t.Model.Label, err)
	}
	out := result{Model: t.Model.Label, Said: res.Text, Note: "The pictures are shown to the person with your answer."}
	var kept []agentkit.Image
	for _, img := range res.Images {
		info, err := t.Store.Put(bytes.NewReader(img.Data))
		if err != nil {
			t.Log.WarnContext(ctx, "image: a picture the model made is not kept", "err", err)
			out.Dropped++
			continue
		}
		kept = append(kept, agentkit.Image{MIME: info.MIME, Ref: info.Ref})
		out.Images = append(out.Images, made{Ref: info.Ref, MIME: info.MIME})
	}
	if res.Costed {
		out.Cost = &res.Cost
	}
	t.Log.InfoContext(ctx, "image: pictures made", "model", t.Model.ID, "made", len(kept), "dropped", out.Dropped,
		"cost_reported", res.Costed, "cost_usd", res.Cost)
	if len(kept) == 0 {
		return "", fmt.Errorf("image model %s: none of the %d pictures it made could be kept", t.Model.Label, len(res.Images))
	}
	agentkit.AttachImages(ctx, kept...)
	data, err := json.Marshal(out)
	if err != nil {
		return "", fmt.Errorf("image: %w", err)
	}
	return string(data), nil
}
