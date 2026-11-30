package serve

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/internal/hitl"
)

func TestHealth(t *testing.T) {
	rec := httptest.NewRecorder()
	handleHealth(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "ok\n" {
		t.Fatalf("GET /healthz = %d %q", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	handleHealth(rec, httptest.NewRequest(http.MethodPost, "/healthz", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /healthz = %d", rec.Code)
	}
}

func metricsFixture(t *testing.T) metricsSource {
	t.Helper()
	devices := testStore(t)
	return metricsSource{
		version: "1.2.3",
		started: time.Unix(1700000000, 0),
		spaces:  openWorkspace(t),
		devices: devices,
		broker:  hitl.NewBroker(hitl.NewLogPusher(slog.New(slog.DiscardHandler)), slog.New(slog.DiscardHandler)),
		hub:     newHub(heartbeat{}),
	}
}

// Only the configured token opens /metrics; it is compared as a bearer.
func TestMetrics_NeedsTheToken(t *testing.T) {
	src := metricsFixture(t)
	for name, header := range map[string]string{
		"no credential":    "",
		"wrong token":      "Bearer nope",
		"token, no bearer": "s3cret",
	} {
		req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
		if header != "" {
			req.Header.Set("Authorization", header)
		}
		rec := httptest.NewRecorder()
		handleMetrics(rec, req, "s3cret", src)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d, want 401", name, rec.Code)
		}
	}
}

func TestMetrics_Renders(t *testing.T) {
	src := metricsFixture(t)
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.Header.Set("Authorization", "Bearer s3cret")
	rec := httptest.NewRecorder()
	handleMetrics(rec, req, "s3cret", src)
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain; version=0.0.4") {
		t.Fatalf("GET /metrics = %d, %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	body := rec.Body.String()
	for _, want := range []string{
		`nocturn_build_info{version="1.2.3"} 1`,
		"nocturn_start_time_seconds 1700000000",
		"nocturn_workspaces 1",
		`nocturn_tools{workspace="main"} `,
		`nocturn_work_due{workspace="main"} 0`,
		"nocturn_devices_paired 0",
		"nocturn_connections 0",
		"nocturn_approvals_pending 0",
		"# TYPE nocturn_mcp_server_up gauge",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics lack %q:\n%s", want, body)
		}
	}
	// Every sample line belongs to a family declared above it.
	declared := map[string]bool{}
	for line := range strings.SplitSeq(strings.TrimSpace(body), "\n") {
		if strings.HasPrefix(line, "# TYPE ") {
			declared[strings.Fields(line)[2]] = true
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		name := line[:strings.IndexAny(line, "{ ")]
		if !declared[name] {
			t.Errorf("sample %q has no TYPE line before it", line)
		}
	}
}

func TestLabelValueEscaping(t *testing.T) {
	if got := lv("a\\b\"c\nd"); got != `"a\\b\"c\nd"` {
		t.Fatalf("lv = %s", got)
	}
}
