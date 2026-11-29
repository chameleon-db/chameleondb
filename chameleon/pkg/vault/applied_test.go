package vault

import (
	"os"
	"path/filepath"
	"testing"
)

func hasApplied(t *testing.T, v *Vault) bool {
	t.Helper()
	applied, err := v.HasAppliedVersion()
	if err != nil {
		t.Fatalf("HasAppliedVersion() error = %v", err)
	}
	return applied
}

func TestHasAppliedVersion_NoVault(t *testing.T) {
	v := NewVault(t.TempDir())
	if hasApplied(t, v) {
		t.Fatal("a directory without a vault has nothing applied")
	}
}

func TestHasAppliedVersion_FreshVault(t *testing.T) {
	v := newInitializedVault(t)
	if hasApplied(t, v) {
		t.Fatal("a fresh vault (INIT only) has nothing applied")
	}
}

func TestHasAppliedVersion_FailedOnly(t *testing.T) {
	v := newInitializedVault(t)
	if err := v.AppendLog("MIGRATE", "v001", map[string]string{"status": "failed", "error": "dial tcp: connection refused"}); err != nil {
		t.Fatal(err)
	}
	if hasApplied(t, v) {
		t.Fatal("a failed apply must not count as applied")
	}
}

func TestHasAppliedVersion_Applied(t *testing.T) {
	v := newInitializedVault(t)
	if err := v.AppendLog("MIGRATE", "v001", map[string]string{"status": "failed", "error": "x"}); err != nil {
		t.Fatal(err)
	}
	// AppendLog writes map entries in any order; both orders must be read.
	for i := 0; i < 2; i++ {
		if err := v.AppendLog("MIGRATE", "v001", map[string]string{"status": "applied", "duration": "3ms"}); err != nil {
			t.Fatal(err)
		}
	}
	if !hasApplied(t, v) {
		t.Fatal("a successful apply must be found")
	}
}

func TestHasAppliedVersion_FieldOrderAndOtherActions(t *testing.T) {
	v := newInitializedVault(t)
	logPath := filepath.Join(v.RootPath, VaultDirName, IntegrityLogName)
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		t.Fatal(err)
	}
	// status=applied outside a MIGRATE line does not count.
	_, _ = f.WriteString("2026-11-29T00:00:00Z [REGISTER] version=v001 status=applied\n")
	f.Close()
	if hasApplied(t, v) {
		t.Fatal("only MIGRATE lines count")
	}

	f, _ = os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0644)
	_, _ = f.WriteString("2026-11-29T00:00:01Z [MIGRATE] version=v001 duration=4ms status=applied\n")
	f.Close()
	if !hasApplied(t, v) {
		t.Fatal("status=applied as the last field must be found")
	}
}
