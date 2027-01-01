package edgepick

// echretry.go — the CDN's own answer to an out-of-date Encrypted Client
// Hello key. The configuration a pack signs is the key the CDN published
// when the pack was made; the CDN changes that key on its own schedule,
// and a hello made with an old one is refused. The refusal carries the
// keys in use now (RFC 9849 "retry_configs"), proven by a certificate
// for the configuration's public name. ECHRetry asks for them.

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"time"
)

var (
	// ErrECHCurrent: the edge accepted the configuration it was shown;
	// the key is not what stopped the route.
	ErrECHCurrent = errors.New("edgepick: the edge accepts this ECH configuration")
	// ErrNoRetry: the edge refused the configuration and offered no
	// usable one in its place.
	ErrNoRetry = errors.New("edgepick: the edge offered no usable ECH configuration")
)

// maxECHList bounds what an edge may hand back.
const maxECHList = 4096

// ECHRetry asks an edge which ECH configuration it uses now.
type ECHRetry struct {
	// Dial: as Exchange.Dial.
	Dial func(ctx context.Context, to netip.AddrPort) (net.Conn, error)
	// ServerName is the route's real name. It travels only inside the
	// encrypted hello.
	ServerName string
	// Roots verify the certificate the edge shows for the public name:
	// the roots the route's own outbound installs. Required: an answer
	// verified by anything else could come from whoever is in between,
	// and the next hello would then show them the name.
	Roots *x509.CertPool
}

// Fetch makes one TLS handshake with config (an ECHConfigList) and
// returns the list the edge offers instead. The offered list must be
// well formed and keep the public names of the one it replaces, so
// nothing new is ever shown on the wire.
func (e ECHRetry) Fetch(ctx context.Context, to netip.AddrPort, config []byte) ([]byte, error) {
	if e.Dial == nil || e.Roots == nil || e.ServerName == "" {
		return nil, errors.New("edgepick: ECH retry needs a dialer, a name and roots")
	}
	names, err := echPublicNames(config)
	if err != nil {
		return nil, err
	}
	raw, err := e.Dial(ctx, to)
	if err != nil {
		return nil, fmt.Errorf("edgepick: connect: %w", err)
	}
	defer raw.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = raw.SetDeadline(dl)
	}
	stop := context.AfterFunc(ctx, func() { _ = raw.SetDeadline(time.Unix(1, 0)) })
	defer stop()
	// crypto/tls verifies a refusal's certificate for the public name
	// against RootCAs before it returns ECHRejectionError.
	err = tls.Client(raw, &tls.Config{
		ServerName:                     e.ServerName,
		RootCAs:                        e.Roots,
		NextProtos:                     []string{"http/1.1"},
		MinVersion:                     tls.VersionTLS13,
		EncryptedClientHelloConfigList: config,
	}).HandshakeContext(ctx)
	if err == nil {
		return nil, ErrECHCurrent
	}
	var rej *tls.ECHRejectionError
	if !errors.As(err, &rej) {
		return nil, fmt.Errorf("edgepick: handshake: %w", err)
	}
	got := rej.RetryConfigList
	if len(got) == 0 || len(got) > maxECHList || bytes.Equal(got, config) {
		return nil, ErrNoRetry
	}
	offered, err := echPublicNames(got)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNoRetry, err)
	}
	for n := range offered {
		if !names[n] {
			return nil, fmt.Errorf("%w: another public name", ErrNoRetry)
		}
	}
	return append([]byte(nil), got...), nil
}

// echPublicNames is the set of public names in an ECHConfigList
// (configs of a version this client does not speak are skipped).
func echPublicNames(list []byte) (map[string]bool, error) {
	bad := errors.New("edgepick: malformed ECH configuration list")
	u16 := func(b []byte) (int, []byte, bool) {
		if len(b) < 2 {
			return 0, nil, false
		}
		return int(binary.BigEndian.Uint16(b)), b[2:], true
	}
	// vec cuts one 2-byte-length vector.
	vec := func(b []byte) (v, rest []byte, ok bool) {
		n, b, ok := u16(b)
		if !ok || len(b) < n {
			return nil, nil, false
		}
		return b[:n], b[n:], true
	}
	rest, tail, ok := vec(list)
	if !ok || len(tail) != 0 {
		return nil, bad
	}
	out := map[string]bool{}
	for len(rest) > 0 {
		ver, r, ok := u16(rest)
		if !ok {
			return nil, bad
		}
		body, r, ok := vec(r)
		if !ok {
			return nil, bad
		}
		rest = r
		if ver != 0xfe0d {
			continue
		}
		if len(body) < 3 { // config_id, kem_id
			return nil, bad
		}
		b := body[3:]
		if _, b, ok = vec(b); !ok { // public_key
			return nil, bad
		}
		if _, b, ok = vec(b); !ok { // cipher_suites
			return nil, bad
		}
		if len(b) < 2 || len(b) < 2+int(b[1]) || b[1] == 0 { // maximum_name_length, public_name
			return nil, bad
		}
		out[string(b[2:2+int(b[1])])] = true
	}
	if len(out) == 0 {
		return nil, bad
	}
	return out, nil
}
