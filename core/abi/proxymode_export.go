//go:build cshared

package abi

import "C"

import "unsafe"

// engine_set_proxy_mode turns the desktop's proxy mode on or off
// (SetProxyMode, proxymode.go): the engine's instance listens on
// 127.0.0.1:<port> instead of reading a TUN. Takes effect at the next
// connect. Optional for hosts: Android never calls it.
//
//	req:  {"enabled": true, "port": 34567}   port 0 or absent = draw one
//	      {"enabled": false}
//	out:  {"result":"ok|no_proxy_mode|busy|bad_request",
//	       "capable":true,"enabled":true,
//	       "listen":"127.0.0.1:34567","port_moved":false}
//
// Returns the number of bytes written (a refusal included: the answer
// says which), -1 if the engine is not initialised, -2 if `out` is too
// small. A refusal is also kept in recent_errors as result=<code>.
//
//export engine_set_proxy_mode
func engine_set_proxy_mode(reqJSON *C.char, out unsafe.Pointer, outLen C.int) (rc C.int) {
	defer exportGuard("engine_set_proxy_mode", &rc)
	body, err := SetProxyModeJSON(C.GoString(reqJSON))
	if err != nil {
		return exportFail("engine_set_proxy_mode", err)
	}
	if r := proxyModeResultOf(body); r != ProxyModeOK {
		noteExportFailure("engine_set_proxy_mode", "result="+r)
	}
	return copyOut(body, out, outLen)
}
