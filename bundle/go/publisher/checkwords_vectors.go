package publisher

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"daal/bundle-go/bundle"
)

// CheckWordVectorsPath is where the shared check-word vectors live,
// relative to the repository root. The Go test and the Rust tests both
// read this one file. Rewrite it with
//
//	cd bundle/go && go run ./cmd/bundle-rs-fixtures -check-words-out ../../specs/test-vectors/fingerprints/check-words-v1.json
const CheckWordVectorsPath = "specs/test-vectors/fingerprints/check-words-v1.json"

// CheckWordSweepCount is how many generated keys the sweep covers.
const CheckWordSweepCount = 10000

// CheckWordVectorCase is one pinned input and the words it must give.
type CheckWordVectorCase struct {
	Name           string   `json:"name"`
	PublicKeyHex   string   `json:"public_key_hex,omitempty"`
	FingerprintHex string   `json:"fingerprint_hex"`
	Indexes        []int    `json:"indexes"`
	English        []string `json:"en"`
	Persian        []string `json:"fa"`
}

// CheckWordSweep pins the words of many generated keys with one hash.
type CheckWordSweep struct {
	Count     int    `json:"count"`
	KeyRule   string `json:"key_rule"`
	LineRule  string `json:"line_rule"`
	SHA256Hex string `json:"sha256"`
	FirstLine string `json:"first_line"`
}

// CheckWordVectors is the whole vectors file.
type CheckWordVectors struct {
	Spec             string                `json:"spec"`
	Note             string                `json:"note"`
	EnglishSHA256    string                `json:"en_sha256"`
	PersianSHA256    string                `json:"fa_sha256"`
	FingerprintCases []CheckWordVectorCase `json:"fingerprint_cases"`
	KeyCases         []CheckWordVectorCase `json:"key_cases"`
	Sweep            CheckWordSweep        `json:"sweep"`
}

const (
	sweepKeyPrefix = "daal check words v1 sweep "
	sweepKeyRule   = `public key i (i = 0 .. count-1) is SHA-256 of the ASCII text "daal check words v1 sweep " followed by i in decimal`
	sweepLineRule  = `for each key, in order: fingerprint hex, a space, the four indexes in decimal separated by spaces, a space, the English words joined by "-", a space, the Persian words joined by "-", then "\n"; sha256 is over all lines`
)

// BuildCheckWordVectors computes the vectors from the Go renderer and
// the embedded lists. The test compares the result with the file in the
// tree; the Rust tests read the same file.
func BuildCheckWordVectors() (CheckWordVectors, error) {
	wl := DefaultWordlists()
	if len(wl.English) != bundle.CheckWordListSize || len(wl.Persian) != bundle.CheckWordListSize {
		return CheckWordVectors{}, fmt.Errorf("check-word lists are not usable")
	}
	enSum := sha256.Sum256([]byte(englishList))
	faSum := sha256.Sum256([]byte(persianList))
	v := CheckWordVectors{
		Spec:          "specs/fingerprint-rendering-v1.md",
		Note:          "Written by bundle/go/cmd/bundle-rs-fixtures -check-words-out. Read by bundle/go/publisher/checkwords_test.go, client-shell/tauri/bundle-rs/tests/check_words.rs and client-shell/tauri/daal-wizard/src/publisher_key.rs. Words come from lists that are still candidates (bundle/go/publisher/wordlists/STATUS).",
		EnglishSHA256: hex.EncodeToString(enSum[:]),
		PersianSHA256: hex.EncodeToString(faSum[:]),
	}

	fpCases := []struct{ name, fp string }{
		{"all zero", strings.Repeat("00", 32)},
		{"all ones", strings.Repeat("ff", 32)},
		{"first three bytes zero, rest ones", "000000" + strings.Repeat("ff", 29)},
		{"top bit only", "80" + strings.Repeat("00", 31)},
		{"bit 44 only", "0000000000" + "10" + strings.Repeat("00", 26)},
		{"bits after 44 do not count", "0000000000" + "0f" + strings.Repeat("ff", 26)},
		{"counting bytes", "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"},
		{"indexes 1 2 3 2046", packIndexes([4]int{1, 2, 3, 2046}) + strings.Repeat("a5", 26)},
		{"indexes 2047 0 2047 0", packIndexes([4]int{2047, 0, 2047, 0}) + strings.Repeat("5a", 26)},
	}
	for _, c := range fpCases {
		raw, err := hex.DecodeString(c.fp)
		if err != nil {
			return CheckWordVectors{}, err
		}
		cs, err := vectorCase(c.name, raw, wl)
		if err != nil {
			return CheckWordVectors{}, err
		}
		v.FingerprintCases = append(v.FingerprintCases, cs)
	}

	keyCases := []struct{ name, pub string }{
		{"key all zero", strings.Repeat("00", 32)},
		{"key all ones", strings.Repeat("ff", 32)},
		{"key of sevens (the old test-rendering.json key)", strings.Repeat("07", 32)},
		{"RFC 8032 test 1 public key", "d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a"},
		// Found by search: its fingerprint starts with three zero bytes.
		{"key whose fingerprint starts with three zero bytes", "3c749b2681900a232068946f21b70a19d46d5ecaeed1798598e9ba7f1857dbfd"},
	}
	for _, c := range keyCases {
		pub, err := hex.DecodeString(c.pub)
		if err != nil {
			return CheckWordVectors{}, err
		}
		sum := sha256.Sum256(pub)
		cs, err := vectorCase(c.name, sum[:], wl)
		if err != nil {
			return CheckWordVectors{}, err
		}
		cs.PublicKeyHex = c.pub
		v.KeyCases = append(v.KeyCases, cs)
	}

	h := sha256.New()
	for i := 0; i < CheckWordSweepCount; i++ {
		line, err := SweepLine(i)
		if err != nil {
			return CheckWordVectors{}, err
		}
		if i == 0 {
			v.Sweep.FirstLine = strings.TrimSuffix(line, "\n")
		}
		h.Write([]byte(line))
	}
	v.Sweep.Count = CheckWordSweepCount
	v.Sweep.KeyRule = sweepKeyRule
	v.Sweep.LineRule = sweepLineRule
	v.Sweep.SHA256Hex = hex.EncodeToString(h.Sum(nil))
	return v, nil
}

// SweepLine is line i of the sweep, as sweepLineRule describes.
func SweepLine(i int) (string, error) {
	pub := sha256.Sum256([]byte(fmt.Sprintf("%s%d", sweepKeyPrefix, i)))
	words, ok := CheckWordsForKey(pub[:])
	if !ok {
		return "", fmt.Errorf("check-word lists are not usable")
	}
	fp := sha256.Sum256(pub[:])
	idx, err := bundle.CheckWordIndexes(fp[:])
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s %d %d %d %d %s %s\n", words.FingerprintHex, idx[0], idx[1], idx[2], idx[3],
		strings.Join(words.English[:], "-"), strings.Join(words.Persian[:], "-")), nil
}

// MarshalCheckWordVectors writes the file the way it is kept in the tree.
func MarshalCheckWordVectors(v CheckWordVectors) ([]byte, error) {
	body, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(body, '\n'), nil
}

func vectorCase(name string, fp []byte, wl bundle.Wordlists) (CheckWordVectorCase, error) {
	idx, err := bundle.CheckWordIndexes(fp)
	if err != nil {
		return CheckWordVectorCase{}, err
	}
	cs := CheckWordVectorCase{Name: name, FingerprintHex: hex.EncodeToString(fp), Indexes: idx[:]}
	for _, n := range idx {
		cs.English = append(cs.English, wl.English[n])
		cs.Persian = append(cs.Persian, wl.Persian[n])
	}
	return cs, nil
}

// packIndexes writes four 11-bit numbers as the first six bytes of a
// fingerprint (the last four bits of byte 6 are zero). Used only to
// build vectors that hit chosen list positions.
func packIndexes(idx [4]int) string {
	var acc uint64
	for _, n := range idx {
		acc = acc<<11 | uint64(n&0x7ff)
	}
	acc <<= 4 // 44 bits into 48
	b := make([]byte, 6)
	for i := 5; i >= 0; i-- {
		b[i] = byte(acc)
		acc >>= 8
	}
	return hex.EncodeToString(b)
}
