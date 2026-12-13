package relaypack

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"testing"

	"daal/bundle-go/bundle"
	"daal/bundle-go/fieldreport"
)

func ftAddress() string {
	var pub [32]byte
	pub[0] = 9
	return fieldreport.EncodeAddress(pub)
}

const ftDrop = "https://script.google.com/macros/s/AKfycbTestInboxDeployment0123456789/exec"

// ftGate is a valid gate listing slot's ref and 15 decoys, unsorted.
func ftGate(t *testing.T, until, slot string) *bundle.FieldTestGate {
	t.Helper()
	slots := []string{bundle.FieldTestSlotRef(slot)}
	for len(slots) < bundle.FieldTestGateSlots {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		slots = append(slots, hex.EncodeToString(b))
	}
	sort.Sort(sort.Reverse(sort.StringSlice(slots)))
	return &bundle.FieldTestGate{Until: until, ReportTo: ftAddress(), DropRef: bundle.FieldTestDropRef(ftDrop), Slots: slots}
}

func day(offset int) string { return testBindNow.UTC().AddDate(0, 0, offset).Format("2006-01-02") }

// The gate is written into every route's signed config, sorted; the
// pack verifies; the engine's reader finds it; nothing secret is in it.
func TestBindAndSign_FieldTestGateOnEveryRoute(t *testing.T) {
	rec := minimalRec(t)
	_, priv := fixedKey(t, 0x42)
	plain, err := BindAndSign(rec, priv, defaultOpts())
	if err != nil {
		t.Fatal(err)
	}
	again, _ := BindAndSign(rec, priv, defaultOpts())
	if !bytes.Equal(plain.SBPBytes, again.SBPBytes) {
		t.Fatal("not deterministic without a gate")
	}
	slot := "AAECAwQFBgc"
	opts := defaultOpts()
	opts.FieldTestGate = ftGate(t, day(60), slot)
	res, err := BindAndSign(rec, priv, opts)
	if err != nil {
		t.Fatalf("BindAndSign with a gate: %v", err)
	}
	if bytes.Equal(plain.SBPBytes, res.SBPBytes) {
		t.Fatal("the gate changed nothing")
	}
	b, err := bundle.ParseSBP(bytes.NewReader(res.SBPBytes), int64(len(res.SBPBytes)))
	if err != nil {
		t.Fatal(err)
	}
	if err := bundle.VerifyBundle(b); err != nil {
		t.Fatalf("VerifyBundle: %v", err)
	}
	member := &bundle.FieldTestMember{Until: day(60), ReportTo: ftAddress(), Drop: ftDrop, Slot: slot,
		Tok: bundle.FieldTestDropToken(make([]byte, 32), slot)}
	for _, r := range b.Manifest.Routes {
		g, err := bundle.FieldTestGateFromEngineConfig(bundle.EngineFamilyConfig(r.FamilySpecificConfig))
		if err != nil {
			t.Fatalf("route %s: %v", r.ID, err)
		}
		if !sort.StringsAreSorted(g.Slots) || g.Until != day(60) || !member.Matches(g) {
			t.Fatalf("route %s: gate %+v", r.ID, g)
		}
		if bytes.Contains(r.FamilySpecificConfig, []byte(ftDrop)) || bytes.Contains(r.FamilySpecificConfig, []byte(slot)) {
			t.Fatalf("route %s: the gate carries the inbox URL or a slot", r.ID)
		}
	}
	pp, _ := bundle.ParseSBP(bytes.NewReader(plain.SBPBytes), int64(len(plain.SBPBytes)))
	for _, r := range pp.Manifest.Routes {
		if bytes.Contains(r.FamilySpecificConfig, []byte(bundle.FieldTestGateKey)) {
			t.Fatalf("route %s carries a gate without one", r.ID)
		}
	}
}

func TestBindAndSign_FieldTestGateRefusals(t *testing.T) {
	rec := minimalRec(t)
	_, priv := fixedKey(t, 0x42)
	slot := "AAECAwQFBgc"
	try := func(g *bundle.FieldTestGate, reportTo string) error {
		opts := defaultOpts()
		opts.FieldTestGate = g
		opts.ReportTo = reportTo
		_, err := BindAndSign(rec, priv, opts)
		return err
	}
	if err := try(ftGate(t, day(61), slot), ""); !errors.Is(err, ErrFieldTestGateTooLong) {
		t.Errorf("until signed+61 d: %v", err)
	}
	if err := try(ftGate(t, day(60), slot), ""); err != nil {
		t.Errorf("until signed+60 d: %v", err)
	}
	short := ftGate(t, day(30), slot)
	short.Slots = short.Slots[:15]
	long := ftGate(t, day(30), slot)
	long.Slots = append(long.Slots, "0123456789abcdef0123456789abcdef")
	dup := ftGate(t, day(30), slot)
	dup.Slots[1] = dup.Slots[0]
	upper := ftGate(t, day(30), slot)
	upper.Slots[3] = "0123456789ABCDEF0123456789ABCDEF"
	badAddr := ftGate(t, day(30), slot)
	badAddr.ReportTo = "daal1notanaddress"
	badDrop := ftGate(t, day(30), slot)
	badDrop.DropRef = "zz"
	badDate := ftGate(t, day(30), slot)
	badDate.Until = "2027-2-1"
	reserved := ftGate(t, day(30), bundle.FieldTestReservedSlot)
	for name, g := range map[string]*bundle.FieldTestGate{"15 slots": short, "17 slots": long, "duplicate": dup,
		"upper hex": upper, "report_to": badAddr, "drop_ref": badDrop, "until": badDate, "reserved slot": reserved} {
		err := try(g, "")
		if !errors.Is(err, ErrBadFieldTestGate) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := try(ftGate(t, day(30), slot), ftAddress()); !errors.Is(err, ErrFieldTestGateWithReportTo) {
		t.Errorf("gate with report-to: %v", err)
	}
}

func ftMember(slot string) *bundle.FieldTestMember {
	return &bundle.FieldTestMember{Until: day(60), ReportTo: ftAddress(), Drop: ftDrop, Slot: slot,
		Tok: bundle.FieldTestDropToken(bytes.Repeat([]byte{7}, 32), slot)}
}

// The member rides in the per-recipient half, never in the manifest;
// the signature still verifies; every rewrite drops one already in the
// input.
func TestRewrite_FieldTestMemberOnlyWhereGiven(t *testing.T) {
	in := buildStubPack(t, []string{"vless-reality", "hysteria2"})
	m := ftMember("AAECAwQFBgc")
	out, _, err := RewriteProfilesForRecipientWithFieldTest(in, fullParams(), nil, nil, m)
	if err != nil {
		t.Fatal(err)
	}
	got, err := bundle.ReadFieldTestMember(out)
	if err != nil || *got != *m {
		t.Fatalf("member: %+v %v", got, err)
	}
	b, err := bundle.ParseSBP(bytes.NewReader(out), int64(len(out)))
	if err != nil {
		t.Fatal(err)
	}
	if err := bundle.VerifyBundle(b); err != nil {
		t.Fatalf("the signature no longer verifies: %v", err)
	}
	manifest, _ := bundle.CanonicalManifestJSON(b.Manifest)
	if bytes.Contains(manifest, []byte(m.Tok)) || bytes.Contains(manifest, []byte(m.Drop)) {
		t.Fatal("the member is in the signed manifest")
	}

	sec := &bundle.UpdateSecret{Audience: bundle.AudiencePeople,
		Secret: bundle.DeriveUpdateSecret([]byte("root"), "rp-1", bundle.AudiencePeople)}
	wrappers := map[string]func([]byte) ([]byte, error){
		"Recipient": func(p []byte) ([]byte, error) {
			o, _, err := RewriteProfilesForRecipient(p, fullParams())
			return o, err
		},
		"WithSecret": func(p []byte) ([]byte, error) {
			o, _, err := RewriteProfilesForRecipientWithSecret(p, fullParams(), sec)
			return o, err
		},
		"WithMembers": func(p []byte) ([]byte, error) {
			o, _, err := RewriteProfilesForRecipientWithMembers(p, fullParams(), sec, nil)
			return o, err
		},
		"WithFieldTest(nil)": func(p []byte) ([]byte, error) {
			o, _, err := RewriteProfilesForRecipientWithFieldTest(p, fullParams(), sec, nil, nil)
			return o, err
		},
	}
	for name, w := range wrappers {
		again, err := w(out)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := bundle.ReadFieldTestMember(again); !errors.Is(err, bundle.ErrNoFieldTestMember) {
			t.Errorf("%s: a member rode through a reused input: %v", name, err)
		}
	}
	// Another tester's file replaces, never adds.
	m2 := ftMember("__________8")
	again, _, err := RewriteProfilesForRecipientWithFieldTest(out, fullParams(), nil, nil, m2)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := bundle.ReadFieldTestMember(again); got == nil || got.Slot != m2.Slot {
		t.Fatalf("member %+v", got)
	}
	// A malformed member is refused, and the error names no value.
	bad := ftMember("AAAAAAAAAAA") // the reserved self-test slot
	if _, _, err := RewriteProfilesForRecipientWithFieldTest(in, fullParams(), nil, nil, bad); err == nil {
		t.Fatal("a member naming the reserved slot was written")
	} else if bytes.Contains([]byte(fmt.Sprint(err)), []byte(bad.Tok)) {
		t.Fatal("the error quotes the token")
	}
}
