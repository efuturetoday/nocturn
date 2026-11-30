package push_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/efuturetoday/nocturn/internal/push"
)

// fakeGoogle plays the service account's token endpoint and the FCM send endpoint. Tokens in gone
// answer 404 UNREGISTERED; every other send succeeds and is recorded.
type fakeGoogle struct {
	srv       *httptest.Server
	mu        sync.Mutex
	exchanges int
	sends     []map[string]any
	auth      []string
	gone      map[string]bool
}

func newFakeGoogle(t *testing.T) *fakeGoogle {
	g := &fakeGoogle{gone: map[string]bool{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		g.exchanges++
		g.mu.Unlock()
		_ = r.ParseForm()
		if r.Form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" || r.Form.Get("assertion") == "" {
			http.Error(w, "bad grant", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"ya29.test","token_type":"Bearer","expires_in":3600}`))
	})
	mux.HandleFunc("/v1/projects/proj-1/messages:send", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var msg map[string]any
		_ = json.Unmarshal(body, &msg)
		token := msg["message"].(map[string]any)["token"].(string)
		g.mu.Lock()
		g.auth = append(g.auth, r.Header.Get("Authorization"))
		gone := g.gone[token]
		if !gone {
			g.sends = append(g.sends, msg)
		}
		g.mu.Unlock()
		if gone {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"status":"NOT_FOUND","details":[{"errorCode":"UNREGISTERED"}]}}`))
			return
		}
		_, _ = w.Write([]byte(`{"name":"projects/proj-1/messages/1"}`))
	})
	g.srv = httptest.NewServer(mux)
	t.Cleanup(g.srv.Close)
	return g
}

// serviceAccountJSON is a service account key with a fresh RSA key and the given token URI.
func serviceAccountJSON(t *testing.T, tokenURI string) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	b, _ := json.Marshal(map[string]string{
		"type": "service_account", "project_id": "proj-1", "client_email": "push@proj-1.iam.gserviceaccount.com",
		"private_key": pemKey, "token_uri": tokenURI,
	})
	return string(b)
}

func newFCM(t *testing.T, g *fakeGoogle, onBad func(string)) *push.FCM {
	t.Helper()
	f, err := push.NewFCM(push.FCMConfig{
		Credentials: serviceAccountJSON(t, g.srv.URL+"/token"),
		Endpoint:    g.srv.URL + "/v1/projects/%s/messages:send",
		HTTPClient:  g.srv.Client(),
		OnBadToken:  onBad,
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestFCM_SendsWithAnAccessToken(t *testing.T) {
	g := newFakeGoogle(t)
	f := newFCM(t, g, nil)
	m := push.Message{Title: "Nocturn", Body: "approve http_read?", Data: map[string]string{"type": "approval"}}
	if err := f.Send(context.Background(), m, []string{"tok-a", "tok-b"}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if err := f.Send(context.Background(), m, []string{"tok-a"}); err != nil {
		t.Fatalf("second Send: %v", err)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.exchanges != 1 {
		t.Errorf("token exchanges = %d, want 1 (the access token is reused)", g.exchanges)
	}
	if len(g.sends) != 3 {
		t.Fatalf("sends = %d, want 3", len(g.sends))
	}
	for _, a := range g.auth {
		if a != "Bearer ya29.test" {
			t.Errorf("Authorization = %q", a)
		}
	}
	msg := g.sends[0]["message"].(map[string]any)
	if msg["notification"].(map[string]any)["body"] != "approve http_read?" ||
		msg["data"].(map[string]any)["type"] != "approval" ||
		msg["android"].(map[string]any)["priority"] != "high" {
		t.Errorf("message = %v", msg)
	}
}

// A token FCM no longer knows is handed to OnBadToken; the rest are still delivered.
func TestFCM_UnregisteredTokenIsReported(t *testing.T) {
	g := newFakeGoogle(t)
	g.gone["stale"] = true
	var bad []string
	f := newFCM(t, g, func(tok string) { bad = append(bad, tok) })
	if err := f.Send(context.Background(), push.Message{Title: "t"}, []string{"stale", "fresh"}); err != nil {
		t.Fatalf("Send = %v, want nil (one token delivered)", err)
	}
	if len(bad) != 1 || bad[0] != "stale" {
		t.Errorf("OnBadToken got %v, want [stale]", bad)
	}
	// Only stale tokens: nothing delivered is an error.
	if err := f.Send(context.Background(), push.Message{Title: "t"}, []string{"stale"}); err == nil {
		t.Error("Send with no deliverable token succeeded")
	}
	if err := f.Send(context.Background(), push.Message{}, nil); err == nil {
		t.Error("Send with no tokens succeeded")
	}
}

func TestNewFCM_RefusesBadCredentials(t *testing.T) {
	for name, creds := range map[string]string{
		"not json":        "{not json",
		"wrong type":      `{"type":"authorized_user","project_id":"p","client_email":"e","private_key":"k"}`,
		"missing project": `{"type":"service_account","client_email":"e","private_key":"k"}`,
		"missing file":    filepath.Join(t.TempDir(), "absent.json"),
	} {
		if _, err := push.NewFCM(push.FCMConfig{Credentials: creds}); err == nil {
			t.Errorf("%s: NewFCM succeeded", name)
		}
	}
	// A path to the key works like its content.
	path := filepath.Join(t.TempDir(), "sa.json")
	if err := os.WriteFile(path, []byte(serviceAccountJSON(t, "https://oauth2.example/token")), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := push.NewFCM(push.FCMConfig{Credentials: path}); err != nil {
		t.Errorf("NewFCM from a path: %v", err)
	}
}

func TestFCMFromEnv_OffWhenUnset(t *testing.T) {
	t.Setenv("NOCTURN_FCM_CREDENTIALS", "")
	if f, err := push.FCMFromEnv(nil); f != nil || err != nil {
		t.Fatalf("FCMFromEnv unset = %v, %v; want nil, nil", f, err)
	}
}
