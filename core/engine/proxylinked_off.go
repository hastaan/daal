//go:build !(singbox && daal_proxy)

package engine

// HasProxyInbound: see proxylinked_on.go. FALSE here: the stub, or a
// singbox build without `daal_proxy` (Android, iOS).
const HasProxyInbound = false
