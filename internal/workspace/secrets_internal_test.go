package workspace

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/efuturetoday/nocturn/internal/secret"
)

// testMaster derives a master with a tiny work factor so the scrypt cost doesn't dominate the test.
func testMaster(t *testing.T) *secret.Master {
	t.Helper()
	m, err := secret.DeriveMaster("passphrase", []byte("salt-salt-salt-1"), secret.WithWorkFactor(1))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// TestBuildWorkspaceSecrets_Isolation is the per-workspace guarantee: each workspace opens its own
// vault at <dir>/vault.enc under its own derived key, so a secret in one is neither present in nor
// decryptable by another. A locked master yields no injector/scanner/vault.
func TestBuildWorkspaceSecrets_Isolation(t *testing.T) {
	m := testMaster(t)
	log := slog.New(slog.DiscardHandler)

	dirA, dirB := t.TempDir(), t.TempDir()
	secA, err := buildWorkspaceSecrets(m, dirA, "a", log)
	vaultA := secA.vault
	if err != nil || vaultA == nil {
		t.Fatalf("workspace a: vault=%v err=%v", vaultA, err)
	}
	if _, err := os.Stat(filepath.Join(dirA, "vault.enc")); err != nil {
		t.Fatalf("vault not created at <dir>/vault.enc: %v", err)
	}
	if err := vaultA.Set("mcp:x@h/oauth", []byte("tokenA")); err != nil {
		t.Fatal(err)
	}

	secB, err := buildWorkspaceSecrets(m, dirB, "b", log)
	vaultB := secB.vault
	if err != nil || vaultB == nil {
		t.Fatalf("workspace b: vault=%v err=%v", vaultB, err)
	}
	if _, ok := vaultB.Get("mcp:x@h/oauth"); ok {
		t.Fatal("workspace b's vault sees workspace a's secret — not isolated")
	}

	// Crypto isolation: workspace b's key must NOT decrypt workspace a's vault file.
	if _, err := secret.OpenVault(filepath.Join(dirA, "vault.enc"), m.WorkspaceKey("b")); err == nil {
		t.Fatal("workspace b's key decrypted workspace a's vault — keys not domain-separated")
	}

	// A locked master (nil) runs the workspace without credentials, but still with a scanner: its
	// pattern tier needs no vault.
	locked, err := buildWorkspaceSecrets(nil, t.TempDir(), "c", log)
	if err != nil {
		t.Fatalf("nil master: %v", err)
	}
	if locked.master != nil || locked.vault != nil || locked.resolution != nil || locked.injector != nil {
		t.Fatalf("nil master must yield no vault and no credentials; got %+v", locked)
	}
	if locked.scanner == nil {
		t.Fatal("nil master must still yield a scanner")
	}
}
