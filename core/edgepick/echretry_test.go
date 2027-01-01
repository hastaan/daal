package edgepick

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"errors"
	"math/big"
	"net"
	"net/netip"
	"testing"
	"time"
)

// echKey makes one ECHConfig for a public name; list wraps configs.
func echKey(t *testing.T, id byte, public string) (config, priv []byte) {
	t.Helper()
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub := k.PublicKey().Bytes()
	var b []byte
	b = append(b, id, 0, 0x20)
	b = binary.BigEndian.AppendUint16(b, uint16(len(pub)))
	b = append(b, pub...)
	b = append(b, 0, 4, 0, 1, 0, 1, 0, byte(len(public)))
	b = append(b, public...)
	b = append(b, 0, 0)
	config = binary.BigEndian.AppendUint16([]byte{0xfe, 0x0d}, uint16(len(b)))
	return append(config, b...), k.Bytes()
}

func echList(config []byte) []byte {
	return append(binary.BigEndian.AppendUint16(nil, uint16(len(config))), config...)
}

// echEdge is a TLS server holding config's key and a certificate for
// names; it returns its address and the pool that trusts it.
func echEdge(t *testing.T, config, priv []byte, names ...string) (netip.AddrPort, *x509.CertPool) {
	t.Helper()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "edge"}, DNSNames: names,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	cfg := &tls.Config{
		Certificates:             []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: k}},
		MinVersion:               tls.VersionTLS13,
		EncryptedClientHelloKeys: []tls.EncryptedClientHelloKey{{Config: config, PrivateKey: priv, SendAsRetry: true}},
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(5 * time.Second))
				_ = tls.Server(c, cfg).Handshake()
			}()
		}
	}()
	return netip.MustParseAddrPort(ln.Addr().String()), pool
}

func TestECHRetry(t *testing.T) {
	const public, inner = "public.example", "w7.example.com"
	old, _ := echKey(t, 1, public)
	now, priv := echKey(t, 2, public)
	moved, movedPriv := echKey(t, 3, "other.example")
	dial := func(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", to.String())
	}
	fetch := func(to netip.AddrPort, roots *x509.CertPool, config []byte) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return ECHRetry{Dial: dial, ServerName: inner, Roots: roots}.Fetch(ctx, to, config)
	}
	edge, roots := echEdge(t, now, priv, public, inner)

	// An old key is answered with the present one.
	got, err := fetch(edge, roots, echList(old))
	if err != nil || !bytes.Equal(got, echList(now)) {
		t.Fatalf("old key: %x %v", got, err)
	}
	// The present key is the edge's own.
	if _, err := fetch(edge, roots, got); !errors.Is(err, ErrECHCurrent) {
		t.Fatalf("present key: %v", err)
	}
	// Someone in between, with a certificate the route does not trust:
	// their key is never taken.
	_, others := echEdge(t, now, priv, public)
	if got, err := fetch(edge, others, echList(old)); err == nil || got != nil {
		t.Fatalf("an unproven answer was taken: %x %v", got, err)
	}
	// Trusted, but not for the public name.
	wrong, wrongRoots := echEdge(t, now, priv, inner)
	if got, err := fetch(wrong, wrongRoots, echList(old)); err == nil || got != nil {
		t.Fatalf("an answer for another name was taken: %x %v", got, err)
	}
	// A key that would show another public name on the wire.
	mv, mvRoots := echEdge(t, moved, movedPriv, public, inner)
	if _, err := fetch(mv, mvRoots, echList(old)); !errors.Is(err, ErrNoRetry) {
		t.Fatalf("another public name: %v", err)
	}
	for _, bad := range [][]byte{nil, {0}, {0, 4, 1, 2, 3, 4}, echList(old)[:20], append(echList(old), 0)} {
		if _, err := fetch(edge, roots, bad); err == nil {
			t.Fatalf("malformed list %x accepted", bad)
		}
	}
}
