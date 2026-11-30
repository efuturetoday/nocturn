package imagegen_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/attachment"
	"github.com/efuturetoday/nocturn/internal/hitl"
	"github.com/efuturetoday/nocturn/internal/imagegen"
	"github.com/efuturetoday/nocturn/internal/secret"
)

// png is a picture whose bytes say PNG, told apart by tag.
func png(tag string) []byte { return []byte("\x89PNG\r\n\x1a\n" + tag) }

// painter paints a picture per asked one and remembers what it was asked.
type painter struct {
	mu    sync.Mutex
	asked []imagegen.Request
	out   func(n int) [][]byte
}

func (p *painter) Paint(_ context.Context, r imagegen.Request) (imagegen.Result, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked = append(p.asked, r)
	res := imagegen.Result{Text: "Here.", Cost: 0.03 * float64(r.N), Costed: true}
	pictures := p.out
	if pictures == nil {
		pictures = func(n int) [][]byte {
			var out [][]byte
			for i := range n {
				out = append(out, png(r.Prompt+string(rune('a'+i))))
			}
			return out
		}
	}
	for _, data := range pictures(r.N) {
		res.Images = append(res.Images, agentkit.Image{MIME: "image/png", Data: data})
	}
	return res, nil
}

// approver answers every ask the same way and remembers the action and the cost it was told.
type approver struct {
	mu      sync.Mutex
	approve bool
	asked   []gate.Action
	costs   []float64
}

func (a *approver) Ask(ctx context.Context, act gate.Action, _ gate.Recall, _ []gate.Grant) (bool, gate.Grant, gate.Recall, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.asked = append(a.asked, act)
	a.costs = append(a.costs, hitl.CostOf(ctx))
	return a.approve, gate.Grant{Kind: act.Kind, Target: act.Target}, gate.RecallNever, nil
}

// script is an LLM that makes the calls it is given, one per round, then answers.
type script struct {
	mu    sync.Mutex
	calls []agentkit.ToolCall
	n     int
}

func (s *script) Next(context.Context, []agentkit.Message, []agentkit.ToolSpec) (agentkit.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.n < len(s.calls) {
		s.n++
		return agentkit.Step{ToolCalls: []agentkit.ToolCall{s.calls[s.n-1]}}, nil
	}
	return agentkit.Step{Answer: "done"}, nil
}

type rig struct {
	store   *attachment.Store
	painter *painter
	ask     *approver
	tools   agentkit.ToolSet
}

func newRig(t *testing.T, approve, edits bool, scanner *secret.Scanner) *rig {
	t.Helper()
	store, err := attachment.Open(t.TempDir(), attachment.Limits{MaxBytes: 1 << 20, MaxAudioBytes: 1 << 20, PerMessage: 4})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	r := &rig{store: store, painter: &painter{}, ask: &approver{approve: approve}}
	list, err := imagegen.Tools(imagegen.Config{
		Painter: r.painter,
		Model:   imagegen.Model{Label: "Nano Banana", ID: "google/gemini-2.5-flash-image", Edits: edits, Price: 0.04},
		Store:   store,
		Scanner: scanner,
	})
	if err != nil {
		t.Fatal(err)
	}
	if r.tools, err = agentkit.NewToolSet(list...); err != nil {
		t.Fatal(err)
	}
	return r
}

// turn runs one turn that makes calls in order, and returns the ToolEnd of each and the results.
func (r *rig) turn(t *testing.T, calls ...agentkit.ToolCall) []agentkit.ToolEnd {
	t.Helper()
	var mu sync.Mutex
	var ends []agentkit.ToolEnd
	// The tree lets the holder have the tools (the name check) and asks about the image kind.
	ctx := gate.With(t.Context(), gate.PolicyFunc(func(_ context.Context, a gate.Action) gate.Ruling {
		if a.Kind == imagegen.Kind {
			return gate.AskWith(gate.RecallAlways)
		}
		return gate.Allowed()
	}), gate.NewMemGrants(), r.ask)
	ctx = agentkit.WithSink(ctx, func(e agentkit.Event) {
		if end, ok := e.(agentkit.ToolEnd); ok {
			mu.Lock()
			ends = append(ends, end)
			mu.Unlock()
		}
	})
	if _, err := agentkit.Once(ctx, &script{calls: calls}, "draw", agentkit.WithTools(r.tools), agentkit.WithMedia(r.store.Load, 4)); err != nil {
		t.Fatalf("turn: %v", err)
	}
	return ends
}

func call(id, tool, args string) agentkit.ToolCall {
	return agentkit.ToolCall{ID: id, Tool: tool, Args: args}
}

func TestGenerate_AsksForTheModelWithItsCostThenKeepsAndAttachesThePictures(t *testing.T) {
	r := newRig(t, true, false, nil)
	ends := r.turn(t, call("c1", imagegen.GenerateTool, `{"prompt":"a lighthouse at dusk","size":"landscape","n":2}`))

	if len(r.ask.asked) != 1 || r.ask.asked[0].Kind != imagegen.Kind || r.ask.asked[0].Target != "google/gemini-2.5-flash-image" {
		t.Fatalf("asked %+v, want one ask of the image kind for the model", r.ask.asked)
	}
	if r.ask.costs[0] != 0.08 {
		t.Fatalf("the ask was told a cost of %v, want two pictures at the owner's price", r.ask.costs[0])
	}
	if len(r.painter.asked) != 1 || r.painter.asked[0].Shape != imagegen.ShapeLandscape || r.painter.asked[0].N != 2 {
		t.Fatalf("painted %+v", r.painter.asked)
	}
	if len(ends) != 1 || len(ends[0].Images) != 2 || ends[0].Err != nil {
		t.Fatalf("ToolEnd %+v, want two pictures attached", ends)
	}
	var res struct {
		Images []struct{ Ref, MIME string }
		Model  string
		Cost   *float64
	}
	if err := json.Unmarshal([]byte(ends[0].Result), &res); err != nil {
		t.Fatalf("result %q: %v", ends[0].Result, err)
	}
	if len(res.Images) != 2 || res.Images[0].Ref != ends[0].Images[0].Ref || res.Model != "Nano Banana" || res.Cost == nil || *res.Cost != 0.06 {
		t.Fatalf("result %+v", res)
	}
	for _, img := range ends[0].Images {
		if img.Data != nil || img.MIME != "image/png" {
			t.Fatalf("attached %+v, want a reference without bytes", img)
		}
		if _, err := r.store.Use(img.Ref); err != nil {
			t.Fatalf("picture %s is not kept: %v", img.Ref, err)
		}
	}
}

func TestGenerate_ADenialPaintsNothing(t *testing.T) {
	r := newRig(t, false, false, nil)
	ends := r.turn(t, call("c1", imagegen.GenerateTool, `{"prompt":"a lighthouse"}`))
	if ends[0].Err == nil || !strings.Contains(ends[0].Err.Error(), "denied") || len(r.painter.asked) != 0 || len(ends[0].Images) != 0 {
		t.Fatalf("a denied call ended %+v and painted %d", ends[0], len(r.painter.asked))
	}
}

func TestGenerate_ASecretInThePromptNeverLeaves(t *testing.T) {
	secrets := secret.NewStore()
	secrets.Set("api", []byte("SUPERSECRETVALUE123"))
	r := newRig(t, true, false, secret.NewScanner(secrets))
	ends := r.turn(t, call("c1", imagegen.GenerateTool, `{"prompt":"a sign that reads SUPERSECRETVALUE123"}`))
	if ends[0].Err == nil || strings.Contains(ends[0].Err.Error(), "SUPERSECRET") {
		t.Fatalf("ended %v, want a refusal that does not name the secret", ends[0].Err)
	}
	if len(r.ask.asked) != 0 || len(r.painter.asked) != 0 {
		t.Fatal("a prompt with a secret reached the gate or the painter")
	}
}

func TestGenerate_RefusesWhatItWouldNotAsk(t *testing.T) {
	r := newRig(t, true, false, nil)
	for _, args := range []string{`{}`, `{"prompt":"  "}`, `{"prompt":"x","n":5}`, `{"prompt":"x","n":0}`, `{"prompt":"x","size":"round"}`, `{"prompt":"` + strings.Repeat("x", 4001) + `"}`} {
		if ends := r.turn(t, call("c1", imagegen.GenerateTool, args)); ends[0].Err == nil {
			t.Errorf("%s: taken", args)
		}
	}
	if len(r.ask.asked) != 0 {
		t.Fatalf("a refused call was asked about: %+v", r.ask.asked)
	}
}

func TestGenerate_OutsideAConversationPaysForNothing(t *testing.T) {
	r := newRig(t, true, false, nil)
	_, err := r.tools.Call(gate.With(t.Context(), gate.PolicyFunc(func(context.Context, gate.Action) gate.Ruling { return gate.Allowed() }), nil, nil),
		imagegen.GenerateTool, `{"prompt":"x"}`)
	if err == nil || len(r.painter.asked) != 0 {
		t.Fatalf("a call outside a turn: %v, painted %d", err, len(r.painter.asked))
	}
}

func TestGenerate_WhatIsNotAPictureIsNotKept(t *testing.T) {
	r := newRig(t, true, false, nil)
	r.painter.out = func(int) [][]byte { return [][]byte{[]byte("<html>")} }
	ends := r.turn(t, call("c1", imagegen.GenerateTool, `{"prompt":"x"}`))
	if ends[0].Err == nil || len(ends[0].Images) != 0 {
		t.Fatalf("ended %+v, want nothing kept and the call failed", ends[0])
	}
}

func TestEdit_ChangesThePictureOfTheConversation(t *testing.T) {
	r := newRig(t, true, true, nil)
	ends := r.turn(t,
		call("c1", imagegen.GenerateTool, `{"prompt":"a lighthouse"}`),
		call("c2", imagegen.EditTool, `{"prompt":"darker"}`),
	)
	if len(ends) != 2 || ends[1].Err != nil {
		t.Fatalf("ends %+v", ends)
	}
	made := ends[0].Images[0].Ref
	edit := r.painter.asked[1]
	if len(edit.Inputs) != 1 || edit.Inputs[0].Ref != made || string(edit.Inputs[0].Data) != string(png("a lighthousea")) {
		t.Fatalf("the edit was given %+v, want the newest picture with its bytes", edit.Inputs)
	}
	if edit.Shape != "" || r.ask.costs[1] != 0.04 {
		t.Fatalf("an edit asked shape %q at %v", edit.Shape, r.ask.costs[1])
	}
	if len(ends[1].Images) != 1 || ends[1].Images[0].Ref == made {
		t.Fatalf("the edit attached %+v, want a new picture", ends[1].Images)
	}
}

func TestEdit_NamesAPictureByTheBeginningOfItsRef(t *testing.T) {
	r := newRig(t, true, true, nil)
	ends := r.turn(t, call("c1", imagegen.GenerateTool, `{"prompt":"a lighthouse","n":2}`))
	first := ends[0].Images[0].Ref

	ends = r.turn(t,
		call("c1", imagegen.GenerateTool, `{"prompt":"a lighthouse","n":2}`),
		call("c2", imagegen.EditTool, `{"image":"`+first[:10]+`","prompt":"darker","mask":"`+first+`"}`),
		call("c3", imagegen.EditTool, `{"image":"0123456789abcdef","prompt":"darker"}`),
		call("c4", imagegen.EditTool, `{"image":"abc","prompt":"darker"}`),
	)
	edit := r.painter.asked[len(r.painter.asked)-1]
	if edit.Inputs[0].Ref != first || edit.Mask == nil || edit.Mask.Ref != first {
		t.Fatalf("the edit was given %+v and mask %+v, want the named picture", edit.Inputs, edit.Mask)
	}
	if ends[2].Err == nil || !strings.Contains(ends[2].Err.Error(), first[:12]) {
		t.Fatalf("an unknown ref ended %v, want the conversation's pictures listed", ends[2].Err)
	}
	if ends[3].Err == nil {
		t.Fatal("three characters named a picture")
	}
}

func TestEdit_NothingToChange(t *testing.T) {
	r := newRig(t, true, true, nil)
	ends := r.turn(t, call("c1", imagegen.EditTool, `{"prompt":"darker"}`))
	if ends[0].Err == nil || len(r.ask.asked) != 0 {
		t.Fatalf("an edit of no picture ended %v after %d asks", ends[0].Err, len(r.ask.asked))
	}
}

func TestTools_AModelThatDoesNotEditHasNoEditTool(t *testing.T) {
	r := newRig(t, true, false, nil)
	if _, ok := r.tools[imagegen.EditTool]; ok {
		t.Fatal("image_edit exists for a model that takes no pictures")
	}
	if _, err := imagegen.Tools(imagegen.Config{}); err == nil {
		t.Fatal("tools without a painter, a store or a model were built")
	}
}
