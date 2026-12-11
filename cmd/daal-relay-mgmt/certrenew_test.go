package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// withSiteName gives the test a /etc/daal/site-name of its own. An empty
// name means "no file". siteNamePath is a package variable, so the old
// value is put back when the test ends.
func withSiteName(t *testing.T, name string) {
	t.Helper()
	prev := siteNamePath
	p := filepath.Join(t.TempDir(), "site-name")
	if name != "" {
		if err := os.WriteFile(p, []byte(name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	siteNamePath = p
	t.Cleanup(func() { siteNamePath = prev })
}

// writeSiteNameCert writes what the relay-v1.7.0 first-boot file leaves
// on a relay with a site name (design note 4.1): a self-signed P-256
// certificate, CA:TRUE as `openssl req -x509` makes it, CN and the one
// DNS name the site name, no address, ending at notAfter. Returns the
// certificate and its key.
func writeSiteNameCert(t *testing.T, srv *server, site string, notAfter time.Time) (*x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	spki, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	ski := sha256.Sum256(spki)
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(11),
		Subject:               pkix.Name{CommonName: site},
		NotBefore:             notAfter.Add(-dataPlaneCertValidity),
		NotAfter:              notAfter,
		DNSNames:              []string{site},
		BasicConstraintsValid: true,
		IsCA:                  true,
		SubjectKeyId:          ski[:20],
		AuthorityKeyId:        ski[:20],
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, _ := x509.MarshalPKCS8PrivateKey(key)
	srv.tlsKeyPath = filepath.Join(filepath.Dir(srv.tlsCertPath), "tls-key.pem")
	if err := os.WriteFile(srv.tlsCertPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(srv.tlsKeyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	c, _ := x509.ParseCertificate(der)
	return c, key
}

// renewServer is a test relay whose anchor and seam paths are in its own
// temporary folder, with a clock the test moves.
func renewServer(t *testing.T) (*server, *time.Time) {
	t.Helper()
	srv, _, _, _ := newTestServer(t)
	dir := filepath.Dir(srv.tlsCertPath)
	srv.tlsAnchorPath = filepath.Join(dir, "tls-anchor.pem")
	srv.tlsRootPath = filepath.Join(dir, "tls-root.pem")
	srv.certRenewSeamPath = filepath.Join(dir, "cert-renew-test.json")
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	srv.now = func() time.Time { return now }
	srv.logf = func(string, ...any) {}
	return srv, &now
}

// CERT-90D. With 31 days left nothing happens; with 30 the certificate is
// renewed: same key, same raw subject, the same names in order plus
// www.<site>, a new serial, 90 days from now. A client holding the first
// certificate as its root accepts the new one, and the first is kept and
// handed out.
func TestRenew_ThirtyDaysLeftRenewsThirtyOneDoesNot(t *testing.T) {
	srv, now := renewServer(t)
	withSiteName(t, "quietmaple.net")
	first, _ := writeSiteNameCert(t, srv, "quietmaple.net", now.Add(31*24*time.Hour))
	reloads := 0
	srv.singboxControl = func(string) error { reloads++; return nil }

	renewed, err := srv.renewDataPlaneCert(*now)
	if err != nil || renewed {
		t.Fatalf("31 days left: renewed=%v err=%v, want no renewal", renewed, err)
	}
	if reloads != 0 {
		t.Fatalf("31 days left: %d reloads, want 0", reloads)
	}
	if got := readCert(t, srv.tlsCertPath); got.SerialNumber.Cmp(first.SerialNumber) != 0 {
		t.Fatal("31 days left: the certificate was rewritten")
	}

	*now = now.Add(24 * time.Hour) // 30 days left
	renewed, err = srv.renewDataPlaneCert(*now)
	if err != nil || !renewed {
		t.Fatalf("30 days left: renewed=%v err=%v, want a renewal", renewed, err)
	}
	if reloads != 1 {
		t.Errorf("one renewal took %d reloads, want exactly 1", reloads)
	}
	got := readCert(t, srv.tlsCertPath)
	if !reflect.DeepEqual(got.RawSubjectPublicKeyInfo, first.RawSubjectPublicKeyInfo) {
		t.Fatal("the renewed certificate has a different key: every pin in the field would die")
	}
	if !reflect.DeepEqual(got.RawSubject, first.RawSubject) || !reflect.DeepEqual(got.RawIssuer, first.RawSubject) {
		t.Error("subject or issuer changed: a naive client holding the first certificate cannot find it as the issuer")
	}
	if !reflect.DeepEqual(got.DNSNames, []string{"quietmaple.net", "www.quietmaple.net"}) || len(got.IPAddresses) != 0 {
		t.Errorf("names = %v %v, want [quietmaple.net www.quietmaple.net] and no address", got.DNSNames, got.IPAddresses)
	}
	firstPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: first.Raw})
	if kept, _ := os.ReadFile(srv.tlsRootPath); string(kept) != string(firstPEM) {
		t.Error("the first certificate was not kept as the root")
	}
	if srv.readTLSCertPEM() != string(firstPEM) {
		t.Error("/users/provision would hand out the renewed certificate, not the root phones already hold")
	}
	// STR-2: exactly 90 days of life, as first boot's openssl -days 90.
	if !got.NotBefore.Equal(now.Add(-time.Hour)) {
		t.Errorf("NotBefore = %s, want an hour ago", got.NotBefore)
	}
	if life := got.NotAfter.Sub(got.NotBefore); life != dataPlaneCertValidity {
		t.Errorf("life = %s, want exactly %s", life, dataPlaneCertValidity)
	}
	if got.SerialNumber.Cmp(first.SerialNumber) == 0 {
		t.Error("serial number reused")
	}
	roots := x509.NewCertPool()
	roots.AddCert(first)
	if _, err := got.Verify(x509.VerifyOptions{Roots: roots, DNSName: "quietmaple.net", CurrentTime: *now}); err != nil {
		t.Errorf("a client trusting the first certificate refuses the renewed one: %v", err)
	}
	// The key file is never touched.
	if st, err := os.Stat(srv.tlsKeyPath); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("key file: %v %v", st, err)
	}

	// The next check finds 90 days left and does nothing.
	if renewed, err := srv.renewDataPlaneCert(*now); err != nil || renewed {
		t.Errorf("right after a renewal: renewed=%v err=%v", renewed, err)
	}
}

// An old relay's certificate (an address and the cover host) is renewed
// with every name kept in the same order: renewal never decides names.
func TestRenew_KeepsAddressAndDNSNamesInOrder(t *testing.T) {
	srv, now := renewServer(t)
	srv.now = func() time.Time { return *now }
	first := writeFirstBootCert(t, srv, "cover.example.org", "203.0.113.10", "2001:db8::10")
	*now = first.NotAfter.Add(-time.Hour)
	if renewed, err := srv.renewDataPlaneCert(*now); err != nil || !renewed {
		t.Fatalf("renewed=%v err=%v", renewed, err)
	}
	got := readCert(t, srv.tlsCertPath)
	if want := []string{"cover.example.org", "www.example.org"}; !reflect.DeepEqual(got.DNSNames, want) || !reflect.DeepEqual(ipStrings(got.IPAddresses), ipStrings(first.IPAddresses)) {
		t.Errorf("names %v %v, want %v %v", got.DNSNames, ipStrings(got.IPAddresses), want, ipStrings(first.IPAddresses))
	}
	roots := x509.NewCertPool()
	roots.AddCert(first)
	if _, err := got.Verify(x509.VerifyOptions{Roots: roots, DNSName: "203.0.113.10", CurrentTime: *now}); err != nil {
		t.Errorf("a client trusting the first certificate refuses the renewed one: %v", err)
	}
	if !reflect.DeepEqual(got.RawSubject, first.RawSubject) {
		t.Error("subject changed")
	}
}

// A failed reload puts the old certificate back and reloads again, so the
// file on disk is always the one sing-box would load next.
func TestRenew_FailedReloadPutsTheOldCertificateBack(t *testing.T) {
	srv, now := renewServer(t)
	writeSiteNameCert(t, srv, "quietmaple.net", now.Add(time.Hour))
	before, _ := os.ReadFile(srv.tlsCertPath)
	calls := 0
	srv.singboxControl = func(string) error {
		calls++
		if calls == 1 {
			return errors.New("reload refused")
		}
		return nil
	}
	renewed, err := srv.renewDataPlaneCert(*now)
	if renewed || err == nil {
		t.Fatalf("renewed=%v err=%v, want a failure", renewed, err)
	}
	after, _ := os.ReadFile(srv.tlsCertPath)
	if string(after) != string(before) {
		t.Fatal("the renewed certificate stayed on disk after its reload failed")
	}
	if calls != 2 {
		t.Errorf("%d reloads, want 2 (the failed one, then the one that restores)", calls)
	}
}

// No certificate on the box (a relay that serves no TLS family): nothing
// to renew, and not an error.
func TestRenew_NoCertificateIsNotAFault(t *testing.T) {
	srv, now := renewServer(t)
	if renewed, err := srv.renewDataPlaneCert(*now); renewed || err != nil {
		t.Fatalf("renewed=%v err=%v", renewed, err)
	}
}

// A key file that is not the certificate's key is refused: a renewal must
// never move the pin.
func TestRenew_RefusesAForeignKey(t *testing.T) {
	srv, now := renewServer(t)
	writeSiteNameCert(t, srv, "quietmaple.net", now.Add(time.Hour))
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKCS8PrivateKey(other)
	if err := os.WriteFile(srv.tlsKeyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(srv.tlsCertPath)
	if renewed, err := srv.renewDataPlaneCert(*now); renewed || err == nil {
		t.Fatalf("renewed=%v err=%v, want a refusal", renewed, err)
	}
	if after, _ := os.ReadFile(srv.tlsCertPath); string(after) != string(before) {
		t.Fatal("the certificate was rewritten under a foreign key")
	}
}

// writeAnchor makes the anchor shape of design note 4.2 from the relay's
// own key: a CA certificate for the site name, ten years.
func writeAnchor(t *testing.T, srv *server, key *ecdsa.PrivateKey, site string, now time.Time) *x509.Certificate {
	t.Helper()
	spki, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	ski := sha256.Sum256(spki)
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(99),
		Subject:               pkix.Name{CommonName: site},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(3650 * 24 * time.Hour),
		DNSNames:              []string{site},
		BasicConstraintsValid: true,
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		SubjectKeyId:          ski[:20],
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(srv.tlsAnchorPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		t.Fatal(err)
	}
	c, _ := x509.ParseCertificate(der)
	return c
}

// The anchor shape (outcome B of CERT-ANCHOR): the renewed leaf is
// signed under the anchor, verifies with only the anchor trusted, and the
// anchor is what a phone is handed.
func TestRenew_WithAnAnchorTheLeafIsUnderIt(t *testing.T) {
	srv, now := renewServer(t)
	withSiteName(t, "quietmaple.net")
	_, key := writeSiteNameCert(t, srv, "quietmaple.net", now.Add(time.Hour))
	anchor := writeAnchor(t, srv, key, "quietmaple.net", *now)

	if renewed, err := srv.renewDataPlaneCert(*now); err != nil || !renewed {
		t.Fatalf("renewed=%v err=%v", renewed, err)
	}
	leaf := readCert(t, srv.tlsCertPath)
	if !reflect.DeepEqual(leaf.RawIssuer, anchor.RawSubject) {
		t.Error("the leaf's issuer is not the anchor")
	}
	if leaf.IsCA {
		t.Error("the leaf under the anchor is a CA")
	}
	if err := leaf.CheckSignatureFrom(anchor); err != nil {
		t.Fatalf("the leaf is not signed by the anchor: %v", err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(anchor)
	// Long after the first leaf would have ended: the anchor alone is
	// enough.
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: "quietmaple.net", CurrentTime: now.Add(60 * 24 * time.Hour)}); err != nil {
		t.Errorf("the renewed leaf does not verify under the anchor: %v", err)
	}
	if !reflect.DeepEqual(leaf.DNSNames, []string{"quietmaple.net", "www.quietmaple.net"}) {
		t.Errorf("leaf names %v: a leaf equal to the anchor in subject and names would not chain", leaf.DNSNames)
	}
	if !reflect.DeepEqual(leaf.RawSubjectPublicKeyInfo, anchor.RawSubjectPublicKeyInfo) {
		t.Error("the leaf is not on the anchor's key")
	}
	anchorPEM, _ := os.ReadFile(srv.tlsAnchorPath)
	if srv.readTLSCertPEM() != string(anchorPEM) {
		t.Error("/users/provision would hand out the leaf, not the anchor")
	}
}

// An anchor on another key is refused, never quietly replaced by a
// self-signed leaf phones holding the anchor would not accept.
func TestRenew_AnAnchorOnAnotherKeyIsRefused(t *testing.T) {
	srv, now := renewServer(t)
	writeSiteNameCert(t, srv, "quietmaple.net", now.Add(time.Hour))
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	writeAnchor(t, srv, other, "quietmaple.net", *now)
	before, _ := os.ReadFile(srv.tlsCertPath)
	if renewed, err := srv.renewDataPlaneCert(*now); renewed || err == nil {
		t.Fatalf("renewed=%v err=%v, want a refusal", renewed, err)
	}
	if after, _ := os.ReadFile(srv.tlsCertPath); string(after) != string(before) {
		t.Fatal("the certificate was rewritten")
	}
}

// The seam is read only within its bounds; anything else means the real
// periods.
func TestRenewSeam_Bounds(t *testing.T) {
	srv, _ := renewServer(t)
	real := defaultCertRenewPolicy()
	cases := []struct {
		body string
		want certRenewPolicy
	}{
		{`{"validity_seconds":120,"renew_before_seconds":60,"check_every_seconds":10}`,
			certRenewPolicy{validity: 120 * time.Second, renewBefore: 60 * time.Second, checkEvery: 10 * time.Second, fromSeam: true}},
		{`{"validity_seconds":59,"renew_before_seconds":10,"check_every_seconds":10}`, real},
		{`{"validity_seconds":120,"renew_before_seconds":60,"check_every_seconds":4}`, real},
		{`{"validity_seconds":120,"renew_before_seconds":120,"check_every_seconds":10}`, real},
		{`{"validity_seconds":120,"renew_before_seconds":-1,"check_every_seconds":10}`, real},
		{`{"validity_seconds":7776001,"renew_before_seconds":60,"check_every_seconds":10}`, real},
		// R3A-5: a check further apart than the validity would let the
		// certificate run out, and a huge one wrapped round to a negative
		// wait (a busy loop).
		{`{"validity_seconds":120,"renew_before_seconds":60,"check_every_seconds":121}`, real},
		{`{"validity_seconds":120,"renew_before_seconds":60,"check_every_seconds":1000000000}`, real},
		{`{"validity_seconds":120,"renew_before_seconds":60,"check_every_seconds":10000000000}`, real},
		{`{"validity_seconds":120,"renew_before_seconds":60,"check_every_seconds":120}`,
			certRenewPolicy{validity: 120 * time.Second, renewBefore: 60 * time.Second, checkEvery: 120 * time.Second, fromSeam: true}},
		// A validity so large that it wraps round in nanoseconds.
		{`{"validity_seconds":18446744174,"renew_before_seconds":60,"check_every_seconds":10}`, real},
		{`{"validity_seconds":9223372036,"renew_before_seconds":60,"check_every_seconds":10}`, real},
		{`not json`, real},
		{``, real},
	}
	for _, c := range cases {
		if err := os.WriteFile(srv.certRenewSeamPath, []byte(c.body), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := srv.certRenewPolicy(); got != c.want {
			t.Errorf("%q: policy %+v, want %+v", c.body, got, c.want)
		}
	}
	os.Remove(srv.certRenewSeamPath)
	if got := srv.certRenewPolicy(); got != real {
		t.Errorf("no seam file: %+v, want %+v", got, real)
	}
}

// The short-life certificate and the moved clock: with the seam the loop
// renews at its first check whatever time is left, then again each time
// the certificate is within renew_before of its end, on the same key
// every time. The clock is moved by the loop's own wait.
func TestRenewLoop_ShortLifeCertificateAndAMovedClock(t *testing.T) {
	srv, now := renewServer(t)
	withSiteName(t, "quietmaple.net")
	first, _ := writeSiteNameCert(t, srv, "quietmaple.net", now.Add(80*24*time.Hour))
	if err := os.WriteFile(srv.certRenewSeamPath,
		[]byte(`{"validity_seconds":120,"renew_before_seconds":60,"check_every_seconds":10}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var notAfters []time.Time
	srv.singboxControl = func(string) error {
		mu.Lock()
		notAfters = append(notAfters, readCert(t, srv.tlsCertPath).NotAfter)
		mu.Unlock()
		return nil
	}
	checks := 0
	var waits []time.Duration
	srv.sleep = func(d time.Duration, stop <-chan struct{}) bool {
		waits = append(waits, d)
		checks++
		*now = now.Add(d)
		return checks < 13 // 13 checks, 120 seconds of moved clock
	}
	srv.certRenewLoop(nil)

	// Check 1 at t=0 renews (the seam's first check) to t+120. Checks at
	// t=10..60 find more than 60 s left; t=60 finds exactly 60 left and
	// renews to t+180; t=120 finds 60 left and renews again.
	if len(notAfters) != 3 {
		t.Fatalf("%d renewals (%v), want 3", len(notAfters), notAfters)
	}
	start := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	want := []time.Time{start.Add(120 * time.Second), start.Add(180 * time.Second), start.Add(240 * time.Second)}
	if !reflect.DeepEqual(notAfters, want) {
		t.Errorf("NotAfter after each renewal = %v, want %v", notAfters, want)
	}
	for _, w := range waits {
		if w != 10*time.Second {
			t.Errorf("waited %s between checks, want the seam's 10 s and no jitter", w)
		}
	}
	got := readCert(t, srv.tlsCertPath)
	if !reflect.DeepEqual(got.RawSubjectPublicKeyInfo, first.RawSubjectPublicKeyInfo) {
		t.Fatal("the key moved across renewals")
	}
	// Every renewal starts from the root, so the extra name is added once.
	if !reflect.DeepEqual(got.DNSNames, []string{"quietmaple.net", "www.quietmaple.net"}) {
		t.Errorf("names %v", got.DNSNames)
	}
	roots := x509.NewCertPool()
	roots.AddCert(first)
	if _, err := got.Verify(x509.VerifyOptions{Roots: roots, DNSName: "quietmaple.net", CurrentTime: *now}); err != nil {
		t.Errorf("after three renewals a phone holding the first certificate refuses: %v", err)
	}
}

// Without the seam the loop checks every 6 hours plus up to 30 minutes,
// and a failure is logged once, not at every check.
func TestRenewLoop_RealPeriodsAndOneLineForARepeatedFailure(t *testing.T) {
	srv, now := renewServer(t)
	writeSiteNameCert(t, srv, "quietmaple.net", now.Add(time.Hour))
	srv.singboxControl = func(string) error { return errors.New("reload refused") }
	var lines []string
	srv.logf = func(f string, a ...any) { lines = append(lines, fmt.Sprintf(f, a...)) }
	n := 0
	srv.sleep = func(d time.Duration, stop <-chan struct{}) bool {
		if d < certCheckEvery || d >= certCheckEvery+certCheckJitter {
			t.Errorf("waited %s, want 6 h plus less than 30 min", d)
		}
		n++
		*now = now.Add(time.Minute)
		return n < 4
	}
	srv.certRenewLoop(nil)
	if len(lines) != 1 {
		t.Fatalf("%d log lines for the same failure four times, want 1: %q", len(lines), lines)
	}
	if !strings.Contains(lines[0], "could not be renewed") {
		t.Errorf("log line %q", lines[0])
	}
}

// The stop channel ends the loop.
func TestRenewLoop_Stops(t *testing.T) {
	srv, _ := renewServer(t)
	srv.sleep = sleepOrStop
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { srv.certRenewLoop(stop); close(done) }()
	close(stop)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the loop did not stop")
	}
}

// One lock: a renewal and a /rotate-tls at the same time leave one
// consistent certificate on the same key (run with -race).
func TestRenew_AndRotateTLSHoldOneLock(t *testing.T) {
	srv, _, priv, _ := newTestServer(t)
	dir := filepath.Dir(srv.tlsCertPath)
	srv.tlsAnchorPath = filepath.Join(dir, "tls-anchor.pem")
	srv.tlsRootPath = filepath.Join(dir, "tls-root.pem")
	srv.certRenewSeamPath = filepath.Join(dir, "seam.json")
	srv.logf = func(string, ...any) {}
	withSiteName(t, "quietmaple.net")
	first, _ := writeSiteNameCert(t, srv, "quietmaple.net", srv.now().Add(time.Hour))
	ts := httptest.NewServer(srv.routes())
	defer ts.Close()

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := srv.checkAndRenew(srv.now(), defaultCertRenewPolicy(), true); err != nil {
				t.Errorf("renew: %v", err)
			}
		}()
		go func(i int) {
			defer wg.Done()
			body := fmt.Sprintf(`{"new_sni":"cover%d.example.org"}`, i)
			req, _ := http.NewRequest("POST", ts.URL+"/rotate-tls", strings.NewReader(body))
			signReq(req, priv, "rotate-tls", srv.now().Unix())
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Errorf("rotate-tls: %v", err)
				return
			}
			resp.Body.Close()
			if resp.StatusCode != 200 {
				t.Errorf("rotate-tls: status %d", resp.StatusCode)
			}
		}(i)
	}
	wg.Wait()
	got := readCert(t, srv.tlsCertPath)
	if !reflect.DeepEqual(got.RawSubjectPublicKeyInfo, first.RawSubjectPublicKeyInfo) {
		t.Fatal("the key moved")
	}
	if !reflect.DeepEqual(got.DNSNames, []string{"quietmaple.net", "www.quietmaple.net"}) {
		t.Errorf("names %v: a cover host reached the certificate of a site-name relay", got.DNSNames)
	}
	if leftovers, _ := filepath.Glob(filepath.Join(dir, ".tls-cert-*")); len(leftovers) != 0 {
		t.Errorf("temporary files left behind: %v", leftovers)
	}
}

// SITE-NAME: a cover move on a relay with a site name renews the
// certificate and leaves its names alone: the cover host must never
// reach a port but 443.
func TestRotateTLS_SiteNameRelayRenewsInsteadOfNamingTheCover(t *testing.T) {
	srv, _, priv, configPath := newTestServer(t)
	srv.tlsAnchorPath = filepath.Join(t.TempDir(), "none.pem")
	srv.certRenewSeamPath = ""
	withSiteName(t, "quietmaple.net")
	first, _ := writeSiteNameCert(t, srv, "quietmaple.net", srv.now().Add(40*24*time.Hour))
	ts := httptest.NewServer(srv.routes())
	defer ts.Close()

	resp := rotateTLS(t, ts, priv, `{"new_sni":"new-cover.example.net"}`, 200)
	for _, want := range []string{"cover_sni", "tls_certificate", "tls_cert_renewed"} {
		if !contains(resp.Changed, want) {
			t.Errorf("changed = %v, want %s in it", resp.Changed, want)
		}
	}
	if len(resp.Warnings) != 0 {
		t.Errorf("warnings %v", resp.Warnings)
	}
	got := readCert(t, srv.tlsCertPath)
	if !reflect.DeepEqual(got.DNSNames, []string{"quietmaple.net", "www.quietmaple.net"}) || len(got.IPAddresses) != 0 {
		t.Errorf("names = %v %v, want the site name and www under it, no cover host", got.DNSNames, got.IPAddresses)
	}
	if !reflect.DeepEqual(got.RawSubjectPublicKeyInfo, first.RawSubjectPublicKeyInfo) || !reflect.DeepEqual(got.RawSubject, first.RawSubject) {
		t.Error("key or subject changed")
	}
	if !got.NotAfter.After(first.NotAfter) || !got.NotAfter.Equal(srv.now().Add(-time.Hour).Add(dataPlaneCertValidity)) {
		t.Errorf("NotAfter %s, want 90 days from an hour ago", got.NotAfter)
	}
	// The reply hands out the root phones hold, not the renewed one.
	if certFromPEM(t, resp.TLSCertPEM).SerialNumber.Cmp(first.SerialNumber) != 0 {
		t.Error("tls_cert_pem is not the kept root")
	}
	// REALITY moved; ws-in kept the site name.
	doc := readDoc(t, configPath)
	if coverSNI(doc) != "new-cover.example.net" {
		t.Errorf("vless-in server_name = %q", coverSNI(doc))
	}
	ws := findInboundByTag(doc, tagWS)
	if sn, _ := ws["tls"].(map[string]any)["server_name"].(string); sn != "www.cloudflare.com" {
		// The fixture's ws-in predates the site name; the point is that a
		// cover move did not write the NEW cover host onto it.
		t.Errorf("ws-in server_name = %q: a cover move must not touch ws-in on a site-name relay", sn)
	}
}

// Without a site name nothing changes: the cover move re-issues under the
// new cover host as before (TestRotateTLS_ReissuesTheCertificateForTheNewCoverHost
// holds the detail).
func TestRotateTLS_WithoutASiteNameReissuesAsBefore(t *testing.T) {
	srv, _, priv, _ := newTestServer(t)
	withSiteName(t, "")
	writeFirstBootCert(t, srv, "old-cover.example.org", "203.0.113.10")
	ts := httptest.NewServer(srv.routes())
	defer ts.Close()
	resp := rotateTLS(t, ts, priv, `{"new_sni":"new-cover.example.net"}`, 200)
	if contains(resp.Changed, "tls_cert_renewed") {
		t.Errorf("changed = %v: an old relay does not renew on a cover move", resp.Changed)
	}
	if got := readCert(t, srv.tlsCertPath).DNSNames; !reflect.DeepEqual(got, []string{"new-cover.example.net", "old-cover.example.org"}) {
		t.Errorf("names %v", got)
	}
}

// A failed reload after a site-name cover move puts the old certificate
// back with the old config.
func TestRotateTLS_SiteNameRenewalRollsBackWithTheConfig(t *testing.T) {
	srv, _, priv, configPath := newTestServer(t)
	withSiteName(t, "quietmaple.net")
	writeSiteNameCert(t, srv, "quietmaple.net", srv.now().Add(40*24*time.Hour))
	certBefore, _ := os.ReadFile(srv.tlsCertPath)
	cfgBefore, _ := os.ReadFile(configPath)
	calls := 0
	srv.singboxControl = func(string) error {
		calls++
		if calls == 1 {
			return errors.New("reload refused")
		}
		return nil
	}
	ts := httptest.NewServer(srv.routes())
	defer ts.Close()
	rotateTLS(t, ts, priv, `{"new_sni":"new-cover.example.net"}`, 500)
	if after, _ := os.ReadFile(srv.tlsCertPath); string(after) != string(certBefore) {
		t.Error("the renewed certificate survived a failed reload")
	}
	if after, _ := os.ReadFile(configPath); string(after) != string(cfgBefore) {
		t.Error("the config survived a failed reload")
	}
}

// THE ROOT (certrenew.go): why a renewal adds a name. A certificate equal
// to the one a client holds in subject, key and names does not chain to
// it: the verifier takes it for the same certificate twice. This is
// Go's verifier; Chromium's path builder applies the same RFC 4158 rule.
// If this test ever passes the other way, the extra name can go.
func TestRenew_ACopyWithTheSameNamesWouldNotChain(t *testing.T) {
	srv, now := renewServer(t)
	first, key := writeSiteNameCert(t, srv, "quietmaple.net", now.Add(time.Hour))
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(12), NotBefore: now.Add(-time.Hour), NotAfter: now.Add(dataPlaneCertValidity),
		DNSNames: first.DNSNames, BasicConstraintsValid: true, IsCA: true,
		SubjectKeyId: first.SubjectKeyId, AuthorityKeyId: first.SubjectKeyId, RawSubject: first.RawSubject,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	same, _ := x509.ParseCertificate(der)
	roots := x509.NewCertPool()
	roots.AddCert(first)
	if _, err := same.Verify(x509.VerifyOptions{Roots: roots, DNSName: "quietmaple.net", CurrentTime: *now}); err == nil {
		t.Fatal("an exact copy chained: the reason for the extra name is gone, see certrenew.go")
	}
}

// A certificate that names no host cannot be told apart from its root
// by a name, so it is not renewed (and the check says why).
func TestRenew_AnAddressOnlyCertificateIsRefused(t *testing.T) {
	srv, now := renewServer(t)
	first := writeFirstBootCert(t, srv, "", "203.0.113.10")
	*now = first.NotAfter.Add(-time.Hour)
	if renewed, err := srv.renewDataPlaneCert(*now); renewed || err == nil || !strings.Contains(err.Error(), "names no host") {
		t.Fatalf("renewed=%v err=%v", renewed, err)
	}
}

func TestExtraRenewalName(t *testing.T) {
	cases := []struct {
		in   []string
		want string
		ok   bool
	}{
		{[]string{"quietmaple.net"}, "www.quietmaple.net", true},
		{[]string{"www.quietmaple.net"}, "quietmaple.net", true},
		{[]string{"www.quietmaple.net", "quietmaple.net"}, "www.www.quietmaple.net", true},
		// STR-3: www and the domain, never www.<sub>.<domain>.
		{[]string{"cdn.brightriver.io"}, "www.brightriver.io", true},
		{[]string{"api.brownmesa.studio"}, "www.brownmesa.studio", true},
		{[]string{"api.brownmesa.studio", "www.brownmesa.studio"}, "brownmesa.studio", true},
		{[]string{"brown-mesa.studio"}, "www.brown-mesa.studio", true},
		{nil, "", false},
	}
	for _, c := range cases {
		got, ok := extraRenewalName(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("%v: %q %v, want %q %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

// An old-shape relay (no site name) that renewed and then moves its
// cover host: the re-issue starts from the root (no extra name carried),
// and the re-issued certificate becomes the root that is handed out.
func TestRotateTLS_ReissueAfterARenewalStartsFromTheRoot(t *testing.T) {
	srv, _, priv, _ := newTestServer(t)
	withSiteName(t, "")
	first := writeFirstBootCert(t, srv, "old-cover.example.org", "203.0.113.10")
	srv.logf = func(string, ...any) {}
	if _, err := srv.checkAndRenew(srv.now(), defaultCertRenewPolicy(), true); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.routes())
	defer ts.Close()
	resp := rotateTLS(t, ts, priv, `{"new_sni":"new-cover.example.net"}`, 200)
	got := readCert(t, srv.tlsCertPath)
	if want := []string{"new-cover.example.net", "old-cover.example.org"}; !reflect.DeepEqual(got.DNSNames, want) {
		t.Errorf("names %v, want %v", got.DNSNames, want)
	}
	if resp.TLSCertPEM == "" || certFromPEM(t, resp.TLSCertPEM).SerialNumber.Cmp(got.SerialNumber) != 0 {
		t.Error("the reply does not hand out the re-issued certificate")
	}
	if srv.readTLSCertPEM() != resp.TLSCertPEM {
		t.Error("the kept root was not moved to the re-issued certificate")
	}
	roots := x509.NewCertPool()
	roots.AddCert(first)
	if _, err := got.Verify(x509.VerifyOptions{Roots: roots, DNSName: "old-cover.example.org", CurrentTime: srv.now()}); err != nil {
		t.Errorf("a phone holding the first certificate refuses the re-issued one: %v", err)
	}
	// And the next renewal chains to both.
	if _, err := srv.checkAndRenew(srv.now(), defaultCertRenewPolicy(), true); err != nil {
		t.Fatal(err)
	}
	renewed := readCert(t, srv.tlsCertPath)
	roots.AddCert(got)
	for _, held := range []*x509.Certificate{first, got} {
		pool := x509.NewCertPool()
		pool.AddCert(held)
		if _, err := renewed.Verify(x509.VerifyOptions{Roots: pool, DNSName: "203.0.113.10", CurrentTime: srv.now()}); err != nil {
			t.Errorf("holding %v: the renewal does not chain: %v", held.DNSNames, err)
		}
	}
}

// writeOpensslShapeCert writes what first boot's `openssl req -x509`
// leaves: a 20-byte serial, exactly 90 days, and the extensions in
// openssl's order (subject key id, authority key id, critical basic
// constraints, then the alternative names in the order -addext gave
// them, the address first on an old-shape relay). sanOrder lists the
// names in that order; an entry that parses as an address is one.
func writeOpensslShapeCert(t *testing.T, srv *server, cn string, notAfter time.Time, sanOrder ...string) *x509.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	spki, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	ski := sha256.Sum256(spki)
	mustExt := func(id []int, critical bool, v any) pkix.Extension {
		b, err := asn1.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return pkix.Extension{Id: id, Critical: critical, Value: b}
	}
	var gns []asn1.RawValue
	for _, n := range sanOrder {
		if ip := net.ParseIP(n); ip != nil {
			gns = append(gns, asn1.RawValue{Class: asn1.ClassContextSpecific, Tag: 7, Bytes: ip.To4()})
		} else {
			gns = append(gns, asn1.RawValue{Class: asn1.ClassContextSpecific, Tag: 2, Bytes: []byte(n)})
		}
	}
	type aki struct {
		ID []byte `asn1:"optional,tag:0"`
	}
	type bc struct {
		IsCA bool `asn1:"optional"`
	}
	serial := new(big.Int).SetBytes([]byte{0x0a, 0x48, 0x7d, 0x2b, 0x3b, 0x35, 0x00, 0xd7, 0xc4, 0xc0, 0x7d, 0x1a, 0xa4, 0x7a, 0x18, 0xeb, 0x14, 0xa5, 0x4a, 0x12})
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: cn},
		NotBefore:    notAfter.Add(-dataPlaneCertValidity),
		NotAfter:     notAfter,
		ExtraExtensions: []pkix.Extension{
			mustExt([]int{2, 5, 29, 14}, false, ski[:20]),
			mustExt([]int{2, 5, 29, 35}, false, aki{ID: ski[:20]}),
			mustExt([]int{2, 5, 29, 19}, true, bc{IsCA: true}),
			mustExt([]int{2, 5, 29, 17}, false, gns),
		},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, _ := x509.MarshalPKCS8PrivateKey(key)
	srv.tlsKeyPath = filepath.Join(filepath.Dir(srv.tlsCertPath), "tls-key.pem")
	if err := os.WriteFile(srv.tlsCertPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(srv.tlsKeyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// extShape is a certificate's extensions as a prober reads them: the
// order, and which are critical.
func extShape(c *x509.Certificate) []string {
	var out []string
	for _, e := range c.Extensions {
		out = append(out, fmt.Sprintf("%v/%v", e.Id, e.Critical))
	}
	return out
}

// sanTags lists the kinds of the alternative names in their order on
// the wire: "dns" or "ip".
func sanTags(t *testing.T, c *x509.Certificate) []string {
	t.Helper()
	for _, e := range c.Extensions {
		if !e.Id.Equal(oidSubjectAltName) {
			continue
		}
		var seq asn1.RawValue
		if _, err := asn1.Unmarshal(e.Value, &seq); err != nil {
			t.Fatal(err)
		}
		var out []string
		for in := seq.Bytes; len(in) > 0; {
			var v asn1.RawValue
			var err error
			if in, err = asn1.Unmarshal(in, &v); err != nil {
				t.Fatal(err)
			}
			switch v.Tag {
			case 2:
				out = append(out, "dns:"+string(v.Bytes))
			case 7:
				out = append(out, "ip:"+net.IP(v.Bytes).String())
			default:
				out = append(out, fmt.Sprintf("tag%d", v.Tag))
			}
		}
		return out
	}
	return nil
}

// STR-2: a renewed certificate has first boot's shape. One handshake on
// a data port must not tell a renewed relay from a new one: the same
// extensions in the same order, a 20-byte serial, exactly 90 days.
func TestRenew_KeepsTheFirstBootShape(t *testing.T) {
	srv, now := renewServer(t)
	withSiteName(t, "api.brownmesa.studio")
	root := writeOpensslShapeCert(t, srv, "api.brownmesa.studio", now.Add(29*24*time.Hour), "api.brownmesa.studio")
	if renewed, err := srv.renewDataPlaneCert(*now); err != nil || !renewed {
		t.Fatalf("renewed=%v err=%v", renewed, err)
	}
	got := readCert(t, srv.tlsCertPath)
	if g, w := extShape(got), extShape(root); !reflect.DeepEqual(g, w) {
		t.Errorf("extensions %v, want first boot's %v", g, w)
	}
	if g := sanTags(t, got); !reflect.DeepEqual(g, []string{"dns:api.brownmesa.studio", "dns:www.brownmesa.studio"}) {
		t.Errorf("names on the wire %v", g)
	}
	if n := got.SerialNumber.BitLen(); n <= 128 || n > 159 {
		t.Errorf("serial of %d bits, want openssl's 20 bytes with the top bit clear", n)
	}
	if life := got.NotAfter.Sub(got.NotBefore); life != dataPlaneCertValidity {
		t.Errorf("life %s, want exactly %s", life, dataPlaneCertValidity)
	}
	if !reflect.DeepEqual(got.SubjectKeyId, root.SubjectKeyId) || !reflect.DeepEqual(got.AuthorityKeyId, root.SubjectKeyId) || !got.IsCA {
		t.Error("key ids or basic constraints changed")
	}
	pool := x509.NewCertPool()
	pool.AddCert(root)
	if _, err := got.Verify(x509.VerifyOptions{Roots: pool, DNSName: "api.brownmesa.studio", CurrentTime: *now}); err != nil {
		t.Errorf("a phone holding the first certificate refuses the renewed one: %v", err)
	}
}

// An old-shape relay's first-boot certificate names its address first
// (DAAL_SAN is "IP:...,DNS:<cover>"). The renewal keeps that order, and
// so does a cover re-issue.
func TestRenewAndReissue_KeepTheOrderOfTheNames(t *testing.T) {
	srv, now := renewServer(t)
	withSiteName(t, "")
	root := writeOpensslShapeCert(t, srv, "old-cover.example.org", now.Add(29*24*time.Hour), "203.0.113.10", "old-cover.example.org")
	if renewed, err := srv.renewDataPlaneCert(*now); err != nil || !renewed {
		t.Fatalf("renewed=%v err=%v", renewed, err)
	}
	got := readCert(t, srv.tlsCertPath)
	if g, w := sanTags(t, got), []string{"ip:203.0.113.10", "dns:old-cover.example.org", "dns:www.example.org"}; !reflect.DeepEqual(g, w) {
		t.Errorf("renewal: names on the wire %v, want %v", g, w)
	}
	if g, w := extShape(got), extShape(root); !reflect.DeepEqual(g, w) {
		t.Errorf("renewal: extensions %v, want %v", g, w)
	}

	newPEM, _, changed, _, err := srv.reissueDataPlaneCert("new-cover.example.net")
	if err != nil || !changed {
		t.Fatalf("re-issue: changed=%v err=%v", changed, err)
	}
	re := certFromPEM(t, newPEM)
	if g, w := sanTags(t, re), []string{"ip:203.0.113.10", "dns:new-cover.example.net", "dns:old-cover.example.org"}; !reflect.DeepEqual(g, w) {
		t.Errorf("re-issue: names on the wire %v, want %v", g, w)
	}
	if g, w := extShape(re), extShape(root); !reflect.DeepEqual(g, w) {
		t.Errorf("re-issue: extensions %v, want %v", g, w)
	}
	if n := re.SerialNumber.BitLen(); n <= 128 || n > 159 {
		t.Errorf("re-issue: serial of %d bits", n)
	}
	pool := x509.NewCertPool()
	pool.AddCert(root)
	for _, name := range []string{"old-cover.example.org", "new-cover.example.net", "203.0.113.10"} {
		if _, err := re.Verify(x509.VerifyOptions{Roots: pool, DNSName: name, CurrentTime: *now}); err != nil {
			t.Errorf("re-issue: a phone holding the first certificate refuses %s: %v", name, err)
		}
	}
}

// The serial is drawn as openssl draws it: positive, below 2^159.
func TestNewCertSerial_TwentyBytesLikeOpenssl(t *testing.T) {
	longest := 0
	for i := 0; i < 256; i++ {
		n, err := newCertSerial()
		if err != nil {
			t.Fatal(err)
		}
		if n.Sign() <= 0 || n.BitLen() > 159 {
			t.Fatalf("serial %x", n)
		}
		if n.BitLen() > longest {
			longest = n.BitLen()
		}
	}
	if longest < 156 {
		t.Errorf("the longest of 256 serials has %d bits, want close to 159", longest)
	}
}

// R3A-1, STR-6: /identity states renews_cert only while a renewal can
// work. A relay that says it renews when it cannot hides the warning
// the app would show while the last 30 days run out.
func TestRenewsCert_OnlyWhenARenewalCanWork(t *testing.T) {
	t.Run("a site name", func(t *testing.T) {
		srv, now := renewServer(t)
		withSiteName(t, "quietmaple.net")
		writeSiteNameCert(t, srv, "quietmaple.net", now.Add(80*24*time.Hour))
		if !srv.renewsCert() {
			t.Error("renews_cert absent on a relay that can renew")
		}
	})
	t.Run("an address only", func(t *testing.T) {
		srv, _ := renewServer(t)
		writeFirstBootCert(t, srv, "", "203.0.113.10")
		if srv.renewsCert() {
			t.Error("renews_cert stated for a certificate that names no host, which is never renewed")
		}
	})
	t.Run("no certificate", func(t *testing.T) {
		srv, _ := renewServer(t)
		if srv.renewsCert() {
			t.Error("renews_cert stated with no certificate")
		}
	})
	t.Run("a broken root", func(t *testing.T) {
		srv, now := renewServer(t)
		writeSiteNameCert(t, srv, "quietmaple.net", now.Add(80*24*time.Hour))
		if err := os.WriteFile(srv.tlsRootPath, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if srv.renewsCert() {
			t.Error("renews_cert stated while the kept root cannot be read")
		}
	})
	t.Run("a root on another key", func(t *testing.T) {
		srv, now := renewServer(t)
		other := filepath.Join(t.TempDir(), "tls-cert.pem")
		srv2, _ := renewServer(t)
		srv2.tlsCertPath = other
		writeSiteNameCert(t, srv2, "quietmaple.net", now.Add(80*24*time.Hour))
		otherPEM, _ := os.ReadFile(other)
		writeSiteNameCert(t, srv, "quietmaple.net", now.Add(80*24*time.Hour))
		if err := os.WriteFile(srv.tlsRootPath, otherPEM, 0o644); err != nil {
			t.Fatal(err)
		}
		if srv.renewsCert() {
			t.Error("renews_cert stated while the kept root is on another key")
		}
	})
	t.Run("the last check failed", func(t *testing.T) {
		srv, now := renewServer(t)
		writeSiteNameCert(t, srv, "quietmaple.net", now.Add(time.Hour))
		srv.singboxControl = func(string) error { return errors.New("reload refused") }
		if _, err := srv.renewDataPlaneCert(*now); err == nil {
			t.Fatal("the renewal did not fail")
		}
		if srv.renewsCert() {
			t.Error("renews_cert stated while renewals fail")
		}
		srv.singboxControl = func(string) error { return nil }
		if renewed, err := srv.renewDataPlaneCert(*now); err != nil || !renewed {
			t.Fatalf("renewed=%v err=%v", renewed, err)
		}
		if !srv.renewsCert() {
			t.Error("renews_cert not stated again after a renewal worked")
		}
	})
}

// CERT-ROOT-FALLBACK (review R3A-3). Once a relay has renewed, the served
// certificate is a renewal, and a phone that took it as its root could not
// chain the next renewal to it. So a kept root that is empty, not a
// certificate, or on another key must never be replaced by the served
// certificate in what /users/provision hands out: the answer is "", and
// renews_cert goes away too. A root that is simply absent still means
// "not renewed yet", and the served certificate is the root then.
func TestReadTLSCertPEM_BrokenRootIsRefusedNotReplaced(t *testing.T) {
	srv, now := renewServer(t)
	withSiteName(t, "quietmaple.net")
	first, _ := writeSiteNameCert(t, srv, "quietmaple.net", now.Add(10*24*time.Hour))
	srv.singboxControl = func(string) error { return nil }
	firstPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: first.Raw}))

	// Not renewed yet: no root file, the served certificate is the root.
	if got := srv.readTLSCertPEM(); got != firstPEM {
		t.Fatal("before any renewal the served certificate must be handed out")
	}
	if renewed, err := srv.renewDataPlaneCert(*now); err != nil || !renewed {
		t.Fatalf("renewal: %v %v", renewed, err)
	}
	if got := srv.readTLSCertPEM(); got != firstPEM {
		t.Fatal("after a renewal the kept root must be handed out")
	}
	servedPEM, _ := os.ReadFile(srv.tlsCertPath)

	otherKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	otherTmpl := &x509.Certificate{SerialNumber: big.NewInt(5), Subject: pkix.Name{CommonName: "quietmaple.net"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), DNSNames: []string{"quietmaple.net"}}
	otherDER, err := x509.CreateCertificate(rand.Reader, otherTmpl, otherTmpl, &otherKey.PublicKey, otherKey)
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string][]byte{
		"empty":        {},
		"garbage":      []byte("not a certificate\n"),
		"bad DER":      pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte{0x30, 0x03, 0x02, 0x01, 0x01}}),
		"another key":  pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: otherDER}),
		"a key, not a": pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte{1, 2, 3}}),
	} {
		if err := os.WriteFile(srv.tlsRootPath, body, 0o644); err != nil {
			t.Fatal(err)
		}
		got := srv.readTLSCertPEM()
		if got == string(servedPEM) {
			t.Errorf("%s root: the renewed certificate was handed out as the root", name)
		}
		if got != "" {
			t.Errorf("%s root: handed out %d bytes, want nothing", name, len(got))
		}
		if srv.renewsCert() {
			t.Errorf("%s root: renews_cert still stated", name)
		}
	}

	// Unreadable is the same as broken (a folder in its place reads as an error).
	if err := os.Remove(srv.tlsRootPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(srv.tlsRootPath, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := srv.readTLSCertPEM(); got != "" {
		t.Errorf("unreadable root: handed out %d bytes, want nothing", len(got))
	}
}
