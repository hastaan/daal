package bootstrap

// forged.go: a DNS answer no public host can have is treated as no answer.
//
// Iran's filter answers a blocked name itself, in transit, whichever
// resolver was asked, and the answer is a private address (10.10.34.34 to
// 10.10.34.36). Dialling it is refused, or reaches the filter's own page,
// and looks like a host that is down. Every host the direct dialer is
// given a NAME for is a public one, so such an answer is a lookup that
// failed: nothing is sent to it, the dial moves on to the name's next
// address, and with none left the error is a *net.DNSError, which is what
// makes the Google front use its shipped address (dialFront).
//
// An address written as a literal is not checked: nobody forged it.

import (
	"context"
	"net"
	"net/netip"
	"syscall"
)

// nat64 is the well-known prefix a phone on an IPv6-only network reaches
// IPv4 hosts through (RFC 6052); the last four bytes are the host's.
var nat64 = netip.MustParsePrefix("64:ff9b::/96")

// fakeIP6 (fc00::/7) and 198.18.0.0/15 are what another VPN or proxy on
// the device hands out for every name when it resolves names itself; the
// connection works, so they are not taken for a forgery.
var fakeIP6 = netip.MustParsePrefix("fc00::/7")

var globalIP6 = netip.MustParsePrefix("2000::/3")

// forgedAnswer reports whether a resolver's answer for a public name is
// an address no public host can have.
func forgedAnswer(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	if nat64.Contains(a) {
		b := a.As16()
		a = netip.AddrFrom4([4]byte(b[12:]))
	}
	if a.Is4() {
		return !a.IsGlobalUnicast() || a.IsPrivate() || a.As4()[0] == 0
	}
	return !globalIP6.Contains(a) && !fakeIP6.Contains(a)
}

// refuseForged is a net.Dialer ControlContext for a dial of name: it runs
// for each address just before the connect, and stops the forged ones.
func refuseForged(name string) func(context.Context, string, string, syscall.RawConn) error {
	return func(_ context.Context, _, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil || !forgedAnswer(ap.Addr()) {
			return nil
		}
		return &net.DNSError{Err: "the answer is not a public address", Name: name}
	}
}
