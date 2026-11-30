package workspace

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/internal/egress"
	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/mail"
	"github.com/efuturetoday/nocturn/internal/mcp"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/secret/oauth"
)

// A skill's credential takes its value from a vault entry made for its host: the picker lists the
// entry, the shard points at it, and the request carries it.
func TestCredentials_SkillTakesAVaultSecret(t *testing.T) {
	srv, seen := echoServer(t)
	w, dir := secretWorkspace(t, &fakeCollection{material: map[string]secret.Material{}}, nil)
	writeCredentialSkill(t, dir, "house", srv.URL)
	host := strings.TrimPrefix(srv.URL, "http://")
	if err := w.Reload(); err != nil {
		t.Fatal(err)
	}

	if err := w.CreateVaultSecret("house", []byte("house-token-value"), VaultSecret{Destinations: []string{host}}); err != nil {
		t.Fatal(err)
	}
	if err := w.CreateVaultSecret("house", []byte("another"), VaultSecret{Destinations: []string{host}}); err == nil || !strings.Contains(err.Error(), "exists") {
		t.Fatalf("a second entry of the name: %v", err)
	}
	choices := w.SecretChoices()
	i := slices.IndexFunc(choices, func(c SecretChoice) bool { return c.Alias == "vault/house" })
	if i < 0 || choices[i].Source != "vault" || !slices.Equal(choices[i].Destinations, []string{host}) {
		t.Fatalf("choices %+v", choices)
	}
	if j := slices.IndexFunc(choices, func(c SecretChoice) bool { return c.Alias == "ext/house/token" }); j < 0 ||
		choices[j].Source != SourceExtension || choices[j].Owner != "house" {
		t.Fatalf("the skill's own credential is not listed as kept in its shard: %+v", choices)
	}

	if err := w.BindCredential("house", "vault/house"); err != nil {
		t.Fatal(err)
	}
	if err := w.Reload(); err != nil {
		t.Fatal(err)
	}
	if n, _ := w.perms.cur.Load().tree.Node("secret/ext/house/token"); n.From != "vault:house" {
		t.Fatalf("the credential's node comes from %q", n.From)
	}
	if err := w.perms.set(permtree.Rule{Node: "builtin/http_read", Target: "*", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner}); err != nil {
		t.Fatal(err)
	}
	out, err := callAs(w, permtree.InChat("c1"), nil, "http_read", `{"url":"`+srv.URL+`/"}`)
	if err != nil {
		t.Fatal(err)
	}
	if got := seen().Get("Authorization"); got != "Bearer house-token-value" {
		t.Fatalf("Authorization %q", got)
	}
	if strings.Contains(out, "house-token-value") {
		t.Fatalf("the echo reached the model: %s", out)
	}
}

// A picker names a source's item as the source does, and a vault entry by nothing but its alias.
func TestCredentials_ChoicesSayWhatAPersonCallsThem(t *testing.T) {
	coll := &fakeCollection{material: map[string]secret.Material{}}
	coll.set(secret.Item{Ref: secret.Ref{Source: "bitwarden", Item: "p1"}, Name: "Portainer API", Type: secret.ItemNote,
		Destinations: []secret.Destination{{Scheme: "https", Host: "portainer.example"}}})
	w, _ := secretWorkspace(t, coll, nil)
	if err := w.Reload(); err != nil {
		t.Fatal(err)
	}
	if err := w.CreateVaultSecret("house", []byte("v"), VaultSecret{Destinations: []string{"portainer.example"}}); err != nil {
		t.Fatal(err)
	}
	labels := map[string]string{}
	for _, c := range w.SecretChoices() {
		labels[c.Source] = c.Label
	}
	if labels["bitwarden"] != "Portainer API" || labels["vault"] != "" {
		t.Fatalf("labels by source: %v", labels)
	}
}

// A secret is given only to a consumer whose host it may go to; an extension's own credential, a
// secret that is not there and the mailbox are refused.
func TestCredentials_RefusedOffItsDestinations(t *testing.T) {
	srv, _ := echoServer(t)
	w, dir := secretWorkspace(t, &fakeCollection{material: map[string]secret.Material{}}, nil)
	writeCredentialSkill(t, dir, "house", srv.URL)
	if err := w.Reload(); err != nil {
		t.Fatal(err)
	}
	if err := w.CreateVaultSecret("other", []byte("v"), VaultSecret{Destinations: []string{"api.other.example"}}); err != nil {
		t.Fatal(err)
	}
	for alias, want := range map[string]string{
		"vault/other":     "may go to api.other.example, not to " + strings.TrimPrefix(srv.URL, "http://"),
		"ext/house/token": "house's own",
		"vault/nothing":   "no secret",
	} {
		if err := w.BindCredential("house", alias); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("binding %s: %v, want %q", alias, err, want)
		}
	}
	if err := w.BindCredential("mail/imap", "vault/other"); err == nil {
		t.Error("the mailbox took a reference")
	}
}

// A reference written beside the daemon (`secret set --ref`) is no way round a secret's destinations:
// an item made for another host does not ride the credential's requests.
func TestCredentials_AReferenceKeepsToItsDestinations(t *testing.T) {
	srv, seen := echoServer(t)
	coll := &fakeCollection{material: map[string]secret.Material{
		"bitwarden:bank": secret.Token{Value: []byte("bank-token-value")},
	}}
	coll.set(secret.Item{Ref: secret.Ref{Source: "bitwarden", Item: "bank"}, Name: "Bank", Type: secret.ItemLogin,
		Destinations: []secret.Destination{{Scheme: "https", Host: "bank.example"}}})
	w, dir := secretWorkspace(t, coll, nil)
	writeCredentialSkill(t, dir, "house", srv.URL)
	if err := w.Reload(); err != nil {
		t.Fatal(err)
	}
	if _, err := SetCredential(w.sec.master, dir, "test", "house", CredentialValue{Ref: &secret.Ref{Source: "bitwarden", Item: "bank"}}); err != nil {
		t.Fatal(err)
	}
	if err := w.Reload(); err != nil {
		t.Fatal(err)
	}
	if err := w.perms.set(permtree.Rule{Node: "builtin/http_read", Target: "*", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner}); err != nil {
		t.Fatal(err)
	}
	if _, err := callAs(w, permtree.InChat("c1"), nil, "http_read", `{"url":"`+srv.URL+`/"}`); err == nil {
		t.Fatal("the request went out with a credential that may not go there")
	}
	if got := seen().Get("Authorization"); got != "" {
		t.Fatalf("Authorization %q reached another host", got)
	}
}

// An MCP server is given a secret by alias: its mcp.json names it instead of a token, its own column
// allows it, the token it held goes, and a later choice takes the former Allow back. A secret for
// another host is refused, at the add too, and so is a server that signs in with OAuth.
func TestCredentials_ServerTakesASecret(t *testing.T) {
	coll := &fakeCollection{material: map[string]secret.Material{
		"bitwarden:ptr":  secret.Token{Value: []byte("portainer-token")},
		"bitwarden:ptr2": secret.Token{Value: []byte("portainer-token-2")},
	}}
	dest := []secret.Destination{{Scheme: "https", Host: "portainer.home.example"}}
	coll.set(
		secret.Item{Ref: secret.Ref{Source: "bitwarden", Item: "ptr"}, Name: "Portainer", Type: secret.ItemValue, Destinations: dest},
		secret.Item{Ref: secret.Ref{Source: "bitwarden", Item: "ptr2"}, Name: "Portainer new", Type: secret.ItemValue, Destinations: dest},
		secret.Item{Ref: secret.Ref{Source: "bitwarden", Item: "bank"}, Name: "Bank", Type: secret.ItemValue,
			Destinations: []secret.Destination{{Scheme: "https", Host: "bank.example"}}},
	)
	w, dir := secretWorkspace(t, coll, nil)
	extDir := filepath.Join(dir, "extensions")
	const srvURL = "https://portainer.home.example/mcp"
	if err := mcp.Write(extDir, mcp.Server{Name: "portainer", URL: srvURL, Auth: "token"}); err != nil {
		t.Fatal(err)
	}
	tokenKey := mcp.SecretName("portainer", "portainer.home.example")
	shard, err := secret.OpenShard(w.sec.master, dir, "test", "extensions/portainer")
	if err != nil {
		t.Fatal(err)
	}
	if err := shard.Set(tokenKey, []byte("old-token")); err != nil {
		t.Fatal(err)
	}

	if err := w.BindCredential("portainer", "bank"); err == nil || !strings.Contains(err.Error(), "not to portainer.home.example") {
		t.Fatalf("a secret for another host: %v", err)
	}
	if err := w.BindCredential("portainer", "portainer"); err != nil {
		t.Fatal(err)
	}
	srv, err := mcp.Read(extDir, "portainer")
	if err != nil || srv.Secret != "portainer" || srv.Auth != "" || srv.URL != srvURL {
		t.Fatalf("mcp.json %+v, %v", srv, err)
	}
	if shard, _ = secret.OpenShard(w.sec.master, dir, "test", "extensions/portainer"); shard.Store().Exists(tokenKey) {
		t.Fatal("the server kept the token it no longer uses")
	}
	u, _ := url.Parse(srvURL)
	ctx := secret.WithOwner(t.Context(), "ext:portainer")
	if placed, err := w.named.Use(ctx, egress.SecretUse{Alias: "portainer", URL: u, Connection: true}); err != nil || placed.Value != "Bearer portainer-token" {
		t.Fatalf("the connection's secret: %+v, %v", placed, err)
	}

	if err := w.BindCredential("portainer", "portainer-new"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.named.Use(ctx, egress.SecretUse{Alias: "portainer", URL: u, Connection: true}); err == nil {
		t.Fatal("the former secret is still allowed for the server")
	}
	if _, err := w.named.Use(ctx, egress.SecretUse{Alias: "portainer-new", URL: u, Connection: true}); err != nil {
		t.Fatal(err)
	}

	if err := w.ext.AddMCPServer(mcp.Server{Name: "bankish", URL: srvURL, Secret: "bank"}); err == nil {
		t.Fatal("a server was declared with a secret for another host")
	}
	if err := mcp.Write(extDir, mcp.Server{Name: "signed", URL: srvURL, Auth: "oauth"}); err != nil {
		t.Fatal(err)
	}
	if err := w.BindCredential("signed", "portainer"); err == nil || !strings.Contains(err.Error(), "OAuth") {
		t.Fatalf("an OAuth server: %v", err)
	}
}

// An OAuth client's secret declared from a device is kept in the server's own shard, never in
// mcp.json, and it is the client a sign-in and a refresh use.
func TestCredentials_OAuthClientSecretStaysOutOfMCPJSON(t *testing.T) {
	w, dir := secretWorkspace(t, &fakeCollection{material: map[string]secret.Material{}}, nil)
	const clientSecret = "oauth-client-secret-5d1e"
	srv := mcp.Server{Name: "crm", URL: "https://crm.example/mcp", OAuth: &mcp.OAuthDecl{
		AuthURL: "https://crm.example/authorize", TokenURL: "https://crm.example/token",
		ClientID: "nocturn", ClientSecret: clientSecret, Scopes: []string{"read"},
	}}
	if err := w.ext.AddMCPServer(srv); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "extensions", "crm", mcp.ConfigFile))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), clientSecret) {
		t.Fatalf("mcp.json holds the client secret in clear: %s", raw)
	}
	tokens := extension.NewShardTokens(w.sec.master, dir, "test", slog.New(slog.DiscardHandler))
	var p OAuthProvider
	for _, d := range DiscoverOAuth(dir) {
		if d.Name == "crm" {
			p = d
		}
	}
	if rec := oauth.ChooseClient(p.Declared(), tokens, p.SecretName, "", ""); rec.ClientID != "nocturn" || rec.ClientSecret != clientSecret {
		t.Fatalf("the client a sign-in uses: %+v", rec)
	}
}

// The mailbox is set up through the workspace: the servers checked before anything is written, then
// the password in the mailbox's own shard for both halves, and the account.
func TestSetupMail(t *testing.T) {
	w, dir := secretWorkspace(t, &fakeCollection{material: map[string]secret.Material{}}, nil)
	oldDiscover, oldVerify := discoverMail, verifyMail
	t.Cleanup(func() { discoverMail, verifyMail = oldDiscover, oldVerify })
	discoverMail = func(context.Context, string) (string, string) {
		return "imap.home.example:993", "smtp.home.example:587"
	}
	verifyMail = func(_ context.Context, _ mail.Account, imapPw, smtpPw string) error {
		if imapPw != "mail-password" || smtpPw != "mail-password" {
			return errors.New("login refused")
		}
		return nil
	}
	if _, err := SetupMail(t.Context(), w.sec.master, dir, "test", MailSetup{User: "ich@home.example"}, []byte("wrong")); err == nil {
		t.Fatal("a mailbox that does not log in was set up")
	}
	if _, err := os.Stat(filepath.Join(dir, mail.Dir, mail.ConfigFile)); err == nil {
		t.Fatal("a failed check wrote the account")
	}
	acct, err := SetupMail(t.Context(), w.sec.master, dir, "test", MailSetup{User: "ich@home.example", SMTP: "mail.home.example:465"}, []byte("mail-password"))
	if err != nil {
		t.Fatal(err)
	}
	if acct.IMAPAddr != "imap.home.example:993" || acct.SMTPAddr != "mail.home.example:465" || acct.From != "ich@home.example" {
		t.Fatalf("account %+v", acct)
	}
	got, password, err := mailAccount(w.sec.master, dir, "test")
	if err != nil || got != acct || password != "mail-password" {
		t.Fatalf("read back %+v %q %v", got, password, err)
	}
	shard, err := secret.OpenShard(w.sec.master, dir, "test", mail.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := shard.Get(mail.Owner + "/" + mail.CredentialSMTP); !ok || string(v) != "mail-password" {
		t.Fatal("the submission password is not in the mailbox's shard")
	}
}

// A device sets the mailbox up with its password, edits it without one (logging in with the stored
// passwords, which stay), sees which passwords are stored, and removes it with both of them.
func TestMailbox_SetupEditRemove(t *testing.T) {
	w, dir := secretWorkspace(t, &fakeCollection{material: map[string]secret.Material{}}, nil)
	oldDiscover, oldVerify := discoverMail, verifyMail
	t.Cleanup(func() { discoverMail, verifyMail = oldDiscover, oldVerify })
	discoverMail = func(context.Context, string) (string, string) {
		return "imap.home.example:993", "smtp.home.example:587"
	}
	var logins []string
	verifyMail = func(_ context.Context, a mail.Account, imapPw, smtpPw string) error {
		logins = append(logins, a.IMAPAddr+" "+imapPw+" "+smtpPw)
		if imapPw != "mail-password" {
			return errors.New("login refused")
		}
		return nil
	}
	if _, ok, err := w.Mailbox(); ok || err != nil {
		t.Fatalf("a mailbox before any: %v %v", ok, err)
	}
	if err := w.SetupMailbox(t.Context(), MailSetup{User: "ich@home.example", IMAP: "a:1", SMTP: "b:2"}, nil); err == nil {
		t.Fatal("a first setup without a password")
	}
	if err := w.SetupMailbox(t.Context(), MailSetup{User: "ich@home.example"}, []byte("mail-password")); err != nil {
		t.Fatal(err)
	}
	m, ok, err := w.Mailbox()
	if err != nil || !ok || m.User != "ich@home.example" || !m.IMAPPassword || !m.SMTPPassword {
		t.Fatalf("mailbox %+v %v %v", m, ok, err)
	}
	edit := MailSetup{User: "ich@home.example", From: "Ich <ich@home.example>", IMAP: "imap2.home.example:993", SMTP: "smtp.home.example:587"}
	if err := w.SetupMailbox(t.Context(), edit, nil); err != nil {
		t.Fatal(err)
	}
	if logins[len(logins)-1] != "imap2.home.example:993 mail-password mail-password" {
		t.Fatalf("the edit logged in as %q", logins[len(logins)-1])
	}
	if m, _, _ := w.Mailbox(); m.IMAPAddr != "imap2.home.example:993" || m.From != "Ich <ich@home.example>" {
		t.Fatalf("after the edit %+v", m)
	}
	if err := w.RemoveMailbox(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, mail.Dir)); !os.IsNotExist(err) {
		t.Fatalf("the mailbox's folder stayed: %v", err)
	}
	if _, ok, _ := w.Mailbox(); ok {
		t.Fatal("a mailbox after its removal")
	}
}

// A mailbox set up, edited or removed while the workspace is open brings its tools in or takes them
// out at the next reload, as `nocturn mail setup` and the app promise: no restart.
func TestMailbox_ToolsFollowAReload(t *testing.T) {
	w, _ := secretWorkspace(t, &fakeCollection{material: map[string]secret.Material{}}, nil)
	oldDiscover, oldVerify := discoverMail, verifyMail
	t.Cleanup(func() { discoverMail, verifyMail = oldDiscover, oldVerify })
	discoverMail = func(context.Context, string) (string, string) {
		return "imap.home.example:993", "smtp.home.example:587"
	}
	verifyMail = func(context.Context, mail.Account, string, string) error { return nil }
	hasMail := func() bool { return slices.Contains(w.Inventory().Tools, mail.SendTool) }

	if hasMail() {
		t.Fatal("mail tools before any mailbox")
	}
	if err := w.SetupMailbox(t.Context(), MailSetup{User: "ich@home.example"}, []byte("mail-password")); err != nil {
		t.Fatal(err)
	}
	if err := w.Reload(); err != nil {
		t.Fatal(err)
	}
	if !hasMail() {
		t.Fatal("the mailbox set up has no tools after a reload")
	}
	first := w.snapshot().mailbox
	if err := w.Reload(); err != nil {
		t.Fatal(err)
	}
	if w.snapshot().mailbox != first {
		t.Fatal("a reload that changed nothing replaced the mailbox and its connection")
	}
	edit := MailSetup{User: "ich@home.example", IMAP: "imap2.home.example:993", SMTP: "smtp.home.example:587"}
	if err := w.SetupMailbox(t.Context(), edit, nil); err != nil {
		t.Fatal(err)
	}
	if err := w.Reload(); err != nil {
		t.Fatal(err)
	}
	if got := w.snapshot().mailbox; got == first || got.Account().IMAPAddr != "imap2.home.example:993" {
		t.Fatal("the edited account did not reach the mail tools at the reload")
	}
	if err := w.RemoveMailbox(); err != nil {
		t.Fatal(err)
	}
	if err := w.Reload(); err != nil {
		t.Fatal(err)
	}
	if hasMail() {
		t.Fatal("the mail tools outlived the mailbox's removal and a reload")
	}
}
