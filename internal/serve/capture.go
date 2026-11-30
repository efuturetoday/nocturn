package serve

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/internal/auth"
)

// The capture domain: asking an appliance to record its own microphone, so a voice can be enrolled
// through the channel it will later be recognised through.
//
// It is deliberately not part of the voice domain. A voice session opens a live model, bills for
// every second, streams the room to a provider, and mutes the microphone upstream whenever the board
// speaks — all of which enrolment neither needs nor wants. What it needs is the microphone and
// nothing else, which is a different thing to ask for and therefore a different command.
//
// Nothing here writes audio. The device streams on the uplink it already has, and the daemon writes
// it exactly as it writes speech during a conversation — see enroll.go, and note the recording only
// happens at all when NOCTURN_VOICE_CAPTURE armed it.

// CaptureStart asks a device to begin streaming its microphone. Device is named rather than implied,
// because the connection asking is not the one recording: enrolment is driven from a phone or a
// command line, and the microphone is in the hallway.
type CaptureStart struct {
	Cmd    string `json:"cmd" tstype:"'capture.start'"`
	Device string `json:"device"`
}

// CaptureStop ends it. The device also stops on its own after a bounded time, so a caller that dies
// mid-recording cannot leave a microphone streaming — this is the polite path, not the only one.
type CaptureStop struct {
	Cmd    string `json:"cmd" tstype:"'capture.stop'"`
	Device string `json:"device"`
}

// CaptureCommand is what reaches the device. The wire shape is flat and the device matches on the
// command string alone, since it already knows which device it is.
type CaptureCommand struct {
	Type string `json:"type" tstype:"'capture.start' | 'capture.stop'"` // "capture.start" | "capture.stop"
}

// captureCmd routes the capture domain, which only a class that may record reaches (domains).
func (c *conn) captureCmd(ctx context.Context, cmd string, data []byte) {
	var m struct {
		Device string `json:"device"`
	}
	if err := json.Unmarshal(data, &m); err != nil || m.Device == "" {
		c.badRequest(ctx, "bad "+cmd+": a device is required")
		return
	}

	switch cmd {
	case "capture.start", "capture.stop":
		// control reaches the device's newest connection, or nobody when it is offline. Silence is
		// the honest answer: the daemon cannot know whether a device it cannot reach is recording.
		c.hub.relayCapture(m.Device, cmd)
		c.log.Info("capture command relayed", "cmd", cmd, "target", m.Device)
	default:
		c.badRequest(ctx, "unknown command: "+cmd)
	}
}

// relayCapture sends a capture command to a device's newest connection and reports whether one that
// records was there to take it.
func (h *hub) relayCapture(device, cmd string) bool {
	target := h.newest(device)
	if target == nil {
		return false
	}
	reached := target.can.receives(streamSession)
	if reached {
		target.deliver(CaptureCommand{Type: cmd})
	}
	// Stopping ends the last recording here too. Nothing else would: recordings are cut by silence or
	// by length, and a device that has stopped sending produces neither — the tail would sit in a
	// buffer until the connection happened to drop.
	if cmd == "capture.stop" {
		target.capture.flush(time.Now())
	}
	return reached
}

// handleCapture starts or stops a recording for `nocturn enroll`, which has no WebSocket of its own
// to be told anything on (handleReload says why the command line is answered over HTTP). Unlike the
// wire command it names the device by its id or by a name only one device has, and it is answered
// with the device the command reached, so the command line never reports a recording nobody makes:
// a name nobody has is 404, a name several devices share or a device that is not connected 409.
func handleCapture(w http.ResponseWriter, r *http.Request, devices *auth.Store, h *hub, log *slog.Logger) {
	caller, ok := devices.Lookup(bearerOf(r))
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if !capabilitiesOf(caller.Class).captureAudio {
		log.Warn("capture refused", "remote", r.RemoteAddr, "caller", caller.Class)
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var body struct {
		Cmd    string `json:"cmd"`
		Device string `json:"device"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Device == "" ||
		(body.Cmd != "capture.start" && body.Cmd != "capture.stop") {
		http.Error(w, "name a device and capture.start or capture.stop", http.StatusBadRequest)
		return
	}
	d, err := captureTarget(devices.List(), body.Device)
	if err != nil {
		status := http.StatusConflict
		if errors.Is(err, errNoSuchDevice) {
			status = http.StatusNotFound
		}
		http.Error(w, err.Error(), status)
		return
	}
	if !h.relayCapture(d.ID, body.Cmd) {
		http.Error(w, fmt.Sprintf("%s (%s) is not connected", d.Name, d.ID), http.StatusConflict)
		return
	}
	log.Info("capture command relayed", "cmd", body.Cmd, "target", d.ID, "by", caller.Name)
	writeJSON(w, map[string]string{"id": d.ID, "name": d.Name})
}

// errNoSuchDevice is a capture naming a device the household does not have.
var errNoSuchDevice = errors.New("no such device")

// captureTarget is the device ref names: the one with that id, or else the one device with that name,
// ignoring case. A name several devices share names none of them.
func captureTarget(all []auth.Device, ref string) (auth.Device, error) {
	var named []auth.Device
	for _, d := range all {
		if d.ID == ref {
			return d, nil
		}
		if strings.EqualFold(d.Name, ref) {
			named = append(named, d)
		}
	}
	switch len(named) {
	case 0:
		return auth.Device{}, fmt.Errorf("%w: no device has the id or the name %q", errNoSuchDevice, ref)
	case 1:
		return named[0], nil
	}
	ids := make([]string, len(named))
	for i, d := range named {
		ids[i] = d.ID
	}
	return auth.Device{}, fmt.Errorf("%d devices are named %q; name one by its id: %s", len(named), ref, strings.Join(ids, ", "))
}
