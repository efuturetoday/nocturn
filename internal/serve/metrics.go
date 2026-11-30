package serve

import (
	"crypto/subtle"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/hitl"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// handleHealth answers a liveness probe: the daemon is serving. It says nothing else, so it needs no
// credential; Serve only listens once every workspace is open.
func handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, "ok\n")
}

// metricsSource is what /metrics reads, at the moment it is scraped: nothing is counted in between,
// so there is no state to keep and none to get wrong.
type metricsSource struct {
	version string
	started time.Time
	spaces  *workspace.Registry
	devices *auth.Store
	broker  *hitl.Broker
	hub     *hub
}

// handleMetrics serves the daemon's state in the Prometheus text format, to a scraper presenting the
// configured token as a bearer. It names installed MCP servers, which say what a household uses, so
// it is off unless a token is configured, and the token is compared in constant time.
func handleMetrics(w http.ResponseWriter, r *http.Request, token string, src metricsSource) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if subtle.ConstantTimeCompare([]byte(bearerOf(r)), []byte(token)) != 1 {
		w.Header().Set("WWW-Authenticate", `Bearer realm="nocturn metrics"`)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = io.WriteString(w, src.render())
}

// render writes every metric family, each with its HELP and TYPE.
func (s metricsSource) render() string {
	var b strings.Builder
	family := func(name, typ, help string) {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, typ)
	}

	family("nocturn_build_info", "gauge", "The running daemon's version, as a label; always 1.")
	fmt.Fprintf(&b, "nocturn_build_info{version=%s} 1\n", lv(s.version))
	family("nocturn_start_time_seconds", "gauge", "When the daemon started, in Unix seconds.")
	fmt.Fprintf(&b, "nocturn_start_time_seconds %d\n", s.started.Unix())

	spaces := openSpaces(s.spaces)
	sort.Slice(spaces, func(i, j int) bool { return spaces[i].Name() < spaces[j].Name() })
	family("nocturn_workspaces", "gauge", "Open workspaces.")
	fmt.Fprintf(&b, "nocturn_workspaces %d\n", len(spaces))

	family("nocturn_tools", "gauge", "Tools in a workspace's toolset.")
	for _, ws := range spaces {
		fmt.Fprintf(&b, "nocturn_tools{workspace=%s} %d\n", lv(ws.Name()), len(ws.Inventory().Tools))
	}
	family("nocturn_mcp_server_up", "gauge", "1 when a declared MCP server is connected, else 0; state says how far it got.")
	for _, ws := range spaces {
		for _, m := range ws.Inventory().MCP {
			up := 0
			if m.State == workspace.MCPConnected {
				up = 1
			}
			fmt.Fprintf(&b, "nocturn_mcp_server_up{workspace=%s,server=%s,state=%s} %d\n", lv(ws.Name()), lv(m.Name), lv(string(m.State)), up)
		}
	}
	family("nocturn_work_due", "gauge", "Work items with a time still to come.")
	for _, ws := range spaces {
		due := 0
		for _, it := range ws.Work().List() {
			if it.Due() {
				due++
			}
		}
		fmt.Fprintf(&b, "nocturn_work_due{workspace=%s} %d\n", lv(ws.Name()), due)
	}

	devices := s.devices.List()
	family("nocturn_devices_paired", "gauge", "Paired devices.")
	fmt.Fprintf(&b, "nocturn_devices_paired %d\n", len(devices))
	family("nocturn_devices_push", "gauge", "Paired devices that can be woken by a push, by platform.")
	byPlatform := map[string]int{}
	for _, t := range s.devices.PushTargets() {
		p := t.Platform
		if p == "" {
			p = "ios"
		}
		byPlatform[p]++
	}
	for _, p := range sortedKeys(byPlatform) {
		fmt.Fprintf(&b, "nocturn_devices_push{platform=%s} %d\n", lv(p), byPlatform[p])
	}
	family("nocturn_connections", "gauge", "Devices connected over the WebSocket right now.")
	fmt.Fprintf(&b, "nocturn_connections %d\n", s.hub.count())
	family("nocturn_approvals_pending", "gauge", "Approvals waiting for an answer.")
	fmt.Fprintf(&b, "nocturn_approvals_pending %d\n", s.broker.Pending())
	return b.String()
}

// lv renders a label value: quoted, with the three escapes the text format knows (backslash, double
// quote, newline).
func lv(v string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(v) + `"`
}

func sortedKeys(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// count is how many connections the hub holds.
func (h *hub) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.conns)
}
