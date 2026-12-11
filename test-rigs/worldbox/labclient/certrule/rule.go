// Package certrule is the relay's certificate renewal rule, copied from
// cmd/daal-relay-mgmt (certrenew.go, tlscert.go) so the CERT-ANCHOR probe
// (../certanchor) makes renewals exactly as a relay does
// (CERTANCHOR-PROBE-RULE): the root's extensions in the root's order, a
// 20-byte serial, NotBefore an hour back, exactly the given life, and the
// one extra name extraRenewalName picks. That program is its own module
// and a main package, so it cannot be imported; TestCopiesMatchTheRelay
// fails when a copied declaration here differs from the relay's.
//
// Everything below the exported functions is a verbatim copy. Do not edit
// it here: edit the relay and copy it again.
package certrule

import (
	"crypto"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"errors"
	"fmt"
	"math/big"
	"net"
	"strings"
	"time"
)

// Renewal is the certificate a relay writes when it renews root, the
// certificate phones hold (base and root are the same certificate, as on
// a relay with no anchor): the relay's renewDataPlaneCert without the
// files. DER.
func Renewal(root *x509.Certificate, key crypto.Signer, now time.Time, validity time.Duration) ([]byte, error) {
	return renew(root, root, key, now, validity)
}

// Redate is the same with nothing to differ from, so no name is added: an
// exact re-date of root (same key, subject, names and extensions, new
// dates and serial). No relay makes it; the probe asks whether Cronet
// would accept one.
func Redate(root *x509.Certificate, key crypto.Signer, now time.Time, validity time.Duration) ([]byte, error) {
	return renew(root, nil, key, now, validity)
}

func renew(base, root *x509.Certificate, key crypto.Signer, now time.Time, validity time.Duration) ([]byte, error) {
	serial, err := newCertSerial()
	if err != nil {
		return nil, err
	}
	tmpl, err := renewedCertTemplate(base, root, serial, now, validity)
	if err != nil {
		return nil, err
	}
	return signLikeBase(tmpl, base, key)
}

// ---- verbatim copies from cmd/daal-relay-mgmt ----------------------------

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

func contains(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}

// copySubject gives tmpl the subject of old, byte for byte, except the
// legacy subject that names the app, which is retired once for the
// certificate's own first name. tmpl's names must be set first. Shared by
// the cover re-issue and the renewal (certrenew.go).
func copySubject(tmpl, old *x509.Certificate) {
	if subjectNamesTheApp(old) {
		// Retired, once: see "THE PRICE" in the file comment. Self-signed,
		// so the issuer is this same neutral name.
		tmpl.Subject = pkix.Name{CommonName: neutralCommonName(tmpl.DNSNames, tmpl.IPAddresses)}
		return
	}
	// Copied byte for byte: a client that trusts the old certificate
	// finds the new one's issuer by this name.
	tmpl.RawSubject = old.RawSubject
}

// subjectNamesTheApp reports whether a certificate carries the legacy
// subject: exactly one attribute, a CN equal to "daal-relay". Exact, not
// a substring test: the neutral CN is the cover host, and a cover host
// that merely contains the letters (edaalat.example, a domain with
// "daal" in it) must not be renamed, because every rename ends every
// naive pack minted before it ("THE PRICE"). The parsed value is
// compared rather than RawSubject, because openssl writes the CN as a
// UTF8String and Go's encoder as a PrintableString.
func subjectNamesTheApp(c *x509.Certificate) bool {
	names := c.Subject.Names
	if len(names) != 1 || !names[0].Type.Equal(oidCommonName) {
		return false
	}
	v, ok := names[0].Value.(string)
	return ok && v == legacyCommonName
}

// neutralCommonName is the subject v2.yaml.tmpl writes: the
// certificate's own first name — the cover host, or the address when
// there is none. It is what the ordinary self-signed recipe produces,
// differs per relay, and repeats a SAN, so it tells a prober nothing
// the certificate does not already say.
func neutralCommonName(dnsNames []string, ips []net.IP) string {
	for _, n := range dnsNames {
		if n != "" && len(n) <= maxCommonNameLen {
			return n
		}
	}
	for _, ip := range ips {
		if ip != nil {
			return ip.String()
		}
	}
	return "localhost"
}

// newCertSerial draws a random positive serial below 2^159: 20 bytes
// with the top bit clear, as openssl draws the serial of the certificate
// first boot makes. A shorter serial on a renewed certificate would set
// it apart from first boot's on the wire.
func newCertSerial() (*big.Int, error) {
	limit := new(big.Int).Lsh(big.NewInt(1), 159)
	for {
		n, err := rand.Int(rand.Reader, limit)
		if err != nil {
			return nil, err
		}
		if n.Sign() > 0 {
			return n, nil
		}
	}
}

// signLikeBase signs tmpl, self-signed, with base's extensions in base's
// order: each is copied byte for byte (criticality too), except the
// subjectAltName, which is written with tmpl's names in base's order
// (sanLikeBase). Left to itself Go writes its own order (basic
// constraints first), which differs from the openssl certificate first
// boot makes and would tell a prober which certificates this program
// made. An extension base does not have is written by Go as usual.
func signLikeBase(tmpl, base *x509.Certificate, key crypto.Signer) ([]byte, error) {
	exts := make([]pkix.Extension, 0, len(base.Extensions))
	for _, e := range base.Extensions {
		if e.Id.Equal(oidSubjectAltName) {
			san, err := sanLikeBase(e, tmpl.DNSNames, tmpl.IPAddresses)
			if err != nil {
				return nil, err
			}
			e = san
		}
		exts = append(exts, e)
	}
	t := *tmpl
	t.ExtraExtensions = exts
	return x509.CreateCertificate(rand.Reader, &t, &t, key.Public(), key)
}

// sanLikeBase writes a subjectAltName naming dns and ips, keeping the
// order of base's entries: the DNS names where base's first DNS name
// was, each address where base had it, anything else base names as it
// was. An address base names that ips does not is dropped; a name or an
// address base does not have is added at the end. openssl writes the
// names in the order first boot gives them (the address first on an
// old-shape relay), Go writes DNS names first; this keeps openssl's.
func sanLikeBase(base pkix.Extension, dns []string, ips []net.IP) (pkix.Extension, error) {
	var seq asn1.RawValue
	rest, err := asn1.Unmarshal(base.Value, &seq)
	if err != nil || len(rest) > 0 || seq.Class != asn1.ClassUniversal || seq.Tag != asn1.TagSequence {
		return pkix.Extension{}, errors.New("the certificate's alternative names cannot be read")
	}
	dnsEntry := func(name string) ([]byte, error) {
		for i := 0; i < len(name); i++ {
			if name[i] > 0x7e || name[i] < 0x20 {
				return nil, fmt.Errorf("the name %q is not plain ASCII", name)
			}
		}
		return asn1.Marshal(asn1.RawValue{Class: asn1.ClassContextSpecific, Tag: 2, Bytes: []byte(name)})
	}
	ipEntry := func(ip net.IP) ([]byte, error) {
		if v4 := ip.To4(); v4 != nil {
			ip = v4
		}
		return asn1.Marshal(asn1.RawValue{Class: asn1.ClassContextSpecific, Tag: 7, Bytes: ip})
	}
	var out []byte
	dnsDone := false
	addDNS := func() error {
		for _, n := range dns {
			b, err := dnsEntry(n)
			if err != nil {
				return err
			}
			out = append(out, b...)
		}
		dnsDone = true
		return nil
	}
	usedIP := make([]bool, len(ips))
	for in := seq.Bytes; len(in) > 0; {
		var v asn1.RawValue
		if in, err = asn1.Unmarshal(in, &v); err != nil {
			return pkix.Extension{}, errors.New("the certificate's alternative names cannot be read")
		}
		switch {
		case v.Class == asn1.ClassContextSpecific && v.Tag == 2:
			if !dnsDone {
				if err := addDNS(); err != nil {
					return pkix.Extension{}, err
				}
			}
		case v.Class == asn1.ClassContextSpecific && v.Tag == 7:
			for i, ip := range ips {
				if !usedIP[i] && ip.Equal(net.IP(v.Bytes)) {
					usedIP[i] = true
					out = append(out, v.FullBytes...)
					break
				}
			}
		default:
			out = append(out, v.FullBytes...)
		}
	}
	if !dnsDone {
		if err := addDNS(); err != nil {
			return pkix.Extension{}, err
		}
	}
	for i, ip := range ips {
		if !usedIP[i] {
			b, err := ipEntry(ip)
			if err != nil {
				return pkix.Extension{}, err
			}
			out = append(out, b...)
		}
	}
	value, err := asn1.Marshal(asn1.RawValue{Class: asn1.ClassUniversal, Tag: asn1.TagSequence, IsCompound: true, Bytes: out})
	if err != nil {
		return pkix.Extension{}, err
	}
	return pkix.Extension{Id: base.Id, Critical: base.Critical, Value: value}, nil
}

// maxCommonNameLen is X.509's upper bound on a CN (ub-common-name).
// cloud-init applies the same bound (openssl refuses longer).
const maxCommonNameLen = 64

// legacyCommonName is the one subject any template ever wrote
// (openssl req -subj "/CN=daal-relay", before v2.yaml.tmpl's neutral
// CN).
const legacyCommonName = "daal-relay"

var oidCommonName = asn1.ObjectIdentifier{2, 5, 4, 3}

var oidSubjectAltName = asn1.ObjectIdentifier{2, 5, 29, 17}

// renewedNotBeforeSlack: certrenew.go's const block.
const renewedNotBeforeSlack = time.Hour
