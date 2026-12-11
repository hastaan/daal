package publisher

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"daal/bundle-go/bundle"
)

// The SHA-256 of each list. A change here is a change of the words every
// phone shows for every key: once a family phone has the lists, never.
const (
	englishListSHA256 = "f81faa2f3736692262e60a204370da02caf6a8462eae3457de3da352b6f80202"
	persianListSHA256 = "aa0213ed86ef5fc68d4cd14253f6aa407bc02272fc123510796180349eb609e1"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func TestCheckWordListsArePinned(t *testing.T) {
	for _, c := range []struct {
		name, body, want string
	}{
		{"en-2048.txt", englishList, englishListSHA256},
		{"fa-2048.txt", persianList, persianListSHA256},
	} {
		sum := sha256.Sum256([]byte(c.body))
		if got := hex.EncodeToString(sum[:]); got != c.want {
			t.Errorf("%s: sha256 %s, pinned %s", c.name, got, c.want)
		}
	}
}

func TestCheckWordListsShape(t *testing.T) {
	wl := DefaultWordlists()
	if len(wl.English) != 2048 || len(wl.Persian) != 2048 {
		t.Fatalf("lists not usable: en %d, fa %d words", len(wl.English), len(wl.Persian))
	}
	for _, list := range [][]string{wl.English, wl.Persian} {
		for _, w := range list {
			n := utf8.RuneCountInString(w)
			if n < 2 || n > 7 {
				t.Errorf("%q: %d letters, want 2 to 7", w, n)
			}
			for _, r := range w {
				if !unicode.IsLetter(r) {
					t.Errorf("%q: %U is not a letter", w, r)
				}
			}
		}
	}
	for _, w := range wl.English {
		if w != strings.ToLower(w) {
			t.Errorf("%q: English words are lower case", w)
		}
	}
}

// The Rust side embeds its own copy of the lists. The copies must be the
// same bytes, or a key shows other words on the publisher's screen than
// on the family's phone.
func TestRustCopiesOfCheckWordListsMatch(t *testing.T) {
	dir := filepath.Join(repoRoot(t), "client-shell", "tauri", "bundle-rs", "wordlists")
	for name, want := range map[string]string{
		"en-2048.txt": englishList, "fa-2048.txt": persianList, "STATUS": wordlistStatusFile,
	} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("read Rust copy: %v", err)
		}
		if !bytes.Equal(got, []byte(want)) {
			t.Errorf("client-shell/tauri/bundle-rs/wordlists/%s differs from bundle/go/publisher/wordlists/%s", name, name)
		}
	}
}

var approvedLine = regexp.MustCompile(`^approved \d{4}-\d{2}-\d{2} en=([0-9a-f]{64}) fa=([0-9a-f]{64})$`)

// STATUS is "candidate" until the owner approves the lists. An approval
// names the SHA-256 of both lists, so a list changed after its approval
// fails here.
func TestWordlistStatus(t *testing.T) {
	st := WordlistStatus()
	if st == WordlistStatusCandidate {
		return
	}
	m := approvedLine.FindStringSubmatch(st)
	if m == nil {
		t.Fatalf("wordlists/STATUS line 1 is %q: want %q or \"approved YYYY-MM-DD en=<sha256> fa=<sha256>\"", st, WordlistStatusCandidate)
	}
	if m[1] != englishListSHA256 || m[2] != persianListSHA256 {
		t.Fatalf("wordlists/STATUS approves other lists than the ones in the tree")
	}
}

// The shared vectors file must be what the Go renderer gives today. The
// Rust tests read the same file, so a change on one side alone fails.
func TestCheckWordVectorsFileMatchesGo(t *testing.T) {
	v, err := BuildCheckWordVectors()
	if err != nil {
		t.Fatal(err)
	}
	want, err := MarshalCheckWordVectors(v)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(repoRoot(t), filepath.FromSlash(CheckWordVectorsPath)))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s is not what the Go check words give. If the rule or a list changed on purpose, "+
			"rewrite it with bundle-rs-fixtures -check-words-out and change the Rust side to match", CheckWordVectorsPath)
	}
	if v.EnglishSHA256 != englishListSHA256 || v.PersianSHA256 != persianListSHA256 {
		t.Fatal("vectors name other lists than the pinned ones")
	}
}

// referenceIndexes reads the first 44 bits one bit at a time: an
// implementation that shares nothing with CheckWordIndexes.
func referenceIndexes(fp []byte) [4]int {
	var out [4]int
	for bit := 0; bit < 44; bit++ {
		v := int(fp[bit/8]>>(7-bit%8)) & 1
		out[bit/11] = out[bit/11]<<1 | v
	}
	return out
}

func TestCheckWordIndexesAgainstBitReader(t *testing.T) {
	edges := [][]byte{
		make([]byte, 32),
		bytes.Repeat([]byte{0xff}, 32),
		append([]byte{0, 0, 0}, bytes.Repeat([]byte{0xff}, 29)...),
		append([]byte{0xff, 0xff, 0xff}, make([]byte, 29)...),
	}
	for i := 0; i < 10000; i++ {
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			t.Fatal(err)
		}
		edges = append(edges, b)
	}
	for _, fp := range edges {
		got, err := bundle.CheckWordIndexes(fp)
		if err != nil {
			t.Fatal(err)
		}
		if want := referenceIndexes(fp); got != want {
			t.Fatalf("fingerprint %x: indexes %v, bit reader %v", fp, got, want)
		}
		for _, n := range got {
			if n < 0 || n > 2047 {
				t.Fatalf("index %d out of range", n)
			}
		}
	}
	if _, err := bundle.CheckWordIndexes(make([]byte, 5)); err == nil {
		t.Fatal("a 5-byte fingerprint must be refused")
	}
}

// RenderFingerprint (the engine's trust prompt) and CheckWordsForKey give
// the same four words, in the same order, for any key.
func TestRenderFingerprintAgreesWithCheckWordsForKey(t *testing.T) {
	for i := 0; i < 2000; i++ {
		pub := make([]byte, 32)
		if _, err := rand.Read(pub); err != nil {
			t.Fatal(err)
		}
		r, err := bundle.RenderFingerprint(bundle.PublisherFingerprint(pub), DefaultWordlists())
		if err != nil {
			t.Fatal(err)
		}
		cw, ok := CheckWordsForKey(pub)
		if !ok {
			t.Fatal("lists not usable")
		}
		if r.EN != strings.Join(cw.English[:], "-") || r.FA != strings.Join(cw.Persian[:], "-") || r.Hex != cw.FingerprintHex {
			t.Fatalf("key %x: engine %q / %q, check words %v / %v", pub, r.EN, r.FA, cw.English, cw.Persian)
		}
	}
}

// A list that is not exactly 2048 distinct words gives no words at all,
// never words that carry fewer bits.
func TestParseWordlistRefusesBadLists(t *testing.T) {
	good := englishList
	bad := map[string]string{
		"sixteen words":     strings.Repeat("alpha\n", 16),
		"no final newline":  strings.TrimSuffix(good, "\n"),
		"windows newlines":  strings.ReplaceAll(good, "\n", "\r\n"),
		"one word missing":  good[strings.Index(good, "\n")+1:],
		"one word twice":    strings.Replace(good, "absorb\n", "ability\n", 1),
		"word with a space": strings.Replace(good, "absorb\n", "ab sorb\n", 1),
		"empty line":        strings.Replace(good, "absorb\n", "\n", 1),
		"byte order mark":   "\uFEFF" + good,
	}
	if _, ok := parseWordlist(good); !ok {
		t.Fatal("the real list must parse")
	}
	for name, body := range bad {
		if _, ok := parseWordlist(body); ok {
			t.Errorf("%s: parsed, want refused", name)
		}
	}
}

// Keygen writes the real words into publisher.meta.json.
func TestKeygenWritesRealCheckWords(t *testing.T) {
	meta, err := Keygen(KeygenOptions{OutDir: t.TempDir(), Label: "t"})
	if err != nil {
		t.Fatal(err)
	}
	wl := DefaultWordlists()
	in := func(list []string, w string) bool {
		for _, x := range list {
			if x == w {
				return true
			}
		}
		return false
	}
	en := strings.Split(meta.KeyFingerprintEN, "-")
	fa := strings.Split(meta.KeyFingerprintFA, "-")
	if len(en) != 4 || len(fa) != 4 {
		t.Fatalf("want four words each, got %q / %q", meta.KeyFingerprintEN, meta.KeyFingerprintFA)
	}
	for i := range en {
		if !in(wl.English, en[i]) || !in(wl.Persian, fa[i]) {
			t.Fatalf("words not from the lists: %q / %q", meta.KeyFingerprintEN, meta.KeyFingerprintFA)
		}
	}
}

// The owner approves the lists by one line in STATUS, and after that they
// never change. So the checks that justify them, and the pairs a reader
// judged and kept, must be kept beside them: anyone with a clone can then
// check a revised list again, and STATUS says where they are.
func TestWordlistChecksAreKeptBesideTheLists(t *testing.T) {
	tools := filepath.Join("wordlists", "tools")
	for _, name := range []string{
		"en-check.py", "en-ear-ok.txt", "check.py", "ear-ok.txt",
		"RULES.md", "deny.txt", "say.txt", "build.py",
		// The words a reviewer asked the owner to weigh before approving.
		"owner-reading-notes.md",
	} {
		if _, err := os.Stat(filepath.Join(tools, name)); err != nil {
			t.Errorf("wordlists/tools/%s is missing: %v", name, err)
		}
	}
	if !strings.Contains(wordlistStatusFile, "bundle/go/publisher/wordlists/tools/") {
		t.Errorf("wordlists/STATUS does not say where the checks are kept")
	}
	for _, q := range []string{"plural, -ing and", "No person has heard a pair", "tools/owner-reading-notes.md"} {
		if !strings.Contains(wordlistStatusFile, q) {
			t.Errorf("wordlists/STATUS does not name the open question %q", q)
		}
	}
	// The kept lists pass their own checks. Skipped where there is no
	// python3, except under CI, where a skip would hide that the sound
	// checks never ran (WORDS-CHECK-SKIP); --no-dict keeps the English
	// check off the machine's own dictionary files, so the answer is the
	// same everywhere.
	py, err := exec.LookPath("python3")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("python3 not found: the word-list checks cannot run, and CI must run them")
		}
		t.Skip("python3 not found")
	}
	for _, args := range [][]string{
		{"en-check.py", "--quiet", "--no-dict"},
		{"check.py", "--quiet"},
	} {
		cmd := exec.Command(py, append([]string{"-B"}, args...)...)
		cmd.Dir = tools
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("python3 %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
}
