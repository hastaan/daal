//go:build cshared

package abi

import "C"

import "errors"

// engine_unlock_secrets is one of two Phase 2D release ABI symbols.
// The PIN vault it opened is gone (VAULT-shell-rest); the symbol stays
// because the C ABI is append-only, and it now always returns -2
// (vault profile not enabled). Its argument is never read or logged.

//export engine_unlock_secrets
func engine_unlock_secrets(pin *C.char) (rc C.int) {
	defer exportGuard("engine_unlock_secrets", &rc)
	err := UnlockSecrets(C.GoString(pin))
	if err == nil {
		return 0
	}
	// Fixed texts, never the error: this call is handed the PIN.
	if errors.Is(err, ErrVaultProfileNotEnabled) {
		return exportFailCode("engine_unlock_secrets", -2, "vault profile not enabled")
	}
	return exportFailCode("engine_unlock_secrets", -1, "unlock failed")
}

// engine_set_allow_bulk_capable is the second Phase 2D release ABI
// symbol. Sets the budget engine's per-session bulk-capable
// opt-in flag, which the ranker honours when filtering routes in
// lifeline-strict. The flag is cleared by every NewSession (engine
// init or session-epoch bump) and survives SetMode and
// network_changed.
//
// Pass `1` to allow, `0` to disallow. Always returns 0; if the
// budget engine has not been instantiated (no SetRouteBudget call
// yet) the call is a no-op.

//export engine_set_allow_bulk_capable
func engine_set_allow_bulk_capable(allow C.int) (rc C.int) {
	defer exportGuard("engine_set_allow_bulk_capable", &rc)
	SetAllowBulkCapable(allow != 0)
	return 0
}
