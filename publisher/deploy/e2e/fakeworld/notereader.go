package fakeworld

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"daal/bundle-go/bundle"
	"daal/bundle-go/fullnote"
	"daal/publisher/deploy/freshness"
)

// NoteRead is what a test gives ReadFullNote: the file n as the fake
// GitHub received it, and what a person's phone holds.
type NoteRead struct {
	// N is the file n of a note tag, as committed.
	N []byte `json:"n"`
	// Secret is the update secret u, standard base64 of 32 bytes, and
	// Audience its audience ("people", "people/<g>").
	Secret   string `json:"secret_b64"`
	Audience string `json:"audience"`
	// PublisherPubHex is the relay's publisher root key: the document
	// and the pack must both be signed under it.
	PublisherPubHex string `json:"publisher_pub_hex"`
	// RelayPackID, when set, is the pack id the phone runs: the
	// document must name it, or name it in supersedes.
	RelayPackID string `json:"relay_pack_id"`
	// NowUnix is the reader's clock; 0 means the real clock.
	NowUnix int64 `json:"now_unix"`
}

// NoteReading is what the reader found. Real is the one verdict a test
// needs: the note opened, its document verified and names no address,
// and the pack beside it is the one the document names and is signed
// by the same publisher. Every other field says where it stopped.
// Nothing secret is in it, and no note name or address.
type NoteReading struct {
	Real bool `json:"real"`
	// Why names the first check that failed ("" when Real).
	Why string `json:"why"`

	Opened              bool   `json:"opened"`
	Epoch               uint64 `json:"epoch"`
	SlotMatches         bool   `json:"slot_matches"`
	HasDocument         bool   `json:"has_document"`
	DocumentVerified    bool   `json:"document_verified"`
	DocumentError       string `json:"document_error,omitempty"`
	NotesOnly           bool   `json:"notes_only"`
	CurrentBundleSHA256 string `json:"current_bundle_sha256"`
	RelayPackID         string `json:"relay_pack_id"`
	Sequence            uint64 `json:"sequence"`
	NotAfter            string `json:"not_after"`
	HasPack             bool   `json:"has_pack"`
	PackSHA256          string `json:"pack_sha256"`
	PackMatches         bool   `json:"pack_matches"`
	PackVerified        bool   `json:"pack_verified"`
	PackError           string `json:"pack_error,omitempty"`
	HasStandbyKey       bool   `json:"has_standby_key"`
}

// noteContainer is the daal-refresh-v2 container, read strictly: an
// unknown member is a container no phone reads.
type noteContainer struct {
	Kind       string `json:"kind"`
	Slot       string `json:"slot"`
	Freshness  string `json:"freshness"`
	Pack       string `json:"pack"`
	StandbyKey string `json:"standby_key"`
}

// ReadFullNote opens one full note of the git-tag carrier the way a
// phone does: the text form of n, the seal under each reader epoch of
// the person's secret (fullnote.Open, the phone's own opener), the
// container under the slot that secret gives, the document checked
// with the helper's verifier, and the pack's hash and signature.
//
// It is a test's reader, not the phone's walk: it says whether a note
// is real, and does not decide what a phone would apply.
func ReadFullNote(in NoteRead) NoteReading {
	var out NoteReading
	stop := func(why string) NoteReading { out.Why = why; return out }

	now := time.Unix(in.NowUnix, 0).UTC()
	if in.NowUnix == 0 {
		now = time.Now().UTC()
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(in.Secret)
	if err != nil || len(raw) != bundle.UpdateSecretLen || !bundle.UpdateAudienceOK(in.Audience) {
		return stop("bad_secret")
	}
	pub, err := hex.DecodeString(in.PublisherPubHex)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return stop("bad_publisher_key")
	}
	u := &bundle.UpdateSecret{Audience: in.Audience}
	copy(u.Secret[:], raw)

	sealed, err := bundle.DecodeFullNoteText(strings.TrimSpace(string(in.N)))
	if err != nil {
		return stop("not_a_note")
	}
	// Filler is random bytes of a sealed note's size: no secret opens it.
	o, err := fullnote.Open(bundle.NoteCarrierGitTag, now, sealed, []*bundle.UpdateSecret{u})
	if err != nil {
		return stop("did_not_open")
	}
	out.Opened, out.Epoch = true, o.Epoch

	var c noteContainer
	dec := json.NewDecoder(bytes.NewReader(o.Container))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil || dec.More() || c.Kind != "daal-refresh-v2" {
		return stop("not_a_container")
	}
	out.SlotMatches = c.Slot == o.Slot
	if !out.SlotMatches {
		return stop("slot_mismatch")
	}
	out.HasStandbyKey = c.StandbyKey != ""
	if c.Freshness == "" {
		return stop("no_document")
	}
	out.HasDocument = true
	docBytes, err := base64.StdEncoding.Strict().DecodeString(c.Freshness)
	if err != nil {
		return stop("document_not_base64")
	}
	doc, err := freshness.VerifyDocument(docBytes, freshness.VerifyOpts{
		PublisherRootPub:  ed25519.PublicKey(pub),
		Now:               now,
		ExpectRelayPackID: in.RelayPackID,
	})
	if err != nil {
		out.DocumentError = err.Error()
		return stop("document_refused")
	}
	out.DocumentVerified = true
	out.NotesOnly = doc.NotesOnly()
	out.CurrentBundleSHA256 = strings.ToLower(doc.CurrentBundleSHA256)
	out.RelayPackID = doc.RelayPackID
	out.Sequence = doc.Sequence
	out.NotAfter = doc.NotAfter
	if !out.NotesOnly {
		return stop("document_names_an_address")
	}
	if c.Pack == "" {
		return stop("no_pack")
	}
	out.HasPack = true
	pack, err := base64.StdEncoding.Strict().DecodeString(c.Pack)
	if err != nil {
		return stop("pack_not_base64")
	}
	sum := sha256.Sum256(pack)
	out.PackSHA256 = hex.EncodeToString(sum[:])
	out.PackMatches = out.PackSHA256 == out.CurrentBundleSHA256
	if !out.PackMatches {
		return stop("pack_mismatch")
	}
	if err := verifyPack(pack, pub); err != nil {
		out.PackError = err.Error()
		return stop("pack_refused")
	}
	out.PackVerified = true
	out.Real = true
	return out
}

// verifyPack checks the pack's own signature, on the real clock (packs
// live months; the importer checks the same way), and that the
// publisher who signed it is the one the document names.
func verifyPack(pack, pub []byte) error {
	b, err := bundle.ParseSBP(bytes.NewReader(pack), int64(len(pack)))
	if err != nil {
		return fmt.Errorf("parse: %w", err)
	}
	if err := bundle.VerifyBundle(b); err != nil {
		return fmt.Errorf("verify: %w", err)
	}
	if !bytes.Equal(b.PublisherPub, pub) {
		return errors.New("signed by another publisher")
	}
	return nil
}
