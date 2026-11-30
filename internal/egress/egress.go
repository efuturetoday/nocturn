// Package egress is the one way an HTTP request leaves nocturn on behalf of a tool or a connection.
// http_read, http_write and every remote MCP message go through Guard.Do, so the four steps that make
// a request safe to send happen in one place, in one order, for all of them:
//
//  1. the gate: the host is an action of netgate.Kind (skipped only for Ungated setup traffic);
//  2. the egress scan: URL, body and the caller's header values, for a stored secret or a key
//     pattern, BEFORE anything host-owned is added, so the host's own bearer is never flagged;
//  3. credential injection: a credential bound to the host is stamped on host-side, scoped to the
//     owner on the ctx (secret.WithOwner), so the model, a script or a plugin never handles it; a
//     secret the caller names by its alias (Request.As) is put in only after the permission tree let
//     the call use it with the request's host (Secrets), and the leak scanner learns its value;
//  4. ingress redaction: a stored secret or key pattern echoed back in the body is replaced before
//     the caller reads it, and the body is capped. The whole body is redacted at once, unless the
//     caller asks to stream it (an MCP server's event stream), which redacts line by line.
//
// Every redirect hop is a fresh request to a possibly different host and is checked again: refused
// with credentials in its URL, gated on its host (or, for Ungated traffic and a request carrying a
// named secret, refused off the original host), egress-scanned. Without that a redirect would be a
// way around the gate.
package egress

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/netgate"
	"github.com/efuturetoday/nocturn/internal/secret"
)

// DefaultLimit caps a response body when a Request names no Limit.
const DefaultLimit = 10 << 20 // 10 MiB

// maxRedirects bounds how many redirect hops a request follows.
const maxRedirects = 10

// Guard sends requests through the gate, the leak scanner and the credential injector. It holds no
// authority itself: the gate machinery is read from the ctx of each request.
type Guard struct {
	client  *http.Client
	creds   *secret.Injector // host-owned credentials; nil = nothing to inject (a locked vault)
	secrets Secrets          // secrets named by alias; nil = a request naming one is refused
	scanner *secret.Scanner
}

// Secrets puts a secret a request names by its alias into it. It decides first: the permission tree
// must let the holder on ctx (or, for a connection, its extension) use the secret with the request's
// host, which must be one of the secret's exact destinations. Only then is the material resolved,
// host-side, into the header it rides in.
type Secrets interface {
	Use(ctx context.Context, use SecretUse) (secret.Placed, error)
}

// SecretUse is one request's use of a named secret.
type SecretUse struct {
	Alias string
	URL   *url.URL
	// Connection says the secret is a connection's own (an MCP server's header): it is decided in the
	// column of the extension the ctx is owned by (secret.WithOwner), allowed or not, never asked.
	Connection bool
}

// Option configures a Guard.
type Option func(*Guard)

// WithSecrets lets requests name a secret by its alias (Request.As).
func WithSecrets(s Secrets) Option { return func(g *Guard) { g.secrets = s } }

// New builds a Guard. The scanner is required: a request that leaves unscanned is the failure this
// package exists to prevent, so its absence is a wiring error, not a mode. creds may be nil when there
// is nothing to inject.
func New(creds *secret.Injector, scanner *secret.Scanner, opts ...Option) (*Guard, error) {
	if scanner == nil {
		return nil, errors.New("egress: a leak scanner is required")
	}
	g := &Guard{creds: creds, scanner: scanner}
	for _, o := range opts {
		o(g)
	}
	g.client = &http.Client{Timeout: 30 * time.Second, CheckRedirect: g.checkRedirect}
	return g, nil
}

// Request is one outbound HTTP request as its caller built it, before anything host-owned is added.
type Request struct {
	Method string
	URL    string
	Header http.Header // the caller's own headers; scanned like the body, never credentials
	Body   []byte

	// Limit caps the response body in bytes; 0 means DefaultLimit.
	Limit int64

	// Stream hands the body on as it arrives, redacted line by line, for a caller that must read
	// before the response ends (Server-Sent Events). Otherwise the body is read up to Limit and
	// redacted as a whole, which also finds a stored value that spans lines (a PEM key); a streamed
	// body cannot promise that.
	Stream bool

	// Ungated skips the gate, for setup traffic the operator configured (an MCP server's handshake),
	// never for anything the model asked for. Scanning and injection still apply, and the request may
	// not leave the URL's host: a redirect elsewhere is refused, since nobody is asked about it.
	Ungated bool

	// As names a secret node by its alias ("portainer-api"): its value goes into the header its item
	// says, host-side, once the permission tree let the call use it with this request's host. The
	// caller never sees the value, and a redirect may not take it to another host.
	As string
	// Connection marks As as the connection's own secret (see SecretUse.Connection).
	Connection bool
}

// mode travels on the request's ctx so checkRedirect knows how the request it continues was sent.
type mode struct {
	ungated bool
	pinned  bool // a named secret rides: the request stays on its host
	host    string
}

type modeKey struct{}

// Do sends r. A refusal (invalid URL, gate denial, leak) returns an error before anything is sent. On
// success the response body is ingress-redacted and capped (see Request.Stream); the caller closes it
// as usual. Response headers are returned as received: SafeHeaders filters them for a caller that
// hands them on.
func (g *Guard) Do(ctx context.Context, r Request) (*http.Response, error) {
	u, err := url.Parse(r.URL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("invalid url: %q", r.URL)
	}
	if u.User != nil {
		return nil, errors.New("invalid url: credentials in the url are not accepted")
	}

	// 1. The gate. The tool supplies the target semantics: what a host pattern means (netgate).
	if !r.Ungated {
		if err := gate.Check(ctx, gate.Action{Kind: netgate.Kind, Target: u.Host}); err != nil {
			return nil, err
		}
	}

	// 2. The egress scan, over everything the caller built and nothing the host adds.
	parts := append([]string{u.String(), string(r.Body)}, headerValues(r.Header)...)
	if err := g.scanner.ScanEgress(parts...); err != nil {
		return nil, fmt.Errorf("egress blocked: %w", err)
	}

	// 3. Injection: a credential bound to this host, for the owner on ctx. None bound, or a locked
	// vault, injects nothing and the request goes out unauthenticated.
	// A query credential comes back in the URL, which is then what is sent; the caller's URL is the
	// one any error names.
	header := r.Header.Clone()
	if header == nil {
		header = http.Header{}
	}
	sent := u.String()
	if g.creds != nil {
		sr := secret.Request{Method: r.Method, URL: sent, Headers: map[string]string{}}
		if _, err := g.creds.InjectMatching(ctx, &sr, u.Host); err != nil {
			return nil, fmt.Errorf("credential injection: %w", err)
		}
		for k, v := range sr.Headers {
			header.Set(k, v)
		}
		sent = sr.URL
	}
	if r.As != "" {
		if g.secrets == nil {
			return nil, fmt.Errorf("secret %q: no secrets can be named here", r.As)
		}
		placed, err := g.secrets.Use(ctx, SecretUse{Alias: r.As, URL: u, Connection: r.Connection})
		if err != nil {
			return nil, fmt.Errorf("secret %q: %w", r.As, err)
		}
		g.scanner.Remember(placed.Known...)
		header.Set(placed.Header, placed.Value)
	}

	var body io.Reader
	if len(r.Body) > 0 {
		body = bytes.NewReader(r.Body)
	}
	reqCtx := context.WithValue(ctx, modeKey{}, mode{ungated: r.Ungated, pinned: r.As != "", host: u.Host})
	req, err := http.NewRequestWithContext(reqCtx, r.Method, sent, body)
	if err != nil {
		return nil, fmt.Errorf("invalid url: %q", u.String())
	}
	req.Header = header
	resp, err := g.client.Do(req)
	if err != nil {
		// net/http names the URL it sent, which may carry an injected query credential.
		if ue, ok := errors.AsType[*url.Error](err); ok {
			ue.URL = u.String()
		}
		return nil, fmt.Errorf("fetch: %w", err) // a refused redirect lands here too, still errors.Is-able
	}
	if resp.Request != nil && resp.Request.URL != nil && resp.Request.URL.String() == sent {
		// The request the response answers carries the URL as sent; hand on the caller's.
		resp.Request = resp.Request.Clone(resp.Request.Context())
		resp.Request.URL = u
	}

	// 4. Ingress redaction, before the caller reads a byte (or, streaming, as it reads).
	limit := r.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	if r.Stream {
		resp.Body = &redactingBody{src: bufio.NewReader(io.LimitReader(resp.Body, limit)), closer: resp.Body, scanner: g.scanner}
		return resp, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	resp.Body.Close()
	if err != nil {
		return nil, fmt.Errorf("read body: %w", err)
	}
	resp.Body = io.NopCloser(bytes.NewReader(g.scanner.RedactIngress(data)))
	return resp, nil
}

// checkRedirect authorizes each redirect hop the client is about to follow. req carries the original
// request's ctx, so the gate machinery is still installed, and req.URL is the new target. An error
// stops the follow; the redirect's body never reaches the caller.
func (g *Guard) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return fmt.Errorf("stopped after %d redirects", maxRedirects)
	}
	if req.URL.User != nil {
		return errors.New("redirect to a url carrying credentials")
	}
	ctx := req.Context()
	m, _ := ctx.Value(modeKey{}).(mode) // absent = gated: the safe reading
	if m.pinned && req.URL.Host != m.host {
		return fmt.Errorf("redirect from %s to %s refused: a named secret stays on its host", m.host, req.URL.Host)
	}
	if m.ungated {
		if req.URL.Host != m.host {
			return fmt.Errorf("redirect from %s to %s refused: ungated traffic stays on its host", m.host, req.URL.Host)
		}
	} else if err := gate.Check(ctx, gate.Action{Kind: netgate.Kind, Target: req.URL.Host}); err != nil {
		return err
	}
	if err := g.scanner.ScanEgress(req.URL.String()); err != nil {
		return fmt.Errorf("egress blocked: %w", err)
	}
	return nil
}

// credentialHeaders are response headers SafeHeaders drops: they carry credentials or auth challenges
// a reflecting or authenticating endpoint could otherwise launder into a transcript. Canonical casing.
var credentialHeaders = map[string]bool{
	"Set-Cookie":          true,
	"Set-Cookie2":         true,
	"Authorization":       true,
	"Proxy-Authorization": true,
	"Www-Authenticate":    true,
	"Proxy-Authenticate":  true,
}

// SafeHeaders flattens response headers to one value per name, the first, for a caller that hands
// them on (to the model, a script): credential-bearing headers are dropped entirely and every other
// value is ingress-redacted. Without it the headers are a leak channel the body redaction never sees.
func (g *Guard) SafeHeaders(h http.Header) map[string]string {
	out := make(map[string]string, len(h))
	for k, v := range h {
		if credentialHeaders[http.CanonicalHeaderKey(k)] || len(v) == 0 {
			continue
		}
		out[k] = string(g.scanner.RedactIngress([]byte(v[0])))
	}
	return out
}

// headerValues flattens a header's values for the egress scan.
func headerValues(h http.Header) []string {
	var out []string
	for _, vs := range h {
		out = append(out, vs...)
	}
	return out
}

// redactingBody redacts a response stream line by line while keeping its shape, so a streaming caller
// (an MCP server's SSE frames) still reads incrementally. It finds every secret that fits on one line;
// a stored value spanning lines (a PEM key) can pass in pieces, which is why streaming is opt-in.
type redactingBody struct {
	src     *bufio.Reader
	closer  io.Closer
	scanner *secret.Scanner
	buf     []byte
	err     error
}

func (r *redactingBody) Read(p []byte) (int, error) {
	if len(r.buf) == 0 {
		if r.err != nil {
			return 0, r.err
		}
		line, err := r.src.ReadBytes('\n') // data and err together at EOF
		r.err = err
		if len(line) > 0 {
			r.buf = r.scanner.RedactIngress(line)
		}
		if len(r.buf) == 0 {
			return 0, r.err
		}
	}
	n := copy(p, r.buf)
	r.buf = r.buf[n:]
	return n, nil
}

func (r *redactingBody) Close() error { return r.closer.Close() }
