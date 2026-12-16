//go:build singbox && daal_proxy

package desync

import (
	"github.com/sagernet/sing-box/adapter/inbound"
	"github.com/sagernet/sing-box/protocol/mixed"
)

// registerProxyInbound adds sing-box's `mixed` inbound (HTTP CONNECT,
// HTTP absolute-form and SOCKS4/5 on one port): the desktop's loopback
// proxy (core/engine proxymode.go).
//
// A tag, `daal_proxy`, and not every singbox build: measured on
// 2026-12-16, registering it grows the Android arm64 engine by 218 KB
// (35,398,704 → 35,622,320 bytes, stripped, packed relocs), over the
// 150 KB the spec allowed for "no tag" (specs/desktop-proxy-mode-v1.md
// §1.1). Android never runs proxy mode, so it does not carry the code.
// tools/build-engine-desktop.sh and the rig's ENGINE_TAGS set it.
func registerProxyInbound(in *inbound.Registry) { mixed.RegisterInbound(in) }
