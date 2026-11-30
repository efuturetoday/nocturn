package agentkit

import (
	"context"
	"slices"
	"sync"
)

// Images a tool makes, and the images a tool may refer to, carried in ctx like the call's frame and
// name. A tool's result is text (Tool.Call); a picture it made rides beside that text instead: the
// tool hands it to AttachImages, and the turn's loop puts it on the call's result message
// (Message.Images on the RoleTool message) and on the call's ToolEnd. From there it is history like any
// other image: kept by reference, loaded for the model within the media budget (WithMedia), shown by a
// surface.

type madeKey struct{}
type conversationKey struct{}

// made collects the images the calls under one ToolSet.Call attach, and hands them on to the call
// around it. A loop's own (kept) is where they end: on the result message of the call it ran.
type made struct {
	mu     sync.Mutex
	images []Image
	parent *made
	kept   bool
}

func (m *made) add(images ...Image) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.images = append(m.images, images...)
}

func (m *made) take() []Image {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.images
	m.images = nil
	return out
}

func madeFrom(ctx context.Context) *made {
	m, _ := ctx.Value(madeKey{}).(*made)
	return m
}

// withMade opens a collector for one call under whatever collects around it.
func withMade(ctx context.Context, kept bool) (context.Context, *made) {
	m := &made{parent: madeFrom(ctx), kept: kept}
	return context.WithValue(ctx, madeKey{}, m), m
}

// AttachImages hands the images a tool made to the call it runs in: they ride on that call's result
// message and its ToolEnd, and on every call around it up to the turn's own, a script's call to a
// tool included. A sub-agent's turn keeps its own. Give each image its MIME and its Ref, the name the
// consumer's MediaLoader loads it by, and no Data: the loop loads it for the model when it is in the
// budget, as it does every image of the history.
//
// It reports whether anything will keep them: false outside a turn's tool call (a tool called
// directly, or by a surface that has no conversation), when the images go nowhere. A tool that would
// make an image at a cost asks CanAttachImages before it does.
func AttachImages(ctx context.Context, images ...Image) bool {
	if !CanAttachImages(ctx) {
		return false
	}
	madeFrom(ctx).add(images...)
	return true
}

// CanAttachImages reports whether images a tool attaches now are kept: whether the call runs inside a
// turn's loop, which puts them on its result message.
func CanAttachImages(ctx context.Context) bool {
	for m := madeFrom(ctx); m != nil; m = m.parent {
		if m.kept {
			return true
		}
	}
	return false
}

// ConversationImages is the images of the conversation the calling turn has so far, newest first:
// those its messages came with and those earlier calls made, without their Data. It is what a tool
// that works on a picture of this conversation chooses from — "the last one", or one by its Ref — so
// it can reach no image the model was not shown in this conversation. Empty outside a turn's call.
func ConversationImages(ctx context.Context) []Image {
	conv, _ := ctx.Value(conversationKey{}).([]Message)
	var out []Image
	for _, m := range slices.Backward(conv) {
		for _, img := range slices.Backward(m.Images) {
			img.Data = nil
			out = append(out, img)
		}
	}
	return out
}

// withConversation puts the turn's conversation so far on the ctx its tools are called with. conv is
// read only, and the loop only appends after it, so the slice it holds never changes under a tool.
func withConversation(ctx context.Context, conv []Message) context.Context {
	return context.WithValue(ctx, conversationKey{}, slices.Clip(conv))
}
