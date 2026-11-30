package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/efuturetoday/nocturn/internal/mail"
	"github.com/efuturetoday/nocturn/internal/secret"
)

// This file is the mailbox as a workspace is given one (ADR-17): its account (mail/mail.json) and its
// two passwords, each an entry of the mailbox's own shard (mail/secrets.enc), written by SetCredential
// as every credential is. `nocturn mail setup` and `mail check` call these, and so does a device
// through the daemon (Workspace.Mailbox, SetupMailbox, RemoveMailbox), which also edits the account
// with the passwords it holds and removes the mailbox. Every discovery pass reads the account again
// (mailboxFor), so a reload is what brings a change to the mail tools.

// MailSetup is what a mailbox is set up with besides its password. IMAP and SMTP are host:port; an
// empty one is discovered from the address (mail.Discover), never overriding one that is given.
type MailSetup struct {
	User string // the login, usually the address itself
	From string // the address messages are sent as; User when empty
	IMAP string
	SMTP string
}

// The mail servers' checks, variables so a test can stand in for the network.
var (
	discoverMail = mail.Discover
	verifyMail   = mail.Verify
)

// SetupMail gives a workspace its mailbox: it fills in the servers the setup does not name, logs in to
// both with the password and only then stores it, for both halves, and the account. Nothing is written
// when the check fails: a half-configured mailbox fails later, in a transcript nobody reads. It
// returns the account as written. No error names the password.
func SetupMail(ctx context.Context, master *secret.Master, wsDir, wsName string, s MailSetup, password []byte) (mail.Account, error) {
	if _, err := os.Stat(wsDir); err != nil {
		return mail.Account{}, fmt.Errorf("no workspace %q at %s", wsName, wsDir)
	}
	if master == nil {
		return mail.Account{}, errors.New("the vault is locked")
	}
	if s.User == "" {
		return mail.Account{}, errors.New("a mailbox needs its login")
	}
	if len(password) == 0 {
		return mail.Account{}, errors.New("an empty password")
	}
	if s.IMAP == "" || s.SMTP == "" {
		imapAddr, smtpAddr := discoverMail(ctx, s.User)
		if s.IMAP == "" {
			s.IMAP = imapAddr
		}
		if s.SMTP == "" {
			s.SMTP = smtpAddr
		}
	}
	if s.IMAP == "" || s.SMTP == "" {
		return mail.Account{}, errors.New("could not work out the servers: name the IMAP and the SMTP server")
	}
	if s.From == "" {
		s.From = s.User
	}
	acct := mail.Account{IMAPAddr: s.IMAP, SMTPAddr: s.SMTP, User: s.User, From: s.From}
	// The same password for both halves, which is what a mailbox normally is. Where a provider wants
	// separate ones, the second is set afterwards (`nocturn secret set mail/smtp`).
	if err := verifyMail(ctx, acct, string(password), string(password)); err != nil {
		return mail.Account{}, err
	}
	// The mailbox gets its own folder in the workspace, with its own shard beside the account file:
	// the passwords then belong to the mailbox and go when it goes.
	if err := os.MkdirAll(filepath.Join(wsDir, mail.Dir), 0o700); err != nil {
		return mail.Account{}, err
	}
	for _, half := range []string{mail.CredentialIMAP, mail.CredentialSMTP} {
		if _, err := SetCredential(master, wsDir, wsName, mail.Dir+"/"+half, CredentialValue{Value: password}); err != nil {
			return mail.Account{}, fmt.Errorf("store the %s password: %w", half, err)
		}
	}
	if err := mail.SaveAccount(filepath.Join(wsDir, mail.Dir, mail.ConfigFile), acct); err != nil {
		return mail.Account{}, err
	}
	return acct, nil
}

// mailAccount is the workspace's mailbox account and its IMAP password, for a check.
func mailAccount(master *secret.Master, wsDir, wsName string) (mail.Account, string, error) {
	acct, ok, err := mail.LoadAccount(filepath.Join(wsDir, mail.Dir, mail.ConfigFile))
	if err != nil {
		return mail.Account{}, "", err
	}
	if !ok {
		return mail.Account{}, "", fmt.Errorf("workspace %q has no mailbox", wsName)
	}
	password, err := mailPassword(master, wsDir, wsName, mail.CredentialIMAP)
	if err != nil {
		return mail.Account{}, "", fmt.Errorf("%s: %w", acct.User, err)
	}
	return acct, string(password), nil
}

// mailPassword is the password of one half of the mailbox (mail.CredentialIMAP, CredentialSMTP), as
// its shard holds it.
func mailPassword(master *secret.Master, wsDir, wsName, half string) ([]byte, error) {
	c, err := ResolveCredential(wsDir, mail.Dir+"/"+half)
	if err != nil {
		return nil, err
	}
	shard, err := openCredentialShard(master, wsDir, wsName, c.Rel)
	if err != nil {
		return nil, err
	}
	password, ok := shard.Get(c.Key)
	if !ok || len(password) == 0 {
		return nil, fmt.Errorf("no %s password stored", half)
	}
	return password, nil
}

// Mailbox is the workspace's mailbox as a surface shows it: its account and which passwords are
// stored, never their values.
type Mailbox struct {
	mail.Account
	// IMAPPassword and SMTPPassword say a password is stored for each half.
	IMAPPassword bool
	SMTPPassword bool
}

// Mailbox is the workspace's mailbox, ok false when it has none.
func (w *Workspace) Mailbox() (Mailbox, bool, error) {
	acct, ok, err := mail.LoadAccount(filepath.Join(w.dir, mail.Dir, mail.ConfigFile))
	if err != nil || !ok {
		return Mailbox{}, false, err
	}
	m := Mailbox{Account: acct}
	if w.sec.master != nil {
		_, imapErr := mailPassword(w.sec.master, w.dir, w.name, mail.CredentialIMAP)
		_, smtpErr := mailPassword(w.sec.master, w.dir, w.name, mail.CredentialSMTP)
		m.IMAPPassword, m.SMTPPassword = imapErr == nil, smtpErr == nil
	}
	return m, true, nil
}

// SetupMailbox gives the workspace its mailbox as `nocturn mail setup` does (SetupMail), or, without
// a password, edits the one it has: the account changes, logged in to with the passwords the shard
// holds, which stay. Nothing is written unless both servers take the login. The mail tools follow at
// the workspace's next reload.
func (w *Workspace) SetupMailbox(ctx context.Context, s MailSetup, password []byte) error {
	if len(password) > 0 {
		_, err := SetupMail(ctx, w.sec.master, w.dir, w.name, s, password)
		return err
	}
	if _, ok, err := w.Mailbox(); err != nil || !ok {
		if err == nil {
			err = errors.New("there is no mailbox yet: its password is needed to set one up")
		}
		return err
	}
	imapPassword, err := mailPassword(w.sec.master, w.dir, w.name, mail.CredentialIMAP)
	if err != nil {
		return err
	}
	smtpPassword, err := mailPassword(w.sec.master, w.dir, w.name, mail.CredentialSMTP)
	if err != nil {
		return err
	}
	if s.User == "" || s.IMAP == "" || s.SMTP == "" {
		return errors.New("an edit names the login and both servers")
	}
	if s.From == "" {
		s.From = s.User
	}
	acct := mail.Account{IMAPAddr: s.IMAP, SMTPAddr: s.SMTP, User: s.User, From: s.From}
	if err := verifyMail(ctx, acct, string(imapPassword), string(smtpPassword)); err != nil {
		return err
	}
	return mail.SaveAccount(filepath.Join(w.dir, mail.Dir, mail.ConfigFile), acct)
}

// CheckMailbox logs in to the mailbox as it is configured and lists the newest message of its inbox,
// and reports how many it listed (0 or 1).
func (w *Workspace) CheckMailbox(ctx context.Context) (int, error) {
	_, headers, err := CheckMail(ctx, w.sec.master, w.dir, w.name)
	return len(headers), err
}

// RemoveMailbox takes the workspace's mailbox away: its folder, which holds its account and its shard
// with both passwords (a credential dies with its owner, ADR-20). The rules on its tools stay, for a
// mailbox set up again. Its tools go at the workspace's next reload.
func (w *Workspace) RemoveMailbox() error {
	return os.RemoveAll(filepath.Join(w.dir, mail.Dir))
}

// CheckMail connects with the workspace's mailbox as it is configured and lists the newest message of
// its inbox, if there is one.
func CheckMail(ctx context.Context, master *secret.Master, wsDir, wsName string) (mail.Account, []mail.Header, error) {
	acct, password, err := mailAccount(master, wsDir, wsName)
	if err != nil {
		return mail.Account{}, nil, err
	}
	c, err := mail.Dial(ctx, acct, password)
	if err != nil {
		return acct, nil, err
	}
	defer c.Close()
	headers, err := c.List(ctx, "INBOX", 1)
	return acct, headers, err
}

// mailboxFor is the mailbox a discovery pass offers for the account mail/mail.json names now: the
// current snapshot's when the account is the same, so a reload that changed nothing keeps its one
// connection, and a new one otherwise. Reload closes the one a new snapshot no longer holds. The
// passwords are read from the mailbox's shard each time a connection is opened, so one set with
// `nocturn secret set mail/<half>` needs no reload at all.
func (w *Workspace) mailboxFor(acct mail.Account) *mail.Mailbox {
	if cur := w.snapshot(); cur != nil && cur.mailbox != nil && cur.mailbox.Account() == acct {
		return cur.mailbox
	}
	return mail.New(mail.Config{
		Account: acct,
		Password: func(half string) (string, bool) {
			if w.sec.master == nil {
				return "", false
			}
			v, err := mailPassword(w.sec.master, w.dir, w.name, half)
			return string(v), err == nil
		},
		Scanner: w.sec.scanner,
		// Attachments: read from the mount and the kept files, each read put to the gate.
		Files: mailFiles{mnt: w.mnt, ws: w},
		Log:   w.log.With("component", "mail"),
	})
}
