package serve

import (
	"context"

	"github.com/efuturetoday/nocturn/internal/view"
)

// ── client → server ──────────────────────────────────────────────────────────

// ModelListCmd asks for the model presets a chat may run on. They are the daemon's, not a
// workspace's, so it names none.
type ModelListCmd struct {
	Cmd string `json:"cmd" tstype:"'model.list'"`
}

// ── server → client ──────────────────────────────────────────────────────────

// ModelList is the model presets, in the owner's order, and the one a chat that names none runs on —
// and whether a message may be spoken: a preset that hears audio takes a voice note as it is
// (ModelPreset.Audio), and VoiceNotes, absent when the daemon has no transcriber, says who writes one
// down for the others. The app offers the microphone for the chosen preset when either holds. Like
// the presets it is the daemon's, so it rides here, on the answer every device asks for when it
// connects.
//
// ImageModel, absent when the owner named none, is the model the image tools draw with: what the app
// names in an approval of one, and whether a picture can be edited.
type ModelList struct {
	Type       string             `json:"type" tstype:"'model.list'"`
	Default    string             `json:"default"`
	Presets    []view.ModelPreset `json:"presets"`
	VoiceNotes *view.VoiceNotes   `json:"voiceNotes,omitempty"`
	ImageModel *view.ImageModel   `json:"imageModel,omitempty"`
}

// modelCmd dispatches a model.* action.
func (c *conn) modelCmd(ctx context.Context, cmd string, _ []byte) {
	switch cmd {
	case "model.list":
		c.send(ctx, modelList(c.hub))
	default:
		c.badRequest(ctx, "unknown action: "+cmd)
	}
}

// modelList renders the daemon's presets for the wire.
func modelList(h *hub) ModelList {
	list := ModelList{Type: "model.list", Default: h.models.Default(), Presets: view.ModelPresets(h.models), ImageModel: view.ImageModelOf(h.models)}
	if h.notes != nil {
		list.VoiceNotes = &view.VoiceNotes{By: h.notes.by}
	}
	return list
}
