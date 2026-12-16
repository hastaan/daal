//go:build singbox && !daal_proxy

package desync

import "github.com/sagernet/sing-box/adapter/inbound"

// registerProxyInbound: not a `daal_proxy` build (Android), so no proxy
// inbound; a config naming `mixed` fails the parse. See
// proxy_inbound_on.go.
func registerProxyInbound(*inbound.Registry) {}
