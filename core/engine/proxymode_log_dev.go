//go:build !nofieldtest

package engine

import "os"

// singBoxLogEnvHonoured: this build (a development or field-test build)
// reads DAAL_SINGBOX_LOG. A release build (`nofieldtest`) never does.
const singBoxLogEnvHonoured = true

// singBoxLogOff reports whether Start turns sing-box's own log off in
// proxy mode (engine_singbox.go shapeStartConfig). In a development or
// field-test build, DAAL_SINGBOX_LOG=1 in the engine's environment sends
// it to stderr instead, for a developer reading a session by hand. A
// release build has the twin in proxymode_log_release.go: always off, so
// no change to a session's environment can turn browsing logging on.
func singBoxLogOff() bool { return os.Getenv("DAAL_SINGBOX_LOG") != "1" }
