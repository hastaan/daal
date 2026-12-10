// The relay's own site name (relay-v1.7.0, specs/relay-v1.7.0.md §3).
//
// WHY. Before this release the certificate on 8444, 8445 and 443/udp
// named the same cover host whose real certificate answers on 443/tcp.
// One address, one name, two certificates: a prober needs one handshake
// to see it (docs/prober-audit.md, S-1). A relay built from the 1.7.0
// first-boot file instead has a name of its own, drawn at random by the
// helper, and its data-plane certificate names only that. The cover
// host is then seen only on 443/tcp, through REALITY.
//
// The helper writes the name to /etc/daal/site-name at first boot. This
// program never makes one up and never changes it. Its presence changes
// three things here:
//
//   - ws-in's tls.server_name is the site name, not vless-in's cover
//     host (appendWSUser);
//   - a cover move on /rotate-tls leaves ws-in's name alone
//     (surgicalSetSNI);
//   - a cover move renews the certificate instead of adding the cover
//     host to it (handleRotateTLS, certrenew.go).
//
// A relay without the file (every relay built before this release, and
// every relay built by a provider that does not pass the name) keeps the
// old behaviour in all three places.
package main

import (
	"os"
	"strings"
)

// siteNamePath is where first boot writes the site name. A variable, not
// a constant, so tests point it at a temp file; nothing else assigns it.
var siteNamePath = "/etc/daal/site-name"

// maxSiteNameLen is the longest name accepted from the file. The helper
// draws names of at most 40 characters; 64 is X.509's bound on a CN,
// which is where the name also goes.
const maxSiteNameLen = 64

// readSiteName returns the relay's site name and true, or "" and false
// when the file is absent or does not hold a valid name. Invalid content
// counts as absent: a broken file must not change what ws-in is called
// or how a cover move treats the certificate.
func readSiteName() (string, bool) {
	if siteNamePath == "" {
		return "", false
	}
	b, err := os.ReadFile(siteNamePath)
	if err != nil {
		return "", false
	}
	name := strings.TrimSpace(string(b))
	if !validSiteName(name) {
		return "", false
	}
	return name, true
}

// validSiteName accepts a lower-case LDH host name with at least one
// dot: labels of letters, digits and hyphens, none empty, none starting
// or ending with a hyphen, none longer than 63, the whole at most
// maxSiteNameLen. An IP literal has no letters in its last label and is
// refused, so an address can never be taken for a site name.
func validSiteName(name string) bool {
	if name == "" || len(name) > maxSiteNameLen || !strings.Contains(name, ".") {
		return false
	}
	labels := strings.Split(name, ".")
	for _, l := range labels {
		if l == "" || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
			return false
		}
		for i := 0; i < len(l); i++ {
			c := l[i]
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	// The top-level label must hold a letter: "10.0.0.1" is not a name.
	tld := labels[len(labels)-1]
	return strings.IndexFunc(tld, func(r rune) bool { return r >= 'a' && r <= 'z' }) >= 0
}
