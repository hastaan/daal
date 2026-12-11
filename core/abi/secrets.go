package abi

import (
	"errors"
)

// ErrVaultProfileNotEnabled is what UnlockSecrets always returns:
// there is no PIN vault. The route store's key is the plain file
// <state>/secrets.key and nothing on the connect path asks for a PIN,
// so an engine started by Android with no app on screen (F17) can
// connect. The Phase 2D "vault" profile was never switched on by any
// build and was removed (VAULT-shell-rest).
var ErrVaultProfileNotEnabled = errors.New("abi: vault storage profile not enabled")

// UnlockSecrets is engine_unlock_secrets. The symbol stays because the
// C ABI is append-only; the call unlocks nothing and never reads its
// argument. It returns ErrVaultProfileNotEnabled once the engine is
// up (and panics through mustCore before, like every other call).
func UnlockSecrets(pin string) error {
	_ = pin
	mustCore()
	return ErrVaultProfileNotEnabled
}

// SecretsUnlocked reports whether the route store's secrets can be
// read. Always true after Init: there is no PIN gate.
func SecretsUnlocked() bool {
	mustCore()
	return true
}

// StorageProfile is the storage-profile label kept for diagnostics
// readers. There is one profile, "keystore".
func StorageProfile() string {
	mustCore()
	return "keystore"
}

// PutSecret stores a secrets_kv entry through the engine's
// routestore. NOT part of the release ABI surface — this is a
// thin host helper used by the soak harness (3E.8) to satisfy
// the `wasm.SecretsKV` interface without giving soak code
// direct routestore access. Returns nil on success or an error
// from the underlying routestore.
func PutSecret(key string, plaintext []byte) error {
	c := mustCore()
	c.mu.Lock()
	store := c.store
	c.mu.Unlock()
	if store == nil {
		return errors.New("abi: routestore not initialised")
	}
	return store.PutSecret(key, plaintext)
}

// GetSecret reads a secrets_kv entry. NOT part of the release
// ABI surface — see PutSecret.
func GetSecret(key string) ([]byte, error) {
	c := mustCore()
	c.mu.Lock()
	store := c.store
	c.mu.Unlock()
	if store == nil {
		return nil, errors.New("abi: routestore not initialised")
	}
	return store.GetSecret(key)
}

// ListSecretKeys lists secrets_kv keys matching the given
// prefix. NOT part of the release ABI surface — see PutSecret.
func ListSecretKeys(prefix string) ([]string, error) {
	c := mustCore()
	c.mu.Lock()
	store := c.store
	c.mu.Unlock()
	if store == nil {
		return nil, errors.New("abi: routestore not initialised")
	}
	return store.ListSecretKeys(prefix)
}

// SetAllowBulkCapable sets the budget engine's per-session
// bulk-capable opt-in flag. NOT a release ABI surface: the desktop
// reaches this via a Tauri command. The flag defaults to false on
// every engine_init and is cleared by NewSession; it survives
// SetMode and engine_network_changed.
//
// If the budget engine has not been instantiated yet (no
// SetRouteBudget call has happened), this is a no-op — the flag
// will be set the first time the budget engine is constructed via
// the lazy ensureBudget path.
func SetAllowBulkCapable(allow bool) {
	if eng := budgetEngineIfPresent(); eng != nil {
		eng.SetAllowBulkCapableThisSession(allow)
	}
}
