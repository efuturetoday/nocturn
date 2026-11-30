package agentkit

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

// MediaLoader returns the bytes of the image or recording a consumer named ref (Image.Ref, Audio.Ref).
// The consumer owns where they live; agentkit only asks, once per turn, for the ones the model is sent
// (WithMedia).
type MediaLoader func(ctx context.Context, ref string) ([]byte, error)

// ErrNoImageInput is what an adapter refuses a turn with when its model takes no images and the
// person sent one. Refusing is the point: dropping the picture would have the model answer a
// question about something it never saw.
var ErrNoImageInput = errors.New("agentkit: this model takes no images")

// ErrNoAudioInput is what an adapter refuses a turn with when its model hears no audio and the turn's
// own input is a recording nothing was written down from: the model would answer a note, not what was
// said.
var ErrNoAudioInput = errors.New("agentkit: this model takes no audio")

// NoAudio is conv for a model that hears no audio: every recording's Data is dropped, so Shown renders
// its transcript, or its AudioNote where none was made — and a recording without a transcript on the
// turn's own input refuses the turn with ErrNoAudioInput.
func NoAudio(conv []Message) ([]Message, error) {
	cur := lastUser(conv)
	out := slices.Clone(conv)
	for i := range out {
		if out[i].Audio == nil {
			continue
		}
		if i == cur && out[i].Content == "" {
			return nil, ErrNoAudioInput
		}
		a := *out[i].Audio
		a.Data = nil
		out[i].Audio = &a
	}
	return out, nil
}

// TextOnly is conv for a model that takes no images: every earlier image becomes an ImageNote
// (its Data dropped, so Shown renders the note), and an image on the turn's own input — the last
// user message — refuses the turn with ErrNoImageInput. A conversation that switched to such a model
// therefore goes on, and only a new picture is refused.
func TextOnly(conv []Message) ([]Message, error) {
	cur := lastUser(conv)
	out := slices.Clone(conv)
	for i := range out {
		if len(out[i].Images) == 0 {
			continue
		}
		if i == cur {
			return nil, ErrNoImageInput
		}
		imgs := slices.Clone(out[i].Images)
		for j := range imgs {
			imgs[j].Data = nil
		}
		out[i].Images = imgs
	}
	return out, nil
}

// lastUser is the index of the last user message in conv, the turn's own input, or -1.
func lastUser(conv []Message) int {
	for i, m := range slices.Backward(conv) {
		if m.Role == RoleUser {
			return i
		}
	}
	return -1
}

// images gives conv's images the Data the model is sent, newest first: all of the turn's own input
// and history earlier ones, loaded through the media loader where they do not hold their bytes yet.
// Every other image is left without Data, which an adapter renders as an ImageNote (Message.Shown).
// conv is not changed; what is returned shares no Images slice with it.
func (c *config) images(ctx context.Context, conv []Message) ([]Message, error) {
	cur := lastUser(conv)
	budget := c.history
	out := slices.Clone(conv)
	for i := range slices.Backward(out) {
		if len(out[i].Images) == 0 {
			continue
		}
		imgs := slices.Clone(out[i].Images)
		for j := range slices.Backward(imgs) {
			if i != cur {
				if budget == 0 {
					imgs[j].Data = nil
					continue
				}
				budget--
			}
			if len(imgs[j].Data) > 0 {
				continue
			}
			if c.media == nil && i != cur {
				continue // nothing to load an earlier image with: a note, as configured
			}
			data, err := c.load(ctx, imgs[j].Ref)
			switch {
			case err != nil && i == cur:
				return nil, fmt.Errorf("agentkit: image %q: %w", imgs[j].Ref, err)
			case err != nil:
				c.log.WithContext(ctx).Warn("agentkit: an earlier image could not be loaded", "ref", imgs[j].Ref, "err", err)
			default:
				imgs[j].Data = data
			}
		}
		out[i].Images = imgs
	}
	return out, nil
}

// recordings gives conv's recordings the Data a model that hears them is sent, newest first, by the
// rule images follow: the turn's own and history earlier ones (counted apart from the images). The
// rest are left without Data, which Shown renders as their transcript or an AudioNote. A recording on
// the turn's own input that cannot be loaded fails the turn when nothing was written down from it, and
// is otherwise left to its transcript. An adapter whose model hears no audio drops the Data (NoAudio).
// conv is not changed; no Audio is shared with it.
func (c *config) recordings(ctx context.Context, conv []Message) ([]Message, error) {
	cur := lastUser(conv)
	budget := c.history
	out := slices.Clone(conv)
	for i := range slices.Backward(out) {
		if out[i].Audio == nil {
			continue
		}
		a := *out[i].Audio
		out[i].Audio = &a
		if i != cur {
			if budget == 0 {
				a.Data = nil
				continue
			}
			budget--
		}
		if len(a.Data) > 0 || (c.media == nil && i != cur) {
			continue
		}
		data, err := c.load(ctx, a.Ref)
		switch {
		case err != nil && i == cur && out[i].Content == "":
			return nil, fmt.Errorf("agentkit: recording %q: %w", a.Ref, err)
		case err != nil:
			c.log.WithContext(ctx).Warn("agentkit: a recording could not be loaded", "ref", a.Ref, "err", err)
		default:
			a.Data = data
		}
	}
	return out, nil
}

// errNoMedia is what loading an image fails with when the session was given no loader.
var errNoMedia = errors.New("no media loader configured (WithMedia)")

func (c *config) load(ctx context.Context, ref string) ([]byte, error) {
	if c.media == nil {
		return nil, errNoMedia
	}
	return c.media(ctx, ref)
}
