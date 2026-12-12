//go:build cshared

package abi

import "C"

import "unsafe"

//export engine_subscription_add
func engine_subscription_add(publisherFP, url, displayName *C.char, out unsafe.Pointer, outLen C.int) (rc C.int) {
	defer exportGuard("engine_subscription_add", &rc)
	body, err := SubscriptionAdd(C.GoString(publisherFP), C.GoString(url), C.GoString(displayName))
	if err != nil && body == "" {
		return exportFail("engine_subscription_add", err)
	}
	return copyOut(body, out, outLen)
}

//export engine_subscription_refresh
func engine_subscription_refresh(subscriptionID *C.char, timeoutMs C.int, out unsafe.Pointer, outLen C.int) (rc C.int) {
	defer exportGuard("engine_subscription_refresh", &rc)
	body, err := SubscriptionRefresh(C.GoString(subscriptionID), int(timeoutMs))
	if err != nil && body == "" {
		return exportFail("engine_subscription_refresh", err)
	}
	return copyOut(body, out, outLen)
}

//export engine_subscription_remove
func engine_subscription_remove(subscriptionID *C.char) (rc C.int) {
	defer exportGuard("engine_subscription_remove", &rc)
	if err := SubscriptionRemove(C.GoString(subscriptionID)); err != nil {
		return exportFail("engine_subscription_remove", err)
	}
	return 0
}

//export engine_subscription_list
func engine_subscription_list(out unsafe.Pointer, outLen C.int) (rc C.int) {
	defer exportGuard("engine_subscription_list", &rc)
	body, err := SubscriptionList()
	if err != nil {
		return exportFail("engine_subscription_list", err)
	}
	return copyOut(body, out, outLen)
}

//export engine_revocation_refresh_all
func engine_revocation_refresh_all(timeoutMs C.int, out unsafe.Pointer, outLen C.int) (rc C.int) {
	defer exportGuard("engine_revocation_refresh_all", &rc)
	body, err := RevocationRefreshAll(int(timeoutMs))
	if err != nil && body == "" {
		return exportFail("engine_revocation_refresh_all", err)
	}
	return copyOut(body, out, outLen)
}

//export engine_pointer_rotation_status
func engine_pointer_rotation_status(out unsafe.Pointer, outLen C.int) (rc C.int) {
	defer exportGuard("engine_pointer_rotation_status", &rc)
	body, err := PointerRotationStatus()
	if err != nil {
		return exportFail("engine_pointer_rotation_status", err)
	}
	return copyOut(body, out, outLen)
}

//export engine_diagnostics_explain
func engine_diagnostics_explain(out unsafe.Pointer, outLen C.int) (rc C.int) {
	defer exportGuard("engine_diagnostics_explain", &rc)
	body, err := DiagnosticsExplain()
	if err != nil {
		return exportFail("engine_diagnostics_explain", err)
	}
	return copyOut(body, out, outLen)
}
