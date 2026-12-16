//go:build singbox && cgo && linux

package main

import (
	"encoding/json"
	"strconv"
	"time"

	"daal/core/abi"
)

// proxyCmd is the desktop's proxy-mode switch: `on`, `off`, or `on <port>`
// (a port of the person's choosing). It returns the engine's answer as
// the engine gave it, and the diagnostics' proxy_mode block read right
// after, which is what the desktop's page shows.
func proxyCmd(args []string) map[string]any {
	req := map[string]any{}
	if len(args) > 0 {
		req["enabled"] = args[0] != "off"
	}
	if len(args) > 1 {
		port, err := strconv.Atoi(args[1])
		if err != nil {
			return map[string]any{"result": "bad_request", "error": "port: " + err.Error()}
		}
		req["port"] = port
	}
	body, _ := json.Marshal(req)
	t0 := time.Now()
	out, err := abi.SetProxyModeJSON(string(body))
	ev := map[string]any{"answer": rawJSON(out), "error": errString(err), "ms": time.Since(t0).Milliseconds()}
	var st abi.ProxyModeStatus
	if json.Unmarshal([]byte(out), &st) == nil {
		ev["result"], ev["enabled"], ev["listen"], ev["port_moved"] = st.Result, st.Enabled, st.Listen, st.PortMoved
	}
	d, _ := abi.ExportDiagnostics()
	var doc struct {
		Proxy json.RawMessage `json:"proxy_mode"`
	}
	_ = json.Unmarshal([]byte(d), &doc)
	ev["diag_proxy_mode"] = rawJSON(string(doc.Proxy))
	return ev
}
