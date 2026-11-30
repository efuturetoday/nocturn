package push

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/jwt"
)

// fcmScope is the OAuth scope the FCM HTTP v1 API takes.
const fcmScope = "https://www.googleapis.com/auth/firebase.messaging"

// fcmEndpoint is the HTTP v1 send endpoint; %s is the Firebase project id.
const fcmEndpoint = "https://fcm.googleapis.com/v1/projects/%s/messages:send"

// FCMConfig configures the Firebase Cloud Messaging adapter, which reaches Android devices.
// Credentials is a Firebase service account key (the JSON a project's console downloads), either its
// content or a path to the file; the project id and the signing key are read from it. OnBadToken, if
// set, is called with any token FCM reports as no longer registered, so the caller can drop it.
type FCMConfig struct {
	Credentials string
	OnBadToken  func(token string)

	// Endpoint overrides the send URL (tests); %s is replaced with the project id.
	Endpoint string
	// TokenURL overrides the service account's token endpoint (tests).
	TokenURL string
	// HTTPClient overrides the client for both the token exchange and the sends.
	HTTPClient *http.Client
}

// FCM delivers pushes to Android devices through the FCM HTTP v1 API, authenticated as a service
// account. The access token is minted from the account's key and refreshed by x/oauth2 before it
// expires; no Google SDK is involved.
type FCM struct {
	cfg      FCMConfig
	endpoint string
	tokens   oauth2.TokenSource
	client   *http.Client
}

var _ Sender = (*FCM)(nil)

// serviceAccount is the part of a service account key FCM needs.
type serviceAccount struct {
	Type        string `json:"type"`
	ProjectID   string `json:"project_id"`
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"`
	TokenURI    string `json:"token_uri"`
}

// FCMFromEnv builds the adapter from NOCTURN_FCM_CREDENTIALS (the service account JSON, or a path to
// it), reporting unregistered tokens to onBadToken. It returns nil, nil when the variable is unset:
// Android push is simply off.
func FCMFromEnv(onBadToken func(token string)) (*FCM, error) {
	creds := os.Getenv("NOCTURN_FCM_CREDENTIALS")
	if creds == "" {
		return nil, nil
	}
	return NewFCM(FCMConfig{Credentials: creds, OnBadToken: onBadToken})
}

// NewFCM reads the service account and builds the adapter. It fails if the credentials are missing,
// not a service account key, or lack a project id, an email or a private key.
func NewFCM(cfg FCMConfig) (*FCM, error) {
	raw := []byte(cfg.Credentials)
	if !strings.HasPrefix(strings.TrimSpace(cfg.Credentials), "{") {
		b, err := os.ReadFile(cfg.Credentials)
		if err != nil {
			return nil, fmt.Errorf("fcm: read credentials: %w", err)
		}
		raw = b
	}
	var sa serviceAccount
	if err := json.Unmarshal(raw, &sa); err != nil {
		return nil, fmt.Errorf("fcm: credentials are not JSON: %w", err)
	}
	switch {
	case sa.Type != "service_account":
		return nil, fmt.Errorf("fcm: credentials are a %q, want a service_account key", sa.Type)
	case sa.ProjectID == "" || sa.ClientEmail == "" || sa.PrivateKey == "":
		return nil, errors.New("fcm: the service account key lacks project_id, client_email or private_key")
	}
	tokenURL := cmp.Or(cfg.TokenURL, sa.TokenURI, "https://oauth2.googleapis.com/token")
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	jwtCfg := &jwt.Config{
		Email:      sa.ClientEmail,
		PrivateKey: []byte(sa.PrivateKey),
		TokenURL:   tokenURL,
		Scopes:     []string{fcmScope},
	}
	// The token source does its own exchanges with this client; it caches and refreshes the token.
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, client)
	endpoint := cmp.Or(cfg.Endpoint, fcmEndpoint)
	return &FCM{
		cfg:      cfg,
		endpoint: fmt.Sprintf(endpoint, sa.ProjectID),
		tokens:   oauth2.ReuseTokenSource(nil, jwtCfg.TokenSource(ctx)),
		client:   client,
	}, nil
}

// Send delivers m to every token. A token FCM reports as unregistered is passed to OnBadToken. It
// returns nil if at least one token was delivered, else an error, so "nobody reachable" fails closed.
func (f *FCM) Send(ctx context.Context, m Message, tokens []string) error {
	if len(tokens) == 0 {
		return errors.New("fcm: no device tokens")
	}
	access, err := f.tokens.Token()
	if err != nil {
		return fmt.Errorf("fcm: access token: %w", err)
	}
	var delivered int
	var lastErr error
	for _, tok := range tokens {
		switch err := f.push(ctx, access.AccessToken, tok, m); err {
		case nil:
			delivered++
		case errBadToken:
			if f.cfg.OnBadToken != nil {
				f.cfg.OnBadToken(tok)
			}
		default:
			lastErr = err
		}
	}
	if delivered == 0 {
		if lastErr != nil {
			return lastErr
		}
		return errors.New("fcm: no token delivered")
	}
	return nil
}

// fcmMessage is the HTTP v1 request body: a notification the system shows while the app is in the
// background, the data the app reads on tap, and high priority so an approval wakes a dozing phone.
func fcmMessage(m Message, token string) map[string]any {
	data := make(map[string]string, len(m.Data))
	maps.Copy(data, m.Data)
	return map[string]any{"message": map[string]any{
		"token":        token,
		"notification": map[string]string{"title": m.Title, "body": m.Body},
		"data":         data,
		"android":      map[string]string{"priority": "high"},
	}}
}

// push posts one message for a single token.
func (f *FCM) push(ctx context.Context, access, token string, m Message) error {
	body, err := json.Marshal(fcmMessage(m, token))
	if err != nil {
		return fmt.Errorf("fcm: marshal message: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("fcm: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("Content-Type", "application/json")
	resp, err := f.client.Do(req)
	if err != nil {
		return fmt.Errorf("fcm: post: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<12))
	var r struct {
		Error struct {
			Status  string `json:"status"`
			Details []struct {
				ErrorCode string `json:"errorCode"`
			} `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(respBody, &r)
	// A token that is gone answers 404 NOT_FOUND with the FCM error code UNREGISTERED.
	if resp.StatusCode == http.StatusNotFound {
		return errBadToken
	}
	for _, d := range r.Error.Details {
		if d.ErrorCode == "UNREGISTERED" {
			return errBadToken
		}
	}
	return fmt.Errorf("fcm: status %d: %s", resp.StatusCode, r.Error.Status)
}
