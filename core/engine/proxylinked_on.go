//go:build singbox && daal_proxy

package engine

// HasProxyInbound reports whether this build can run proxy mode: the
// real data plane with the `mixed` inbound registered (core/desync
// proxy_inbound_on.go). TRUE here: the desktop engine
// (tools/build-engine-desktop.sh) and the rig's.
const HasProxyInbound = true
