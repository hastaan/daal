// Renewing the data-plane certificate (relay-v1.7.0, CERT-90D;
// specs/relay-v1.7.0.md §6).
//
// WHY. First boot makes /etc/daal/tls-cert.pem with 90 days of life
// (v2.yaml.tmpl explains why it cannot be longer). Before this file
// nothing made a new one except a cover move on /rotate-tls. Six
// families pin the key and ignore the dates, but naive rides Cronet,
// which checks them: on a relay whose disguise was never changed, naive
// stopped on day 91 and nobody was told.
//
// WHAT. This program checks the certificate when it starts and then
// every 6 hours (plus up to 30 minutes of random delay, so a fleet does
// not renew in step). With 30 days or less left it writes a new one:
//
//   - the SAME KEY, so the pin every pack and every signed endpoint
//     carries does not move, and no phone needs anything new;
//   - the same raw subject, so a naive client finds the certificate it
//     holds as the issuer (tlscert.go, "WHY THE SUBJECT IS OTHERWISE
//     COPIED");
//   - the same names in the same order, plus ONE more when that is needed
//     to tell the new certificate apart from the one phones hold (below);
//   - a new random serial, NotBefore one hour ago, and exactly 90 days of
//     life from there;
//   - the root's extensions, in the root's order, byte for byte except
//     the names (signLikeBase, tlscert.go).
//
// THE SHAPE. Anybody who completes a handshake on a data port sees this
// certificate. First boot makes it with the common `openssl req -x509`
// recipe. A renewal made with Go's defaults would differ from that in
// ways one handshake can read (extension order, a 16-byte serial, a life
// of 90 days and one hour), and the whole renewed fleet would share that
// shape. So the renewal copies the root's extensions in order, draws a
// 20-byte serial as openssl does, and keeps the life at exactly 90 days.
//
// THE ROOT, AND WHY THE NAMES MUST DIFFER FROM IT. A naive client trusts
// the certificate it was handed when its file was made, as a root. A
// certificate verifier that builds a path refuses a path in which two
// certificates have the same subject, the same key and the same
// alternative names (RFC 4158 §2.4.2: it is treated as the same
// certificate twice, a loop). Go's verifier does this (alreadyInChain in
// crypto/x509), and Chromium's path builder, which Cronet and so naive
// use, is built on the same rule. A renewed certificate that copied the
// held one's subject, key and names exactly would therefore not chain to
// it, and naive would stop at the first renewal instead of the last day.
// The re-issue on a cover move never hit this, because it adds a name;
// the rig proves that path with the real naive client (op:l2 old-pack).
// So:
//
//   - the certificate phones are handed is kept as the ROOT,
//     /etc/daal/tls-root.pem (saved from the served file before the
//     first renewal overwrites it; the re-issue on a cover move replaces
//     it, because that one is handed out). /users/provision,
//     /rotate-credentials and /rotate-tls hand out the root, never a
//     renewed certificate;
//   - a renewed certificate has the root's names and, when it would
//     otherwise equal the root in subject and names, one more: "www."
//     and the first name's domain (api.brownmesa.studio gives
//     www.brownmesa.studio, brownmesa.studio gives www.brownmesa.studio),
//     or the first name without its "www.". It is the ordinary pair a web
//     server's certificate names.
//
// Whether Cronet still accepts the root once the root's OWN date has
// passed is the open question CERT-ANCHOR (design note 3.4). If it does
// not, only the anchor shape below helps.
//
// It is written by rename, then sing-box is reloaded once. If that
// reload fails the old file goes back and sing-box is reloaded again, so
// the file on disk is always the one sing-box would load next. The
// reload closes every open connection, so about every 60 days, at a
// random hour, everyone connected to the relay drops once and connects
// again by themselves. sing-box would also pick the new file up on its
// own, but only the reload proves it loaded, and only the reload lets a
// failure put the old file back.
//
// WHAT /identity SAYS. renews_cert is stated only while a renewal can
// work: there is a certificate, a renewed one can be told apart from the
// root (it names a host, or there is an anchor), the kept root and the
// anchor are readable and on the key, and the last check did not fail.
// Otherwise the app shows the certificate's end date, as it does for a
// relay from before this program.
//
// THE ANCHOR SHAPE. If first boot wrote /etc/daal/tls-anchor.pem (a
// long-lived CA certificate on the same key; spec §6.1), the new leaf is
// signed under it instead of by itself. Phones then hold the anchor, and
// the leaf can expire and be renewed under them. The key is the same
// either way. The anchor is the root then, and the same rule holds: a
// leaf that equals the anchor in subject and names gets one more name.
//
// ONE LOCK. /rotate-tls also writes this file. Both hold cfgMu, so a
// renewal and a cover move cannot interleave and leave a certificate on
// disk that neither of them wrote.
//
// THE TEST SEAM. /etc/daal/cert-renew-test.json shortens every period so
// the rig can watch two renewals in a few minutes. It is absent on real
// relays and nothing writes it; see certRenewSeam.
package main

import (
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"strings"
	"time"
)

const (
	// certRenewBefore: renew when this much life or less is left. Thirty
	// days leaves room for a relay that is down for a while, and for
	// several failed checks, before naive stops.
	certRenewBefore = 30 * 24 * time.Hour
	// certCheckEvery and certCheckJitter: how often the check runs.
	certCheckEvery  = 6 * time.Hour
	certCheckJitter = 30 * time.Minute
	// renewedNotBeforeSlack backdates NotBefore so a phone whose clock is
	// a little behind still accepts the new certificate.
	renewedNotBeforeSlack = time.Hour

	defaultTLSAnchorPath     = "/etc/daal/tls-anchor.pem"
	defaultTLSRootPath       = "/etc/daal/tls-root.pem"
	defaultCertRenewSeamPath = "/etc/daal/cert-renew-test.json"
)

// certRenewPolicy is the set of periods one check uses.
type certRenewPolicy struct {
	validity    time.Duration
	renewBefore time.Duration
	checkEvery  time.Duration
	// fromSeam: the periods came from the test seam. The first check
	// then renews whatever time is left, and no jitter is added.
	fromSeam bool
}

func defaultCertRenewPolicy() certRenewPolicy {
	return certRenewPolicy{
		validity:    dataPlaneCertValidity,
		renewBefore: certRenewBefore,
		checkEvery:  certCheckEvery,
	}
}

// certRenewSeam is the shape of the test seam file.
type certRenewSeam struct {
	ValiditySeconds    int64 `json:"validity_seconds"`
	RenewBeforeSeconds int64 `json:"renew_before_seconds"`
	CheckEverySeconds  int64 `json:"check_every_seconds"`
}

// certRenewPolicy reads the test seam. An absent, unreadable or out of
// bounds file means the real periods: a seam can only shorten the
// periods within bounds, and nothing it says can stop renewal or make a
// certificate longer-lived than the real one. The bounds are compared in
// seconds, before any multiplication, so a huge value cannot wrap round
// into one that looks in bounds; and a check is never further apart than
// the validity, so a seam cannot leave a certificate to run out.
func (s *server) certRenewPolicy() certRenewPolicy {
	p := defaultCertRenewPolicy()
	if s.certRenewSeamPath == "" {
		return p
	}
	b, err := os.ReadFile(s.certRenewSeamPath)
	if err != nil {
		return p
	}
	var seam certRenewSeam
	if err := json.Unmarshal(b, &seam); err != nil {
		return p
	}
	maxValidity := int64(dataPlaneCertValidity / time.Second)
	if seam.ValiditySeconds < 60 || seam.ValiditySeconds > maxValidity ||
		seam.CheckEverySeconds < 5 || seam.CheckEverySeconds > seam.ValiditySeconds ||
		seam.RenewBeforeSeconds < 0 || seam.RenewBeforeSeconds >= seam.ValiditySeconds {
		return p
	}
	return certRenewPolicy{
		validity:    time.Duration(seam.ValiditySeconds) * time.Second,
		renewBefore: time.Duration(seam.RenewBeforeSeconds) * time.Second,
		checkEvery:  time.Duration(seam.CheckEverySeconds) * time.Second,
		fromSeam:    true,
	}
}

// certFollowsSiteName reports whether a cover move renews the
// certificate instead of re-issuing it under the new cover host: true on
// a relay with a site name (sitename.go) and on a relay with an anchor,
// whose leaf must stay under the anchor.
func (s *server) certFollowsSiteName() bool {
	if _, ok := readSiteName(); ok {
		return true
	}
	if s.tlsAnchorPath != "" {
		if _, err := os.Stat(s.tlsAnchorPath); err == nil {
			return true
		}
	}
	return false
}

// renewedCertTemplate is base again with new dates and a new serial:
// the same names in the same order, the same subject (copySubject), the
// same key usage. When the result would equal root in subject and names,
// one name is added (see "THE ROOT" above). The life is exactly validity,
// as openssl's -days gives. Pure.
func renewedCertTemplate(base, root *x509.Certificate, serial *big.Int, now time.Time, validity time.Duration) (*x509.Certificate, error) {
	notBefore := now
	if validity >= 24*time.Hour {
		// Only the test seam's lives are shorter; an hour of slack would
		// eat them whole.
		notBefore = now.Add(-renewedNotBeforeSlack)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		NotBefore:             notBefore,
		NotAfter:              notBefore.Add(validity),
		DNSNames:              append([]string(nil), base.DNSNames...),
		IPAddresses:           append([]net.IP(nil), base.IPAddresses...),
		BasicConstraintsValid: base.BasicConstraintsValid,
		IsCA:                  base.IsCA,
		KeyUsage:              base.KeyUsage,
		ExtKeyUsage:           append([]x509.ExtKeyUsage(nil), base.ExtKeyUsage...),
		SubjectKeyId:          base.SubjectKeyId,
		AuthorityKeyId:        base.SubjectKeyId,
	}
	copySubject(tmpl, base)
	if root != nil && sameSubject(tmpl, base, root) && sameNames(tmpl.DNSNames, tmpl.IPAddresses, root) {
		extra, ok := extraRenewalName(tmpl.DNSNames)
		if !ok {
			return nil, errors.New("this certificate names no host, so a renewed one could not be told apart from the one phones hold; not renewing")
		}
		tmpl.DNSNames = append(tmpl.DNSNames, extra)
	}
	return tmpl, nil
}

// sameSubject reports whether the subject tmpl will carry (copied from
// base, or the neutral name copySubject gives a retired legacy subject)
// is root's subject.
func sameSubject(tmpl, base, root *x509.Certificate) bool {
	if len(tmpl.RawSubject) > 0 {
		return string(tmpl.RawSubject) == string(root.RawSubject)
	}
	return tmpl.Subject.String() == root.Subject.String()
}

// sameNames reports whether dns and ips are exactly root's names.
func sameNames(dns []string, ips []net.IP, root *x509.Certificate) bool {
	if len(dns) != len(root.DNSNames) || len(ips) != len(root.IPAddresses) {
		return false
	}
	for i := range dns {
		if !strings.EqualFold(dns[i], root.DNSNames[i]) {
			return false
		}
	}
	for i := range ips {
		if !ips[i].Equal(root.IPAddresses[i]) {
			return false
		}
	}
	return true
}

// extraRenewalName picks the one name a renewed certificate adds, from
// the first name it can: a name without its "www." (when what is left
// still has a dot), else "www." and the name's domain: the name itself
// when it has two labels, the name without its first label when it has
// more (api.brownmesa.studio gives www.brownmesa.studio, never
// www.api.brownmesa.studio, which real certificates almost never name).
// It is the ordinary pair a web server's certificate names, and it is
// under the relay's own name, never the cover host's unless that is
// already the certificate's first name (an old-shape relay).
func extraRenewalName(names []string) (string, bool) {
	for _, n := range names {
		var cand string
		if strings.HasPrefix(n, "www.") {
			cand = strings.TrimPrefix(n, "www.")
			if !strings.Contains(cand, ".") {
				continue
			}
		} else if labels := strings.Split(n, "."); len(labels) > 2 {
			cand = "www." + strings.Join(labels[1:], ".")
		} else {
			cand = "www." + n
		}
		if len(cand) > 253 || contains(names, cand) {
			continue
		}
		return cand, true
	}
	// Both of the ordinary pair are already there: prefix the first name
	// again. Odd, but it still names nothing new.
	if len(names) > 0 {
		cand := "www." + names[0]
		if len(cand) <= 253 && !contains(names, cand) {
			return cand, true
		}
	}
	return "", false
}

// readCertFile parses the certificate at path; (nil, nil) when the file
// does not exist.
func readCertFile(path string) (*x509.Certificate, []byte, error) {
	if path == "" {
		return nil, nil, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	block, _ := pem.Decode(b)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, nil, fmt.Errorf("%s holds no certificate", path)
	}
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return c, b, nil
}

// readAnchor returns the anchor certificate, or nil when this relay has
// none. An anchor that exists but cannot be used is an error, never a
// quiet fall back to self-signing: phones that hold the anchor would not
// accept a leaf that is not under it.
func (s *server) readAnchor(m dataPlaneMaterial) (*x509.Certificate, error) {
	anchor, _, err := readCertFile(s.tlsAnchorPath)
	if err != nil {
		return nil, fmt.Errorf("the anchor certificate: %w", err)
	}
	if anchor == nil {
		return nil, nil
	}
	if !samePublicKey(anchor.PublicKey, m.key.Public()) {
		return nil, errors.New("the anchor certificate is not on the data-plane key; not renewing")
	}
	return anchor, nil
}

// readRoot returns the kept root (the certificate phones were handed),
// or nil when none has been kept yet. A root on another key is an error.
func (s *server) readRoot(m dataPlaneMaterial) (*x509.Certificate, error) {
	root, _, err := readCertFile(s.tlsRootPath)
	if err != nil {
		return nil, fmt.Errorf("the kept root certificate: %w", err)
	}
	if root == nil {
		return nil, nil
	}
	if !samePublicKey(root.PublicKey, m.key.Public()) {
		return nil, errors.New("the kept root certificate is not on the data-plane key; not renewing")
	}
	return root, nil
}

// renewCertFile writes a renewed certificate over s.tlsCertPath and
// returns its PEM and a function that puts the old file back. It does
// not reload sing-box and takes no lock: the caller holds cfgMu and
// reloads once (renewDataPlaneCert, or handleRotateTLS).
func (s *server) renewCertFile(now time.Time, validity time.Duration) (newPEM string, restore func(), err error) {
	plan, err := s.planRenewal()
	if err != nil {
		return "", nil, err
	}
	m, anchor := plan.m, plan.anchor
	if plan.keepRoot {
		// The first renewal: the served certificate is the one phones
		// were handed. Keep it before it is overwritten.
		if err := writeCertFile(s.tlsRootPath, m.pem); err != nil {
			return "", nil, fmt.Errorf("keep the root certificate: %w", err)
		}
	}
	serial, err := newCertSerial()
	if err != nil {
		return "", nil, err
	}
	tmpl, err := renewedCertTemplate(plan.base, plan.root, serial, now, validity)
	if err != nil {
		return "", nil, err
	}
	var der []byte
	if anchor != nil {
		// A leaf under the anchor: the anchor is the issuer, by its own
		// subject and key id. (Not built: spec §6.1, outcome A.)
		tmpl.AuthorityKeyId = anchor.SubjectKeyId
		tmpl.IsCA = false
		tmpl.BasicConstraintsValid = true
		der, err = x509.CreateCertificate(rand.Reader, tmpl, anchor, m.key.Public(), m.key)
	} else {
		der, err = signLikeBase(tmpl, plan.base, m.key)
	}
	if err != nil {
		return "", nil, fmt.Errorf("sign the renewed certificate: %w", err)
	}
	out := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := writeCertFile(s.tlsCertPath, out); err != nil {
		return "", nil, fmt.Errorf("write the renewed certificate: %w", err)
	}
	old := m.pem
	return string(out), func() { _ = writeCertFile(s.tlsCertPath, old) }, nil
}

// renewalPlan is what one renewal starts from.
type renewalPlan struct {
	m dataPlaneMaterial
	// anchor is the relay's anchor, nil when it has none.
	anchor *x509.Certificate
	// base gives the names and the subject; root is what phones hold.
	base, root *x509.Certificate
	// keepRoot: no root is kept yet, so this is the first renewal and the
	// served certificate must be kept as the root before it is replaced.
	keepRoot bool
}

// planRenewal reads everything a renewal needs and writes nothing.
// Shared by the renewal and by /identity's renews_cert, so both hold the
// same rules.
func (s *server) planRenewal() (renewalPlan, error) {
	var p renewalPlan
	m, err := s.loadDataPlaneCert()
	if err != nil {
		return p, err
	}
	anchor, err := s.readAnchor(m)
	if err != nil {
		return p, err
	}
	p.m, p.anchor = m, anchor
	if anchor != nil {
		p.base, p.root = m.cert, anchor
		return p, nil
	}
	kept, err := s.readRoot(m)
	if err != nil {
		return p, err
	}
	if kept == nil {
		if s.tlsRootPath == "" {
			return p, errors.New("no place to keep the root certificate")
		}
		kept, p.keepRoot = m.cert, true
	}
	p.base, p.root = kept, kept
	return p, nil
}

// renewsCert reports whether a renewal of the served certificate can
// work right now: what /identity states as renews_cert. See "WHAT
// /identity SAYS" above. It takes cfgMu, so it never sees a renewal half
// done.
func (s *server) renewsCert() bool {
	s.cfgMu.Lock()
	defer s.cfgMu.Unlock()
	if s.certRenewErr != nil {
		return false
	}
	plan, err := s.planRenewal()
	if err != nil {
		return false
	}
	now := s.now()
	_, err = renewedCertTemplate(plan.base, plan.root, big.NewInt(1), now, dataPlaneCertValidity)
	return err == nil
}

// servedCert returns the served certificate, or nil when there is none
// to read.
func (s *server) servedCert() *x509.Certificate {
	if s.tlsCertPath == "" {
		return nil
	}
	b, err := os.ReadFile(s.tlsCertPath)
	if err != nil {
		return nil
	}
	block, _ := pem.Decode(b)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil
	}
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil
	}
	return c
}

// certNotAfter returns the NotAfter of the served certificate, or the
// zero time when there is none to read.
func (s *server) certNotAfter() time.Time {
	if c := s.servedCert(); c != nil {
		return c.NotAfter
	}
	return time.Time{}
}

// renewDataPlaneCert is one check: it renews the certificate when 30
// days or less are left (the seam's period when the seam is set), and
// reports whether it did. A relay with no data-plane certificate has
// nothing to renew and reports false with no error.
func (s *server) renewDataPlaneCert(now time.Time) (bool, error) {
	return s.checkAndRenew(now, s.certRenewPolicy(), false)
}

// checkAndRenew is renewDataPlaneCert with the policy given. force
// renews whatever time is left (the seam's first check). The outcome is
// kept in certRenewErr for /identity: a check that fails withdraws
// renews_cert until a later check succeeds.
func (s *server) checkAndRenew(now time.Time, p certRenewPolicy, force bool) (renewed bool, err error) {
	s.cfgMu.Lock()
	defer s.cfgMu.Unlock()
	defer func() { s.certRenewErr = err }()
	notAfter := s.certNotAfter()
	if notAfter.IsZero() {
		// No certificate, or one that cannot be read: renewCertFile says
		// which, and an absent one is not a fault.
		if _, err := s.loadDataPlaneCert(); err != nil && !errors.Is(err, errNoDataPlaneCert) {
			return false, err
		}
		return false, nil
	}
	if !force && notAfter.Sub(now) > p.renewBefore {
		return false, nil
	}
	_, restore, err := s.renewCertFile(now, p.validity)
	if err != nil {
		if errors.Is(err, errNoDataPlaneCert) {
			return false, nil
		}
		return false, err
	}
	if err := s.applyReload(restore); err != nil {
		return false, fmt.Errorf("reload after renewing the certificate: %w", err)
	}
	return true, nil
}

// certRenewLoop runs the check at start and then every policy period
// until stop is closed. A failure is written to the log once, and again
// only when it changes or after a success, so a relay that cannot renew
// does not fill its journal (which is kept in memory and small).
func (s *server) certRenewLoop(stop <-chan struct{}) {
	first := true
	lastErr := ""
	for {
		p := s.certRenewPolicy()
		_, err := s.checkAndRenew(s.now(), p, first && p.fromSeam)
		first = false
		switch {
		case err != nil && err.Error() != lastErr:
			lastErr = err.Error()
			s.logf("daal-relay-mgmt: the relay's certificate could not be renewed: %v", err)
		case err == nil:
			lastErr = ""
		}
		wait := p.checkEvery
		if !p.fromSeam {
			wait += randomJitter(certCheckJitter)
		}
		if !s.sleep(wait, stop) {
			return
		}
	}
}

// randomJitter returns a random duration in [0, max).
func randomJitter(max time.Duration) time.Duration {
	if max <= 0 {
		return 0
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(max)))
	if err != nil {
		return 0
	}
	return time.Duration(n.Int64())
}

// sleepOrStop waits d, or returns false at once when stop is closed.
func sleepOrStop(d time.Duration, stop <-chan struct{}) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-stop:
		return false
	}
}
