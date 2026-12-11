//go:build with_gvisor && !linux

package tun

import "github.com/sagernet/gvisor/pkg/tcpip/stack"

// closeStopFDs: see stack_gvisor_stopfd_linux.go. The stop eventfd is a
// Linux fd endpoint's; nothing to close elsewhere.
func closeStopFDs(stack.LinkEndpoint) {}
