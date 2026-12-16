//go:build nofieldtest

package engine

// singBoxLogEnvHonoured: a release build never reads DAAL_SINGBOX_LOG.
const singBoxLogEnvHonoured = false

// singBoxLogOff: in a release build sing-box's own log is always off in
// proxy mode. It would write every destination ("open connection to
// <dest>"), and a menu-launched app's stderr is the systemd journal, on
// disk. See proxymode_log_dev.go for the development twin.
func singBoxLogOff() bool { return true }
