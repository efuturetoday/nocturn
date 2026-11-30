package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// enroll reports a recording only for the device the daemon says it reached, and stops that device
// by its id; a device the daemon cannot name is an error and nothing is reported as done.
func TestEnroll_ReportsOnlyADeviceTheDaemonReached(t *testing.T) {
	var asked []string
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Cmd, Device string }
		if r.URL.Path != "/capture" || r.Header.Get("Authorization") != "Bearer tok" ||
			json.NewDecoder(r.Body).Decode(&body) != nil {
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		asked = append(asked, body.Cmd+" "+body.Device)
		if body.Device != "kitchen" && body.Device != "d-1" {
			http.Error(w, `no device has the id or the name "`+body.Device+`"`, http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "d-1", "name": "kitchen"})
	}))
	defer daemon.Close()

	var out bytes.Buffer
	waited := false
	if err := enroll(&out, daemon.URL, "tok", "kitchen", 5, func() { waited = true }); err != nil {
		t.Fatal(err)
	}
	if !waited || strings.Join(asked, "; ") != "capture.start kitchen; capture.stop d-1" {
		t.Fatalf("asked %q, waited %v", asked, waited)
	}
	if !strings.Contains(out.String(), "recording kitchen (d-1)") || !strings.Contains(out.String(), "done") {
		t.Fatalf("printed %q", out.String())
	}

	out.Reset()
	err := enroll(&out, daemon.URL, "tok", "garage", 5, func() { t.Error("waited for a recording nobody makes") })
	if err == nil || !strings.Contains(err.Error(), "garage") {
		t.Fatalf("a device nobody has: %v", err)
	}
	if out.Len() != 0 {
		t.Fatalf("printed %q for nobody", out.String())
	}
}
