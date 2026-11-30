package extension

import (
	"fmt"
	"log/slog"
	"os"

	"github.com/efuturetoday/nocturn/internal/secret"
)

// ShardTokens keeps each extension's credentials in that extension's own folder shard
// (extensions/<name>/secrets.enc), routed by the credential's SecretName (OwnerOf), and never in the
// workspace vault. It is the oauth.TokenStore the daemon and the CLI both use, so a token stored by
// `nocturn auth` is where the daemon reads it. It holds no open handles: a read or write opens the
// shard transiently (authorizing and refreshing are rare).
type ShardTokens struct {
	master        *secret.Master
	wsDir, wsName string
	log           *slog.Logger // may be nil (a one-shot CLI write does not read)
}

// NewShardTokens builds the token store for one workspace. log may be nil.
func NewShardTokens(master *secret.Master, wsDir, wsName string, log *slog.Logger) ShardTokens {
	return ShardTokens{master: master, wsDir: wsDir, wsName: wsName, log: log}
}

// relPath maps an extension-owned SecretName to its shard folder. ok is false for a name no extension
// owns (a bare workspace secret), so it is never mis-routed.
func (s ShardTokens) relPath(secretName string) (string, bool) {
	folder, ok := OwnerOf(secretName)
	if !ok {
		return "", false
	}
	return Dir + "/" + folder, true
}

// Get reads a credential from its shard; ok is false when the name is not extension-owned or its
// shard or entry is absent (not yet authorized) — fail-closed, never a fallback to another store.
func (s ShardTokens) Get(secretName string) ([]byte, bool) {
	rp, ok := s.relPath(secretName)
	if !ok {
		return nil, false
	}
	if _, err := os.Stat(secret.ShardPath(s.wsDir, rp)); err != nil {
		return nil, false // no shard file → not authorized (the normal case)
	}
	sv, err := secret.OpenShard(s.master, s.wsDir, s.wsName, rp)
	if err != nil {
		// The shard EXISTS but will not open — corrupt, tampered, or a wrong key. Distinct from "not
		// authorized", so surface it; still fail-closed (the credential stays absent, no fallback).
		if s.log != nil {
			s.log.Warn("secret: extension shard unreadable", "shard", rp, "err", err)
		}
		return nil, false
	}
	return sv.Get(secretName)
}

// Set writes a credential into its shard, creating the shard file if needed.
func (s ShardTokens) Set(secretName string, value []byte) error {
	rp, ok := s.relPath(secretName)
	if !ok {
		return fmt.Errorf("secret %q is not an extension-owned credential", secretName)
	}
	sv, err := secret.OpenShard(s.master, s.wsDir, s.wsName, rp)
	if err != nil {
		return err
	}
	return sv.Set(secretName, value)
}
