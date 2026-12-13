package reportdrop

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"

	"daal/bundle-go/bundle"
)

// KeySize is the drop key's length: 32 random bytes made on the
// publisher (custody alias daal.fieldtest.drop.key, §7.4).
const KeySize = 32

// ReservedSlot is the self-test slot (reports-pull --selftest). It is
// never given to a tester, never put in a gate, and a member naming it
// is malformed (bundle.FieldTestReservedSlot).
const ReservedSlot = bundle.FieldTestReservedSlot

// NewKey returns a fresh drop key.
func NewKey() ([]byte, error) {
	k := make([]byte, KeySize)
	if _, err := rand.Read(k); err != nil {
		return nil, err
	}
	return k, nil
}

// ParseKeyHex reads a drop key written as 64 hex (surrounding
// whitespace ignored). The error never quotes the input.
func ParseKeyHex(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if len(s) != 2*KeySize {
		return nil, errors.New("reportdrop: a drop key is 64 hex characters")
	}
	k, err := hex.DecodeString(s)
	if err != nil {
		return nil, errors.New("reportdrop: a drop key is 64 hex characters")
	}
	return k, nil
}

// SlotOK: 11 base64url characters, the canonical encoding of 8 bytes.
func SlotOK(s string) bool { return bundle.FieldTestSlotOK(s) }

// NewSlot returns a fresh random tester slot (8 bytes, 11 base64url
// characters), never the reserved one.
func NewSlot() (string, error) {
	for {
		b := make([]byte, 8)
		if _, err := rand.Read(b); err != nil {
			return "", err
		}
		s := base64.RawURLEncoding.EncodeToString(b)
		if s != ReservedSlot {
			return s, nil
		}
	}
}

// Token is a slot's upload token, the Go port of the script's token_:
// the first 16 bytes of HMAC-SHA256(drop key, "daal-drop-v1\n" + slot)
// as 22 base64url characters. It equals bundle.FieldTestDropToken (a
// test holds the three to one another). A secret of the tester's file.
func Token(dropKey []byte, slot string) string {
	m := hmac.New(sha256.New, dropKey)
	m.Write([]byte(Protocol + "\n" + slot))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil)[:16])
}

// NewRID returns a fresh upload id: 12 random bytes, 16 base64url
// characters (the outbox's rid shape, §4.4).
func NewRID() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// URLOK: the inbox address exactly as a member carries it
// (https://script.google.com/macros/s/<id>/exec).
func URLOK(u string) bool { return bundle.FieldTestDropURLOK(u) }
