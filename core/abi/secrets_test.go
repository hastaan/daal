package abi

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestUnlockSecretsRejectedForKeystoreProfile — keystore profile
// returns ErrVaultProfileNotEnabled so the desktop knows the call
// was a no-op.
func TestUnlockSecretsRejectedForKeystoreProfile(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir, "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Shutdown() })

	if got := StorageProfile(); got != "keystore" {
		t.Fatalf("storage_profile = %q, want keystore", got)
	}
	if !SecretsUnlocked() {
		t.Error("keystore profile should be unlocked at Init")
	}
	if err := UnlockSecrets("anything"); !errors.Is(err, ErrVaultProfileNotEnabled) {
		t.Errorf("UnlockSecrets on keystore profile = %v, want ErrVaultProfileNotEnabled", err)
	}
}

// TestNoVaultMarkerIsRead — a marker file that once switched on the
// PIN vault changes nothing now: the engine stays unlocked, so a start
// with no app on screen never waits for a PIN (F17, VAULT-shell-rest).
func TestNoVaultMarkerIsRead(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".use_"+"vault"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Init(dir, "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Shutdown() })
	if got := StorageProfile(); got != "keystore" {
		t.Fatalf("storage_profile = %q, want keystore", got)
	}
	if !SecretsUnlocked() {
		t.Error("the engine must be unlocked at Init")
	}
	if rc := SetPushRendezvousEnabled(true); rc != 0 {
		t.Errorf("push opt-in rc=%d, want 0", rc)
	}
}

// TestUnlockSecretsNeverEchoesItsArgument — whatever is handed to the
// leftover ABI call must not reach diagnostics.
func TestUnlockSecretsNeverEchoesItsArgument(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir, "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Shutdown() })
	pin := "DISTINCTIVE-PIN-SHOULD-NEVER-APPEAR-IN-DIAG-7E2A"
	if err := UnlockSecrets(pin); !errors.Is(err, ErrVaultProfileNotEnabled) {
		t.Fatalf("UnlockSecrets = %v", err)
	}
	body, err := ExportDiagnostics()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body, pin) {
		t.Fatalf("argument leaked into diagnostics:\n%s", body)
	}
}

// TestExportDiagnosticsCarries2DFields — the 2D additive widening:
// secrets_unlocked, storage_profile, session_allows_bulk_capable.
func TestExportDiagnosticsCarries2DFields(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir, "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Shutdown() })

	body, err := ExportDiagnostics()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"secrets_unlocked"`,
		`"storage_profile"`,
		`"session_allows_bulk_capable"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing 2D field %s in:\n%s", want, body)
		}
	}
}

// TestLifelineStrictActiveSinceAppearsOnlyWhenActive — the
// lifeline_strict_active_since field must NOT be rendered when the
// mode is not lifeline-strict.
func TestLifelineStrictActiveSinceAppearsOnlyWhenActive(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir, "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Shutdown() })

	body, err := ExportDiagnostics()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body, "lifeline_strict_active_since") {
		t.Error("field present despite not being in lifeline-strict")
	}
	if err := SetMode("lifeline-strict"); err != nil {
		t.Fatal(err)
	}
	body, _ = ExportDiagnostics()
	if !strings.Contains(body, "lifeline_strict_active_since") {
		t.Error("field missing while in lifeline-strict")
	}
}
