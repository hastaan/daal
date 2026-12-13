package bundle

// fieldtest.go — the per-tester switch of the field test
// (specs/field-test-v1.md §1).
//
// Two halves, and test mode needs BOTH:
//
//  1. The TESTER MEMBER, archive member FieldTestMemberPath of the inner
//     `.sbp`, beside update/secret.json and update/carriers.json. It is
//     written only into a PERSON's file (a `.sbpx`, sealed to that
//     person), never into the Everyone file and never into
//     manifest.json:
//
//     {"v":1,"until":"2027-02-10","report_to":"daal1…",
//     "drop":"https://script.google.com/macros/s/<id>/exec",
//     "slot":"<11 b64url>","tok":"<22 b64url>"}
//
//     The drop URL and the token live ONLY here (encrypted to the
//     person, then in secrets_kv on the phone under
//     FieldTestMemberStoreKey). Like the carriers, the member is NOT
//     signed, its member set is exact, its size bounded (2 KiB), and a
//     malformed member is ABSENT, never a refusal. Every reader that
//     does not know the name skips it, so an old build imports the file
//     unchanged.
//
//  2. The signed GATE, member FieldTestGateKey of each route's signed
//     family_specific_config (written by the binder):
//
//     "_field_test": {"v":1,"until":"2027-02-10","report_to":"daal1…",
//     "drop_ref":"<32 hex>","slots":[16 × "<32 hex>"]}
//
//     It holds a public report address and hashes only, so it may sit on
//     the unencrypted route row (EngineFamilyConfigKeys). `slots` is
//     always exactly 16 entries (the real slot refs plus random decoys)
//     so the public skeleton does not say how many testers there are.
//
// What a planted member can do: nothing without a gate. Its slot ref must
// be in the publisher-signed list, and its report_to and drop ref must
// equal the signed ones (FieldTestMember.Check), so a planter can neither
// redirect reports to their own key or inbox nor enable a phone the
// publisher did not list.

import (
	"archive/zip"
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"time"

	"daal/bundle-go/fieldreport"
)

// FieldTestMemberPath is the archive member carrying the tester member.
const FieldTestMemberPath = "fieldtest/member.json"

// FieldTestGateKey is the family_specific_config member carrying the
// signed gate.
const FieldTestGateKey = "_field_test"

// FieldTestMaxDays bounds every field-test window: a member's until, a
// gate's until after the day it was signed, and how far ahead of today a
// phone accepts a window.
const FieldTestMaxDays = 60

// FieldTestVersion is the only version of the member and the gate.
const FieldTestVersion = 1

// FieldTestGateSlots is the exact number of slot refs every gate carries.
const FieldTestGateSlots = 16

// FieldTestReservedSlot is the slot the inbox self-test writes under
// (`reports-pull --selftest`, specs/field-test-v1.md §7.5). It has the
// shape of a slot (FieldTestSlotOK) but is never a tester's: a member
// naming it is malformed, and the wizard never puts it in a gate.
const FieldTestReservedSlot = "AAAAAAAAAAA"

// maxFieldTestMemberBytes bounds the member: a real one is under 300 bytes.
const maxFieldTestMemberBytes = 2048

// maxFieldTestGateBytes bounds the gate (16 refs of 34 bytes and a header).
const maxFieldTestGateBytes = 2048

var (
	// ErrNoFieldTestMember: the file carries no tester member.
	ErrNoFieldTestMember = errors.New("bundle: no field-test member in this file")
	// ErrFieldTestMemberMalformed: the member is present and unusable.
	// Callers treat it as absent.
	ErrFieldTestMemberMalformed = errors.New("bundle: malformed field-test member")
	// ErrNoFieldTestGate: the route's config carries no gate.
	ErrNoFieldTestGate = errors.New("bundle: no field-test gate")
	// ErrFieldTestGateMalformed: the gate is present and unusable.
	ErrFieldTestGateMalformed = errors.New("bundle: malformed field-test gate")
)

// FieldTestMember is one parsed tester member. Every field is required.
type FieldTestMember struct {
	Until    string // YYYY-MM-DD (UTC calendar day)
	ReportTo string // daal1… (canonical form)
	Drop     string // the inbox /exec URL (FieldTestDropURLOK)
	Slot     string // 11 base64url characters (FieldTestSlotOK)
	Tok      string // 22 base64url characters (FieldTestDropToken)
}

// fieldTestMemberWire fixes the canonical member order.
type fieldTestMemberWire struct {
	V        int    `json:"v"`
	Until    string `json:"until"`
	ReportTo string `json:"report_to"`
	Drop     string `json:"drop"`
	Slot     string `json:"slot"`
	Tok      string `json:"tok"`
}

// FieldTestGate is one parsed signed gate.
type FieldTestGate struct {
	Until    string   // YYYY-MM-DD
	ReportTo string   // daal1…
	DropRef  string   // FieldTestDropRef of the inbox URL
	Slots    []string // exactly FieldTestGateSlots distinct 32-hex refs, sorted
}

type fieldTestGateWire struct {
	V        int      `json:"v"`
	Until    string   `json:"until"`
	ReportTo string   `json:"report_to"`
	DropRef  string   `json:"drop_ref"`
	Slots    []string `json:"slots"`
}

// FieldTestMemberStoreKey is the secrets_kv key under which a device
// keeps the tester member of a route's file (its canonical JSON). Never
// on the route row; deleted with the route's endpoint secrets.
func FieldTestMemberStoreKey(routeID string) string { return "fieldtest-member:" + routeID }

var (
	reFieldTestDrop = regexp.MustCompile(`^https://script\.google\.com/macros/s/[A-Za-z0-9_-]{20,120}/exec$`)
	reRef32         = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

// FieldTestDropURLOK: exactly https://script.google.com/macros/s/<id>/exec
// with <id> = [A-Za-z0-9_-]{20,120}; no query, fragment, port or userinfo.
func FieldTestDropURLOK(u string) bool { return reFieldTestDrop.MatchString(u) }

// FieldTestSlotOK: 11 base64url characters, the canonical encoding of 8
// bytes. Shape only (the reserved self-test slot passes).
func FieldTestSlotOK(s string) bool { return b64urlExact(s, 11, 8) }

// fieldTestTokOK: 22 base64url characters, the canonical encoding of 16 bytes.
func fieldTestTokOK(s string) bool { return b64urlExact(s, 22, 16) }

func b64urlExact(s string, chars, n int) bool {
	if len(s) != chars {
		return false
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(s)
	return err == nil && len(b) == n && base64.RawURLEncoding.EncodeToString(b) == s
}

// FieldTestDropRef is hex(SHA-256("daal-fieldtest-drop\n" + url))[0:32]:
// the gate's public handle on the inbox URL.
func FieldTestDropRef(dropURL string) string {
	h := sha256.Sum256([]byte("daal-fieldtest-drop\n" + dropURL))
	return hex.EncodeToString(h[:16])
}

// FieldTestSlotRef is hex(SHA-256("daal-fieldtest-slot\n" + slot))[0:32]:
// the gate's public handle on a tester slot.
func FieldTestSlotRef(slot string) string {
	h := sha256.Sum256([]byte("daal-fieldtest-slot\n" + slot))
	return hex.EncodeToString(h[:16])
}

// FieldTestDropToken is the slot's upload token:
// b64url_nopad(HMAC-SHA256(drop_key, "daal-drop-v1\n" + slot)[0:16]).
// dropKey is the inbox's 32-byte write key; the token is a secret.
func FieldTestDropToken(dropKey []byte, slot string) string {
	m := hmac.New(sha256.New, dropKey)
	m.Write([]byte("daal-drop-v1\n" + slot))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil)[:16])
}

// fieldTestDay parses a canonical YYYY-MM-DD as midnight UTC.
func fieldTestDay(s string) (time.Time, bool) {
	t, err := time.Parse("2006-01-02", s)
	if err != nil || t.Format("2006-01-02") != s {
		return time.Time{}, false
	}
	return t.UTC(), true
}

// utcDay is t's UTC calendar day at midnight.
func utcDay(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// reportToOK: a daal1… address in its canonical (lowercase, bare) form.
func reportToOK(s string) bool {
	pub, err := fieldreport.DecodeAddress(s)
	return err == nil && fieldreport.EncodeAddress(pub) == s
}

// Validate applies the member rules (shape only; Check holds the dates).
func (m *FieldTestMember) Validate() error {
	bad := func(what string) error { return fmt.Errorf("%w: %s", ErrFieldTestMemberMalformed, what) }
	switch {
	case m == nil:
		return bad("nil")
	case !func() bool { _, ok := fieldTestDay(m.Until); return ok }():
		return bad("until")
	case !reportToOK(m.ReportTo):
		return bad("report_to")
	case !FieldTestDropURLOK(m.Drop):
		return bad("drop")
	case !FieldTestSlotOK(m.Slot) || m.Slot == FieldTestReservedSlot:
		return bad("slot")
	case !fieldTestTokOK(m.Tok):
		return bad("tok")
	}
	return nil
}

// MarshalFieldTestMember is the member's canonical bytes
// (v, until, report_to, drop, slot, tok).
func MarshalFieldTestMember(m FieldTestMember) ([]byte, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return json.Marshal(fieldTestMemberWire{V: FieldTestVersion, Until: m.Until, ReportTo: m.ReportTo,
		Drop: m.Drop, Slot: m.Slot, Tok: m.Tok})
}

// ParseFieldTestMemberJSON reads the member (as carried, as a device
// stored it under FieldTestMemberStoreKey, or as the creds JSON's
// field_test). Strict: the exact member set, no duplicates, v = 1, every
// rule, at most 2 KiB. The error never quotes a value.
func ParseFieldTestMemberJSON(raw []byte) (*FieldTestMember, error) {
	bad := func(what string) (*FieldTestMember, error) {
		return nil, fmt.Errorf("%w: %s", ErrFieldTestMemberMalformed, what)
	}
	if len(raw) > maxFieldTestMemberBytes {
		return bad("too long")
	}
	top, err := strictObject(raw)
	if err != nil {
		return bad("not an object")
	}
	if len(top) != 6 {
		return bad("member set")
	}
	var v int
	if err := json.Unmarshal(top["v"], &v); err != nil || v != FieldTestVersion {
		return bad("version")
	}
	m := &FieldTestMember{}
	for k, dst := range map[string]*string{"until": &m.Until, "report_to": &m.ReportTo, "drop": &m.Drop,
		"slot": &m.Slot, "tok": &m.Tok} {
		r, ok := top[k]
		if !ok || jsonStringStrict(r, dst) != nil {
			return bad("member set")
		}
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return m, nil
}

// jsonStringStrict decodes a JSON string (never null, never another type).
func jsonStringStrict(raw json.RawMessage, dst *string) error {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || t[0] != '"' {
		return errors.New("not a string")
	}
	return json.Unmarshal(t, dst)
}

// ReadFieldTestMember finds the member in a `.sbp` archive (bounded
// read). ErrNoFieldTestMember when absent, ErrFieldTestMemberMalformed
// when unusable (a phone treats both as absent).
func ReadFieldTestMember(sbp []byte) (*FieldTestMember, error) {
	zr, err := zip.NewReader(bytes.NewReader(sbp), int64(len(sbp)))
	if err != nil {
		return nil, fmt.Errorf("%w: archive", ErrFieldTestMemberMalformed)
	}
	for _, f := range zr.File {
		if f.Name != FieldTestMemberPath {
			continue
		}
		if f.UncompressedSize64 > maxFieldTestMemberBytes {
			return nil, fmt.Errorf("%w: too long", ErrFieldTestMemberMalformed)
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("%w: open", ErrFieldTestMemberMalformed)
		}
		data, err := io.ReadAll(io.LimitReader(rc, maxFieldTestMemberBytes+1))
		rc.Close()
		if err != nil {
			return nil, fmt.Errorf("%w: read", ErrFieldTestMemberMalformed)
		}
		return ParseFieldTestMemberJSON(data)
	}
	return nil, ErrNoFieldTestMember
}

// Validate applies the gate rules: v 1, a canonical date, a canonical
// daal1… address, a 32-hex drop ref, exactly 16 distinct 32-hex slot
// refs (as signed they are also sorted: ParseFieldTestGateJSON). The 60-day bound against the signing date is the binder's
// and Check's (the gate alone does not know when it was signed).
func (g *FieldTestGate) Validate() error {
	bad := func(what string) error { return fmt.Errorf("%w: %s", ErrFieldTestGateMalformed, what) }
	if g == nil {
		return bad("nil")
	}
	if _, ok := fieldTestDay(g.Until); !ok {
		return bad("until")
	}
	if !reportToOK(g.ReportTo) {
		return bad("report_to")
	}
	if !reRef32.MatchString(g.DropRef) {
		return bad("drop_ref")
	}
	if len(g.Slots) != FieldTestGateSlots {
		return bad("slots count")
	}
	seen := make(map[string]bool, len(g.Slots))
	for _, s := range g.Slots {
		if !reRef32.MatchString(s) {
			return bad("slots entry")
		}
		if seen[s] {
			return bad("slots not distinct")
		}
		seen[s] = true
	}
	return nil
}

// MarshalFieldTestGate is the gate's canonical bytes (v, until,
// report_to, drop_ref, slots sorted). The input's Slots are not changed.
func MarshalFieldTestGate(g FieldTestGate) ([]byte, error) {
	slots := append([]string(nil), g.Slots...)
	sort.Strings(slots)
	g.Slots = slots
	if err := g.Validate(); err != nil {
		return nil, err
	}
	return json.Marshal(fieldTestGateWire{V: FieldTestVersion, Until: g.Until, ReportTo: g.ReportTo,
		DropRef: g.DropRef, Slots: slots})
}

// ParseFieldTestGateJSON reads a gate as signed: strict member set
// (v, until, report_to, drop_ref, slots), no duplicates, every rule.
func ParseFieldTestGateJSON(raw []byte) (*FieldTestGate, error) {
	bad := func(what string) (*FieldTestGate, error) {
		return nil, fmt.Errorf("%w: %s", ErrFieldTestGateMalformed, what)
	}
	if len(raw) > maxFieldTestGateBytes {
		return bad("too long")
	}
	top, err := strictObject(raw)
	if err != nil {
		return bad("not an object")
	}
	if len(top) != 5 {
		return bad("member set")
	}
	var v int
	if err := json.Unmarshal(top["v"], &v); err != nil || v != FieldTestVersion {
		return bad("version")
	}
	g := &FieldTestGate{}
	for k, dst := range map[string]*string{"until": &g.Until, "report_to": &g.ReportTo, "drop_ref": &g.DropRef} {
		r, ok := top[k]
		if !ok || jsonStringStrict(r, dst) != nil {
			return bad("member set")
		}
	}
	sl, ok := top["slots"]
	if !ok || len(bytes.TrimSpace(sl)) == 0 || bytes.TrimSpace(sl)[0] != '[' {
		return bad("slots")
	}
	var raws []json.RawMessage
	if err := json.Unmarshal(sl, &raws); err != nil {
		return bad("slots")
	}
	for _, r := range raws {
		var s string
		if jsonStringStrict(r, &s) != nil {
			return bad("slots entry")
		}
		g.Slots = append(g.Slots, s)
	}
	if err := g.Validate(); err != nil {
		return nil, err
	}
	if !sort.StringsAreSorted(g.Slots) {
		return bad("slots not sorted")
	}
	return g, nil
}

// FieldTestGateFromEngineConfig reads the gate from a route row's
// engine config (EngineFamilyConfig's output). ErrNoFieldTestGate when
// the config is empty or carries none; ErrFieldTestGateMalformed when
// the member is there and unusable (test mode treats both as "no gate").
func FieldTestGateFromEngineConfig(engineConfigJSON string) (*FieldTestGate, error) {
	if len(bytes.TrimSpace([]byte(engineConfigJSON))) == 0 {
		return nil, ErrNoFieldTestGate
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal([]byte(engineConfigJSON), &all); err != nil {
		return nil, fmt.Errorf("%w: config", ErrFieldTestGateMalformed)
	}
	raw, ok := all[FieldTestGateKey]
	if !ok {
		return nil, ErrNoFieldTestGate
	}
	return ParseFieldTestGateJSON(raw)
}

// Matches is §1.1 rule 5 alone: the member's report_to equals the
// gate's, its drop URL hashes to the gate's drop_ref, and its slot ref
// is listed. Dates are not looked at (Check).
func (m *FieldTestMember) Matches(g *FieldTestGate) bool {
	if m == nil || g == nil || m.Validate() != nil || g.Validate() != nil {
		return false
	}
	if m.ReportTo != g.ReportTo || FieldTestDropRef(m.Drop) != g.DropRef {
		return false
	}
	ref := FieldTestSlotRef(m.Slot)
	for _, s := range g.Slots {
		if s == ref {
			return true
		}
	}
	return false
}

// Check is §1.1 rules 5 and 6 for one member against the gate on its
// route: signedAt is the route's signed manifest created_at
// (RouteEndpointSignedAtKey), now the phone's clock. ok means test mode
// may be on for this route until the returned UTC day (inclusive,
// midnight UTC of min(M.until, G.until)). why is a closed word when not
// ok: no_member, no_gate, report_to, drop_ref, slot, signed_at,
// gate_too_long, too_far, expired. Rule 7 (the local revoked list) is
// the engine's.
func (m *FieldTestMember) Check(g *FieldTestGate, signedAt, now time.Time) (until time.Time, ok bool, why string) {
	if m == nil || m.Validate() != nil {
		return time.Time{}, false, "no_member"
	}
	if g == nil || g.Validate() != nil {
		return time.Time{}, false, "no_gate"
	}
	switch {
	case m.ReportTo != g.ReportTo:
		return time.Time{}, false, "report_to"
	case FieldTestDropRef(m.Drop) != g.DropRef:
		return time.Time{}, false, "drop_ref"
	case !m.Matches(g):
		return time.Time{}, false, "slot"
	}
	if signedAt.IsZero() {
		return time.Time{}, false, "signed_at"
	}
	mu, _ := fieldTestDay(m.Until)
	gu, _ := fieldTestDay(g.Until)
	if gu.After(utcDay(signedAt).AddDate(0, 0, FieldTestMaxDays)) {
		return time.Time{}, false, "gate_too_long"
	}
	eff := mu
	if gu.Before(eff) {
		eff = gu
	}
	today := utcDay(now)
	if eff.After(today.AddDate(0, 0, FieldTestMaxDays)) {
		return time.Time{}, false, "too_far"
	}
	if today.After(eff) {
		return time.Time{}, false, "expired"
	}
	return eff, true, ""
}
