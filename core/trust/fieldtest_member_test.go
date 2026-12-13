package trust_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"

	"daal/bundle-go/bundle"
	"daal/bundle-go/fieldreport"
	"daal/bundle-go/importer"
	"daal/core/trust"
)

const ftDrop = "https://script.google.com/macros/s/AKfycbzTrustStoreInbox0123456789/exec"

func ftAddr() string {
	var pub [32]byte
	for i := range pub {
		pub[i] = byte(70 + i)
	}
	return fieldreport.EncodeAddress(pub)
}

func ftMember(t *testing.T, slot, until string) []byte {
	t.Helper()
	raw, err := bundle.MarshalFieldTestMember(bundle.FieldTestMember{Until: until, ReportTo: ftAddr(),
		Drop: ftDrop, Slot: slot, Tok: bundle.FieldTestDropToken(bytes.Repeat([]byte{3}, 32), slot)})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// ftEngineConfig is a row's engine config whose gate lists the slots.
func ftEngineConfig(t *testing.T, slots ...string) string {
	t.Helper()
	g := bundle.FieldTestGate{Until: "2027-02-01", ReportTo: ftAddr(), DropRef: bundle.FieldTestDropRef(ftDrop)}
	for _, s := range slots {
		g.Slots = append(g.Slots, bundle.FieldTestSlotRef(s))
	}
	for i := 0; len(g.Slots) < bundle.FieldTestGateSlots; i++ {
		h := sha256.Sum256([]byte(fmt.Sprint("decoy", i)))
		g.Slots = append(g.Slots, hex.EncodeToString(h[:16]))
	}
	raw, err := bundle.MarshalFieldTestGate(g)
	if err != nil {
		t.Fatal(err)
	}
	return `{"_desync":{"v":1},"_field_test":` + string(raw) + `}`
}

// SaveImport keeps the tester member in secrets_kv beside the commitment
// (specs/field-test-v1.md §1.2), never on the row: a save without one
// keeps it; an older-until member does not replace a held one that still
// passes the gate; a valid one replaces a held one that fails it; a route
// saved without a commitment, and a deleted route, hold none.
func TestStoreAdapter_KeepsTheFieldTestMember(t *testing.T) {
	a := &trust.StoreAdapter{S: openStore(t)}
	r := testRouteInputWithModifiers("")
	r.Endpoint = []byte(`{"v":1,"server":"203.0.113.9","port":443}`)
	r.SignedAt = "2026-12-13T10:00:00Z"
	save := func(member []byte, engineConfig string) {
		t.Helper()
		r.Profile = []byte("profile")
		r.FieldTestMember = member
		r.EngineConfig = engineConfig
		if err := a.SaveImport(testPublisherInput(), []importer.RouteInput{r}); err != nil {
			t.Fatal(err)
		}
	}
	held := func() string {
		got, err := a.S.GetSecret(bundle.FieldTestMemberStoreKey(r.RouteID))
		if err != nil {
			return ""
		}
		return string(got)
	}
	const slotA, slotB = "AAAAAAAAAAE", "BBBBBBBBBBA"
	cfgA := ftEngineConfig(t, slotA)
	current := ftMember(t, slotA, "2027-02-01")

	save(current, cfgA)
	if held() != string(current) {
		t.Fatalf("not kept: %q", held())
	}
	// Never on the row.
	row, err := a.S.GetRoute(r.RouteID)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"script.google", slotA, "fieldtest-member"} {
		if strings.Contains(row.FamilySpecificConfigJSON, s) {
			t.Fatalf("the row holds %q: %s", s, row.FamilySpecificConfigJSON)
		}
	}
	save(nil, cfgA) // a refresh, an older file, the Everyone file
	if held() != string(current) {
		t.Fatalf("a save without a member cleared it: %q", held())
	}
	save([]byte(`{"v":1,"slot":"x"}`), cfgA) // malformed: absent
	if held() != string(current) {
		t.Fatalf("a malformed member replaced the held one: %q", held())
	}
	// Re-importing an OLD tester file (older until, a revoked slot) does
	// not swap out the current member while it passes the gate.
	old := ftMember(t, slotB, "2027-01-01")
	save(old, cfgA)
	if held() != string(current) {
		t.Fatalf("an older-until member replaced a valid one: %q", held())
	}
	// The same until replaces (the newer file wins a tie).
	same := ftMember(t, slotB, "2027-02-01")
	save(same, cfgA)
	if held() != string(same) {
		t.Fatalf("an equal-until member did not replace: %q", held())
	}
	// A held member that fails the gate on the row being saved is
	// replaced even by an older-until one.
	save(current, cfgA)
	cfgB := ftEngineConfig(t, slotB) // slot A is no longer listed
	save(old, cfgB)
	if held() != string(old) {
		t.Fatalf("a member failing the gate was kept: %q", held())
	}
	// No gate on the row at all: the held member fails rule 5.
	save(current, cfgA)
	save(old, `{"_desync":{"v":1}}`)
	if held() != string(old) {
		t.Fatalf("a member with no gate was kept: %q", held())
	}

	// A route saved without a commitment holds none.
	save(current, cfgA)
	r.Endpoint, r.SignedAt = nil, ""
	if err := a.S.DeleteRoute(r.RouteID); err != nil {
		t.Fatal(err)
	}
	if held() != "" {
		t.Fatal("DeleteRoute left the member behind")
	}
	if err := a.S.PutSecret(bundle.FieldTestMemberStoreKey(r.RouteID), current); err != nil {
		t.Fatal(err)
	}
	save(nil, "")
	if held() != "" {
		t.Fatal("a route saved without a commitment kept the member")
	}
}
