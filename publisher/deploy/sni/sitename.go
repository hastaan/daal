package sni

// sitename.go: the relay's own site name (SITE-NAME, PROBER-S-1/H-2;
// specs/relay-v1.7.0.md §3.1).
//
// Until wave 3 one relay address showed the cover host twice: the real
// site's certificate on 443 (REALITY) and a self-signed copy naming the
// same host on 8444, 8445 and 443/udp. One handshake on each port tells
// a prober what the box is. A relay built from the wave 3 template
// instead names its data-plane certificate after a site of its own,
// drawn here, and the cover host is seen on 443 only.
//
// The name is drawn at random, from crypto/rand in production. It is
// never derived from the publisher key (the cover pick is, so anyone
// holding that key can compute it), from the address (a name tied to an
// address ties a moved address to the burned one), from the cover host
// or from the relay's name. A rebuild draws a new one.

import (
	cryptorand "crypto/rand"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"strings"
)

//go:embed sitename_first.txt
var siteFirstWordsText string

//go:embed sitename_second.txt
var siteSecondWordsText string

//go:embed sitename_taken.txt
var siteTakenLabelsText string

var (
	siteFirstWords  = strings.Fields(siteFirstWordsText)
	siteSecondWords = strings.Fields(siteSecondWordsText)
	siteTakenLabels = takenLabels(siteTakenLabelsText)
)

// takenLabels reads sitename_taken.txt: one label per line, lines that
// start with '#' are notes.
func takenLabels(text string) map[string]bool {
	out := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out[line] = true
	}
	return out
}

// siteTLDs are common generic top-level domains. Country domains are
// left out: a country code says something about where a site is.
var siteTLDs = []string{
	"com", "net", "org", "io", "co", "app", "dev", "site",
	"online", "cloud", "tech", "info", "me", "shop", "studio", "space",
}

// siteSubdomains are the host labels an ordinary site puts in front of
// its domain.
var siteSubdomains = []string{"www", "api", "cdn", "static", "app", "files"}

// MaxSiteNameLen bounds a drawn site name. Short enough for any X.509
// CN (64) and any label rule, and for a line on a certificate a person
// might read.
const MaxSiteNameLen = 40

// MaxHelloNameLen bounds a hello name a caller passes in (the CLI's
// --hello-name). Wider than MaxSiteNameLen so a site name from a later
// release with longer words is still taken, and still within a CN.
const MaxHelloNameLen = 64

// siteNameDraws bounds the redraws NewSiteName makes when a draw is too
// long or collides with a forbidden name. Each redraw is very unlikely;
// the bound only keeps a broken reader from looping for ever.
const siteNameDraws = 64

// NewSiteName draws a site name from r. Production passes crypto/rand's
// Reader; a test may pass a fixed reader, and the same bytes then give
// the same name (the function is deterministic, a relay's name is not).
//
// Shapes, equally likely: <w1><w2>.<tld>, <w1>-<w2>.<tld> and
// <sub>.<w1><w2>.<tld>. About 24 bits of choice in all.
func NewSiteName(r io.Reader) (string, error) {
	if r == nil {
		r = cryptorand.Reader
	}
	for i := 0; i < siteNameDraws; i++ {
		name, err := drawSiteName(r)
		if err != nil {
			return "", err
		}
		if ValidSiteName(name) == nil {
			return name, nil
		}
	}
	return "", errors.New("sni: could not draw a site name")
}

func drawSiteName(r io.Reader) (string, error) {
	pick := func(list []string) (string, error) {
		n, err := cryptorand.Int(r, big.NewInt(int64(len(list))))
		if err != nil {
			return "", fmt.Errorf("sni: draw site name: %w", err)
		}
		return list[n.Int64()], nil
	}
	shape, err := cryptorand.Int(r, big.NewInt(3))
	if err != nil {
		return "", fmt.Errorf("sni: draw site name: %w", err)
	}
	w1, err := pick(siteFirstWords)
	if err != nil {
		return "", err
	}
	w2, err := pick(siteSecondWords)
	if err != nil {
		return "", err
	}
	tld, err := pick(siteTLDs)
	if err != nil {
		return "", err
	}
	switch shape.Int64() {
	case 0:
		return w1 + w2 + "." + tld, nil
	case 1:
		return w1 + "-" + w2 + "." + tld, nil
	default:
		sub, err := pick(siteSubdomains)
		if err != nil {
			return "", err
		}
		return sub + "." + w1 + w2 + "." + tld, nil
	}
}

// ValidSiteName is the rule for a site name this release draws and
// writes into a relay's first-boot file: a lowercase LDH name with at
// least one dot, at most MaxSiteNameLen bytes, never containing "daal",
// never a cover pool host, never blanket-blocked (ValidHost) and never
// the label of a well-known site (sitename_taken.txt, with or without
// the dash, under any top-level domain).
//
// The taken-label rule is for drawing only. ValidHelloName does not
// apply it, so a name drawn by an earlier build, and stored in a
// record, is still taken as a hello name.
func ValidSiteName(name string) error {
	if len(name) > MaxSiteNameLen {
		return fmt.Errorf("sni: site name %q longer than %d", name, MaxSiteNameLen)
	}
	if err := validNamedHost(name); err != nil {
		return err
	}
	labels := strings.Split(name, ".")
	if len(labels) >= 2 {
		if l := strings.ReplaceAll(labels[len(labels)-2], "-", ""); siteTakenLabels[l] {
			return fmt.Errorf("sni: %q spells a well-known site", name)
		}
	}
	return nil
}

// ValidHelloName is the rule for the name the pinned families present
// in their hello (`--hello-name`): a hostname, never an IP literal,
// lowercase LDH with at least one dot, at most MaxHelloNameLen bytes.
// The helper does not check that it is the relay's site name; the
// wizard only ever passes the record's site_name.
func ValidHelloName(name string) error {
	if len(name) > MaxHelloNameLen {
		return fmt.Errorf("sni: hello name longer than %d", MaxHelloNameLen)
	}
	return validNamedHost(name)
}

func validNamedHost(name string) error {
	if net.ParseIP(name) != nil {
		return fmt.Errorf("sni: %q is an address, not a name", name)
	}
	if err := ValidHost(name); err != nil {
		return err
	}
	if strings.Contains(name, "daal") {
		return fmt.Errorf("sni: %q names the app", name)
	}
	for _, e := range pool {
		if e.Host == name {
			return fmt.Errorf("sni: %q is a cover pool host", name)
		}
	}
	if name == LegacyCoverSNI {
		return fmt.Errorf("sni: %q is the old fleet-wide cover host", name)
	}
	return nil
}
