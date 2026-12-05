package fakeworld

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"daal/bundle-go/bundle"
	"daal/bundle-go/fullnote"
	"daal/publisher/deploy/cli"
	"daal/publisher/deploy/cloudflare"
	"daal/publisher/deploy/freshness"
	"daal/publisher/deploy/freshness/backends/gittag"
)

// net/http reads the proxy settings once per process, and crypto/x509
// reads SSL_CERT_FILE once. So every test here that goes through the
// proxy shares one world, made on first use and set in the process's
// environment for good.
var (
	shared     *World
	sharedErr  error
	sharedOnce sync.Once
	sharedDir  string
)

func world(t *testing.T) *World {
	t.Helper()
	sharedOnce.Do(func() {
		if sharedDir, sharedErr = os.MkdirTemp("", "fakeworld-test-"); sharedErr != nil {
			return
		}
		if shared, sharedErr = New(sharedDir, "tok-e2e", []string{"anytls"}); sharedErr != nil {
			return
		}
		for _, kv := range shared.Env() {
			k, v, _ := strings.Cut(kv, "=")
			os.Setenv(k, v)
		}
	})
	if sharedErr != nil {
		t.Fatal(sharedErr)
	}
	return shared
}

func TestMain(m *testing.M) {
	code := m.Run()
	if shared != nil {
		shared.Close()
	}
	if sharedDir != "" {
		os.RemoveAll(sharedDir)
	}
	os.Exit(code)
}

// The listing verbs against an account that has nothing in it, through
// the real hcloud client and this package's proxy. The app reads their
// stdout as a JSON array; `null` (a nil slice) used to fail that parse
// and blocked the "use a server I already own" step for a new account.
func TestEmptyAccountListsAsAnEmptyArrayNotNull(t *testing.T) {
	w := world(t)
	dir := t.TempDir()
	tok := filepath.Join(dir, "tok")
	if err := os.WriteFile(tok, []byte("tok-e2e"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfBefore := w.State().CloudflareFetches
	for _, verb := range [][]string{
		{"list-servers", "--provider", "hetzner", "--token-file", tok},
		// No such region in the fake's price list: nothing is sold there.
		{"list-server-types", "--provider", "hetzner", "--region", "ash", "--token-file", tok},
	} {
		var out, errb bytes.Buffer
		if rc := cli.Run(verb, &out, &errb); rc != 0 {
			t.Fatalf("%s rc=%d: %s", verb[0], rc, errb.String())
		}
		if got := strings.TrimSpace(out.String()); got != "[]" {
			t.Errorf("%s on an empty account printed %q, want []", verb[0], got)
		}
	}
	if st := w.State(); len(st.Unmodelled) != 0 || len(st.Requests) == 0 || st.CloudflareFetches != cfBefore {
		t.Fatalf("the calls must reach the fake and only modelled endpoints: %+v", st)
	}

	// Cloudflare's published ranges are modelled and counted, so a test
	// can prove a verb did or did not contact Cloudflare. The fetch is
	// the product's own, through the same proxy as the rest.
	r, err := cloudflare.FetchEdgeRanges(context.Background(), cloudflare.NewHTTPSEdgeRangeFetcher(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(r.V4, ",") != strings.Join(CloudflareRangesV4, ",") || strings.Join(r.V6, ",") != strings.Join(CloudflareRangesV6, ",") {
		t.Fatalf("ranges = %+v", r)
	}
	if st := w.State(); st.CloudflareFetches != cfBefore+2 || len(st.Unmodelled) != 0 {
		t.Fatalf("state = %+v", st)
	}
}

// ---- the shared vector (specs/update-ladder-v2.md §6.8) -------------

const vectorDir = "../../freshness/testdata/notes-only-v1"

type vectorInputs struct {
	NowUnix         int64  `json:"now_unix"`
	Epoch           uint64 `json:"epoch"`
	Sequence        uint64 `json:"sequence"`
	NotAfter        string `json:"not_after"`
	PublisherPubHex string `json:"publisher_pub_hex"`
	UpdateAudience  string `json:"update_audience"`
	UpdateSecretHex string `json:"update_secret_hex"`
	Pack            struct {
		File        string `json:"file"`
		SHA256      string `json:"sha256"`
		RelayPackID string `json:"relay_pack_id"`
	} `json:"pack"`
}

func vector(t *testing.T) (vectorInputs, bundle.UpdateSecret) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(vectorDir, "inputs.json"))
	if err != nil {
		t.Fatalf("the shared vector is missing (lane 1A makes it): %v", err)
	}
	var in vectorInputs
	if err := json.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	u, err := hex.DecodeString(in.UpdateSecretHex)
	if err != nil || len(u) != bundle.UpdateSecretLen {
		t.Fatalf("inputs.json: update secret: %v", err)
	}
	s := bundle.UpdateSecret{Audience: in.UpdateAudience}
	copy(s.Secret[:], u)
	return in, s
}

func vectorFile(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(vectorDir, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func readVectorNote(in vectorInputs, u bundle.UpdateSecret, n []byte) NoteReading {
	return ReadFullNote(NoteRead{
		N: n, Secret: base64.StdEncoding.EncodeToString(u.Secret[:]), Audience: u.Audience,
		PublisherPubHex: in.PublisherPubHex, RelayPackID: in.Pack.RelayPackID, NowUnix: in.NowUnix,
	})
}

// reseal is the vector's container with its members changed, sealed
// again under u at the vector's epoch: what a writer that got one part
// wrong would have put in n.
func reseal(t *testing.T, in vectorInputs, u bundle.UpdateSecret, change func(m map[string]string)) []byte {
	t.Helper()
	var m map[string]string
	if err := json.Unmarshal(vectorFile(t, "container.json"), &m); err != nil {
		t.Fatal(err)
	}
	change(m)
	c, _ := json.Marshal(m)
	sealed, err := fullnote.Seal(u.Secret, bundle.NoteCarrierGitTag, in.Epoch, c, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return gittag.RenderNote(bundle.EncodeFullNoteText(sealed))
}

// vectorKey is the vector's publisher root key (seed 00 01 … 1f), a
// published test value that signs nothing real.
func vectorKey() ed25519.PrivateKey {
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i)
	}
	return ed25519.NewKeyFromSeed(seed)
}

// The reader this package gives the app's end-to-end test calls the
// vector's note real, and calls every way of getting it wrong not
// real. This is what makes "a filler note fails the test" true.
func TestReadFullNote_RealOnlyForARealNotesOnlyNote(t *testing.T) {
	in, u := vector(t)

	got := readVectorNote(in, u, vectorFile(t, "note.txt"))
	if !got.Real || !got.NotesOnly || !got.PackMatches || !got.PackVerified || got.Epoch != in.Epoch ||
		got.CurrentBundleSHA256 != in.Pack.SHA256 || got.Sequence != in.Sequence || got.NotAfter != in.NotAfter {
		t.Fatalf("the vector's note: %+v", got)
	}

	// Filler, as the writer makes it when it has no container.
	filler, err := gittag.NoteFile(gittag.PublishInput{Owner: "famowner", Repo: "abcdefghijkl", Secret: u, Seq: 1,
		Now: time.Unix(in.NowUnix, 0)})
	if err != nil {
		t.Fatal(err)
	}
	if r := readVectorNote(in, u, filler); r.Real || r.Why != "did_not_open" {
		t.Fatalf("filler read as %+v", r)
	}

	// Another secret, another publisher, another pack id.
	other := u
	other.Secret[0] ^= 1
	if r := readVectorNote(in, other, vectorFile(t, "note.txt")); r.Real || r.Why != "did_not_open" {
		t.Fatalf("another secret: %+v", r)
	}
	wrongPub := in
	wrongPub.PublisherPubHex = strings.Repeat("ab", 32)
	if r := readVectorNote(wrongPub, u, vectorFile(t, "note.txt")); r.Real || r.Why != "document_refused" {
		t.Fatalf("another publisher: %+v", r)
	}
	wrongID := in
	wrongID.Pack.RelayPackID = "rp-not-this-one"
	if r := readVectorNote(wrongID, u, vectorFile(t, "note.txt")); r.Real || r.Why != "document_refused" {
		t.Fatalf("another pack id: %+v", r)
	}
	// Past not_after. With the vector's own document no clock reaches
	// this branch: the note stops opening (two weeks on) before its
	// document ends. So a notes-only document with a one-hour life, same
	// pack, sealed in the same week: it opens and reads real inside the
	// hour, and is refused for its expiry only after it.
	pack := vectorFile(t, "pack.sbp")
	short, err := freshness.Build(freshness.BuildOpts{RelayPackID: in.Pack.RelayPackID, Sequence: in.Sequence + 1,
		BundleBytes: pack, PublisherPubHex: in.PublisherPubHex, LastModified: time.Unix(in.NowUnix, 0), TTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	shortSigned, err := freshness.Sign(short, vectorKey())
	if err != nil {
		t.Fatal(err)
	}
	shortNote := reseal(t, in, u, func(m map[string]string) {
		m["freshness"] = base64.StdEncoding.EncodeToString(shortSigned)
	})
	inside := in
	inside.NowUnix += 30 * 60
	if r := readVectorNote(inside, u, shortNote); !r.Real {
		t.Fatalf("a one-hour document inside its hour: %+v", r)
	}
	late := in
	late.NowUnix += 2 * 3600
	if r := readVectorNote(late, u, shortNote); r.Real || r.Why != "document_refused" || !strings.Contains(r.DocumentError, "expired") {
		t.Fatalf("an expired document: %+v", r)
	}

	// The container without its pack, and with other bytes as the pack.
	if r := readVectorNote(in, u, reseal(t, in, u, func(m map[string]string) { delete(m, "pack") })); r.Real || r.Why != "no_pack" {
		t.Fatalf("no pack: %+v", r)
	}
	if r := readVectorNote(in, u, reseal(t, in, u, func(m map[string]string) {
		m["pack"] = base64.StdEncoding.EncodeToString([]byte("not the pack"))
	})); r.Real || r.Why != "pack_mismatch" {
		t.Fatalf("other pack bytes: %+v", r)
	}
	// No document at all, and a slot that is not the note's name.
	if r := readVectorNote(in, u, reseal(t, in, u, func(m map[string]string) { onlyKindAndSlot(m) })); r.Real {
		t.Fatalf("an empty container: %+v", r)
	}
	if r := readVectorNote(in, u, reseal(t, in, u, func(m map[string]string) { m["slot"] = "aaaaaaaaaaaaaaaa" })); r.Real || r.Why != "slot_mismatch" {
		t.Fatalf("the app's placeholder slot: %+v", r)
	}

	// A document that names an address is not a notes-only one, even
	// with the right pack beside it.
	doc, err := freshness.Build(freshness.BuildOpts{RelayPackID: in.Pack.RelayPackID, Sequence: in.Sequence + 1,
		BundleBytes: pack, CurrentSignedURL: "https://pack.invalid/p.sbp", PublisherPubHex: in.PublisherPubHex,
		LastModified: time.Unix(in.NowUnix, 0), TTL: 72 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	signed, err := freshness.Sign(doc, vectorKey())
	if err != nil {
		t.Fatal(err)
	}
	r := readVectorNote(in, u, reseal(t, in, u, func(m map[string]string) {
		m["freshness"] = base64.StdEncoding.EncodeToString(signed)
	}))
	if r.Real || r.Why != "document_names_an_address" || !r.DocumentVerified {
		t.Fatalf("a document with an address: %+v", r)
	}
}

func onlyKindAndSlot(m map[string]string) {
	for k := range m {
		if k != "kind" && k != "slot" {
			delete(m, k)
		}
	}
}

// The helper reaches GitHub through this world with no base address
// flag (§6.6): note-gittag check and publish, in process, through the
// proxy and the test CA. The file n the fake received is the vector's
// note.txt byte for byte, and the reader calls it real.
func TestNoteGitTagReachesTheFakeGitHubWithNoFlag(t *testing.T) {
	w := world(t)
	in, u := vector(t)
	const token, login, repo = "fakeworld-github-token-0001", "famowner", "abcdefghijkl"
	w.AddGitHubToken(token, login)
	hetznerBefore := len(w.State().Requests)
	dir := t.TempDir()

	run := func(verb string, creds map[string]any) map[string]any {
		t.Helper()
		f := filepath.Join(dir, verb+".json")
		b, _ := json.Marshal(creds)
		if err := os.WriteFile(f, b, 0o600); err != nil {
			t.Fatal(err)
		}
		var out, errb bytes.Buffer
		rc := cli.Run([]string{"note-gittag", verb, "--creds-file", f}, &out, &errb)
		var v map[string]any
		_ = json.Unmarshal(out.Bytes(), &v)
		if rc != 0 || v["ok"] != true {
			t.Fatalf("note-gittag %s rc=%d: %s %s", verb, rc, out.String(), errb.String())
		}
		return v
	}

	if v := run("check", map[string]any{"token": token}); v["verdict"] != "ok" || v["login"] != login {
		t.Fatalf("check: %v", v)
	}
	cpath := filepath.Join(dir, "container.json")
	if err := os.WriteFile(cpath, vectorFile(t, "container-app.json"), 0o600); err != nil {
		t.Fatal(err)
	}
	v := run("publish", map[string]any{
		"token": token, "owner": login, "repo": repo,
		"update_secret": base64.StdEncoding.EncodeToString(u.Secret[:]), "update_audience": u.Audience,
		"container_path": cpath, "seq": 1,
		"now": time.Unix(in.NowUnix, 0).UTC().Format(time.RFC3339),
	})
	if v["changed"] != true || v["full"] != "reveal" {
		t.Fatalf("publish: %v", v)
	}

	notes := w.GitHubNotes(login, repo)
	if len(notes) != 1 || notes[0].Seq != 1 {
		t.Fatalf("notes = %+v", notes)
	}
	if !bytes.Equal(notes[0].N, vectorFile(t, "note.txt")) {
		t.Fatalf("n is not the vector's note.txt (%d bytes)", len(notes[0].N))
	}
	if r := readVectorNote(in, u, notes[0].N); !r.Real {
		t.Fatalf("the note the fake received: %+v", r)
	}

	st := w.State()
	if len(st.Unmodelled) != 0 || len(st.Requests) != hetznerBefore || len(st.GitHubRequests) == 0 {
		t.Fatalf("state = %+v", st)
	}
	for _, c := range st.GitHubRequests {
		if strings.Contains(c, token) {
			t.Fatal("a token reached a recorded path")
		}
	}
	t.Logf("%d GitHub calls for one check and one publish", len(st.GitHubRequests))
}
