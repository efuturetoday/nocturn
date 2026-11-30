package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// cmdMCPClient handles `nocturn mcp-client add <name>`: give a remote agent (an MCP client such as
// Claude) a credential for the running daemon's /mcp endpoint, printed once.
func cmdMCPClient(args []string) int {
	if len(args) == 0 || args[0] != "add" {
		mcpClientUsage(os.Stderr)
		return 2
	}
	fs := flag.NewFlagSet("mcp-client add", flag.ContinueOnError)
	addr := fs.String("addr", ":8080", "address of the running daemon")
	fs.Usage = func() { mcpClientUsage(os.Stderr) }
	pos, code, done := parseArgs(fs, args[1:])
	if done {
		return code
	}
	if len(pos) != 1 || strings.TrimSpace(pos[0]) == "" {
		mcpClientUsage(os.Stderr)
		return 2
	}
	bearer, err := addMCPClient(*addr, pos[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, "mcp-client:", err)
		return 1
	}
	fmt.Printf(`Enrolled %q. Its token, shown this once:

  %s

Give it to the client as a request header, "Authorization: Bearer <token>" (in claude.ai: a custom
connector with no sign-in and that header). The endpoint is /mcp on this daemon (/mcp/<workspace> for
another workspace), and it serves only the tools this device's column of the workspace's permission
tree offers: nothing, until you give it tools: nocturn remote allow %s <tool>... (nocturn remote
show %s says what it has). Every call it may make is asked on your phone.
Revoke it by forgetting the device in the app.
`, pos[0], bearer, pos[0], pos[0])
	return 0
}

func mcpClientUsage(w io.Writer) {
	io.WriteString(w, `usage: nocturn mcp-client add <name> [--addr :8080]

  Gives a remote agent (an MCP client such as Claude) a credential for the running daemon's /mcp
  endpoint. Run it on the machine the daemon runs on: it uses the command line's own credential.
`)
}

// addMCPClient asks the running daemon to enrol a remote agent named name and returns its bearer.
func addMCPClient(addr, name string) (string, error) {
	bearer, err := cliBearer()
	if err != nil {
		return "", err
	}
	body, _ := json.Marshal(map[string]string{"name": name})
	req, err := http.NewRequest(http.MethodPost, httpBase(addr)+"/devices/agent", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Content-Type", "application/json")
	res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return "", fmt.Errorf("cannot reach the daemon at %s: %w", addr, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 1<<10))
		return "", fmt.Errorf("the daemon refused: %s %s", res.Status, strings.TrimSpace(string(msg)))
	}
	var out struct {
		Bearer string `json:"bearer"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil || out.Bearer == "" {
		return "", fmt.Errorf("no credential in the daemon's answer")
	}
	return out.Bearer, nil
}
