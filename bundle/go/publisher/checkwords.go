package publisher

import (
	"crypto/sha256"
	_ "embed"
	"strings"
	"sync"

	"daal/bundle-go/bundle"
)

// The two check-word lists. specs/fingerprint-rendering-v1.md says how a
// key becomes four words. These files are the source; the Rust side
// keeps byte-equal copies in client-shell/tauri/bundle-rs/wordlists/, and
// checkwords_test.go fails when the copies differ or a SHA-256 moves.
//
// A list may not change once a family phone has it: the same key would
// then show other words. wordlists/STATUS says whether the lists are
// still candidates.

//go:embed wordlists/en-2048.txt
var englishList string

//go:embed wordlists/fa-2048.txt
var persianList string

//go:embed wordlists/STATUS
var wordlistStatusFile string

// WordlistStatusCandidate is line 1 of wordlists/STATUS while the lists
// may still change. A release check for a family build refuses while the
// status is this value.
const WordlistStatusCandidate = "candidate"

// WordlistStatus returns line 1 of wordlists/STATUS: "candidate" until
// the owner approves both lists, then "approved <date> en=<sha> fa=<sha>".
func WordlistStatus() string {
	line, _, _ := strings.Cut(wordlistStatusFile, "\n")
	return strings.TrimSpace(line)
}

var (
	wordlistsOnce sync.Once
	wordlists     bundle.Wordlists
)

// DefaultWordlists returns the 2048-word English and Persian lists every
// part of the product renders check words with. If an embedded file were
// not exactly 2048 distinct words, the lists come back empty and every
// screen shows no words rather than words that carry fewer bits. The
// tests make sure that never ships.
func DefaultWordlists() bundle.Wordlists {
	wordlistsOnce.Do(func() {
		en, okEN := parseWordlist(englishList)
		fa, okFA := parseWordlist(persianList)
		if okEN && okFA {
			wordlists = bundle.Wordlists{English: en, Persian: fa}
		}
	})
	// A copy of the slice headers is enough: callers only read.
	return wordlists
}

func defaultWordlists() bundle.Wordlists { return DefaultWordlists() }

// parseWordlist reads one word per line, each line ending in "\n".
func parseWordlist(body string) ([]string, bool) {
	if !strings.HasSuffix(body, "\n") || strings.ContainsAny(body, "\r\uFEFF") {
		return nil, false
	}
	words := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
	if len(words) != bundle.CheckWordListSize {
		return nil, false
	}
	seen := make(map[string]bool, len(words))
	for _, w := range words {
		if w == "" || seen[w] || strings.ContainsAny(w, " \t-\u200c") {
			return nil, false
		}
		seen[w] = true
	}
	return words, true
}

// CheckWords is the four words for one publisher key, in both languages.
type CheckWords struct {
	FingerprintHex string
	English        [bundle.CheckWordCount]string
	Persian        [bundle.CheckWordCount]string
}

// CheckWordsForKey returns the check words for a 32-byte Ed25519 public
// key. ok is false when the lists are not usable (see DefaultWordlists).
func CheckWordsForKey(pub []byte) (CheckWords, bool) {
	sum := sha256.Sum256(pub)
	idx, err := bundle.CheckWordIndexes(sum[:])
	wl := DefaultWordlists()
	if err != nil || len(wl.English) != bundle.CheckWordListSize || len(wl.Persian) != bundle.CheckWordListSize {
		return CheckWords{}, false
	}
	out := CheckWords{FingerprintHex: bundle.PublisherFingerprint(pub).Hex}
	for i, n := range idx {
		out.English[i] = wl.English[n]
		out.Persian[i] = wl.Persian[n]
	}
	return out, true
}
