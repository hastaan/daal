package bundle

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
)

type Fingerprint struct {
	Hex string
}

type Wordlists struct {
	English []string
	Persian []string
}

type RenderedFingerprint struct {
	Hex    string
	EN     string
	FA     string
	Visual string
}

func PublisherFingerprint(pub []byte) Fingerprint {
	sum := sha256.Sum256(pub)
	return Fingerprint{Hex: hex.EncodeToString(sum[:])}
}

func RenderFingerprint(fp Fingerprint, wordlists Wordlists) (RenderedFingerprint, error) {
	bytes, err := hex.DecodeString(fp.Hex)
	if err != nil {
		return RenderedFingerprint{}, err
	}
	if len(bytes) < 6 {
		return RenderedFingerprint{}, fmt.Errorf("fingerprint too short")
	}
	// A list of another length gives words that carry fewer bits (or,
	// longer, words a list of 2048 never shows): refused, not wrapped
	// (FP-RENDER-ANYLEN). Every product caller passes the pinned lists.
	if len(wordlists.English) != CheckWordListSize || len(wordlists.Persian) != CheckWordListSize {
		return RenderedFingerprint{}, fmt.Errorf("check-word lists must hold %d words each (English %d, Persian %d)",
			CheckWordListSize, len(wordlists.English), len(wordlists.Persian))
	}
	return RenderedFingerprint{
		Hex:    fp.Hex,
		EN:     renderWords(bytes, wordlists.English),
		FA:     renderWords(bytes, wordlists.Persian),
		Visual: renderVisual(bytes),
	}, nil
}

// The check words. specs/fingerprint-rendering-v1.md is the rule; the
// Rust side (client-shell/tauri/bundle-rs/src/checkwords.rs) implements
// the same rule, and both read specs/test-vectors/fingerprints/
// check-words-v1.json, so a change on one side alone fails a test.
const (
	// CheckWordCount is how many words a person compares.
	CheckWordCount = 4
	// CheckWordBits is how many bits of the fingerprint each word carries.
	CheckWordBits = 11
	// CheckWordListSize is the length of every real word list (2^11).
	CheckWordListSize = 1 << CheckWordBits
)

// CheckWordIndexes returns the four 11-bit numbers taken from the first
// 44 bits of a fingerprint, most significant bit first. Both languages
// use the same four numbers, so the English and the Persian words name
// the same key bits.
func CheckWordIndexes(fp []byte) ([CheckWordCount]int, error) {
	if len(fp) < 6 {
		return [CheckWordCount]int{}, fmt.Errorf("fingerprint too short")
	}
	return [CheckWordCount]int{
		int(fp[0])<<3 | int(fp[1])>>5,
		(int(fp[1])&0x1f)<<6 | int(fp[2])>>2,
		(int(fp[2])&0x03)<<9 | int(fp[3])<<1 | int(fp[4])>>7,
		(int(fp[4])&0x7f)<<4 | int(fp[5])>>4,
	}, nil
}

// renderWords joins the four words with "-". RenderFingerprint has
// already refused a list that is not CheckWordListSize long, so every
// 11-bit index names a word. Every caller in the product takes its lists
// from publisher.DefaultWordlists, whose length and SHA-256 are pinned
// by tests.
func renderWords(bytes []byte, words []string) string {
	indexes, err := CheckWordIndexes(bytes)
	if err != nil || len(words) != CheckWordListSize {
		return ""
	}
	out := make([]string, len(indexes))
	for i, idx := range indexes {
		out[i] = words[idx]
	}
	return strings.Join(out, "-")
}

func renderVisual(bytes []byte) string {
	palette := []string{"#1b1b1b", "#0072b2", "#e69f00", "#009e73", "#cc79a7"}
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" width="50" height="50">`)
	for i := 0; i < 25; i++ {
		color := palette[int(bytes[i%len(bytes)])%len(palette)]
		x := (i % 5) * 10
		y := (i / 5) * 10
		b.WriteString(fmt.Sprintf(`<rect x="%d" y="%d" width="10" height="10" fill="%s"/>`, x, y, color))
	}
	b.WriteString(`</svg>`)
	return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(b.String()))
}
