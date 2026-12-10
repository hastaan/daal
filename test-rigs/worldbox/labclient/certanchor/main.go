//go:build singbox && cgo && linux

// Command wb-certanchor is the CERT-ANCHOR probe (wave 3 design note
// 3.4 and 7.1): which certificates does naive's real client, Chromium's
// network stack through Cronet, accept from a relay when the phone holds
// an older certificate of the same relay as its only trusted root?
//
// A phone keeps, for naive, the certificate its file was made with, as
// a trusted root (tls.certificate of the naive outbound, handed to
// Cronet as its root store: sing-box protocol/naive/outbound.go,
// cronet-go SetTrustedRootCertificates). The relay later serves a
// renewed certificate on the same key. The questions:
//
//   - does Cronet still accept the held certificate once its own date
//     has passed (the probe; outcome A if yes, B if no)?
//   - does it accept a renewal that equals the held one in subject, key
//     and names (an exact re-date), or must the renewal differ (3A's
//     extra name)?
//   - does a long-lived anchor with a 90-day leaf under it work (the
//     shape of outcome B)?
//
// Each case runs in its own process (this binary again, with --case),
// so no verifier cache is shared. The server is sing-box's own naive
// inbound (the relay's), the client is cronet-go's NaiveClient with the
// options sing-box's naive outbound passes (the phone's). Certificates
// are made the way the relay makes them: the first one by the openssl
// line of v2.yaml.tmpl, renewals by the rule of
// cmd/daal-relay-mgmt/certrenew.go (renewedCertTemplate), copied here
// because that package is a program.
//
// The keys are throwaway, made in a scratch folder per run.
//
// Output: one JSON line per case on stdout, and the exit status 0 when
// every control behaved (case 0 and the renewal with a valid root
// connect; the unrelated and expired-leaf controls fail). The probe's
// own answer is data, not a pass or fail.
package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	mDNS "github.com/miekg/dns"
	cronet "github.com/sagernet/cronet-go"
	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/include"
	boxoption "github.com/sagernet/sing-box/option"
	singjson "github.com/sagernet/sing/common/json"
	M "github.com/sagernet/sing/common/metadata"
)

const site = "quietharbor.net"

// A case: what the phone holds, what the relay serves, what the control
// cases must do. expect is "" for the probe cases (recorded, not judged).
type tcase struct {
	ID     string `json:"id"`
	Held   string `json:"held"`
	Served string `json:"served"`
	What   string `json:"what"`
	Expect string `json:"expect,omitempty"` // "connect", "refuse" or "" (the probe)
}

var cases = []tcase{
	{"0-baseline", "root", "root", "the phone holds the first-boot certificate and the relay still serves it", "connect"},
	{"1-renewed", "root", "renewed", "the relay serves a renewal as the 1.7.0 daemon makes it (same key and subject, one more name); the held root is still valid", "connect"},
	{"1x-redate", "root", "redate", "the relay serves an exact re-date of the held root (same key, subject and names, new dates); the held root is still valid", ""},
	{"2-probe", "root-expired", "renewed", "THE PROBE: the held root's own date has passed; the relay serves a valid renewal (one more name)", ""},
	{"2x-probe-redate", "root-expired", "redate", "the held root's date has passed; the relay serves an exact re-date", ""},
	{"3-unrelated", "unrelated-expired", "renewed", "control: the phone holds an unrelated expired certificate (another key)", "refuse"},
	{"4-served-expired", "root-expired", "root-expired", "control: the relay serves the expired certificate itself (naive checks the served dates)", "refuse"},
	{"5-anchor", "anchor", "anchor-leaf", "outcome B's shape: a 3650-day anchor without names (CA) and a 90-day leaf under it", ""},
	{"5x-anchor-expired-leaf", "anchor", "anchor-leaf-expired", "control: the leaf under the anchor has expired", "refuse"},
}

type result struct {
	tcase
	Connected bool   `json:"connected"`
	Error     string `json:"error,omitempty"`
	Verdict   string `json:"verdict"` // ok, RED, or recorded
}

func main() {
	caseID := flag.String("case", "", "run one case (internal)")
	dir := flag.String("dir", "", "scratch folder for the certificates and keys (made if missing)")
	flag.Parse()
	if *dir == "" {
		fmt.Fprintln(os.Stderr, "wb-certanchor: --dir is required")
		os.Exit(2)
	}
	if *caseID != "" {
		os.Exit(runCase(*dir, *caseID))
	}
	if err := makeCerts(*dir); err != nil {
		fmt.Fprintln(os.Stderr, "wb-certanchor: certificates:", err)
		os.Exit(2)
	}
	self, _ := os.Executable()
	bad := 0
	for _, c := range cases {
		var out, errb bytes.Buffer
		cmd := exec.Command(self, "--dir", *dir, "--case", c.ID)
		cmd.Stdout, cmd.Stderr = &out, &errb
		_ = cmd.Run()
		r := result{tcase: c}
		var got struct {
			Connected bool   `json:"connected"`
			Error     string `json:"error"`
		}
		if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &got); err != nil {
			r.Error = "the case did not report: " + strings.TrimSpace(errb.String())
		} else {
			r.Connected, r.Error = got.Connected, got.Error
		}
		switch {
		case c.Expect == "connect" && r.Connected, c.Expect == "refuse" && !r.Connected && !strings.HasPrefix(r.Error, "the case did not report"):
			r.Verdict = "ok"
		case c.Expect == "":
			r.Verdict = "recorded"
			if strings.HasPrefix(r.Error, "the case did not report") {
				r.Verdict, bad = "RED", bad+1
			}
		default:
			r.Verdict, bad = "RED", bad+1
		}
		j, _ := json.Marshal(r)
		fmt.Println(string(j))
	}
	if bad > 0 {
		os.Exit(1)
	}
}

// ---- certificates -----------------------------------------------------

// makeCerts writes, into dir: key.pem (the relay's data-plane key),
// root.pem (the first-boot certificate, by the template's openssl line),
// root-expired.pem, renewed.pem, redate.pem, anchor.pem, anchor-leaf.pem,
// anchor-leaf-expired.pem, unrelated-expired.pem (and its key).
func makeCerts(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	p := func(n string) string { return filepath.Join(dir, n) }
	// The first-boot lines of v2.yaml.tmpl (site-name branch, design note
	// 4.1): a P-256 key, then one self-signed certificate.
	run := func(args ...string) error {
		out, err := exec.Command("openssl", args...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("openssl %s: %v: %s", args[0], err, out)
		}
		return nil
	}
	if err := run("ecparam", "-name", "prime256v1", "-genkey", "-noout", "-out", p("key.pem")); err != nil {
		return err
	}
	if err := run("req", "-x509", "-key", p("key.pem"), "-out", p("root.pem"), "-days", "90",
		"-subj", "/CN="+site, "-addext", "subjectAltName=DNS:"+site); err != nil {
		return err
	}
	key, err := readKey(p("key.pem"))
	if err != nil {
		return err
	}
	root, err := readCert(p("root.pem"))
	if err != nil {
		return err
	}
	now := time.Now()
	sign := func(tmpl, parent *x509.Certificate, signer *ecdsa.PrivateKey, pub any, name string) error {
		der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, pub, signer)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		return os.WriteFile(p(name), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)
	}
	// renewed: certrenew.go renewedCertTemplate with root as both base
	// and root: the same names plus "www.<first>", new dates and serial.
	ren := renewedTemplate(root, now, 90*24*time.Hour, true)
	if err := sign(ren, ren, key, key.Public(), "renewed.pem"); err != nil {
		return err
	}
	// redate: the same, without the extra name.
	rd := renewedTemplate(root, now, 90*24*time.Hour, false)
	if err := sign(rd, rd, key, key.Public(), "redate.pem"); err != nil {
		return err
	}
	// root-expired: the first-boot certificate as it is once its 90 days
	// have passed: every byte of the template the same, the dates moved
	// back by 120 days. Made from the parsed root, so its extensions are
	// openssl's.
	exp := cloneTemplate(root)
	exp.NotBefore, exp.NotAfter = root.NotBefore.Add(-120*24*time.Hour), root.NotAfter.Add(-120*24*time.Hour)
	if err := sign(exp, exp, key, key.Public(), "root-expired.pem"); err != nil {
		return err
	}
	// The anchor shape (design note 4.2 as corrected by 3A's hand-off: no
	// subjectAltName on the anchor), on the same key, and a leaf under it.
	if err := run("req", "-x509", "-key", p("key.pem"), "-out", p("anchor.pem"), "-days", "3650",
		"-subj", "/CN="+site, "-addext", "basicConstraints=critical,CA:TRUE",
		"-addext", "keyUsage=critical,keyCertSign,digitalSignature"); err != nil {
		return err
	}
	anchor, err := readCert(p("anchor.pem"))
	if err != nil {
		return err
	}
	leaf := &x509.Certificate{
		SerialNumber:          serial(),
		Subject:               pkix.Name{CommonName: site},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(90 * 24 * time.Hour),
		DNSNames:              []string{site},
		BasicConstraintsValid: true,
		IsCA:                  false,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		AuthorityKeyId:        anchor.SubjectKeyId,
	}
	if err := sign(leaf, anchor, key, key.Public(), "anchor-leaf.pem"); err != nil {
		return err
	}
	leafExp := *leaf
	leafExp.SerialNumber = serial()
	leafExp.NotBefore, leafExp.NotAfter = now.Add(-100*24*time.Hour), now.Add(-10*24*time.Hour)
	if err := sign(&leafExp, anchor, key, key.Public(), "anchor-leaf-expired.pem"); err != nil {
		return err
	}
	// An unrelated relay's certificate (another key), expired.
	if err := run("ecparam", "-name", "prime256v1", "-genkey", "-noout", "-out", p("unrelated-key.pem")); err != nil {
		return err
	}
	ukey, err := readKey(p("unrelated-key.pem"))
	if err != nil {
		return err
	}
	un := cloneTemplate(root)
	un.SerialNumber = serial()
	un.SubjectKeyId, un.AuthorityKeyId = nil, nil
	un.NotBefore, un.NotAfter = now.Add(-200*24*time.Hour), now.Add(-110*24*time.Hour)
	return sign(un, un, ukey, ukey.Public(), "unrelated-expired.pem")
}

// renewedTemplate follows cmd/daal-relay-mgmt/certrenew.go
// renewedCertTemplate (base = root = the held certificate).
func renewedTemplate(root *x509.Certificate, now time.Time, validity time.Duration, extraName bool) *x509.Certificate {
	t := &x509.Certificate{
		SerialNumber:          serial(),
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(validity),
		DNSNames:              append([]string(nil), root.DNSNames...),
		IPAddresses:           append([]net.IP(nil), root.IPAddresses...),
		BasicConstraintsValid: root.BasicConstraintsValid,
		IsCA:                  root.IsCA,
		KeyUsage:              root.KeyUsage,
		ExtKeyUsage:           append([]x509.ExtKeyUsage(nil), root.ExtKeyUsage...),
		SubjectKeyId:          root.SubjectKeyId,
		AuthorityKeyId:        root.SubjectKeyId,
		RawSubject:            root.RawSubject,
	}
	if extraName {
		t.DNSNames = append(t.DNSNames, "www."+root.DNSNames[0])
	}
	return t
}

func cloneTemplate(c *x509.Certificate) *x509.Certificate {
	return &x509.Certificate{
		SerialNumber:          serial(),
		RawSubject:            c.RawSubject,
		NotBefore:             c.NotBefore,
		NotAfter:              c.NotAfter,
		DNSNames:              append([]string(nil), c.DNSNames...),
		IPAddresses:           append([]net.IP(nil), c.IPAddresses...),
		BasicConstraintsValid: c.BasicConstraintsValid,
		IsCA:                  c.IsCA,
		KeyUsage:              c.KeyUsage,
		ExtKeyUsage:           append([]x509.ExtKeyUsage(nil), c.ExtKeyUsage...),
		SubjectKeyId:          c.SubjectKeyId,
		AuthorityKeyId:        c.AuthorityKeyId,
	}
}

func serial() *big.Int {
	n, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	return n.Add(n, big.NewInt(1))
}

func readCert(path string) (*x509.Certificate, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	blk, _ := pem.Decode(b)
	if blk == nil {
		return nil, errors.New(path + ": no PEM")
	}
	return x509.ParseCertificate(blk.Bytes)
}

// readKey reads the "EC PRIVATE KEY" openssl ecparam -genkey writes.
func readKey(path string) (*ecdsa.PrivateKey, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	for {
		var blk *pem.Block
		blk, b = pem.Decode(b)
		if blk == nil {
			return nil, errors.New(path + ": no EC key")
		}
		if blk.Type == "EC PRIVATE KEY" {
			return x509.ParseECPrivateKey(blk.Bytes)
		}
	}
}

// ---- one case ---------------------------------------------------------

func runCase(dir, id string) int {
	var c *tcase
	for i := range cases {
		if cases[i].ID == id {
			c = &cases[i]
		}
	}
	report := func(ok bool, err error) int {
		out := map[string]any{"connected": ok}
		if err != nil {
			out["error"] = err.Error()
		}
		j, _ := json.Marshal(out)
		fmt.Println(string(j))
		return 0
	}
	if c == nil {
		return report(false, errors.New("unknown case"))
	}
	p := func(n string) string { return filepath.Join(dir, n) }
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// The destination: a TCP echo on loopback.
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return report(false, err)
	}
	go func() {
		for {
			cn, err := echo.Accept()
			if err != nil {
				return
			}
			go func() { defer cn.Close(); _, _ = io.Copy(cn, cn) }()
		}
	}()

	// The relay: sing-box's naive inbound serving c.Served.
	port, err := freePort()
	if err != nil {
		return report(false, err)
	}
	cfg := fmt.Sprintf(`{"log":{"level":"fatal"},
 "inbounds":[{"type":"naive","tag":"naive-in","listen":"127.0.0.1","listen_port":%d,
   "users":[{"username":"u1","password":"p1"}],
   "tls":{"enabled":true,"server_name":%q,"certificate_path":%q,"key_path":%q}}],
 "outbounds":[{"type":"direct","tag":"direct"}]}`, port, site, p(c.Served+".pem"), p("key.pem"))
	bctx := include.Context(ctx)
	opts, err := singjson.UnmarshalExtendedContext[boxoption.Options](bctx, []byte(cfg))
	if err != nil {
		return report(false, fmt.Errorf("server options: %w", err))
	}
	srv, err := box.New(box.Options{Context: bctx, Options: opts})
	if err != nil {
		return report(false, fmt.Errorf("server: %w", err))
	}
	if err := srv.Start(); err != nil {
		return report(false, fmt.Errorf("server start: %w", err))
	}
	defer srv.Close()

	// The phone: the options sing-box's naive outbound hands cronet-go,
	// with the held certificate as the only trusted root and the site name
	// as the verification name (bundle NaiveVerificationName: no IP SAN,
	// so the first DNS name).
	held, err := os.ReadFile(p(c.Held + ".pem"))
	if err != nil {
		return report(false, err)
	}
	cl, err := cronet.NewNaiveClient(cronet.NaiveClientOptions{
		Context:                 ctx,
		ServerAddress:           M.ParseSocksaddrHostPort("127.0.0.1", uint16(port)),
		ServerName:              site,
		Username:                "u1",
		Password:                "p1",
		TrustedRootCertificates: string(held),
		DNSResolver: func(_ context.Context, req *mDNS.Msg) *mDNS.Msg {
			r := new(mDNS.Msg)
			r.SetRcode(req, mDNS.RcodeServerFailure)
			return r
		},
	})
	if err != nil {
		return report(false, fmt.Errorf("client: %w", err))
	}
	if err := cl.Start(); err != nil {
		return report(false, fmt.Errorf("client start: %w", err))
	}
	defer cl.Close()
	conn, err := cl.DialContext(ctx, "tcp", M.ParseSocksaddr(echo.Addr().String()))
	if err != nil {
		return report(false, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	msg := []byte("cert-anchor " + id)
	if _, err := conn.Write(msg); err != nil {
		return report(false, fmt.Errorf("write: %w", err))
	}
	buf := make([]byte, len(msg))
	if _, err := io.ReadFull(conn, buf); err != nil {
		return report(false, fmt.Errorf("read: %w", err))
	}
	if !bytes.Equal(buf, msg) {
		return report(false, errors.New("the echo came back different"))
	}
	return report(true, nil)
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}
