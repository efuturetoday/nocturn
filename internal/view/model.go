package view

import (
	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/attachment"
	"github.com/efuturetoday/nocturn/internal/models"
)

// Effort is a reasoning effort as a chat or an agent sets it: "" leaves it to the model.
type Effort string

const (
	EffortDefault Effort = ""
	EffortLow     Effort = "low"
	EffortMedium  Effort = "medium"
	EffortHigh    Effort = "high"
)

// ModelPreset is one model a chat may run on, as the owner named it. Images, Audio and Effort say
// what it takes: a picker greys out the photo button for one without Images, offers the microphone
// for one with Audio (or when the daemon writes voice notes down), and shows a chat's effort as
// ignored on one without Effort.
type ModelPreset struct {
	Name   string `json:"name"`
	Label  string `json:"label"`
	Model  string `json:"model"` // the provider's id
	Images bool   `json:"images"`
	Audio  bool   `json:"audio"`
	Effort bool   `json:"effort"`
}

// ModelPresets is the presets the daemon offers, [] when none, in the owner's order.
func ModelPresets(c *models.Catalog) []ModelPreset {
	if c == nil {
		return []ModelPreset{}
	}
	return items(c.Presets(), func(p models.Preset) ModelPreset {
		return ModelPreset{Name: p.Name, Label: p.Label, Model: p.Model, Images: p.Images, Audio: p.Audio, Effort: p.Effort}
	})
}

// ImageModel is the model the image tools draw with, as the owner named it: Edits says image_edit
// exists (the model takes pictures to change), Price is one picture in US dollars, 0 when the owner
// stated none.
type ImageModel struct {
	Label string  `json:"label"`
	Model string  `json:"model"` // the provider's id, the target an approval of an image tool names
	Edits bool    `json:"edits"`
	Price float64 `json:"price,omitempty"`
}

// ImageModelOf is the catalog's image model, nil when there is none.
func ImageModelOf(c *models.Catalog) *ImageModel {
	p, ok := c.Image()
	if !ok {
		return nil
	}
	return &ImageModel{Label: p.Label, Model: p.Model, Edits: p.Images, Price: p.PricePerImage}
}

// Image is a picture a message carries, a person's or one an image tool made: Ref is what to fetch it
// by (GET /attachments/{ws}/{ref}).
type Image struct {
	Ref  string `json:"ref"`
	MIME string `json:"mime"`
}

// Images is the view of a message's images, nil when it has none.
func Images(imgs []agentkit.Image) []Image {
	return list(imgs, func(i agentkit.Image) Image { return Image{Ref: i.Ref, MIME: i.MIME} })
}

// Audio is the recording a voice note was spoken as: Ref is what to fetch it by (GET
// /attachments/{ws}/{ref}), DurationMs how long the recorder said it ran. The words are the message's
// content.
type Audio struct {
	Ref        string `json:"ref"`
	MIME       string `json:"mime"`
	DurationMs int64  `json:"durationMs"`
}

// AudioOf is the view of a message's recording, nil when it was written.
func AudioOf(a *agentkit.Audio) *Audio {
	if a == nil {
		return nil
	}
	return &Audio{Ref: a.Ref, MIME: a.MIME, DurationMs: a.DurationMs}
}

// VoiceNotes says the daemon takes voice notes, and who hears them: By names the service a recording
// is sent to for its transcript, so the app can say where the owner's voice goes.
type VoiceNotes struct {
	By string `json:"by"`
}

// Attachment is an image or a recording the daemon kept, as an upload is answered: the ref a
// chat.submit names it by, its type as its bytes say, and its size. Transcript is what a recording
// says, which becomes the voice note's text; "" for an image.
type Attachment struct {
	Ref        string `json:"ref"`
	MIME       string `json:"mime"`
	Size       int64  `json:"size"`
	Transcript string `json:"transcript,omitempty"`
}

// AttachmentOf is a kept file's view, without a transcript.
func AttachmentOf(i attachment.Info) Attachment {
	return Attachment{Ref: i.Ref, MIME: i.MIME, Size: i.Size}
}
