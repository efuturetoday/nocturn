package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/efuturetoday/nocturn/internal/auth"
)

// relayed drains the target device's connection and returns the capture command it was sent.
func relayed(t *testing.T, target *conn) CaptureCommand {
	t.Helper()
	msg := recv(t, target)
	got, ok := msg.(CaptureCommand)
	if !ok {
		t.Fatalf("device received %T, want CaptureCommand", msg)
	}
	return got
}

// wantError takes one message off the caller's queue and fails unless it is a refusal.
func wantError(t *testing.T, c *conn, context string) {
	t.Helper()
	if msg := recv(t, c); msg != nil {
		if _, ok := msg.(ErrorEvent); !ok {
			t.Errorf("%s produced %T, want an Error", context, msg)
		}
	}
}

// household wires a caller and a satellite onto one hub, the way an accepted connection is wired.
func household(t *testing.T, callerCan capabilities) (caller, satellite *conn) {
	t.Helper()
	h := newHub(defaultHeartbeat)

	caller = testConn()
	caller.hub = h
	caller.device = "phone"
	caller.can = callerCan

	satellite = testConn()
	satellite.hub = h
	satellite.device = "kitchen"
	satellite.can = capabilitiesOf("appliance")

	h.add(caller)
	h.add(satellite)
	return caller, satellite
}

func TestCaptureRelaysToTheNamedDevice(t *testing.T) {
	caller, satellite := household(t, capabilities{captureAudio: true})

	for _, cmd := range []string{"capture.start", "capture.stop"} {
		caller.captureCmd(context.Background(), cmd, []byte(`{"cmd":"`+cmd+`","device":"kitchen"}`))
		if got := relayed(t, satellite); got.Type != cmd {
			t.Errorf("device received %q, want %q", got.Type, cmd)
		}
	}
}

// The check that carries the weight: a speaker in the hallway must not be able to switch on the
// microphone in the bedroom. Authority is the CALLER's, and an appliance has none.
func TestCaptureRefusesAnAppliance(t *testing.T) {
	caller, satellite := household(t, capabilitiesOf("appliance"))

	caller.dispatch(context.Background(), []byte(`{"cmd":"capture.start","device":"kitchen"}`))

	msg := recv(t, caller)
	if _, ok := msg.(ErrorEvent); !ok {
		t.Fatalf("caller received %T, want an Error", msg)
	}
	select {
	case got := <-satellite.session:
		t.Fatalf("the target was sent %v despite the refusal", got)
	default:
	}
}

func TestCaptureRequiresADevice(t *testing.T) {
	caller, _ := household(t, capabilities{captureAudio: true})

	for _, body := range []string{
		`{"cmd":"capture.start"}`,             // no device named
		`{"cmd":"capture.start","device":""}`, // named as empty
		`{`,                                   // not JSON at all
	} {
		caller.captureCmd(context.Background(), "capture.start", []byte(body))
		wantError(t, caller, body)
	}
}

func TestCaptureRejectsAnUnknownCommand(t *testing.T) {
	caller, _ := household(t, capabilities{captureAudio: true})

	caller.captureCmd(context.Background(), "capture.explode", []byte(`{"device":"kitchen"}`))
	wantError(t, caller, "capture.explode")
}

// A device that is not connected is not an error: the daemon cannot know whether an unreachable
// device is recording, and inventing an answer would be worse than saying nothing.
func TestCaptureForAnAbsentDeviceIsQuiet(t *testing.T) {
	caller, _ := household(t, capabilities{captureAudio: true})

	caller.captureCmd(context.Background(), "capture.start", []byte(`{"device":"garage"}`))
	select {
	case msg := <-caller.control:
		t.Fatalf("caller received %v, want silence", msg)
	default:
	}
}

// The device is told about a pending approval on the CONTROL queue, which overtakes audio: showing
// a wait after the sentence it interrupted has finished playing would be showing it too late.
func TestWaitingReachesTheDevice(t *testing.T) {
	h := newHub(defaultHeartbeat)
	device := testConn()
	device.hub = h
	device.device = "kitchen"
	device.can = capabilitiesOf("appliance")
	h.add(device)

	sink := &deviceSink{hub: h, device: "kitchen", ws: "main"}

	for _, tc := range []struct {
		on    bool
		state string
	}{
		{true, "approval"},
		{false, "thinking"},
	} {
		if err := sink.Waiting(tc.on); err != nil {
			t.Fatal(err)
		}
		msg := recv(t, device)
		got, ok := msg.(VoiceState)
		if !ok {
			t.Fatalf("device received %T, want VoiceState", msg)
		}
		if got.State != tc.state {
			t.Errorf("Waiting(%v) sent state %q, want %q", tc.on, got.State, tc.state)
		}
		if got.Ws != "main" {
			t.Errorf("Waiting(%v) sent workspace %q, want main", tc.on, got.Ws)
		}
	}
}

// `nocturn enroll --device` names a device by its id or by its name, and is answered with the device
// a recording reached: a name nobody has, a name two devices share and a device that is not
// connected are each refused, so the command never reports a recording nobody makes.
func TestHandleCapture_NamesADeviceByIDOrName(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	h := newHub(defaultHeartbeat)
	log := slog.New(slog.DiscardHandler)
	mint := func(name string, class auth.Class) (bearer string, id string) {
		t.Helper()
		bearer, err := s.Mint(name, class)
		if err != nil {
			t.Fatal(err)
		}
		d, _ := s.Lookup(bearer)
		return bearer, d.ID
	}
	cli, _ := mint("cli", auth.ClassTool)
	appliance, kitchen := mint("Kitchen", auth.ClassAppliance)
	mint("hall", auth.ClassAppliance)
	mint("hall", auth.ClassAppliance)
	mint("bedroom", auth.ClassAppliance)

	satellite := testConn()
	satellite.hub, satellite.device, satellite.can = h, kitchen, capabilitiesOf(auth.ClassAppliance)
	h.add(satellite)

	capture := func(bearer, cmd, device string) *httptest.ResponseRecorder {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"cmd": cmd, "device": device})
		req := httptest.NewRequest(http.MethodPost, "/capture", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+bearer)
		rec := httptest.NewRecorder()
		handleCapture(rec, req, s, h, log)
		return rec
	}

	for _, ref := range []string{"kitchen", kitchen} {
		rec := capture(cli, "capture.start", ref)
		if rec.Code != http.StatusOK {
			t.Fatalf("start %q = %d (%s)", ref, rec.Code, rec.Body)
		}
		var got struct{ ID, Name string }
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.ID != kitchen || got.Name != "Kitchen" {
			t.Fatalf("start %q answered %+v %v", ref, got, err)
		}
		if cmd := relayed(t, satellite); cmd.Type != "capture.start" {
			t.Fatalf("the satellite was sent %q", cmd.Type)
		}
	}
	for ref, want := range map[string]int{
		"garage":  http.StatusNotFound, // nobody
		"hall":    http.StatusConflict, // two devices
		"bedroom": http.StatusConflict, // not connected
		"":        http.StatusBadRequest,
	} {
		if rec := capture(cli, "capture.start", ref); rec.Code != want {
			t.Errorf("start %q = %d (%s), want %d", ref, rec.Code, rec.Body, want)
		}
	}
	if rec := capture(cli, "capture.explode", "kitchen"); rec.Code != http.StatusBadRequest {
		t.Errorf("an unknown command = %d", rec.Code)
	}
	if rec := capture(appliance, "capture.start", "kitchen"); rec.Code != http.StatusForbidden {
		t.Errorf("an appliance started a recording: %d", rec.Code)
	}
	select {
	case msg := <-satellite.session:
		t.Fatalf("a refused capture reached the satellite: %v", msg)
	default:
	}
}
