package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCmdHealth(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("ok\n"))
	}))
	defer ok.Close()
	if code := cmdHealth(strings.TrimPrefix(ok.URL, "http://")); code != 0 {
		t.Errorf("a serving daemon: exit %d, want 0", code)
	}

	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer down.Close()
	if code := cmdHealth(strings.TrimPrefix(down.URL, "http://")); code != 1 {
		t.Errorf("an unhealthy daemon: exit %d, want 1", code)
	}

	gone := httptest.NewServer(http.NotFoundHandler())
	addr := strings.TrimPrefix(gone.URL, "http://")
	gone.Close()
	if code := cmdHealth(addr); code != 1 {
		t.Errorf("no daemon: exit %d, want 1", code)
	}
}
