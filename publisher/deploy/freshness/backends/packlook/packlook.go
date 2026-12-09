// Package packlook asks a download address what file it holds, the way a
// phone would ask (pack-seen design, D-P1).
//
// A relay whose refresh address is on R2 or GitHub Pages publishes a
// document that only NAMES the download address. The publisher puts the
// signed pack there by hand. Look fetches that address once and answers the
// SHA-256 and size of what it found, or one plain word. The wizard compares
// the hash with the pack it signed. Only then can such an address count as
// bringing the pack to the phone.
//
// Look is never looser than a phone. It sends the phone's own request bytes
// (phonefetch.go), follows no redirect, counts only a 200, reads at most the
// phone's pack cap, and gives up sooner than a phone does. A file Look calls
// seen is a file a phone on the same path could get.
//
// Nothing here logs or returns the address. The later upload of the signed
// pack (backlog W3-9) calls Look after its PUT.
package packlook

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// MaxPack is the phone's cap on a pack body: maxFreshnessBundleBytes in
// core/refresh/relaypack_refresh.go. A bigger file is one no phone takes.
// TestLookCapIsThePhones reads that file and fails when the two differ.
const MaxPack = 8 << 20

// headroom is what the read allows past MaxPack for the status line, the
// headers and chunk framing. The phone reads up to 33 MiB; this is stricter.
const headroom = 64 << 10

// DefaultTimeout bounds the whole look: dial, handshake, write and read.
// A phone allows 25 s. A move's result and a give-back wait on this, so it
// is shorter. Shorter only makes the look say "network" more often, which
// changes nothing that is stored.
const DefaultTimeout = 10 * time.Second

// The reason words. They are the whole vocabulary the wizard reads.
const (
	ReasonBadAddress  = "bad_address"
	ReasonNotFound    = "not_found"
	ReasonRedirect    = "redirect"
	ReasonWrongAnswer = "wrong_answer"
	ReasonTooBig      = "too_big"
	ReasonNetwork     = "network"
)

// Result is what one look found. OK is true only when the phone's own
// response reader returned a body. Then SHA256 and Size describe it.
// Otherwise Reason holds one word.
type Result struct {
	OK     bool   `json:"ok"`
	SHA256 string `json:"sha256,omitempty"`
	Size   int64  `json:"size,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// Net holds test seams only. The zero value looks at the real network with
// the system roots and the defaults above.
type Net struct {
	RootCAs *x509.CertPool
	Dial    func(ctx context.Context, network, address string) (net.Conn, error)
	Timeout time.Duration
	Max     int
}

// Usable says whether a phone can fetch this address at all. The same rule
// lives in the wizard (freshness::pack_address_usable) and both test suites
// read one table of cases (testdata/addresses.json).
//
// It is stricter than the phone's splitHTTPSURL on purpose. The phone sends
// every byte after the host as it is, so a space, a control byte or a byte
// above 0x7E would make a request line a host may read differently from
// this look. A '#' would be sent to the host, where a browser would not send
// it. A bad '%' escape fails url.Parse, which the phone runs on the
// document's pack address before it fetches.
func Usable(address string) bool {
	const scheme = "https://"
	if !strings.HasPrefix(address, scheme) {
		return false
	}
	for i := 0; i < len(address); i++ {
		c := address[i]
		if c < 0x21 || c > 0x7E || c == '#' {
			return false
		}
		if c == '%' {
			if i+2 >= len(address) || !isHex(address[i+1]) || !isHex(address[i+2]) {
				return false
			}
		}
	}
	rest := address[len(scheme):]
	hostPart := rest
	if slash := strings.IndexByte(rest, '/'); slash >= 0 {
		hostPart = rest[:slash]
	}
	name := hostPart
	if colon := strings.IndexByte(hostPart, ':'); colon >= 0 {
		name = hostPart[:colon]
		port := hostPart[colon+1:]
		if port == "" || len(port) > 5 {
			return false
		}
		for i := 0; i < len(port); i++ {
			if port[i] < '0' || port[i] > '9' {
				return false
			}
		}
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return false
		}
	}
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '-'
		if !ok {
			return false
		}
	}
	if _, err := url.Parse(address); err != nil {
		return false
	}
	// A host only this device's own network reaches (review H-2). A look
	// there could see a file no phone in Iran can fetch, and a seen file
	// lets an old address be given back. A phone could not use it either.
	if isLocalName(name) {
		return false
	}
	// One trailing dot is the same name in DNS (review ADDR-NUMERIC-FORMS):
	// 127.0.0.1. is a loopback literal too. An empty label is no name.
	bare := strings.TrimSuffix(name, ".")
	labels := strings.Split(bare, ".")
	for _, l := range labels {
		if l == "" {
			return false
		}
	}
	// A name whose last label is a number is an IPv4 address to a system
	// resolver and to a browser, in forms like 127.1, 2130706433,
	// 0x7f.0.0.1 or 010.0.0.1. Only a plain dotted quad is checked here,
	// so every other numeric form is refused: a look there answers
	// "network" forever and the card would wait on a step that cannot work.
	if endsInNumber(labels[len(labels)-1]) {
		ip := net.ParseIP(bare)
		if ip == nil || ip.To4() == nil || strings.Count(bare, ".") != 3 {
			return false
		}
	}
	if ip := net.ParseIP(bare); ip != nil && isLocalIP(ip) {
		return false
	}
	return true
}

// endsInNumber says whether a last label reads as a number, as the URL
// standard's "ends in a number" rule does: all digits, or starting with
// 0x (any 0x label is refused, hex digits or not).
func endsInNumber(label string) bool {
	if len(label) >= 2 && label[0] == '0' && (label[1] == 'x' || label[1] == 'X') {
		return true
	}
	for i := 0; i < len(label); i++ {
		if label[i] < '0' || label[i] > '9' {
			return false
		}
	}
	return label != ""
}

// isLocalName says whether a host name always means this device.
func isLocalName(name string) bool {
	n := strings.ToLower(strings.TrimSuffix(name, "."))
	return n == "localhost" || strings.HasSuffix(n, ".localhost")
}

// isLocalIP says whether an address is one only a local network reaches:
// loopback, private, link-local, unspecified, or shared address space
// 100.64.0.0/10 (review RR2-3: carrier NAT and Tailscale tailnets, whose
// hosts get public certificates). The wizard's
// freshness::pack_address_usable refuses the same IPv4 literals.
//
// The IPv6 forms of an IPv4 address follow the IPv4 rule. net.IP keeps
// an IPv4-mapped address (::ffff:0:0/96) as its IPv4 form, so To4 covers
// it. A NAT64 address (64:ff9b::/96, RFC 6052) carries an IPv4 address in
// its last four bytes, and a translator on this network may reach a
// local one there.
func isLocalIP(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		return ip4[0] == 100 && ip4[1]&0xc0 == 64
	}
	if ip16 := ip.To16(); ip16 != nil && bytes.Equal(ip16[:12], nat64Prefix) {
		return isLocalIP(net.IPv4(ip16[12], ip16[13], ip16[14], ip16[15]))
	}
	return false
}

// nat64Prefix is the well-known NAT64 prefix 64:ff9b::/96.
var nat64Prefix = []byte{0, 0x64, 0xff, 0x9b, 0, 0, 0, 0, 0, 0, 0, 0}

// refuseLocal is the default dialer's Control. It runs after the name was
// resolved, so a public-looking name that resolves to a local address here
// (split-horizon DNS, a hosts file) is refused too. The refusal answers as
// "network": it says nothing about the file a phone would get.
func refuseLocal(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return errLocal
	}
	ip := net.ParseIP(host)
	if ip == nil || isLocalIP(ip) {
		return errLocal
	}
	return nil
}

type localError struct{}

func (localError) Error() string { return "refused a local address" }

var errLocal error = localError{}

func isHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

// Look fetches address once and says what it found. It never returns an
// error: every failure is one of the reason words. No error text is kept,
// because Go's network errors can carry the host name.
func (n Net) Look(ctx context.Context, address string) Result {
	if !Usable(address) {
		return Result{Reason: ReasonBadAddress}
	}
	host, port, path, err := splitHTTPSURL(address)
	if err != nil {
		return Result{Reason: ReasonBadAddress}
	}
	timeout := n.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	max := n.Max
	if max <= 0 {
		max = MaxPack
	}
	// One deadline for everything, so a slow host or one that never closes
	// ends inside the bound.
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	deadline, _ := ctx.Deadline()

	raw, err := n.dialer()(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return Result{Reason: ReasonNetwork}
	}
	defer raw.Close()
	_ = raw.SetDeadline(deadline)

	conn := tls.Client(raw, &tls.Config{
		ServerName: host,
		MinVersion: tls.VersionTLS12,
		RootCAs:    n.RootCAs,
	})
	defer conn.Close()
	_ = conn.SetDeadline(deadline)
	if err := conn.HandshakeContext(ctx); err != nil {
		return Result{Reason: ReasonNetwork}
	}
	if _, err := conn.Write([]byte(buildRequest(path, host, port))); err != nil {
		return Result{Reason: ReasonNetwork}
	}

	limit := max + headroom
	got, readErr := io.ReadAll(io.LimitReader(conn, int64(limit)+1))
	// crypto/tls reads a close at a record boundary as a clean end, as
	// the phone's io.ReadAll does. A stream cut inside a record, a reset
	// or the deadline is an error for both.
	ended := readErr == nil
	return judge(got, ended, limit, max)
}

// dialer is the test seam, or the real dialer, which refuses a local
// address after the name is resolved (refuseLocal).
func (n Net) dialer() func(ctx context.Context, network, address string) (net.Conn, error) {
	if n.Dial != nil {
		return n.Dial
	}
	d := &net.Dialer{Control: refuseLocal}
	return d.DialContext
}

// judge reads one raw answer. ended is false when the read stopped on the
// deadline or a reset before the host closed.
func judge(got []byte, ended bool, limit, max int) Result {
	status, ok := statusOf(got)
	if !ok {
		if len(got) > limit {
			return Result{Reason: ReasonTooBig}
		}
		// No status line yet: nothing was said about the file.
		if !ended || !strings.Contains(string(got), "\r\n") {
			return Result{Reason: ReasonNetwork}
		}
		return Result{Reason: ReasonWrongAnswer}
	}
	switch {
	case status == 200:
	case status == 404 || status == 410:
		return Result{Reason: ReasonNotFound}
	case status == 300 || status == 301 || status == 302 || status == 303 || status == 307 || status == 308:
		// Only a status that names another place is a redirect (review
		// H-4). A 304 to a request with no condition is a broken host or
		// middlebox: it falls to wrong_answer below.
		return Result{Reason: ReasonRedirect}
	case status == 408 || status == 425 || status == 429 || (status >= 500 && status <= 599):
		return Result{Reason: ReasonNetwork}
	default:
		// 401, 403, a 1xx first (the phone reads the first header block
		// and sees no 200), anything else a phone does not take.
		return Result{Reason: ReasonWrongAnswer}
	}
	if len(got) > limit {
		return Result{Reason: ReasonTooBig}
	}
	if !ended {
		// The host did not finish in time. A phone reading to the end
		// would fail too, but that says nothing about the file.
		return Result{Reason: ReasonNetwork}
	}
	body, err := splitHTTPResponse(got)
	if err != nil {
		return Result{Reason: ReasonNetwork}
	}
	idx := strings.Index(string(got), "\r\n\r\n")
	header := string(got[:idx])
	if !isChunked(header) {
		// The phone takes a body shorter than its Content-Length as it
		// is. That is a cut stream, not the file, so it is no answer.
		if n, has := contentLength(header); has && n > len(got)-idx-4 {
			return Result{Reason: ReasonNetwork}
		}
	}
	if len(body) > max {
		return Result{Reason: ReasonTooBig}
	}
	sum := sha256.Sum256(body)
	return Result{OK: true, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(body))}
}

// statusOf reads the status code the way the phone's splitHTTPResponse
// reads its status line. ok is false when the first line is not complete
// or not a status line the phone accepts; the code is then unknown.
func statusOf(got []byte) (int, bool) {
	s := string(got)
	end := strings.Index(s, "\r\n")
	if end < 0 {
		return 0, false
	}
	parts := strings.SplitN(s[:end], " ", 3)
	if len(parts) < 3 || !strings.HasPrefix(parts[0], "HTTP/1.") {
		return 0, false
	}
	code, err := strconv.Atoi(parts[1])
	if err != nil || len(parts[1]) != 3 {
		return 0, false
	}
	return code, true
}
