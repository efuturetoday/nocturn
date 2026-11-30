package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/egress"
	"github.com/efuturetoday/nocturn/internal/secret"
)

const maxBody = 1 << 16 // 64 KiB of response body handed back to the caller

// Net is the network tool group: http_read, http_write, dns_resolve and ping. The HTTP pair sends
// through egress.Guard, which gates the host, scans what leaves, injects a host-owned credential and
// redacts what comes back, so the model (and any script or plugin behind it) never sees a bearer and
// cannot smuggle a secret out. dns_resolve and ping gate and scan their host themselves.
type Net struct {
	egress  *egress.Guard
	scanner *secret.Scanner // the same scanner the guard uses, for dns_resolve and ping
	log     *slog.Logger    // effect trace; the gate and the scanner log their own events
}

// New builds the network tools over a credential injector (nil = nothing to inject) and a leak
// scanner, which is required (egress.New). opts configure the guard (egress.WithSecrets lets a call
// name a secret with "as").
func New(secrets *secret.Injector, scanner *secret.Scanner, opts ...egress.Option) (*Net, error) {
	g, err := egress.New(secrets, scanner, opts...)
	if err != nil {
		return nil, err
	}
	return &Net{egress: g, scanner: scanner, log: slog.New(slog.DiscardHandler)}, nil
}

// SetLogger attaches the effect-trace logger (nil ignored). Call at construction, before the Net is
// shared across tool calls.
func (n *Net) SetLogger(l *slog.Logger) {
	if l != nil {
		n.log = l
	}
}

// Tools exposes the network tools. http_read and http_write are split so the tool the model (or a
// guest's fetch) picks IS the intent: safe methods go through http_read, mutating ones through
// http_write. Both return a JSON envelope {status, statusText, headers, body} so a caller sees the
// real outcome, not just a body (a 404 is not mistaken for success) — the same shape the prelude's
// fetch() reconstructs into a Response.
func (n *Net) Tools() ([]agentkit.Tool, error) {
	read, err := agentkit.NewTool("http_read",
		"Read a URL over HTTP(S) with a safe method (GET/HEAD). Returns a JSON object {status, statusText, headers, body} — the response text is in body.",
		n.read,
		agentkit.WithSchema(agentkit.Object(
			agentkit.Prop("url", agentkit.String("The URL to read")),
			agentkit.Prop("method", agentkit.String("Safe HTTP method (default GET)").WithEnum("GET", "HEAD")),
			agentkit.Prop("as", agentkit.String(asDescription)),
		).Require("url")),
	)
	if err != nil {
		return nil, err
	}
	write, err := agentkit.NewTool("http_write",
		"Send data to a URL with a mutating method (POST/PUT/PATCH/DELETE). Returns a JSON object {status, statusText, headers, body}. This is a write and may require approval.",
		n.write,
		agentkit.WithSchema(agentkit.Object(
			agentkit.Prop("url", agentkit.String("The URL to send to")),
			agentkit.Prop("method", agentkit.String("Mutating HTTP method (default POST)").WithEnum("POST", "PUT", "PATCH", "DELETE")),
			agentkit.Prop("body", agentkit.String("Request body")),
			agentkit.Prop("content_type", agentkit.String("Content-Type of the body (default application/json)")),
			agentkit.Prop("as", agentkit.String(asDescription)),
		).Require("url")),
	)
	if err != nil {
		return nil, err
	}
	resolve, err := n.resolveTool()
	if err != nil {
		return nil, err
	}
	ping, err := n.pingTool()
	if err != nil {
		return nil, err
	}
	// The guard checks the URL's host: the targets of both are at "/url".
	// http_read only reads (GET, HEAD); http_write is what changes things.
	return []agentkit.Tool{gate.WithReadOnly(gate.WithTargets(read, "/url")), gate.WithTargets(write, "/url"), resolve, ping}, nil
}

// asDescription is what the model is told about naming a secret: an alias, never a value.
const asDescription = "Optional: the alias of a secret (from secret_list) to authenticate the request with. The host puts its value into the request; you never see it. The URL's host must be one of the secret's destinations."

func (n *Net) read(ctx context.Context, args string) (string, error) {
	var a struct {
		URL    string `json:"url"`
		Method string `json:"method"`
		As     string `json:"as"`
	}
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	method := methodOrDefault(a.Method, http.MethodGet)
	if method != http.MethodGet && method != http.MethodHead {
		return "", fmt.Errorf("http_read supports only GET/HEAD, not %q", a.Method)
	}
	return n.do(ctx, method, a.URL, "", "", a.As)
}

func (n *Net) write(ctx context.Context, args string) (string, error) {
	var a struct {
		URL         string `json:"url"`
		Method      string `json:"method"`
		Body        string `json:"body"`
		ContentType string `json:"content_type"`
		As          string `json:"as"`
	}
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	method := methodOrDefault(a.Method, http.MethodPost)
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return "", fmt.Errorf("http_write supports only POST/PUT/PATCH/DELETE, not %q", a.Method)
	}
	return n.do(ctx, method, a.URL, a.Body, a.ContentType, a.As)
}

// do is the shared request path of http_read and http_write: validate the arguments, send through the
// egress guard, and return the JSON envelope with the body capped at maxBody and the headers filtered.
// as names a secret by its alias, "" none.
func (n *Net) do(ctx context.Context, method, rawURL, body, contentType, as string) (string, error) {
	if rawURL == "" {
		return "", errors.New("missing required field: url")
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("invalid url: %q", rawURL)
	}
	if u.User != nil {
		return "", errors.New("invalid url: credentials in the url are not accepted")
	}

	req := egress.Request{Method: method, URL: u.String(), Limit: maxBody, As: strings.TrimSpace(as)}
	if body != "" {
		ct := contentType
		if ct == "" {
			ct = "application/json"
		}
		req.Header = http.Header{"Content-Type": {ct}}
		req.Body = []byte(body)
	}
	resp, err := n.egress.Do(ctx, req)
	if err != nil {
		n.log.Warn("http request failed", "method", method, "host", u.Host, "err", err)
		return "", err
	}
	defer resp.Body.Close()
	n.log.Debug("http request", "method", method, "host", u.Host, "status", resp.StatusCode)

	respBody, err := io.ReadAll(resp.Body) // already capped at maxBody and redacted
	if err != nil {
		return "", fmt.Errorf("read body: %w", err)
	}
	out, err := json.Marshal(struct {
		Status     int               `json:"status"`
		StatusText string            `json:"statusText"`
		Headers    map[string]string `json:"headers"`
		Body       string            `json:"body"`
	}{resp.StatusCode, resp.Status, n.egress.SafeHeaders(resp.Header), string(respBody)})
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func methodOrDefault(m, def string) string {
	if m = strings.ToUpper(strings.TrimSpace(m)); m != "" {
		return m
	}
	return def
}
