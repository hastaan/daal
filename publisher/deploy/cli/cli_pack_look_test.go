package cli

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"

	"daal/publisher/deploy/freshness/backends/packlook"
)

// lookHost serves one fixed answer over TLS on 127.0.0.1 and points the
// verb's seam at it.
func lookHost(t *testing.T, answer string) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "secret-host.example"},
		DNSNames: []string{"secret-host.example"}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}})
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				buf := make([]byte, 4096)
				var got []byte
				for !bytes.Contains(got, []byte("\r\n\r\n")) {
					n, err := c.Read(buf)
					if err != nil {
						return
					}
					got = append(got, buf[:n]...)
				}
				_, _ = c.Write([]byte(answer))
			}(c)
		}
	}()
	old := packLookNet
	packLookNet = packlook.Net{RootCAs: roots, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, ln.Addr().String())
	}}
	t.Cleanup(func() { packLookNet = old; ln.Close() })
}

const lookAddress = "https://secret-host.example/very-private-path.sbp"

func TestPackLookVerb(t *testing.T) {
	lookHost(t, "HTTP/1.1 200 OK\r\nContent-Length: 4\r\n\r\npack")
	var out, errb bytes.Buffer
	if rc := Run([]string{"pack-look", "--url", lookAddress}, &out, &errb); rc != 0 {
		t.Fatalf("rc=%d stderr=%q", rc, errb.String())
	}
	var r packlook.Result
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("pack"))
	if !r.OK || r.SHA256 != hex.EncodeToString(sum[:]) || r.Size != 4 || r.Reason != "" {
		t.Fatalf("got %+v", r)
	}
	if strings.Count(out.String(), "\n") != 1 {
		t.Fatalf("want one line, got %q", out.String())
	}

	lookHost(t, "HTTP/1.1 404 Not Found\r\n\r\n")
	out.Reset()
	if rc := Run([]string{"pack-look", "--url", lookAddress}, &out, &errb); rc != 0 {
		t.Fatalf("rc=%d", rc)
	}
	if strings.TrimSpace(out.String()) != `{"ok":false,"reason":"not_found"}` {
		t.Fatalf("got %q", out.String())
	}
}

func TestPackLookNeverPrintsTheAddress(t *testing.T) {
	answers := []string{
		"HTTP/1.1 200 OK\r\nContent-Length: 4\r\n\r\npack",
		"HTTP/1.1 302 Found\r\nLocation: " + lookAddress + "\r\n\r\n",
		"HTTP/1.1 403 Forbidden\r\n\r\n",
		"",
	}
	for _, a := range answers {
		lookHost(t, a)
		var out, errb bytes.Buffer
		Run([]string{"pack-look", "--url", lookAddress}, &out, &errb)
		all := out.String() + errb.String()
		if strings.Contains(all, "secret-host") || strings.Contains(all, "very-private-path") {
			t.Fatalf("the address leaked: %q", all)
		}
	}
	// A dial error carries the host in Go's error text. It must not leak.
	old := packLookNet
	packLookNet = packlook.Net{Dial: func(ctx context.Context, network, a string) (net.Conn, error) {
		return nil, errors.New("dial tcp: lookup secret-host.example: no such host")
	}}
	defer func() { packLookNet = old }()
	var out, errb bytes.Buffer
	if rc := Run([]string{"pack-look", "--url", lookAddress}, &out, &errb); rc != 0 {
		t.Fatalf("rc=%d", rc)
	}
	if strings.TrimSpace(out.String()) != `{"ok":false,"reason":"network"}` || errb.Len() != 0 {
		t.Fatalf("out=%q err=%q", out.String(), errb.String())
	}
	// A bad address is judged without a dial, and not echoed.
	out.Reset()
	Run([]string{"pack-look", "--url", "https://secret-host.example/a b"}, &out, &errb)
	if strings.TrimSpace(out.String()) != `{"ok":false,"reason":"bad_address"}` || strings.Contains(errb.String(), "secret") {
		t.Fatalf("out=%q err=%q", out.String(), errb.String())
	}
}

func TestPackLookFlagError(t *testing.T) {
	for _, args := range [][]string{
		{"pack-look"},
		{"pack-look", "--url"},
		{"pack-look", "--nope", lookAddress},
		{"pack-look", "--url", lookAddress, "extra"},
	} {
		var out, errb bytes.Buffer
		if rc := Run(args, &out, &errb); rc != 2 {
			t.Fatalf("%v: rc=%d", args, rc)
		}
		if out.Len() != 0 || strings.Contains(errb.String(), "secret-host") {
			t.Fatalf("%v: out=%q err=%q", args, out.String(), errb.String())
		}
	}
}
