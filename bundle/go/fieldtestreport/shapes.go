package fieldtestreport

// §3.5 rules 2 and 3 as hand-written scanners. The rules are stated as
// regular expressions in shapes_oracle_test.go, and the scanners are
// checked against them; Go's regexp took ~280 µs for one 300-character
// line, so 2,000 log lines cost most of a second even on a laptop.
// Everything here works on bytes: every class in the rules is ASCII.

import "strings"

func isDigit(c byte) bool    { return c >= '0' && c <= '9' }
func isLower(c byte) bool    { return c >= 'a' && c <= 'z' }
func isAlpha(c byte) bool    { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func isAlnum(c byte) bool    { return isDigit(c) || isAlpha(c) }
func isHexByte(c byte) bool  { return isDigit(c) || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }
func isBlobByte(c byte) bool { return isAlnum(c) || c == '+' || c == '/' || c == '_' || c == '-' }
func isSpaceRE(c byte) bool  { return c == ' ' || c == '\t' || c == '\n' || c == '\f' || c == '\r' }

// crockford: Crockford's base32 symbols, either case (no I, L, O, U).
func isCrockford(c byte) bool {
	if isDigit(c) {
		return true
	}
	if c >= 'A' && c <= 'Z' {
		c += 'a' - 'A'
	}
	return isLower(c) && c != 'i' && c != 'l' && c != 'o' && c != 'u'
}

func asciiLower(s string) string {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 'A' && c <= 'Z' {
			b := []byte(s)
			for j := i; j < len(b); j++ {
				if b[j] >= 'A' && b[j] <= 'Z' {
					b[j] += 'a' - 'A'
				}
			}
			return string(b)
		}
	}
	return s
}

var (
	secretSubstrings = []string{"age-secret-key-", "naive+", "ghp_", "gho_", "ghs_", "github_pat_", "glpat-"}
	secretSchemes    = []string{"vless", "vmess", "trojan", "ss", "ssr", "hysteria2", "hy2", "tuic", "wireguard",
		"wg", "anytls", "socks5", "socks", "daal"}
	secretAssigns = []string{"key", "token", "secret", "password", "pass", "pbk", "sid", "uuid"}
)

// secretShape is §3.5 rule 2: 2 when s holds a secret shape, else 0.
func secretShape(s string) int {
	if hasSecretShape(s) {
		return 2
	}
	return 0
}

func hasSecretShape(s string) bool {
	if strings.Contains(s, "-----BEGIN") || strings.Contains(s, "AKIA") {
		return true
	}
	low := asciiLower(s)
	for _, sub := range secretSubstrings {
		if strings.Contains(low, sub) {
			return true
		}
	}
	n := len(s)
	for i := 0; i < n; i++ {
		switch low[i] {
		case ':':
			// <scheme>://
			if i+2 < n && low[i+1] == '/' && low[i+2] == '/' {
				for _, sc := range secretSchemes {
					if strings.HasSuffix(low[:i], sc) {
						return true
					}
				}
			}
		case '/':
			// //user:pass@
			if i+1 < n && low[i+1] == '/' && userinfoAt(s, i+2) {
				return true
			}
		case '=':
			// key=, token=, … followed by a value
			if i+1 < n && !isSpaceRE(s[i+1]) && !strings.ContainsRune(`"'&;,`, rune(s[i+1])) {
				for _, a := range secretAssigns {
					if strings.HasSuffix(low[:i], a) {
						return true
					}
				}
			}
		}
	}
	// Runs: 32 hex digits; 40 of [A-Za-z0-9+/_-].
	hexRun, blobRun := 0, 0
	for i := 0; i < n; i++ {
		c := s[i]
		if isHexByte(c) {
			hexRun++
			if hexRun >= 32 {
				return true
			}
		} else {
			hexRun = 0
		}
		if isBlobByte(c) {
			blobRun++
			if blobRun >= 40 {
				return true
			}
		} else {
			blobRun = 0
		}
	}
	return hasUUID(s) || hasStandbyCode(s) || hasRecoveryWords(s)
}

// userinfoAt: s[i:] starts with [^\s/@:]+ ':' [^\s/@]* '@'.
func userinfoAt(s string, i int) bool {
	j := i
	for j < len(s) && !isSpaceRE(s[j]) && s[j] != '/' && s[j] != '@' && s[j] != ':' {
		j++
	}
	if j == i || j >= len(s) || s[j] != ':' {
		return false
	}
	for j++; j < len(s) && !isSpaceRE(s[j]) && s[j] != '/' && s[j] != '@'; j++ {
	}
	return j < len(s) && s[j] == '@'
}

// hexAt counts hex digits from i.
func hexAt(s string, i int) int {
	j := i
	for j < len(s) && isHexByte(s[j]) {
		j++
	}
	return j - i
}

// hasUUID: 8 hex '-' 4 hex '-' 4 hex '-' 4 hex '-' 12 hex, anywhere.
func hasUUID(s string) bool {
	for d := 8; d < len(s); d++ {
		if s[d] != '-' {
			continue
		}
		ok := true
		for k := d - 8; k < d; k++ {
			if !isHexByte(s[k]) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		p := d + 1
		for g := 0; g < 3 && ok; g++ {
			if hexAt(s, p) != 4 || p+4 >= len(s) || s[p+4] != '-' {
				ok = false
			}
			p += 5
		}
		if ok && hexAt(s, p) >= 12 {
			return true
		}
	}
	return false
}

// token is a maximal run in s: [start, end).
type token struct{ start, end int }

// runs splits s into maximal runs of the class.
func runs(s string, in func(byte) bool) []token {
	var out []token
	for i := 0; i < len(s); {
		if !in(s[i]) {
			i++
			continue
		}
		j := i
		for j < len(s) && in(s[j]) {
			j++
		}
		out = append(out, token{i, j})
		i = j
	}
	return out
}

// hasStandbyCode: 5 consecutive alphanumeric runs, each 4–6 Crockford
// symbols, each pair separated by exactly one '-' or ' '.
func hasStandbyCode(s string) bool {
	toks := runs(s, isAlnum)
	streak := 0
	for k, t := range toks {
		ok := t.end-t.start >= 4 && t.end-t.start <= 6
		for i := t.start; ok && i < t.end; i++ {
			ok = isCrockford(s[i])
		}
		if !ok {
			streak = 0
			continue
		}
		if streak > 0 {
			prev := toks[k-1]
			if t.start-prev.end != 1 || (s[prev.end] != '-' && s[prev.end] != ' ') {
				streak = 0
			}
		}
		streak++
		if streak >= 5 {
			return true
		}
	}
	return false
}

// hasRecoveryWords: 12 consecutive runs of [a-z], each 3–8 long, each
// pair separated by exactly one space.
func hasRecoveryWords(s string) bool {
	toks := runs(s, isLower)
	streak := 0
	for k, t := range toks {
		if l := t.end - t.start; l < 3 || l > 8 {
			streak = 0
			continue
		}
		if streak > 0 {
			prev := toks[k-1]
			if t.start-prev.end != 1 || s[prev.end] != ' ' {
				streak = 0
			}
		}
		streak++
		if streak >= 12 {
			return true
		}
	}
	return false
}

// addressShape is §3.5 rule 3: an IPv4 dotted quad, an IPv6 literal (two
// or more ':'-separated hex groups with "::" or ≥ 3 colons) or, when
// hosts, a hostname (two or more dot-separated labels, the last
// [A-Za-z]{2,24} or an IDN label xn--…).
func addressShape(s string, hosts bool) bool {
	if hasIPv4(s) || hasIPv6(s) {
		return true
	}
	return hosts && hasHostname(s)
}

// hasIPv4: four consecutive digit runs of 1–3 digits, each pair
// separated by exactly one '.'.
func hasIPv4(s string) bool {
	toks := runs(s, isDigit)
	streak := 0
	for k, t := range toks {
		if t.end-t.start > 3 {
			streak = 0
			continue
		}
		if streak > 0 {
			prev := toks[k-1]
			if t.start-prev.end != 1 || s[prev.end] != '.' {
				streak = 0
			}
		}
		streak++
		if streak >= 4 {
			return true
		}
	}
	return false
}

func isHexOrColon(c byte) bool { return isHexByte(c) || c == ':' }

func hasIPv6(s string) bool {
	for _, t := range runs(s, isHexOrColon) {
		run := s[t.start:t.end]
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
	return false
}

func isHostByte(c byte) bool { return isAlnum(c) || c == '.' || c == '-' }

func labelOKAny(l string) bool {
	if len(l) < 1 || len(l) > 63 {
		return false
	}
	for i := 0; i < len(l); i++ {
		if !isAlnum(l[i]) && l[i] != '-' {
			return false
		}
	}
	return true
}

func tldOK(l string) bool {
	if len(l) > 4 && len(l) <= 63 && (l[0]|0x20) == 'x' && (l[1]|0x20) == 'n' && l[2] == '-' && l[3] == '-' {
		// An IDN top-level label (xn--p1ai): a hostname all the same.
		for i := 4; i < len(l); i++ {
			if !isAlnum(l[i]) && l[i] != '-' {
				return false
			}
		}
		return true
	}
	if len(l) < 2 || len(l) > 24 {
		return false
	}
	for i := 0; i < len(l); i++ {
		if !isAlpha(l[i]) {
			return false
		}
	}
	return true
}

func hasHostname(s string) bool {
	for _, t := range runs(s, isHostByte) {
		run := s[t.start:t.end]
		if strings.IndexByte(run, '.') < 0 {
			continue
		}
		labels := strings.Split(strings.Trim(run, ".-"), ".")
		for j := 1; j < len(labels); j++ {
			if tldOK(labels[j]) && labelOKAny(labels[j-1]) {
				return true
			}
		}
	}
	return false
}
