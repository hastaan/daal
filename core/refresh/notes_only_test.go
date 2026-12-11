package refresh

// The reader of specs/update-ladder-v2.md §6.1 (P1 to P6) and §6.3 (life
// by source, the 30-day date check), with documents this test signs. The
// shared vector of §6.8 is read in notes_only_vector_test.go.

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"daal/core/bootstrap"
)

// signRawDoc signs a document given as a map, so a test can leave a
// member out altogether.
func signRawDoc(t *testing.T, m map[string]any, priv ed25519.PrivateKey) []byte {
	t.Helper()
	delete(m, "signature_hex")
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	body, err := canonicalRawExcluding(raw, "signature_hex")
	if err != nil {
		t.Fatal(err)
	}
	m["signature_hex"] = hex.EncodeToString(ed25519.Sign(priv, body))
	raw, _ = json.Marshal(m)
	out, err := canonicalRawExcluding(raw, "")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// P1: an empty current_signed_url verifies, and so does a document that
// leaves the member out; a value that is not empty is still held to https.
func TestVerify_NotesOnlyDocument(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	opts := FreshnessVerifyOpts{PublisherRootPub: pub, Now: now, ExpectRelayPackID: "rp-1"}

	d := baseDoc(pub, now)
	d.CurrentSignedURL = ""
	doc, err := VerifyFreshnessDocument(signFreshnessDoc(t, d, priv), opts)
	if err != nil || !doc.IsNotesOnly() {
		t.Fatalf("empty address: %v (notes-only %v)", err, doc.IsNotesOnly())
	}

	var m map[string]any
	raw, _ := json.Marshal(baseDoc(pub, now))
	_ = json.Unmarshal(raw, &m)
	delete(m, "current_signed_url")
	doc, err = VerifyFreshnessDocument(signRawDoc(t, m, priv), opts)
	if err != nil || !doc.IsNotesOnly() {
		t.Fatalf("missing member: %v", err)
	}

	for _, bad := range []string{"http://frp.example.com/p.sbp", "https:///p.sbp", "ftp://x/y", "not a url"} {
		d := baseDoc(pub, now)
		d.CurrentSignedURL = bad
		if _, err := VerifyFreshnessDocument(signFreshnessDoc(t, d, priv), opts); err == nil {
			t.Errorf("address %q accepted", bad)
		}
	}
	if (&FreshnessDocument{CurrentSignedURL: "https://a.example.com/p"}).IsNotesOnly() {
		t.Error("a document with an address reads as notes-only")
	}
}

// §6.3, life by source: 96 hours from a mirror or the Google channel (and
// for a caller that leaves MaxLife zero), 384 from a full note. Both dates
// are the document's own, so the clock plays no part.
func TestVerify_LifeBySource(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	sign := func(life time.Duration) []byte {
		d := baseDoc(pub, now)
		d.NotAfter = now.Add(life).Format(time.RFC3339)
		return signFreshnessDoc(t, d, priv)
	}
	cases := []struct {
		life, max time.Duration
		ok        bool
	}{
		{96 * time.Hour, 0, true},
		{97 * time.Hour, 0, false},
		{96 * time.Hour, MirrorDocumentMaxLife, true},
		{97 * time.Hour, MirrorDocumentMaxLife, false},
		{384 * time.Hour, NoteDocumentMaxLife, true},
		{385 * time.Hour, NoteDocumentMaxLife, false},
		{385 * time.Hour, MirrorDocumentMaxLife, false},
		{87600 * time.Hour, NoteDocumentMaxLife, false},
	}
	for _, c := range cases {
		_, err := VerifyFreshnessDocument(sign(c.life), FreshnessVerifyOpts{
			PublisherRootPub: pub, Now: now, ExpectRelayPackID: "rp-1", MaxLife: c.max})
		if c.ok && err != nil {
			t.Errorf("life %s, limit %s: refused: %v", c.life, c.max, err)
		}
		if !c.ok && (!errors.Is(err, ErrFreshnessLifeTooLong) || !isVerificationError(err)) {
			t.Errorf("life %s, limit %s: got %v, want a verification error ErrFreshnessLifeTooLong", c.life, c.max, err)
		}
	}
}

// §6.3, the date check: a document dated up to 30 days after the phone's
// clock is accepted, one dated 31 days after is refused.
func TestVerify_DateAhead(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	sign := func(ahead time.Duration) []byte {
		d := baseDoc(pub, now.Add(ahead))
		return signFreshnessDoc(t, d, priv)
	}
	opts := FreshnessVerifyOpts{PublisherRootPub: pub, Now: now, ExpectRelayPackID: "rp-1"}
	if _, err := VerifyFreshnessDocument(sign(30*24*time.Hour), opts); err != nil {
		t.Fatalf("30 days ahead: %v", err)
	}
	_, err := VerifyFreshnessDocument(sign(31*24*time.Hour), opts)
	if !errors.Is(err, ErrFreshnessFromFuture) || !isVerificationError(err) {
		t.Fatalf("31 days ahead: %v", err)
	}
}

// P6, the rule itself.
func TestCheckFreshnessSequence_HighWaterPack(t *testing.T) {
	X, Y, Z := repeatHex("aa"), repeatHex("bb"), repeatHex("cc")
	cases := []struct {
		name            string
		docSeq          uint64
		docBundle       string
		minSeq          uint64
		have, highWater string
		ok              bool
	}{
		{"higher sequence, any pack", 11, Z, 10, Y, X, true},
		{"lower sequence", 9, X, 10, X, X, false},
		{"equal, the installed pack", 10, Y, 10, Y, X, true},
		{"equal, the recorded pack", 10, X, 10, Y, X, true},
		{"equal, another pack", 10, Z, 10, Y, X, false},
		{"equal, never applied, the recorded pack", 10, X, 10, "", X, true},
		{"equal, never applied, another pack", 10, Z, 10, "", X, false},
		{"equal, older record, installed pack", 10, Y, 10, Y, "", true},
		{"equal, older record, another pack", 10, Z, 10, Y, "", false},
		{"equal, older record, never applied", 10, Z, 10, "", "", true},
	}
	for _, c := range cases {
		err := checkFreshnessSequence(c.docSeq, c.docBundle, c.minSeq, c.have, c.highWater)
		if (err == nil) != c.ok {
			t.Errorf("%s: err %v", c.name, err)
		}
		if err != nil && !errors.Is(err, ErrFreshnessRollback) {
			t.Errorf("%s: %v is not a rollback", c.name, err)
		}
	}
}

// P3 and P5 from an ordinary mirror: a notes-only document is a bare
// document there, with no pack beside it. The source holds nothing: no
// "rejected", no dial for the pack, and nothing stored, above all not the
// high-water mark.
func TestNotesOnly_FromAMirrorWithoutThePackIsNothing(t *testing.T) {
	eps := []string{"https://a.example.com/f.json", "https://b.example.com/f.json"}
	r, store, sf, pub, priv := newRelayFixture(t, eps)
	doc := servedDoc(t, pub, priv, func(d *FreshnessDocument) {
		d.Sequence = 50
		d.CurrentBundleSHA256 = repeatHex("ab")
		d.CurrentSignedURL = ""
	})
	for _, e := range eps {
		sf.bodies[e] = doc
	}
	before := r.loadRecord("rp-1")
	res, err := r.Refresh(context.Background(), "rp-1")
	if !errors.Is(err, errChannelEmpty) || res.Outcome != OutcomeFreshnessUnreachable || res.Applied {
		t.Fatalf("res %+v err %v", res, err)
	}
	if got := sf.tried(); len(got) != len(eps) {
		t.Fatalf("asked %v: only the two mirrors may be asked", got)
	}
	rec := r.loadRecord("rp-1")
	if rec.HighWaterSequence != before.HighWaterSequence || rec.HighWaterBundleSHA256 != "" || len(rec.Mirrors) != 0 {
		t.Fatalf("the document was kept: %+v", rec)
	}
	if store.saveCalls != 0 {
		t.Fatal("something was imported")
	}
}

// P2(a): a notes-only document that names the pack the phone runs is the
// ordinary unchanged answer.
func TestNotesOnly_NamingTheRunningPackIsUnchanged(t *testing.T) {
	eps := []string{"https://a.example.com/f.json", "https://b.example.com/f.json"}
	r, _, sf, pub, priv := newRelayFixture(t, eps)
	running := repeatHex("cd")
	r.saveRecord("rp-1", freshnessRecord{V: 1, CurrentBundleSHA256: running, HighWaterSequence: 10,
		HighWaterBundleSHA256: running})
	doc := servedDoc(t, pub, priv, func(d *FreshnessDocument) {
		d.Sequence = 60
		d.CurrentBundleSHA256 = running
		d.CurrentSignedURL = ""
	})
	for _, e := range eps {
		sf.bodies[e] = doc
	}
	res, err := r.Refresh(context.Background(), "rp-1")
	if err != nil || res.Outcome != OutcomeFreshnessUnchanged {
		t.Fatalf("res %+v err %v", res, err)
	}
	if rec := r.loadRecord("rp-1"); rec.HighWaterSequence != 60 || rec.HighWaterBundleSHA256 != running {
		t.Fatalf("record %+v", rec)
	}
}

// §6.11, last paragraph: a verified document whose mirror list is empty
// does not replace the stored mirror set.
func TestNotesOnly_EmptyMirrorListKeepsTheStoredSet(t *testing.T) {
	eps := []string{"https://a.example.com/f.json", "https://b.example.com/f.json"}
	r, _, sf, pub, priv := newRelayFixture(t, eps)
	running := repeatHex("cd")
	stored := []FreshnessMirror{
		{Provider: "ghpages", URL: "https://c.example.com/f.json"},
		{Provider: "r2", URL: "https://d.example.com/f.json"},
	}
	r.saveRecord("rp-1", freshnessRecord{V: 1, CurrentBundleSHA256: running, Mirrors: stored})
	doc := servedDoc(t, pub, priv, func(d *FreshnessDocument) {
		d.CurrentBundleSHA256 = running
		d.Mirrors = []FreshnessMirror{}
	})
	for _, e := range eps {
		sf.bodies[e] = doc
	}
	if res, err := r.Refresh(context.Background(), "rp-1"); err != nil || res.Outcome != OutcomeFreshnessUnchanged {
		t.Fatalf("res %+v err %v", res, err)
	}
	if got := r.loadRecord("rp-1").Mirrors; len(got) != 2 || got[0] != stored[0] || got[1] != stored[1] {
		t.Fatalf("stored set replaced: %+v", got)
	}
}

// P2(b) and P4 on the Google channel: a notes-only document with its pack
// in the container is applied with no download; without the pack it is
// handled like the empty container, and nothing else in that container
// (here a standby key) is used.
func TestNotesOnly_GoogleContainer(t *testing.T) {
	now := time.Now().UTC()
	t.Run("with the pack", func(t *testing.T) {
		r, store, sf, fr, pub, priv := googleFixture(t, threeMirrors)
		packBody := makePackSBP(t, pub, priv, []string{"r-1"}, now)
		doc := servedDoc(t, pub, priv, func(d *FreshnessDocument) {
			d.CurrentBundleSHA256 = sha256Hex(packBody)
			d.CurrentSignedURL = ""
		})
		fr.body = containerJSON(t, doc, packBody, "")
		res, err := r.RefreshFailureTriggered(context.Background(), "rp-1", "net-a")
		if err != nil || !res.Applied || !res.ViaGoogle {
			t.Fatalf("%+v %v", res, err)
		}
		if got := sf.tried(); len(got) != 2 {
			t.Fatalf("asked %v: the two ordinary mirrors only, never a pack address", got)
		}
		if store.saveCalls == 0 {
			t.Fatal("the pack was not applied")
		}
		if rec := r.loadRecord("rp-1"); rec.CurrentBundleSHA256 != sha256Hex(packBody) ||
			rec.HighWaterBundleSHA256 != sha256Hex(packBody) {
			t.Fatalf("record %+v", rec)
		}
	})
	t.Run("without the pack", func(t *testing.T) {
		r, store, sf, fr, pub, priv := googleFixture(t, threeMirrors)
		doc := servedDoc(t, pub, priv, func(d *FreshnessDocument) {
			d.Sequence = 40
			d.CurrentBundleSHA256 = repeatHex("ef")
			d.CurrentSignedURL = ""
		})
		fr.body = containerJSON(t, doc, nil, "0123456789ABCDEFGHJKMNPQR0")
		sink := &recordingSink{accept: true}
		r.StandbyKeys = sink
		res, err := r.RefreshFailureTriggered(context.Background(), "rp-1", "net-a")
		if err == nil || res.Applied || res.Outcome != OutcomeFreshnessUnreachable || res.StandbyKeyAccepted {
			t.Fatalf("%+v %v", res, err)
		}
		if len(sink.calls) != 0 || store.saveCalls != 0 || len(sf.tried()) != 2 {
			t.Fatalf("something from the container was used: offers %v saves %d asked %v",
				sink.calls, store.saveCalls, sf.tried())
		}
		if rec := r.loadRecord("rp-1"); rec.HighWaterSequence != 0 {
			t.Fatalf("the high-water mark moved: %+v", rec)
		}
	})
}

// A mirror serving a document that lives longer than 96 hours is refused
// for its life (a genuine document, so "unreachable", as on the ladder:
// REJECTED-SPLIT); the same document in a full note is accepted.
func TestNotesOnly_LifeIsCheckedBySourceOnTheWalk(t *testing.T) {
	eps := []string{"https://a.example.com/f.json", "https://b.example.com/f.json"}
	r, _, sf, pub, priv := newRelayFixture(t, eps)
	doc := servedDoc(t, pub, priv, func(d *FreshnessDocument) {
		d.NotAfter = time.Now().UTC().Add(360 * time.Hour).Format(time.RFC3339)
	})
	for _, e := range eps {
		sf.bodies[e] = doc
	}
	res, err := r.Refresh(context.Background(), "rp-1")
	if !errors.Is(err, ErrFreshnessLifeTooLong) || res.Outcome != OutcomeFreshnessUnreachable {
		t.Fatalf("mirror: %+v %v", res, err)
	}

	lr, _, set, now, kit := ladderFixture(t)
	running := repeatHex("cd")
	lr.saveRecord("rp-1", freshnessRecord{V: 1, CurrentBundleSHA256: running})
	note := servedDoc(t, kit.pub, kit.priv, func(d *FreshnessDocument) {
		d.CurrentBundleSHA256 = running
		d.Sequence = 99
		d.NotAfter = now.Add(360 * time.Hour).Format(time.RFC3339)
	})
	slot := kit.slot(t, *now)
	set.github.set([]Note{fullNote(t, "github", slot, slot, note, nil, "")}, nil)
	res, err = lr.RefreshFailureTriggered(context.Background(), "rp-1", "net-a")
	if err != nil || res.Outcome != OutcomeFreshnessUnchanged || !res.ViaLadder {
		t.Fatalf("note: %+v %v", res, err)
	}
	if lr.loadRecord("rp-1").HighWaterSequence != 99 {
		t.Fatal("the note's document was not taken")
	}
}

// P3 in a full note: a notes-only document with no pack for this phone
// gives nothing (the class says nothing_new); with the pack inside it is
// applied with no download.
func TestNotesOnly_FullNote(t *testing.T) {
	t.Run("without the pack", func(t *testing.T) {
		r, store, set, now, kit := ladderFixture(t)
		doc := servedDoc(t, kit.pub, kit.priv, func(d *FreshnessDocument) {
			d.Sequence = 70
			d.CurrentBundleSHA256 = repeatHex("ef")
			d.CurrentSignedURL = ""
		})
		slot := kit.slot(t, *now)
		set.github.set([]Note{fullNote(t, "github", slot, slot, doc, nil, "")}, nil)
		res, _ := r.RefreshFailureTriggered(context.Background(), "rp-1", "net-a")
		if res.Applied || res.ViaLadder || res.Ladder[ClassGitHub] != LadderNothingNew {
			t.Fatalf("%+v", res)
		}
		if store.saveCalls != 0 || r.loadRecord("rp-1").HighWaterSequence != 0 {
			t.Fatal("something from the note was kept")
		}
	})
	t.Run("with the pack", func(t *testing.T) {
		r, store, set, now, kit := ladderFixture(t)
		packBody := makePackSBP(t, kit.pub, kit.priv, []string{"r-1"}, *now)
		doc := servedDoc(t, kit.pub, kit.priv, func(d *FreshnessDocument) {
			d.CurrentBundleSHA256 = sha256Hex(packBody)
			d.CurrentSignedURL = ""
		})
		slot := kit.slot(t, *now)
		set.github.set([]Note{fullNote(t, "github", slot, slot, doc, packBody, "")}, nil)
		downloads := 0
		inner := r.Fetch
		r.Fetch = func(ctx context.Context, url string, d bootstrap.Dialer, timeout time.Duration) ([]byte, error) {
			if !strings.HasSuffix(url, "/f.json") {
				downloads++
			}
			return inner(ctx, url, d, timeout)
		}
		res, err := r.RefreshFailureTriggered(context.Background(), "rp-1", "net-a")
		if err != nil || !res.Applied || !res.ViaLadder || store.saveCalls == 0 || downloads != 0 {
			t.Fatalf("%+v %v downloads=%d", res, err, downloads)
		}
	})
}

// P6, test (d) of §6.8, both directions. A phone that applied pack Y reads
// a mirror document at sequence S naming pack X; the download fails. The
// same document is accepted again (today it would be a rollback), a note
// at S with X inside is applied, and a document at S naming another pack
// is refused, also on a phone that never applied a pack.
func TestHighWaterPack_BothDirections(t *testing.T) {
	r, store, set, now, kit := ladderFixture(t)
	Y := repeatHex("bb")
	r.saveRecord("rp-1", freshnessRecord{V: 1, CurrentBundleSHA256: Y, HighWaterSequence: 10, HighWaterBundleSHA256: Y})
	packX := makePackSBP(t, kit.pub, kit.priv, []string{"r-1"}, *now)
	X := sha256Hex(packX)
	const S = 77
	const packURL = "https://packs.example.com/x.sbp"
	mirrorDoc := servedDoc(t, kit.pub, kit.priv, func(d *FreshnessDocument) {
		d.Sequence = S
		d.CurrentBundleSHA256 = X
		d.CurrentSignedURL = packURL
	})
	serve := map[string][]byte{}
	downloads := 0
	r.Fetch = func(_ context.Context, url string, _ bootstrap.Dialer, _ time.Duration) ([]byte, error) {
		if url == packURL {
			downloads++
			return nil, errors.New("blackholed (test)")
		}
		if b, ok := serve[url]; ok {
			return b, nil
		}
		return nil, errors.New("refused (test)")
	}
	serve["https://a.example.com/f.json"] = mirrorDoc
	serve["https://b.example.com/f.json"] = mirrorDoc

	res, _ := r.RefreshUser(context.Background(), "rp-1")
	if res.Outcome != OutcomeFreshnessBundleFetch || downloads != 1 {
		t.Fatalf("first read: %+v downloads=%d", res, downloads)
	}
	rec := r.loadRecord("rp-1")
	if rec.HighWaterSequence != S || rec.HighWaterBundleSHA256 != X || rec.CurrentBundleSHA256 != Y {
		t.Fatalf("record after the failed download: %+v", rec)
	}
	*now = now.Add(time.Hour)
	res, _ = r.RefreshUser(context.Background(), "rp-1")
	if res.Outcome != OutcomeFreshnessBundleFetch || downloads != 2 {
		t.Fatalf("the same document again: %+v (a rollback here is the fault P6 repairs)", res)
	}

	// The mirrors go dark; the note carries X at the same sequence.
	delete(serve, "https://a.example.com/f.json")
	delete(serve, "https://b.example.com/f.json")
	slot := kit.slot(t, *now)
	set.github.set([]Note{fullNote(t, "github", slot, slot, mirrorDoc, packX, "")}, nil)
	*now = now.Add(time.Hour)
	res, err := r.RefreshFailureTriggered(context.Background(), "rp-1", "net-a")
	if err != nil || !res.Applied || !res.ViaLadder || store.saveCalls == 0 || downloads != 2 {
		t.Fatalf("the note at the same sequence: %+v %v downloads=%d", res, err, downloads)
	}
	if rec := r.loadRecord("rp-1"); rec.CurrentBundleSHA256 != X || rec.HighWaterSequence != S || rec.HighWaterBundleSHA256 != X {
		t.Fatalf("record after the apply: %+v", rec)
	}

	// Another pack at S is a rollback, on this phone and on one that
	// never applied a pack but has seen S with X.
	Z := repeatHex("cc")
	other := servedDoc(t, kit.pub, kit.priv, func(d *FreshnessDocument) {
		d.Sequence = S
		d.CurrentBundleSHA256 = Z
		d.CurrentSignedURL = packURL
	})
	for _, rec := range []freshnessRecord{
		{V: 1, CurrentBundleSHA256: X, HighWaterSequence: S, HighWaterBundleSHA256: X},
		{V: 1, HighWaterSequence: S, HighWaterBundleSHA256: X},
	} {
		r.saveRecord("rp-1", rec)
		serve["https://a.example.com/f.json"] = other
		serve["https://b.example.com/f.json"] = other
		set.github.set(nil, nil)
		*now = now.Add(time.Hour)
		res, _ := r.RefreshUser(context.Background(), "rp-1")
		if res.Outcome != OutcomeFreshnessUnreachable || downloads != 2 {
			t.Fatalf("installed %q: another pack at the mark: %+v downloads=%d", rec.CurrentBundleSHA256, res, downloads)
		}
	}
}
