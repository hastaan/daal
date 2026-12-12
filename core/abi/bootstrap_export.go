//go:build cshared

package abi

import "C"

import "unsafe"

//export engine_bootstrap_install_seeds
func engine_bootstrap_install_seeds(out unsafe.Pointer, outLen C.int) (rc C.int) {
	defer exportGuard("engine_bootstrap_install_seeds", &rc)
	body, err := BootstrapInstallSeeds()
	if err != nil {
		return exportFail("engine_bootstrap_install_seeds", err)
	}
	return copyOut(body, out, outLen)
}

//export engine_bootstrap_refresh
func engine_bootstrap_refresh(timeoutMs C.int, out unsafe.Pointer, outLen C.int) (rc C.int) {
	defer exportGuard("engine_bootstrap_refresh", &rc)
	body, err := BootstrapRefresh(int(timeoutMs))
	if err != nil && body == "" {
		return exportFail("engine_bootstrap_refresh", err)
	}
	return copyOut(body, out, outLen)
}

//export engine_bootstrap_status
func engine_bootstrap_status(out unsafe.Pointer, outLen C.int) (rc C.int) {
	defer exportGuard("engine_bootstrap_status", &rc)
	body, err := BootstrapStatus()
	if err != nil {
		return exportFail("engine_bootstrap_status", err)
	}
	return copyOut(body, out, outLen)
}
