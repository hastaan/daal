package refresh

// The reader's half of the one shared vector (specs/update-ladder-v2.md
// §6.8): the bytes the Go helper made (lane 1A) are read here by the Go
// reader, and by the Rust app in its own test, so the three sides cannot
// drift. Where a case needs a document the vector does not hold, this test
// signs it with the vector key (the published test seed 00 01 … 1f).
//
// The directory is lane 1A's. A run without it fails: the test that
// guards three readers against drift must never pass by skipping.

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"daal/bundle-go/bundle"
	"daal/bundle-go/importer"
	"daal/bundle-go/publisher"
	"daal/core/bootstrap"
	"daal/core/routestore"
	"daal/core/trust"
)

const sharedVectorDir = "../../publisher/deploy/freshness/testdata/notes-only-v1/"

// vectorSigned is the vector's signing time: 2026-12-07T12:00:00Z, e = 2970.
const vectorSigned = int64(1796644800)

type sharedVector struct {
	dir       string
	pub       ed25519.PublicKey
	priv      ed25519.PrivateKey
	document  []byte
	container []byte
	note      []byte
	pack      []byte
	packPrev  []byte
	recipient []byte
	packID    string
	prevID    string
	secretHex string // u (people): a published test value, inputs.json
	newIP     string // the address pack.sbp moves the relay to, inputs.json
}

func loadSharedVector(t *testing.T) *sharedVector {
	t.Helper()
	if _, err := os.Stat(sharedVectorDir); err != nil {
		t.Fatalf("shared vector %s is missing: %v", sharedVectorDir, err)
	}
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(sharedVectorDir, name))
		if err != nil {
			t.Fatalf("shared vector: %v", err)
		}
		return b
	}
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	v := &sharedVector{
		dir:       sharedVectorDir,
		pub:       priv.Public().(ed25519.PublicKey),
		priv:      priv,
		document:  read("document.json"),
		container: read("container.json"),
		note:      bytes.TrimRight(read("note.txt"), "\n"),
		pack:      read("pack.sbp"),
		packPrev:  read("pack-prev.sbp"),
		recipient: read("recipient.sbp"),
	}
	v.packID = vectorPackID(t, v.pack)
	v.prevID = vectorPackID(t, v.packPrev)
	var inputs struct {
		Secret string `json:"update_secret_hex"`
		Seq    int64  `json:"sequence"`
		Pack   struct {
			PublicIP string `json:"public_ip"`
		} `json:"pack"`
	}
	if err := json.Unmarshal(read("inputs.json"), &inputs); err != nil || inputs.Secret == "" {
		t.Fatalf("shared vector inputs.json: %v", err)
	}
	if inputs.Seq != vectorSigned {
		t.Fatalf("shared vector sequence %d, this test expects %d", inputs.Seq, vectorSigned)
	}
	v.secretHex = inputs.Secret
	v.newIP = inputs.Pack.PublicIP
	if v.newIP == "" {
		t.Fatal("shared vector inputs.json: no pack.public_ip")
	}
	if v.packID == v.prevID {
		t.Fatal("shared vector: the two packs share an id; the vector is an L3 move")
	}
	return v
}

func vectorPackID(t *testing.T, body []byte) string {
	t.Helper()
	parsed, err := bundle.ParseSBP(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatalf("shared vector pack: %v", err)
	}
	if parsed.Manifest.RelayPack == nil || parsed.Manifest.RelayPack.RelayPackID == "" {
		t.Fatal("shared vector pack has no relay pack id")
	}
	return parsed.Manifest.RelayPack.RelayPackID
}

func shaHex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// vectorDoc signs a notes-only document with the vector key.
func (v *sharedVector) doc(t *testing.T, packID string, supersedes []string, pack []byte, seq uint64,
	signed time.Time, life time.Duration) []byte {
	t.Helper()
	d := &FreshnessDocument{
		Kind:                FreshnessKind,
		RelayPackID:         packID,
		Supersedes:          supersedes,
		Sequence:            seq,
		CurrentBundleSHA256: shaHex(pack),
		CurrentSignedURL:    "",
		LastModified:        signed.UTC().Format(time.RFC3339),
		NotAfter:            signed.Add(life).UTC().Format(time.RFC3339),
		Mirrors:             []FreshnessMirror{},
		PublisherPubHex:     hex.EncodeToString(v.pub),
	}
	if d.Supersedes == nil {
		d.Supersedes = []string{}
	}
	return signFreshnessDoc(t, d, v.priv)
}

// vectorStore is the RelayPackStore over a real routestore, as core/abi
// binds it.
type vectorStore struct{ S *routestore.Store }

func (a vectorStore) GetSecret(k string) ([]byte, error)         { return a.S.GetSecret(k) }
func (a vectorStore) PutSecret(k string, v []byte) error         { return a.S.PutSecret(k, v) }
func (a vectorStore) ListRoutes() ([]routestore.RouteRow, error) { return a.S.ListRoutes() }
func (a vectorStore) AppendRefreshAudit(kind, refID, outcome string, bytesIn int64, viaTunnel bool, now time.Time) error {
	return a.S.AppendRefreshAudit(kind, refID, outcome, bytesIn, viaTunnel, now)
}

// vectorPhone is a phone that imported recipient.sbp (the pack before the
// move, with one person's credentials) and has never applied a pack.
type vectorPhone struct {
	r         *RelayPackRefresher
	store     *routestore.Store
	now       *time.Time
	downloads int
	notes     func(env *CarrierEnv) []Note
	carrier   *FakeCarrier
}

func newVectorPhone(t *testing.T, v *sharedVector) *vectorPhone {
	t.Helper()
	t.Cleanup(func() { SetTunnelRequired(false); SetGlobalDialer(nil) })
	SetTunnelRequired(false)
	SetGlobalDialer(nil)
	st, err := routestore.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	adapter := &trust.StoreAdapter{S: st}
	wl := publisher.DefaultWordlists()
	verdict, err := importer.ImportBytes(v.recipient, adapter, wl, time.Now().UTC())
	if err != nil {
		t.Fatalf("import recipient.sbp: %v", err)
	}
	if verdict.Kind == importer.VerdictTrustPromptNeeded {
		if _, err := importer.AcceptTrustPrompt("trust", v.recipient, adapter, wl, time.Now().UTC()); err != nil {
			t.Fatalf("accept recipient.sbp: %v", err)
		}
	}
	nowV := time.Unix(vectorSigned, 0).UTC().Add(24 * time.Hour) // week 2970
	p := &vectorPhone{store: st, now: &nowV}
	p.carrier = &FakeCarrier{InfoV: CarrierInfo{Name: "github", Label: bundle.NoteCarrierGitTag,
		Class: ClassGitHub, Rung: 2, Cost: CarrierCost{TCP: 1}, Kinds: NoteMicro | NoteFull}}
	p.carrier.FetchFn = func(_ context.Context, env *CarrierEnv) ([]Note, error) {
		if p.notes == nil {
			return nil, nil
		}
		return p.notes(env), nil
	}
	p.r = &RelayPackRefresher{
		Store:   vectorStore{S: st},
		Adapter: adapter,
		Now:     func() time.Time { return *p.now },
		Fetch: func(context.Context, string, bootstrap.Dialer, time.Duration) ([]byte, error) {
			p.downloads++
			return nil, errors.New("no download in this test")
		},
		DirectDialer:   DialerFn(func() (bootstrap.Dialer, bool, error) { return noDialer{}, false, nil }),
		LadderCarriers: []Carrier{p.carrier},
		LadderGap:      func() time.Duration { return 0 },
	}
	// "Giving the reader u (people) as its held secret" (§6.8 (b)):
	// recipient.sbp carries no update member, so the test writes what an
	// import of a person's file would have kept, and a carriers member
	// naming the git-tag carrier the fake stands in for.
	u := bundle.UpdateSecret{Audience: bundle.AudiencePeople}
	if n, err := hex.Decode(u.Secret[:], []byte(v.secretHex)); err != nil || n != bundle.UpdateSecretLen {
		t.Fatalf("shared vector: update secret: %v", err)
	}
	member, err := bundle.MarshalUpdateSecret(u)
	if err != nil {
		t.Fatal(err)
	}
	carriers, err := bundle.MarshalUpdateCarriers(bundle.UpdateCarriers{
		GitTag: &bundle.GitTagCarrier{Owner: "vector", Repo: "notes"}})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := st.ListRoutes()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.RelayPackID != v.prevID {
			continue
		}
		if err := st.PutSecret(bundle.UpdateSecretStoreKey(row.RouteID), member); err != nil {
			t.Fatal(err)
		}
		if err := st.PutSecret(bundle.UpdateCarriersStoreKey(row.RouteID), carriers); err != nil {
			t.Fatal(err)
		}
	}
	if p.r.loadLadderHeld(v.prevID) == nil {
		t.Fatal("shared vector: recipient.sbp gave the phone no update secret and carriers; the ladder cannot read a note")
	}
	return p
}

// fromText opens the vector's note.txt the way the git-tag carriers do.
func (p *vectorPhone) fromText(text []byte) func(env *CarrierEnv) []Note {
	return func(env *CarrierEnv) []Note {
		n, ok := fullFromText(env, "github", text)
		if !ok {
			return nil
		}
		return []Note{n}
	}
}

// fromContainer hands over an opened container under this week's name.
func (p *vectorPhone) fromContainer(t *testing.T, mutate func(m map[string]any)) func(env *CarrierEnv) []Note {
	return func(env *CarrierEnv) []Note {
		tries := env.Tries(bundle.NoteCarrierGitTag, NoteFull)
		if len(tries) == 0 {
			t.Error("no reader name")
			return nil
		}
		m := map[string]any{"kind": refreshContainerKind, "slot": tries[0].Name}
		mutate(m)
		b, _ := json.Marshal(m)
		return []Note{{Kind: NoteFull, Carrier: "github", Container: b, Slot: tries[0].Name, Epoch: tries[0].Epoch}}
	}
}

func (p *vectorPhone) record(id string) freshnessRecord { return p.r.loadRecord(id) }

func (p *vectorPhone) routes(t *testing.T) string {
	t.Helper()
	rows, err := p.store.ListRoutes()
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, row := range rows {
		prof, _ := p.store.GetSecret("route:" + row.RouteID)
		ep, _ := p.store.GetSecret(trust.RouteEndpointKey(row.RouteID))
		b.WriteString(row.RouteID + "|" + row.RelayPackID + "|" + shaHex(prof) + "|" + shaHex(ep) + ";")
	}
	return b.String()
}

// servers maps each stored route to the address its profile dials.
func (p *vectorPhone) servers(t *testing.T) map[string]string {
	t.Helper()
	rows, err := p.store.ListRoutes()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, row := range rows {
		prof, err := p.store.GetSecret("route:" + row.RouteID)
		if err != nil || len(prof) == 0 {
			continue
		}
		var o struct {
			Server string `json:"server"`
		}
		if err := json.Unmarshal(prof, &o); err != nil {
			t.Fatalf("route %s profile: %v", row.RouteID, err)
		}
		out[row.RouteID] = o.Server
	}
	return out
}

func (p *vectorPhone) walk(t *testing.T, id string) RelayPackResult {
	t.Helper()
	res, _ := p.r.RefreshOnDemand(context.Background(), id)
	return res
}

// (a) document.json is a note document: it verifies at its signing time
// and 14 days later, and is refused 15 days and 11 minutes later. Read as
// a mirror document it is refused for its life at any time.
func TestSharedVector_A_DocumentLife(t *testing.T) {
	v := loadSharedVector(t)
	signed := time.Unix(vectorSigned, 0).UTC()
	for _, at := range []time.Duration{0, 14 * 24 * time.Hour} {
		doc, err := VerifyFreshnessDocument(v.document, FreshnessVerifyOpts{PublisherRootPub: v.pub,
			Now: signed.Add(at), ExpectRelayPackID: v.prevID, MaxLife: NoteDocumentMaxLife})
		if err != nil {
			t.Fatalf("as a note, %s after signing: %v", at, err)
		}
		if !doc.IsNotesOnly() || doc.RelayPackID != v.packID || doc.CurrentBundleSHA256 != shaHex(v.pack) {
			t.Fatalf("document %+v", doc)
		}
	}
	_, err := VerifyFreshnessDocument(v.document, FreshnessVerifyOpts{PublisherRootPub: v.pub,
		Now: signed.Add(15*24*time.Hour + 11*time.Minute), ExpectRelayPackID: v.prevID, MaxLife: NoteDocumentMaxLife})
	if !errors.Is(err, ErrFreshnessExpired) {
		t.Fatalf("as a note, 15 days 11 minutes later: %v", err)
	}
	for _, at := range []time.Duration{0, time.Hour, 14 * 24 * time.Hour} {
		_, err := VerifyFreshnessDocument(v.document, FreshnessVerifyOpts{PublisherRootPub: v.pub,
			Now: signed.Add(at), ExpectRelayPackID: v.prevID})
		if !errors.Is(err, ErrFreshnessLifeTooLong) {
			t.Fatalf("as a mirror document, %s after signing: %v", at, err)
		}
	}
}

// (b) note.txt opens to container.json; the pack inside is applied with
// no download; the record moves to the new pack id with the high-water
// mark and both hashes.
func TestSharedVector_B_NoteIsApplied(t *testing.T) {
	v := loadSharedVector(t)
	p := newVectorPhone(t, v)
	opened := false
	p.notes = func(env *CarrierEnv) []Note {
		n, ok := fullFromText(env, "github", v.note)
		if !ok {
			t.Error("note.txt did not open with the held secret")
			return nil
		}
		opened = true
		if !bytes.Equal(n.Container, bytes.TrimRight(v.container, "\n")) {
			t.Errorf("the opened container differs from container.json")
		}
		return []Note{n}
	}
	before := p.routes(t)
	res := p.walk(t, v.prevID)
	if !opened || !res.Applied || !res.ViaLadder || res.RelayPackID != v.packID {
		t.Fatalf("result %+v", res)
	}
	if p.downloads != 0 {
		t.Fatalf("%d downloads", p.downloads)
	}
	after := p.routes(t)
	if after == before || !strings.Contains(after, "|"+v.packID+"|") {
		t.Fatal("the stored routes did not move to the new pack")
	}
	// The routes must dial the new address, not only carry the new id.
	if servers := p.servers(t); len(servers) == 0 {
		t.Fatal("no stored route profile")
	} else {
		for id, s := range servers {
			if s != v.newIP {
				t.Fatalf("route %s dials %q after the note, want the vector's new address", id, s)
			}
		}
	}
	rec := p.record(v.packID)
	if rec.HighWaterSequence != uint64(vectorSigned) || rec.CurrentBundleSHA256 != shaHex(v.pack) ||
		rec.HighWaterBundleSHA256 != shaHex(v.pack) {
		t.Fatalf("record %+v", rec)
	}
}

// (b2) FIRST-READ: a document naming pack-prev, in a container carrying
// pack-prev, on a phone that imported recipient.sbp: "no change".
func TestSharedVector_B2_FirstReadIsNoChange(t *testing.T) {
	v := loadSharedVector(t)
	p := newVectorPhone(t, v)
	prevSigned := time.Unix(vectorSigned, 0).UTC().Add(-24 * time.Hour)
	doc := v.doc(t, v.prevID, nil, v.packPrev, uint64(prevSigned.Unix()), prevSigned, 360*time.Hour)
	p.notes = p.fromContainer(t, func(m map[string]any) {
		m["freshness"] = base64.StdEncoding.EncodeToString(doc)
		m["pack"] = base64.StdEncoding.EncodeToString(v.packPrev)
	})
	before := p.routes(t)
	res := p.walk(t, v.prevID)
	if res.Applied || res.Changed || res.Outcome != OutcomeFreshnessUnchanged {
		t.Fatalf("the pack the phone holds read as news: %+v", res)
	}
	if p.downloads != 0 {
		t.Fatalf("%d downloads", p.downloads)
	}
	if after := p.routes(t); after != before {
		t.Fatal("the routes changed")
	}
	if rec := p.record(v.prevID); rec.CurrentBundleSHA256 != shaHex(v.packPrev) {
		t.Fatalf("record %+v", rec)
	}
}

// (c) the container of (b) with the pack taken out, and with other bytes
// in its place: no result, the record unchanged, no download.
func TestSharedVector_C_NoPackNoResult(t *testing.T) {
	v := loadSharedVector(t)
	for name, pack := range map[string][]byte{"no pack": nil, "other bytes": []byte("not the pack")} {
		t.Run(name, func(t *testing.T) {
			p := newVectorPhone(t, v)
			p.notes = p.fromContainer(t, func(m map[string]any) {
				m["freshness"] = base64.StdEncoding.EncodeToString(v.document)
				if pack != nil {
					m["pack"] = base64.StdEncoding.EncodeToString(pack)
				}
			})
			before, routes := p.record(v.prevID), p.routes(t)
			res := p.walk(t, v.prevID)
			if res.Applied || res.ViaLadder || p.downloads != 0 {
				t.Fatalf("result %+v downloads %d", res, p.downloads)
			}
			if after := p.record(v.prevID); after.HighWaterSequence != before.HighWaterSequence ||
				after.CurrentBundleSHA256 != before.CurrentBundleSHA256 || p.routes(t) != routes {
				t.Fatalf("something was stored: %+v", after)
			}
		})
	}
}

// (e) a high-water mark above the vector's sequence: no result.
// (f) the mark equal to it and another installed pack: a second container
// at that sequence naming another pack, with that pack inside, gives none.
// (g) a route pinned to another publisher, or a pack id the document does
// not govern: no result. In each, no download and nothing stored.
func TestSharedVector_EFG_NoResult(t *testing.T) {
	v := loadSharedVector(t)
	check := func(t *testing.T, p *vectorPhone, id string) {
		t.Helper()
		before, routes := p.record(id), p.routes(t)
		res := p.walk(t, id)
		if res.Applied || res.ViaLadder || p.downloads != 0 {
			t.Fatalf("result %+v downloads %d", res, p.downloads)
		}
		after := p.record(id)
		if after.HighWaterSequence != before.HighWaterSequence || after.CurrentBundleSHA256 != before.CurrentBundleSHA256 ||
			after.HighWaterBundleSHA256 != before.HighWaterBundleSHA256 || p.routes(t) != routes {
			t.Fatalf("something was stored: %+v", after)
		}
	}
	t.Run("e mark above", func(t *testing.T) {
		p := newVectorPhone(t, v)
		p.r.saveRecord(v.prevID, freshnessRecord{V: 1, HighWaterSequence: uint64(vectorSigned) + 1})
		p.notes = p.fromText(v.note)
		check(t, p, v.prevID)
	})
	t.Run("f same mark another pack", func(t *testing.T) {
		p := newVectorPhone(t, v)
		p.r.saveRecord(v.prevID, freshnessRecord{V: 1, HighWaterSequence: uint64(vectorSigned),
			CurrentBundleSHA256: shaHex([]byte("installed")), HighWaterBundleSHA256: shaHex(v.pack)})
		doc := v.doc(t, v.prevID, nil, v.packPrev, uint64(vectorSigned), time.Unix(vectorSigned, 0), 360*time.Hour)
		p.notes = p.fromContainer(t, func(m map[string]any) {
			m["freshness"] = base64.StdEncoding.EncodeToString(doc)
			m["pack"] = base64.StdEncoding.EncodeToString(v.packPrev)
		})
		check(t, p, v.prevID)
	})
	t.Run("g another publisher", func(t *testing.T) {
		p := newVectorPhone(t, v)
		// An upsert never moves a route to another publisher, so the rows
		// are taken out and put back under one, with what the ladder
		// needs beside them.
		other := shaHex([]byte("another publisher"))
		rows, _ := p.store.ListRoutes()
		pinned, err := p.store.GetPublisher(rows[0].PublisherID)
		if err != nil {
			t.Fatal(err)
		}
		pinned.PublisherID = other
		if err := p.store.UpsertPublisher(pinned); err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			keep := map[string][]byte{}
			for _, k := range []string{"route:" + row.RouteID, trust.RouteEndpointKey(row.RouteID),
				bundle.UpdateSecretStoreKey(row.RouteID), bundle.UpdateCarriersStoreKey(row.RouteID)} {
				if b, err := p.store.GetSecret(k); err == nil && len(b) > 0 {
					keep[k] = b
				}
			}
			if err := p.store.DeleteRoute(row.RouteID); err != nil {
				t.Fatal(err)
			}
			row.PublisherID = other
			if err := p.store.UpsertRoute(row); err != nil {
				t.Fatal(err)
			}
			for k, b := range keep {
				if err := p.store.PutSecret(k, b); err != nil {
					t.Fatal(err)
				}
			}
		}
		rows, _ = p.store.ListRoutes()
		for _, row := range rows {
			if row.PublisherID != other {
				t.Fatal("premise: the route is still pinned to the vector's publisher")
			}
		}
		if p.r.loadLadderHeld(v.prevID) == nil {
			t.Fatal("premise: the ladder holds nothing, so the case proves nothing")
		}
		p.notes = p.fromText(v.note)
		check(t, p, v.prevID)
	})
	t.Run("g pack id not governed", func(t *testing.T) {
		p := newVectorPhone(t, v)
		rows, _ := p.store.ListRoutes()
		for _, row := range rows {
			row.RelayPackID = "rp-neither"
			if err := p.store.UpsertRoute(row); err != nil {
				t.Fatal(err)
			}
		}
		// The premise its sibling case states: the pack is walkable, so
		// the refusal is the document's rule, not an empty ladder.
		if p.r.loadLadderHeld("rp-neither") == nil {
			t.Fatal("premise: the ladder holds nothing for rp-neither, so the case proves nothing")
		}
		p.notes = p.fromText(v.note)
		check(t, p, "rp-neither")
	})
}

// (h) life by source and (i) the date check, with documents signed by the
// vector key. (d), P6 in both directions, is TestHighWaterPack_BothDirections.
func TestSharedVector_HI_LifeAndDate(t *testing.T) {
	v := loadSharedVector(t)
	signed := time.Unix(vectorSigned, 0).UTC()
	verify := func(raw []byte, now time.Time, max time.Duration) error {
		_, err := VerifyFreshnessDocument(raw, FreshnessVerifyOpts{PublisherRootPub: v.pub, Now: now,
			ExpectRelayPackID: v.packID, MaxLife: max})
		return err
	}
	for _, c := range []struct {
		life, max time.Duration
		ok        bool
	}{
		{384 * time.Hour, NoteDocumentMaxLife, true},
		{385 * time.Hour, NoteDocumentMaxLife, false},
		{96 * time.Hour, MirrorDocumentMaxLife, true},
		{97 * time.Hour, MirrorDocumentMaxLife, false},
	} {
		err := verify(v.doc(t, v.packID, nil, v.pack, 1, signed, c.life), signed, c.max)
		if (err == nil) != c.ok || (!c.ok && !errors.Is(err, ErrFreshnessLifeTooLong)) {
			t.Errorf("life %s from a source of %s: %v", c.life, c.max, err)
		}
	}
	if err := verify(v.doc(t, v.packID, nil, v.pack, 1, signed.Add(30*24*time.Hour), 72*time.Hour), signed, 0); err != nil {
		t.Errorf("dated 30 days ahead: %v", err)
	}
	if err := verify(v.doc(t, v.packID, nil, v.pack, 1, signed.Add(31*24*time.Hour), 72*time.Hour), signed, 0); !errors.Is(err, ErrFreshnessFromFuture) {
		t.Errorf("dated 31 days ahead: %v", err)
	}
}

// The device salt on a real store: the store zeroes what it is given, so
// the first call must not hand back the slice it stored.
func TestDeviceSalt_FirstUseOnARealStore(t *testing.T) {
	st, err := routestore.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	r := &RelayPackRefresher{Store: vectorStore{S: st}}
	s1 := r.deviceSalt()
	if len(s1) != 16 || bytes.Equal(s1, make([]byte, 16)) {
		t.Fatalf("first salt %x", s1)
	}
	if s2 := r.deviceSalt(); !bytes.Equal(s1, s2) {
		t.Fatal("the first salt differs from the stored one")
	}
}
