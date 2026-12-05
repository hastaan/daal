package freshness

// The size rules of a document that rides in a full note beside its
// pack (specs/update-ladder-v2.md §6.1, "The largest pack a note may
// carry").

import (
	"fmt"

	"daal/bundle-go/bundle"
)

// noteContainerFrame is the JSON a full note's container spends around
// its two base64 parts:
//
//	{"kind":"daal-refresh-v2","slot":"<16>","freshness":"","pack":"","standby_key":"<26>"}
//
// The standby key is always counted, so a later reveal can never push
// a note over the limit.
const noteContainerFrame = 120

// NotePackMax is the largest pack, in bytes, that fits in a full note
// beside a document of docBytes bytes:
//
//	120 + b64(D) + b64(P) ≤ 65532,  b64(n) = 4 × ceil(n / 3)
//
// It is 0 when the document alone does not leave room for any pack.
func NotePackMax(docBytes int) int {
	room := bundle.MaxFullNoteContainer - noteContainerFrame - b64Len(docBytes)
	if room < 4 {
		return 0
	}
	return room / 4 * 3
}

func b64Len(n int) int { return 4 * ((n + 2) / 3) }

// SignedSize is the exact length the document will have once signed:
// Sign and SignWithSubkey pad it to a multiple of the bucket, and the
// signature is fixed width, so the length is known before signing.
// subkeyCertJSON is the certificate SignWithSubkey will embed, or nil
// for the root key. doc is not changed.
func SignedSize(doc *Document, subkeyCertJSON []byte) (int, error) {
	if doc == nil {
		return 0, fmt.Errorf("freshness: nil document")
	}
	probe := *doc
	probe.SubkeyCert = nil
	if len(subkeyCertJSON) > 0 {
		c, err := canonicalRawJSON(subkeyCertJSON)
		if err != nil {
			return 0, fmt.Errorf("freshness: canonical subkey cert: %w", err)
		}
		probe.SubkeyCert = c
	}
	if err := padTo(&probe); err != nil {
		return 0, err
	}
	b, err := canonicalAll(&probe)
	if err != nil {
		return 0, err
	}
	return len(b), nil
}
