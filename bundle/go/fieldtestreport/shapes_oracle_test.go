package fieldtestreport

// The §3.5 rules 2 and 3 as regular expressions: the readable statement
// of the rules, and the oracle the fast scanners in shapes.go are
// checked against (TestShapesMatchTheOracle). Too slow for the phone
// (a 300-character line took ~280 µs).

import (
	"regexp"
	"strings"
)

var (
	// §3.5 rule 2 as ONE alternation, so a string is scanned once (a
	// full bundle holds up to 2,000 log lines; old phones are slow).
	oracleSecretRe = regexp.MustCompile(strings.Join([]string{
		`(?i:AGE-SECRET-KEY-)`,
		`-----BEGIN`,
		`(?i:(?:vless|vmess|trojan|ss|ssr|hysteria2|hy2|tuic|wireguard|wg|anytls|socks5|socks|daal)://)`,
		`(?i:naive\+)`,
		`//[^\s/@:]+:[^\s/@]*@`,
		`[0-9A-Fa-f]{32}`,
		`[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}`,
		`[A-Za-z0-9+/_-]{40}`,
		`(?i:ghp_|gho_|ghs_|github_pat_|glpat-)`,
		`AKIA`,
		// A standby code: 5 groups of 4–6 Crockford base32 symbols.
		`(?i:(?:^|[^0-9a-z])[0-9a-hjkmnp-tv-z]{4,6}(?:[- ][0-9a-hjkmnp-tv-z]{4,6}){4}(?:$|[^0-9a-z]))`,
		// Recovery words: 12 or more lowercase tokens of 3–8 letters.
		`(?:^|[^a-z])[a-z]{3,8}(?: [a-z]{3,8}){11}(?:$|[^a-z])`,
		`(?i:(?:key|token|secret|password|pass|pbk|sid|uuid)=[^\s"'&;,])`,
	}, "|"))
	oracleIPv4     = regexp.MustCompile(`(^|[^0-9])[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}($|[^0-9])`)
	oracleHexColon = regexp.MustCompile(`[0-9A-Fa-f:]+`)
	oracleHostRun  = regexp.MustCompile(`[A-Za-z0-9.-]+`)
	oracleLabel    = regexp.MustCompile(`^[A-Za-z0-9-]{1,63}$`)
	oracleTLD      = regexp.MustCompile(`^([A-Za-z]{2,24}|[Xx][Nn]--[A-Za-z0-9-]{1,59})$`)
)

// secretShape is §3.5 rule 2: 2 when s holds a secret shape, else 0.
func oracleSecret(s string) int {
	if oracleSecretRe.MatchString(s) {
		return 2
	}
	return 0
}

// addressShape is §3.5 rule 3: an IPv4 dotted quad, an IPv6 literal (two
// or more ':'-separated hex groups with "::" or ≥ 3 colons) or, when
// hosts, a hostname (two or more dot-separated labels, the last
// [A-Za-z]{2,24} or an IDN label xn--…).
func oracleAddress(s string, hosts bool) bool {
	if oracleIPv4.MatchString(s) {
		return true
	}
	for _, run := range oracleHexColon.FindAllString(s, -1) {
		colons := strings.Count(run, ":")
		if colons < 2 {
			continue
		}
		groups := 0
		for _, g := range strings.Split(run, ":") {
			if g != "" {
				groups++
			}
		}
		if groups >= 2 && (strings.Contains(run, "::") || colons >= 3) {
			return true
		}
	}
	if !hosts {
		return false
	}
	for _, run := range oracleHostRun.FindAllString(s, -1) {
		labels := strings.Split(strings.Trim(run, ".-"), ".")
		for j := 1; j < len(labels); j++ {
			if oracleTLD.MatchString(labels[j]) && oracleLabel.MatchString(labels[j-1]) {
				return true
			}
		}
	}
	return false
}
