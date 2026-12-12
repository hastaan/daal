//go:build cshared

package abi

import "C"

import "unsafe"

//export engine_route_summary
func engine_route_summary(routeID *C.char, out unsafe.Pointer, outLen C.int) (rc C.int) {
	defer exportGuard("engine_route_summary", &rc)
	body, err := RouteSummary(C.GoString(routeID))
	if err != nil && body == "" {
		return exportFail("engine_route_summary", err)
	}
	return copyOut(body, out, outLen)
}

//export engine_available_routes
func engine_available_routes(out unsafe.Pointer, outLen C.int) (rc C.int) {
	defer exportGuard("engine_available_routes", &rc)
	body, err := AvailableRoutes()
	if err != nil && body == "" {
		return exportFail("engine_available_routes", err)
	}
	return copyOut(body, out, outLen)
}

//export engine_throughput_snapshot
func engine_throughput_snapshot(out unsafe.Pointer, outLen C.int) (rc C.int) {
	defer exportGuard("engine_throughput_snapshot", &rc)
	body, err := ThroughputSnapshot()
	if err != nil && body == "" {
		return exportFail("engine_throughput_snapshot", err)
	}
	return copyOut(body, out, outLen)
}

//export engine_panic_wipe
func engine_panic_wipe() (rc C.int) {
	defer exportGuard("engine_panic_wipe", &rc)
	if err := PanicWipe(); err != nil {
		return exportFail("engine_panic_wipe", err)
	}
	return 0
}
