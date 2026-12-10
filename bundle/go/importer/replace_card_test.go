package importer_test

// A file whose relay pack another card on this device holds
// (ReasonPackHeldByOtherCard). Only a file whose signer the device
// already trusts is told which card holds it; any other keeps the
// warning that the key does not match. ImportReplacing puts a trusted
// file in place of the card the person confirmed, and hands the store
// that card to remove only with the save.

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"daal/bundle-go/bundle"
	"daal/bundle-go/importer"
)

// heldState is deviceState whose relay packs may be held by other cards:
// holders[pack] lists them in order. It resolves every route under
// "ns/<manifest id>".
type heldState struct {
	*deviceState
	holders  map[string][]importer.HeldBy
	replaced []*importer.HeldBy // PublisherInput.Replace of each save
}

func (h *heldState) holder(pack string, skip *importer.HeldBy) error {
	for _, c := range h.holders[pack] {
		if skip != nil && strings.EqualFold(c.PublisherID, skip.PublisherID) && c.Label == skip.Label {
			continue
		}
		return &importer.PackHeldError{PackID: pack, HeldBy: c}
	}
	return nil
}

func (h *heldState) ids(mids []string) map[string]string {
	out := map[string]string{}
	for _, m := range mids {
		out[m] = "ns/" + m
	}
	return out
}

func (h *heldState) StoredRouteIDs(fp, prior, pack string, mids []string) (map[string]string, error) {
	if err := h.holder(pack, nil); err != nil {
		return nil, err
	}
	return h.ids(mids), nil
}

func (h *heldState) StoredRouteIDsReplacing(fp, prior, pack string, mids []string, replace importer.HeldBy) (map[string]string, error) {
	if err := h.holder(pack, &replace); err != nil {
		return nil, err
	}
	return h.ids(mids), nil
}

func (h *heldState) SaveImport(p importer.PublisherInput, routes []importer.RouteInput) error {
	h.replaced = append(h.replaced, p.Replace)
	return h.deviceState.SaveImport(p, routes)
}

const heldPack = "rp-importer-test-001"

var cardA = importer.HeldBy{PublisherID: "aa11", Label: "Family Relay", RouteID: "r1"}

func heldFile(t *testing.T) (body []byte, fp string, st *heldState) {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	body = makeBundleSignedBy(t, pub, priv, func(m *bundle.Manifest) { addRelayPack(t, m) })
	st = &heldState{deviceState: newDeviceState(), holders: map[string][]importer.HeldBy{heldPack: {cardA}}}
	return body, bundle.PublisherFingerprint(pub).Hex, st
}

// A signer this device trusts is told which card holds the pack; the
// person may put the file in its place, and the store is handed that
// card with the save.
func TestImport_PackHeld_TrustedSignerNamesTheCardAndMayReplaceIt(t *testing.T) {
	body, fp, st := heldFile(t)
	st.pinned[fp] = importer.Pin{TrustLevel: "tofu_friend", KeyStatus: "active"}
	now := time.Now().UTC()
	v, err := importer.ImportBytes(body, st, wordlists(), now)
	if v.Reason != importer.ReasonPackHeldByOtherCard || v.HeldBy == nil || *v.HeldBy != cardA || !errors.Is(err, importer.ErrRouteOwnerConflict) {
		t.Fatalf("verdict %+v %v", v, err)
	}
	if st.saveCalls != 0 {
		t.Fatal("a refused file was saved")
	}
	v, err = importer.ImportReplacing(body, *v.HeldBy, st, wordlists(), now)
	if err != nil || v.Kind != importer.VerdictImported {
		t.Fatalf("replace: %+v %v", v, err)
	}
	if len(st.replaced) != 1 || st.replaced[0] == nil || *st.replaced[0] != cardA {
		t.Fatalf("the store was handed %+v", st.replaced)
	}
	// A plain import hands the store no card.
	st.holders = nil
	if v, err := importer.ImportBytes(body, st, wordlists(), now); err != nil || v.Kind != importer.VerdictImported || st.replaced[1] != nil {
		t.Fatalf("plain import: %+v %v %+v", v, err, st.replaced)
	}
}

// A signer this device does not trust (never seen, trusted "once", or
// its key revoked): the pack-held refusal keeps the warning that the key
// does not match, names no card, and ImportReplacing removes nothing.
// This is a copied file: someone else's key, the same pack id.
func TestImport_PackHeld_UntrustedSignerKeepsTheKeyWarning(t *testing.T) {
	for name, pin := range map[string]*importer.Pin{
		"never seen":  nil,
		"once":        {TrustLevel: "unknown", KeyStatus: "active"},
		"key revoked": {TrustLevel: "tofu_friend", KeyStatus: "revoked"},
	} {
		t.Run(name, func(t *testing.T) {
			body, fp, st := heldFile(t)
			if pin != nil {
				st.pinned[fp] = *pin
			}
			now := time.Now().UTC()
			v, err := importer.ImportBytes(body, st, wordlists(), now)
			if v.Kind != importer.VerdictRejected || v.Reason != "publisher_key_changed" || v.HeldBy != nil || err == nil {
				t.Fatalf("verdict %+v %v", v, err)
			}
			if raw, _ := json.Marshal(v); strings.Contains(string(raw), "HeldBy") {
				t.Fatalf("verdict JSON names a card: %s", raw)
			}
			v, err = importer.ImportReplacing(body, cardA, st, wordlists(), now)
			if v.Kind != importer.VerdictRejected || v.Reason != "publisher_key_changed" || !errors.Is(err, importer.ErrReplaceUntrusted) {
				t.Fatalf("replace: %+v %v", v, err)
			}
			if st.saveCalls != 0 || len(st.replaced) != 0 {
				t.Fatal("an untrusted file was saved")
			}
		})
	}
}

// After the trust question the same holds: a file the person has just
// trusted is not offered another card's place.
func TestAcceptTrustPrompt_PackHeldKeepsTheKeyWarning(t *testing.T) {
	body, _, st := heldFile(t)
	v, err := importer.AcceptTrustPrompt("trust", body, st, wordlists(), time.Now().UTC())
	if v.Reason != "publisher_key_changed" || v.HeldBy != nil || err == nil || st.saveCalls != 0 {
		t.Fatalf("verdict %+v %v", v, err)
	}
}

// A file that carries a rotation chain that does not verify reports the
// rotation's refusal, not the card: the chain is decided before the
// card is named.
func TestImport_PackHeld_FailedRotationReportsTheRotation(t *testing.T) {
	body, _, st := heldFile(t)
	oldPub, _, _ := ed25519.GenerateKey(rand.Reader)
	oldFP := bundle.PublisherFingerprint(oldPub).Hex
	st.pinned[oldFP] = importer.Pin{TrustLevel: "revoked", KeyStatus: "revoked"}
	doc, _ := json.Marshal(importer.RotationChainDoc{V: 1, Kind: "root_rotation", OldRootFingerprintHex: oldFP})
	body = withMember(t, body, "trust/rotation.json", doc)
	v, err := importer.ImportBytes(body, st, wordlists(), time.Now().UTC())
	if v.Reason != "publisher_revoked" || v.HeldBy != nil || err == nil || st.saveCalls != 0 {
		t.Fatalf("verdict %+v %v", v, err)
	}
	if v, err := importer.ImportReplacing(body, cardA, st, wordlists(), time.Now().UTC()); !errors.Is(err, importer.ErrReplaceUntrusted) || st.saveCalls != 0 {
		t.Fatalf("replace: %+v %v", v, err)
	}
}

// Another card that holds the pack too still refuses the file, and is
// the one named: nothing is saved and no card is handed over.
func TestImportReplacing_AnotherHolderStillRefuses(t *testing.T) {
	body, fp, st := heldFile(t)
	st.pinned[fp] = importer.Pin{TrustLevel: "tofu_friend", KeyStatus: "active"}
	cardC := importer.HeldBy{PublisherID: "cc33", Label: "Other", RouteID: "x1"}
	st.holders[heldPack] = []importer.HeldBy{cardA, cardC}
	v, err := importer.ImportReplacing(body, cardA, st, wordlists(), time.Now().UTC())
	if v.Reason != importer.ReasonPackHeldByOtherCard || v.HeldBy == nil || *v.HeldBy != cardC || err == nil {
		t.Fatalf("verdict %+v %v", v, err)
	}
	if st.saveCalls != 0 || len(st.replaced) != 0 {
		t.Fatal("saved past another holder")
	}
}

// A State that cannot replace a card refuses, and saves nothing.
func TestImportReplacing_StateWithoutReplacerRefuses(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	body := makeBundleSignedBy(t, pub, priv, func(m *bundle.Manifest) { addRelayPack(t, m) })
	st := newDeviceState()
	st.pinned[bundle.PublisherFingerprint(pub).Hex] = importer.Pin{TrustLevel: "tofu_friend", KeyStatus: "active"}
	v, err := importer.ImportReplacing(body, cardA, st, wordlists(), time.Now().UTC())
	if v.Kind != importer.VerdictRejected || err == nil || st.saveCalls != 0 {
		t.Fatalf("verdict %+v %v", v, err)
	}
}

// A file whose key rotated from a key the device does not trust in that
// sense (trusted "once", or its key revoked) is that same untrusted
// signer: the held pack keeps the key warning and Replace removes
// nothing. The same chain from a trusted key is told the card, so the
// refusal is the old key's trust, not a broken chain.
func TestImport_PackHeld_RotationFromUntrustedKeyKeepsTheKeyWarning(t *testing.T) {
	for name, tc := range map[string]struct {
		oldPin  importer.Pin
		trusted bool
	}{
		"from once":        {importer.Pin{TrustLevel: "unknown", KeyStatus: "active"}, false},
		"from revoked key": {importer.Pin{TrustLevel: "tofu_friend", KeyStatus: "revoked"}, false},
		"from trusted":     {importer.Pin{TrustLevel: "tofu_friend", KeyStatus: "active"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			now := time.Now().UTC()
			oldPub, oldPriv, _ := ed25519.GenerateKey(rand.Reader)
			newPub, newPriv, _ := ed25519.GenerateKey(rand.Reader)
			body := makeBundleSignedBy(t, newPub, newPriv, func(m *bundle.Manifest) { addRelayPack(t, m) })
			doc := importer.RotationChainDoc{
				V: 1, Kind: "root_rotation",
				OldRootFingerprintHex: bundle.PublisherFingerprint(oldPub).Hex,
				OldRootPubHex:         hex.EncodeToString(oldPub),
				NewRootPubHex:         hex.EncodeToString(newPub),
				TransitionStartsAt:    now.Add(-time.Hour).Format(time.RFC3339),
				TransitionEndsAt:      now.Add(time.Hour).Format(time.RFC3339),
			}
			doc.SignatureHex = hex.EncodeToString(ed25519.Sign(oldPriv, importer.CanonicalRotation(doc)))
			raw, _ := json.Marshal(doc)
			body = withMember(t, body, "trust/rotation.json", raw)
			st := &heldState{deviceState: newDeviceState(), holders: map[string][]importer.HeldBy{heldPack: {cardA}}}
			st.pinned[doc.OldRootFingerprintHex] = tc.oldPin

			v, err := importer.ImportBytes(body, st, wordlists(), now)
			if tc.trusted {
				if v.Reason != importer.ReasonPackHeldByOtherCard || v.HeldBy == nil || *v.HeldBy != cardA {
					t.Fatalf("trusted rotation: %+v %v", v, err)
				}
				return
			}
			if v.Kind != importer.VerdictRejected || v.Reason != "publisher_key_changed" || v.HeldBy != nil || err == nil {
				t.Fatalf("verdict %+v %v", v, err)
			}
			v, err = importer.ImportReplacing(body, cardA, st, wordlists(), now)
			if v.Kind != importer.VerdictRejected || !errors.Is(err, importer.ErrReplaceUntrusted) {
				t.Fatalf("replace: %+v %v", v, err)
			}
			if st.saveCalls != 0 || len(st.replaced) != 0 {
				t.Fatal("a file rotated from an untrusted key replaced a card")
			}
		})
	}
}
