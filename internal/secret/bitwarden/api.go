package bitwarden

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// This file is the wire: the four endpoints the client calls and the shapes it reads from them.
// Field names are the camelCase Vaultwarden 1.37.3 writes; encoding/json matches them regardless of
// case, which also covers the PascalCase of older servers.

// clientVersion is sent as Bitwarden-Client-Version. Vaultwarden leaves SSH key items (type 5) out
// of a sync for clients older than 2024.12.0.
const clientVersion = "2025.12.0"

// deviceTypeSDK is Bitwarden's DeviceType "SDK".
const deviceTypeSDK = "21"

// Response caps: a sync of a large vault is a few MiB; anything far beyond is not a vault.
const (
	maxSyncBytes  = 64 << 20
	maxOtherBytes = 1 << 20
)

// errUnauthorized is an API call answered 401: the access token is no longer accepted.
var errUnauthorized = errors.New("access token refused")

type tokenResponse struct {
	AccessToken string `json:"access_token"`
	ExpiresIn   int    `json:"expires_in"`
	TokenType   string `json:"token_type"`
}

type preloginResponse struct {
	Kdf            int     `json:"kdf"`
	KdfIterations  int     `json:"kdfIterations"`
	KdfMemory      *int    `json:"kdfMemory"`
	KdfParallelism *int    `json:"kdfParallelism"`
	Salt           *string `json:"salt"`
}

type syncResponse struct {
	Profile     syncProfile      `json:"profile"`
	Collections []syncCollection `json:"collections"`
	Ciphers     []syncCipher     `json:"ciphers"`
}

type syncProfile struct {
	ID            string             `json:"id"`
	Email         string             `json:"email"`
	Key           string             `json:"key"`
	PrivateKey    string             `json:"privateKey"`
	Organizations []syncOrganization `json:"organizations"`
}

type syncOrganization struct {
	ID   string `json:"id"`
	Name string `json:"name"` // plaintext
	Key  string `json:"key"`  // the organisation key, RSA-wrapped to this account
}

type syncCollection struct {
	ID             string `json:"id"`
	OrganizationID string `json:"organizationId"`
	Name           string `json:"name"` // EncString under the organisation key
}

// syncCipher is an item as a sync returns it. Every string but the ids is an EncString, under the
// cipher's own key when Key is set and the organisation's otherwise.
type syncCipher struct {
	ID             string      `json:"id"`
	OrganizationID string      `json:"organizationId"`
	CollectionIDs  []string    `json:"collectionIds"`
	Type           int         `json:"type"`
	Name           string      `json:"name"`
	Key            string      `json:"key"`
	DeletedDate    string      `json:"deletedDate"`
	Login          *syncLogin  `json:"login"`
	Fields         []syncField `json:"fields"`
	SSHKey         *syncSSHKey `json:"sshKey"`
}

type syncLogin struct {
	Username string    `json:"username"`
	Password string    `json:"password"`
	TOTP     string    `json:"totp"`
	URIs     []syncURI `json:"uris"`
}

type syncURI struct {
	URI   string `json:"uri"`
	Match *int   `json:"match"`
}

type syncField struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	Type  int    `json:"type"`
}

type syncSSHKey struct {
	PrivateKey     string `json:"privateKey"`
	PublicKey      string `json:"publicKey"`
	KeyFingerprint string `json:"keyFingerprint"`
}

// api is the HTTP side of a Client: base URL, transport and the device it logs in as.
type api struct {
	base       *url.URL
	http       *http.Client
	deviceID   string
	deviceName string
}

// token logs in with the account's API key (grant client_credentials, scope api). Vaultwarden
// returns no refresh token for it; a new login is how the token is renewed, as the bw CLI does it.
func (a *api) token(ctx context.Context, clientID, clientSecret string) (tokenResponse, error) {
	form := url.Values{
		"grant_type":       {"client_credentials"},
		"scope":            {"api"},
		"client_id":        {clientID},
		"client_secret":    {clientSecret},
		"deviceType":       {deviceTypeSDK},
		"deviceIdentifier": {a.deviceID},
		"deviceName":       {a.deviceName},
	}
	var out tokenResponse
	err := a.call(ctx, request{
		method: http.MethodPost, path: "identity/connect/token",
		body: []byte(form.Encode()), contentType: "application/x-www-form-urlencoded",
	}, &out)
	switch {
	case isRefusal(err):
		return tokenResponse{}, fmt.Errorf("login with the API key: %w: %w", ErrRejected, err)
	case err != nil:
		return tokenResponse{}, fmt.Errorf("login with the API key: %w", err)
	}
	if out.AccessToken == "" || !strings.EqualFold(out.TokenType, "Bearer") {
		return tokenResponse{}, fmt.Errorf("login answered no bearer token: %w", ErrMalformed)
	}
	return out, nil
}

func (a *api) prelogin(ctx context.Context, email string) (kdfParams, error) {
	body, err := json.Marshal(map[string]string{"email": email})
	if err != nil {
		return kdfParams{}, err
	}
	var out preloginResponse
	if err := a.call(ctx, request{
		method: http.MethodPost, path: "identity/accounts/prelogin/password",
		body: body, contentType: "application/json",
	}, &out); err != nil {
		return kdfParams{}, fmt.Errorf("prelogin: %w", err)
	}
	// Vaultwarden answers a null salt, meaning the email. A server naming another salt is one this
	// client was not written against.
	if out.Salt != nil && *out.Salt != "" && *out.Salt != normaliseEmail(email) {
		return kdfParams{}, fmt.Errorf("prelogin names a salt other than the email: %w", ErrUnsupportedEncryption)
	}
	p := kdfParams{typ: kdfType(out.Kdf), iterations: out.KdfIterations}
	if out.KdfMemory != nil {
		p.memoryMiB = *out.KdfMemory
	}
	if out.KdfParallelism != nil {
		p.parallelism = *out.KdfParallelism
	}
	return p, p.validate()
}

func (a *api) sync(ctx context.Context, bearer string) (syncResponse, error) {
	var out syncResponse
	if err := a.call(ctx, request{
		method: http.MethodGet, path: "api/sync", query: url.Values{"excludeDomains": {"true"}},
		bearer: bearer, limit: maxSyncBytes,
	}, &out); err != nil {
		return syncResponse{}, fmt.Errorf("sync: %w", err)
	}
	return out, nil
}

// revisionDate is the account's revision, in milliseconds since the epoch. Vaultwarden moves it
// whenever anything the account can see changes, its organisations' items included.
func (a *api) revisionDate(ctx context.Context, bearer string) (int64, error) {
	var raw json.RawMessage
	if err := a.call(ctx, request{method: http.MethodGet, path: "api/accounts/revision-date", bearer: bearer}, &raw); err != nil {
		return 0, fmt.Errorf("revision date: %w", err)
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("revision date %q: %w", raw, ErrMalformed)
	}
	return n, nil
}

// statusError is an answer outside 2xx. Message is the server's own "message", never its body.
type statusError struct {
	Method, Path string
	Status       int
	Message      string
}

func (e *statusError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("%s %s: %d %s", e.Method, e.Path, e.Status, http.StatusText(e.Status))
	}
	return fmt.Sprintf("%s %s: %d %s: %s", e.Method, e.Path, e.Status, http.StatusText(e.Status), e.Message)
}

// isRefusal is an answer that refuses the credentials themselves, as opposed to a rate limit or a
// server failure that a later attempt may get past.
func isRefusal(err error) bool {
	var se *statusError
	return errors.As(err, &se) && (se.Status == http.StatusBadRequest || se.Status == http.StatusUnauthorized || se.Status == http.StatusForbidden)
}

// request is one call: where it goes, what it carries, how large an answer may be (maxOtherBytes
// when zero).
type request struct {
	method      string
	path        string // relative to the base URL
	query       url.Values
	bearer      string
	body        []byte
	contentType string
	limit       int64
}

// call sends r and decodes a 2xx answer into out. A 401 to an authenticated call is
// errUnauthorized, any other answer outside 2xx a *statusError.
func (a *api) call(ctx context.Context, r request, out any) error {
	u := a.base.JoinPath(r.path)
	u.RawQuery = r.query.Encode()
	var body io.Reader
	if r.body != nil {
		body = bytes.NewReader(r.body)
	}
	req, err := http.NewRequestWithContext(ctx, r.method, u.String(), body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Bitwarden-Client-Version", clientVersion)
	req.Header.Set("Device-Type", deviceTypeSDK)
	if r.contentType != "" {
		req.Header.Set("Content-Type", r.contentType)
	}
	if r.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+r.bearer)
	}
	limit := r.limit
	if limit == 0 {
		limit = maxOtherBytes
	}
	method, path, bearer := r.method, r.path, r.bearer
	resp, err := a.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return fmt.Errorf("%s %s: reading the answer: %w", method, path, err)
	}
	if int64(len(data)) > limit {
		return fmt.Errorf("%s %s: answer over %d bytes: %w", method, path, limit, ErrMalformed)
	}
	if resp.StatusCode == http.StatusUnauthorized && bearer != "" {
		return fmt.Errorf("%s %s: %w", method, path, errUnauthorized)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &statusError{Method: method, Path: path, Status: resp.StatusCode, Message: serverMessage(data)}
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%s %s: %w: %w", method, path, ErrMalformed, err)
	}
	return nil
}

// serverMessage is the human part of an error answer: Vaultwarden's "message", or an OAuth
// "error_description"/"error". Nothing else of the body is kept, and it is cut short.
func serverMessage(body []byte) string {
	var e struct {
		Message          string `json:"message"`
		ErrorDescription string `json:"error_description"`
		Error            string `json:"error"`
	}
	if json.Unmarshal(body, &e) != nil {
		return ""
	}
	msg := e.Message
	if msg == "" {
		msg = e.ErrorDescription
	}
	if msg == "" {
		msg = e.Error
	}
	if len(msg) > 200 {
		msg = msg[:200]
	}
	return msg
}

// defaultTimeout bounds every request when the caller hands no http.Client of its own.
const defaultTimeout = 30 * time.Second
