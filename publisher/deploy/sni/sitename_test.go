package sni

import (
	"bytes"
	cryptorand "crypto/rand"
	"strings"
	"testing"
)

func TestNewSiteName_ManyDrawsAreValidVariedAndOfEveryShape(t *testing.T) {
	const draws = 10000
	seen := map[string]bool{}
	repeats := 0
	shapes := map[string]int{}
	for i := 0; i < draws; i++ {
		n, err := NewSiteName(cryptorand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidSiteName(n); err != nil {
			t.Fatalf("draw %d: %v", i, err)
		}
		if len(n) > MaxSiteNameLen {
			t.Fatalf("%q longer than %d", n, MaxSiteNameLen)
		}
		if strings.Contains(n, "daal") {
			t.Fatalf("%q contains daal", n)
		}
		for _, e := range pool {
			if e.Host == n {
				t.Fatalf("%q is a cover pool host", n)
			}
		}
		labels := strings.Split(n, ".")
		switch {
		case len(labels) == 3:
			shapes["sub"]++
		case strings.Contains(labels[0], "-"):
			shapes["dash"]++
		default:
			shapes["plain"]++
		}
		if seen[n] {
			repeats++
		}
		seen[n] = true
	}
	for _, s := range []string{"plain", "dash", "sub"} {
		if shapes[s] == 0 {
			t.Errorf("shape %s never drawn in %d draws (%v)", s, draws, shapes)
		}
	}
	if repeats*100 >= draws {
		t.Errorf("%d repeats in %d draws, want under 1%%", repeats, draws)
	}
}

// The function is deterministic in its reader (a test can pin a name);
// a relay's name is not, because production passes crypto/rand.
func TestNewSiteName_FixedReaderGivesFixedName(t *testing.T) {
	src := bytes.Repeat([]byte{0x5a, 0x13, 0xc4, 0x7e}, 64)
	a, err := NewSiteName(bytes.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewSiteName(bytes.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatalf("same reader, different names: %q %q", a, b)
	}
}

func TestNewSiteName_ShortReaderFails(t *testing.T) {
	if _, err := NewSiteName(bytes.NewReader([]byte{1})); err == nil {
		t.Fatal("a reader that runs dry must be an error, not a fixed name")
	}
}

// At least 24 bits of choice (specs/relay-v1.7.0.md §3.1).
func TestSiteNameWordLists(t *testing.T) {
	if len(siteFirstWords) < 256 || len(siteSecondWords) < 256 {
		t.Fatalf("word lists %d and %d, want at least 256 each", len(siteFirstWords), len(siteSecondWords))
	}
	if len(siteTLDs) < 12 {
		t.Fatalf("%d top-level domains, want at least 12", len(siteTLDs))
	}
	per := float64(len(siteFirstWords)) * float64(len(siteSecondWords)) * float64(len(siteTLDs))
	total := per * float64(2+len(siteSubdomains))
	if total < 1<<24 {
		t.Fatalf("%.0f names, want at least 2^24", total)
	}
	for _, list := range [][]string{siteFirstWords, siteSecondWords, siteTLDs, siteSubdomains} {
		dup := map[string]bool{}
		for _, w := range list {
			if dup[w] {
				t.Errorf("word %q listed twice", w)
			}
			dup[w] = true
			for _, c := range w {
				if c < 'a' || c > 'z' {
					t.Errorf("word %q is not lowercase a-z", w)
				}
			}
			if strings.Contains(w, "daal") {
				t.Errorf("word %q names the app", w)
			}
		}
	}
}

func TestValidHelloName(t *testing.T) {
	for _, ok := range []string{"bluefield.com", "www.bluefield.com", "a-b.io"} {
		if err := ValidHelloName(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "1.2.3.4", "2001:db8::1", "bad_name", "Upper.com", "nodot",
		"x." + strings.Repeat("a", 63) + ".com", "mydaal.com", "www.cloudflare.com", "mirror.xtom.de", "-a.com"} {
		if err := ValidHelloName(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// STR-4: a drawn name never spells a well-known site, under any
// top-level domain and with or without the dash. A name an earlier
// build drew is still taken as a hello name.
func TestValidSiteName_RefusesWellKnownLabels(t *testing.T) {
	for _, bad := range []string{"redhat.com", "red-hat.io", "www.opensea.io", "blackrock.com",
		"api.squarespace.net", "silkroad.shop", "open-net.org"} {
		if err := ValidSiteName(bad); err == nil {
			t.Errorf("%q accepted as a site name", bad)
		}
		if err := ValidHelloName(bad); err != nil {
			t.Errorf("%q refused as a hello name: %v", bad, err)
		}
	}
	for _, ok := range []string{"bluefield.com", "www.amber-meadow.io", "quietkiosk.app"} {
		if err := ValidSiteName(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
}

// STR-4: the taken list is clean, and every label on it is one the
// words can spell (a label they cannot spell is dead weight that hides
// a typo).
func TestSiteNameTakenLabels(t *testing.T) {
	if len(siteTakenLabels) < 100 {
		t.Fatalf("%d taken labels, want the hand list", len(siteTakenLabels))
	}
	spell := map[string]bool{}
	for _, a := range siteFirstWords {
		for _, b := range siteSecondWords {
			spell[a+b] = true
		}
	}
	for l := range siteTakenLabels {
		for _, c := range l {
			if c < 'a' || c > 'z' {
				t.Errorf("taken label %q is not lowercase a-z", l)
			}
		}
		if !spell[l] {
			t.Errorf("taken label %q cannot be drawn", l)
		}
	}
}

// STR-4: words with a circumvention theme are gone. With "open" they
// spelled names like open-lantern and openbridge.
func TestSiteNameWords_NoCircumventionTheme(t *testing.T) {
	themed := map[string]bool{"lantern": true, "bridge": true, "gate": true, "door": true, "port": true,
		"refuge": true, "haven": true, "mirror": true, "socket": true, "key": true, "sanctuary": true}
	for _, list := range [][]string{siteFirstWords, siteSecondWords} {
		for _, w := range list {
			if themed[w] {
				t.Errorf("word %q is still listed", w)
			}
		}
	}
}
