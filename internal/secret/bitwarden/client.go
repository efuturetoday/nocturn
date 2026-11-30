package bitwarden

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/efuturetoday/nocturn/internal/secret"
)

// The errors a caller branches on. Every error the client returns wraps one of them or a transport
// error, and none carries a decrypted value.
var (
	// ErrLocked: the master password does not open the account's key, or the client was locked. It is
	// a secret.ErrSourceLocked.
	ErrLocked = fmt.Errorf("bitwarden: %w", secret.ErrSourceLocked)
	// ErrRejected: the server refused the API key (client id or secret wrong, account disabled). It is
	// a secret.ErrSourceRejected.
	ErrRejected = fmt.Errorf("bitwarden: API key %w", secret.ErrSourceRejected)
	// ErrNotFound: no such item, field, organisation or collection. It is secret.ErrNotFound.
	ErrNotFound = secret.ErrNotFound
	// ErrUnsupportedEncryption: an EncString type, key or KDF this client does not implement, such as
	// type 7 (COSE). Refused, never guessed at.
	ErrUnsupportedEncryption = errors.New("bitwarden: unsupported encryption")
	// ErrIntegrity: a ciphertext does not authenticate under its key: altered, or the wrong key.
	ErrIntegrity = errors.New("bitwarden: ciphertext does not authenticate")
	// ErrMalformed: an answer or an EncString that does not parse.
	ErrMalformed = errors.New("bitwarden: malformed")
)

// DefaultName is the reference prefix a Client answers to unless WithName says otherwise.
const DefaultName = "bitwarden"

// Config is what a Client needs to open one collection: where the server is, the account's API
// key, its email and master password, and which collection it may read.
type Config struct {
	// URL is the server's base URL, https unless the host is loopback ("http://127.0.0.1:8080").
	URL string
	// Email is the account's address: it is the KDF salt.
	Email string
	// ClientID and ClientSecret are the account's personal API key ("user.<uuid>" and its secret).
	ClientID     string
	ClientSecret string
	// MasterPassword opens the account's key. It is used once, by Open, and not kept.
	MasterPassword string
	// Organization optionally narrows the search for Collection to one organisation, by id or name.
	Organization string
	// Collection is the one collection whose items the client exposes, by id or decrypted name.
	Collection string
}

// Option configures a Client.
type Option func(*options)

type options struct {
	name       string
	httpClient *http.Client
	deviceName string
	log        *slog.Logger
}

// WithName sets the reference prefix (default "bitwarden"), for a second Bitwarden source.
func WithName(name string) Option { return func(o *options) { o.name = name } }

// WithHTTPClient sets the HTTP client (a copy of it, which follows no redirect); the default has a
// 30 s timeout per request.
func WithHTTPClient(c *http.Client) Option { return func(o *options) { o.httpClient = c } }

// WithDeviceName sets the device name the server lists for this client (default "nocturn").
func WithDeviceName(name string) Option { return func(o *options) { o.deviceName = name } }

// WithLogger traces syncs and skipped items, by id and never by value.
func WithLogger(l *slog.Logger) Option { return func(o *options) { o.log = l } }

// Skipped is an item in the collection that could not be read, and why. It is left out of List,
// Search and Resolve; the rest of the collection still is.
type Skipped = secret.Skipped

// Client is one unlocked Bitwarden account restricted to one collection, a secret.Source. Keys live
// in its memory only. Search and List answer from the last sync; Resolve decrypts a value from it at
// the moment it is asked; Refresh syncs again when the account's revision date moved. Safe for
// concurrent use.
type Client struct {
	name         string
	api          *api
	log          *slog.Logger
	clientID     string
	organization string
	collection   string

	tokenMu      sync.Mutex
	clientSecret string
	token        string
	tokenExpiry  time.Time

	mu      sync.RWMutex
	private *rsa.PrivateKey // nil once locked
	state   *state
}

var _ secret.Mirror = (*Client)(nil)

// state is one sync, reduced to the collection.
type state struct {
	revision int64
	orgKey   symmetricKey
	items    []secret.Item
	ciphers  map[string]syncCipher // the collection's live items, still encrypted
	skipped  []Skipped
}

// Open logs in with the API key, derives the master key, syncs, and opens the account's keys and
// the collection's organisation key. The returned client is unlocked; the master password and the
// keys derived from it are not kept.
func Open(ctx context.Context, cfg Config, opts ...Option) (*Client, error) {
	c, err := newClient(cfg, opts)
	if err != nil {
		return nil, err
	}
	kdf, err := c.api.prelogin(ctx, cfg.Email)
	if err != nil {
		return nil, err
	}
	master, err := masterKey(cfg.MasterPassword, cfg.Email, kdf)
	if err != nil {
		return nil, err
	}
	defer clear(master)

	rev, resp, err := c.fetch(ctx)
	if err != nil {
		return nil, err
	}
	if normaliseEmail(resp.Profile.Email) != normaliseEmail(cfg.Email) {
		return nil, fmt.Errorf("the API key belongs to another account than %s: %w", cfg.Email, ErrRejected)
	}
	userKey, err := unwrapUserKey(resp.Profile.Key, master)
	if err != nil {
		return nil, err
	}
	defer userKey.wipe()
	priv, err := privateKey(userKey, resp.Profile.PrivateKey)
	if err != nil {
		return nil, err
	}
	st, err := c.build(resp, rev, priv)
	if err != nil {
		return nil, err
	}
	c.private, c.state = priv, st
	c.log.Debug("bitwarden collection opened", "source", c.name, "items", len(st.items), "skipped", len(st.skipped))
	return c, nil
}

func newClient(cfg Config, opts []Option) (*Client, error) {
	o := options{name: DefaultName, deviceName: "nocturn"}
	for _, opt := range opts {
		opt(&o)
	}
	hc := &http.Client{Timeout: defaultTimeout}
	if o.httpClient != nil {
		copied := *o.httpClient
		hc = &copied
	}
	// A redirect is answered, not followed: Go re-sends a 307's body, which for the login is the
	// client secret, to wherever the server points.
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if o.log == nil {
		o.log = slog.New(slog.DiscardHandler)
	}
	base, err := baseURL(cfg.URL)
	if err != nil {
		return nil, err
	}
	for _, f := range []struct{ name, value string }{
		{"Email", cfg.Email}, {"ClientID", cfg.ClientID}, {"ClientSecret", cfg.ClientSecret},
		{"MasterPassword", cfg.MasterPassword}, {"Collection", cfg.Collection},
	} {
		if f.value == "" {
			return nil, fmt.Errorf("bitwarden: Config.%s is empty", f.name)
		}
	}
	return &Client{
		name: o.name,
		api: &api{
			base: base, http: hc,
			deviceID: deviceID(cfg.ClientID), deviceName: o.deviceName,
		},
		log:          o.log,
		clientID:     cfg.ClientID,
		clientSecret: cfg.ClientSecret,
		organization: cfg.Organization,
		collection:   cfg.Collection,
	}, nil
}

// CheckURL reports whether raw can be a server's base URL, as Open will judge it: https, or plain
// http only to a loopback host.
func CheckURL(raw string) error {
	_, err := baseURL(raw)
	return err
}

// baseURL accepts https, and plain http only to a loopback host: the API key and the bearer token
// cross this connection.
func baseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("bitwarden: server URL %q: want https://host[/path]", raw)
	}
	switch u.Scheme {
	case "https":
	case "http":
		host := u.Hostname()
		ip := net.ParseIP(host)
		if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return nil, fmt.Errorf("bitwarden: server URL %q: plain http only to a loopback host", raw)
		}
	default:
		return nil, fmt.Errorf("bitwarden: server URL %q: want https://host[/path]", raw)
	}
	u.RawQuery, u.Fragment = "", ""
	return u, nil
}

// deviceID is a stable device identifier for this API key, so the server lists one device for
// nocturn rather than a new one per start, without anything stored for it.
func deviceID(clientID string) string {
	sum := sha256.Sum256([]byte("nocturn bitwarden device\x00" + clientID))
	b := sum[:16]
	b[6] = b[6]&0x0f | 0x50 // a name-based UUID, version 5's layout
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// Name is the reference prefix this source answers to.
func (c *Client) Name() string { return c.name }

// List returns every item of the collection, by name.
func (c *Client) List(context.Context) ([]secret.Item, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.state == nil {
		return nil, ErrLocked
	}
	return cloneItems(c.state.items), nil
}

// Search returns the collection's items secret.MatchItem accepts for query.
func (c *Client) Search(ctx context.Context, query string) ([]secret.Item, error) {
	items, err := c.List(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(items, func(it secret.Item) bool { return !secret.MatchItem(it, query) }), nil
}

// Skipped returns the items of the last sync that could not be read.
func (c *Client) Skipped() []Skipped {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.state == nil {
		return nil
	}
	return slices.Clone(c.state.skipped)
}

// Resolve decrypts the material ref names from the last sync: with a field, that custom field as a
// Token; without, a login's Login or an SSH key's SSHKey. A note has material only in its fields.
func (c *Client) Resolve(_ context.Context, ref secret.Ref) (secret.Material, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.state == nil {
		return nil, ErrLocked
	}
	if ref.Source != c.name {
		return nil, fmt.Errorf("%s: not a %s reference: %w", ref, c.name, ErrNotFound)
	}
	ci, ok := c.state.ciphers[ref.Item]
	if !ok {
		return nil, fmt.Errorf("%s: no such item in the collection: %w", ref, ErrNotFound)
	}
	key, err := itemKey(c.state.orgKey, ci)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ref, err)
	}
	defer key.wipe()
	m, err := material(key, ci, ref.Field)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ref, err)
	}
	return m, nil
}

// Changed reports whether the account's revision date moved since the last sync: the cheap check
// before a Refresh.
func (c *Client) Changed(ctx context.Context) (bool, error) {
	c.mu.RLock()
	st := c.state
	c.mu.RUnlock()
	if st == nil {
		return false, ErrLocked
	}
	rev, err := c.revision(ctx)
	if err != nil {
		return false, err
	}
	return rev != st.revision, nil
}

// Refresh syncs again when the revision date moved, and reports whether it did. The new sync
// replaces the old one whole, or not at all.
func (c *Client) Refresh(ctx context.Context) (bool, error) {
	changed, err := c.Changed(ctx)
	if err != nil || !changed {
		return false, err
	}
	rev, resp, err := c.fetch(ctx)
	if err != nil {
		return false, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.private == nil {
		return false, ErrLocked
	}
	st, err := c.build(resp, rev, c.private)
	if err != nil {
		return false, err
	}
	c.state.orgKey.wipe()
	c.state = st
	c.log.Debug("bitwarden collection synced", "source", c.name, "items", len(st.items), "skipped", len(st.skipped))
	return true, nil
}

// Lock forgets the keys and the token. A locked client answers ErrLocked to everything; Open
// another to unlock again.
func (c *Client) Lock() {
	c.mu.Lock()
	if c.state != nil {
		c.state.orgKey.wipe()
	}
	c.state, c.private = nil, nil
	c.mu.Unlock()

	c.tokenMu.Lock()
	c.token, c.clientSecret, c.tokenExpiry = "", "", time.Time{}
	c.tokenMu.Unlock()
}

// fetch reads the revision date and then syncs, in that order: a change made while the sync runs
// shows as a moved revision on the next Changed.
func (c *Client) fetch(ctx context.Context) (int64, syncResponse, error) {
	rev, err := c.revision(ctx)
	if err != nil {
		return 0, syncResponse{}, err
	}
	var resp syncResponse
	err = c.authorized(ctx, func(bearer string) (err error) {
		resp, err = c.api.sync(ctx, bearer)
		return err
	})
	return rev, resp, err
}

func (c *Client) revision(ctx context.Context) (int64, error) {
	var rev int64
	err := c.authorized(ctx, func(bearer string) (err error) {
		rev, err = c.api.revisionDate(ctx, bearer)
		return err
	})
	return rev, err
}

// authorized runs call with a bearer token, and once more with a new one if the server no longer
// accepts the first.
func (c *Client) authorized(ctx context.Context, call func(bearer string) error) error {
	bearer, err := c.bearer(ctx, false)
	if err != nil {
		return err
	}
	err = call(bearer)
	if !errors.Is(err, errUnauthorized) {
		return err
	}
	if bearer, err = c.bearer(ctx, true); err != nil {
		return err
	}
	return call(bearer)
}

// tokenMargin is how long before its stated expiry a token is replaced.
const tokenMargin = time.Minute

// bearer returns a live access token, logging in again when the last one is about to expire or
// renew is set.
func (c *Client) bearer(ctx context.Context, renew bool) (string, error) {
	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()
	if c.clientSecret == "" {
		return "", ErrLocked
	}
	if !renew && c.token != "" && time.Now().Before(c.tokenExpiry) {
		return c.token, nil
	}
	tok, err := c.api.token(ctx, c.clientID, c.clientSecret)
	if err != nil {
		return "", err
	}
	life := time.Duration(tok.ExpiresIn) * time.Second
	if life > 2*tokenMargin {
		life -= tokenMargin
	} else {
		life /= 2
	}
	c.token, c.tokenExpiry = tok.AccessToken, time.Now().Add(life)
	return c.token, nil
}

// privateKey opens the account's RSA private key (PKCS#8, a type 2 EncString under the user key).
func privateKey(userKey symmetricKey, wrapped string) (*rsa.PrivateKey, error) {
	if wrapped == "" {
		return nil, fmt.Errorf("the account has no private key, so no organisation key can be opened: %w", ErrNotFound)
	}
	der, err := userKey.decryptString(wrapped)
	if err != nil {
		return nil, fmt.Errorf("private key: %w", err)
	}
	defer clear(der)
	k, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, fmt.Errorf("private key: %w: %w", ErrMalformed, err)
	}
	rk, ok := k.(*rsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("private key is %T, want RSA: %w", k, ErrUnsupportedEncryption)
	}
	return rk, nil
}

// orgKey opens an organisation key, RSA-wrapped to this account.
func orgKey(priv *rsa.PrivateKey, wrapped string) (symmetricKey, error) {
	e, err := parseEncString(wrapped)
	if err != nil {
		return symmetricKey{}, fmt.Errorf("organisation key: %w", err)
	}
	raw, err := decryptRSA(priv, e)
	if err != nil {
		return symmetricKey{}, fmt.Errorf("organisation key: %w", err)
	}
	defer clear(raw)
	return keyFrom64(raw)
}

// itemKey is the key an item's fields are encrypted under: its own key, opened with the
// organisation key, when it has one, and the organisation key otherwise. The result is a copy the
// caller wipes.
func itemKey(org symmetricKey, ci syncCipher) (symmetricKey, error) {
	if ci.Key == "" {
		return keyFrom64(append(slices.Clone(org.enc), org.mac...))
	}
	raw, err := org.decryptString(ci.Key)
	if err != nil {
		return symmetricKey{}, fmt.Errorf("item key: %w", err)
	}
	defer clear(raw)
	return keyFrom64(raw)
}

func cloneItems(items []secret.Item) []secret.Item {
	out := make([]secret.Item, len(items))
	for i, it := range items {
		it.Destinations = slices.Clone(it.Destinations)
		it.Fields = slices.Clone(it.Fields)
		out[i] = it
	}
	return out
}

// errAmbiguous is a name that matches more than one collection or field: refused rather than
// picking one.
func errAmbiguous(what, name string) error {
	return fmt.Errorf("%s %q is not unique: %w", what, name, ErrNotFound)
}
