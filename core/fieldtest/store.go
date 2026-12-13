//go:build !nofieldtest

package fieldtest

// store.go — what test mode keeps on the phone (specs/field-test-v1.md
// §3.6): every value a JSON document in secrets_kv (PutSecret,
// age-encrypted at rest), no new table, no migration. Key names carry no
// time and no address.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"

	"daal/bundle-go/bundle"
)

// Store is the slice of the route store test mode uses
// (*routestore.Store satisfies it).
type Store interface {
	GetSecret(key string) ([]byte, error)
	PutSecret(key string, plaintext []byte) error
	DeleteSecret(key string) error
	ListSecretKeys(prefix string) ([]string, error)
}

// Keys (§3.6).
const (
	KeyPrefix     = "fieldtest-"
	KeyState      = "fieldtest-state"
	KeyRevoked    = "fieldtest-revoked"
	KeyRingPrefix = "fieldtest-ring:"
	KeyOutPrefix  = "fieldtest-out:"
	KeyMemberPfx  = "fieldtest-member:"
)

// Byte caps of the values (§3.6).
const (
	maxStateBytes   = 16 << 10
	maxRevoked      = 16
	maxOutValue     = 256<<10 + 64<<10 // the sealed file in base64 plus the envelope
	ttlDays         = 14
	outboxMax       = 30
	outboxMaxBytes  = 4 << 20
	outboxTTLDays   = 14
	relayMapMax     = 64
	attemptsKeepMax = 64
)

// putJSON stores v under key. PutSecret wipes the bytes it is handed, so
// they are never reused.
func putJSON(st Store, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return st.PutSecret(key, b)
}

// getJSON reads key into v; false when absent or unreadable.
func getJSON(st Store, key string, v any) bool {
	ok, err := readJSON(st, key, v)
	return ok && err == nil
}

// Absent: err is the store's "no such key" (sql.ErrNoRows), not a read
// that failed.
func Absent(err error) bool { return errors.Is(err, sql.ErrNoRows) }

// readJSON reads key into v. found is false when the key is absent or
// its value is not JSON of v's shape (kept data that is lost anyway);
// err is non-nil only when the store could not be read (Repair 2,
// RS-2/RR-4: a failed read is never taken for "nothing kept").
func readJSON(st Store, key string, v any) (found bool, err error) {
	b, err := st.GetSecret(key)
	if Absent(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if len(b) == 0 {
		return false, nil
	}
	return json.Unmarshal(b, v) == nil, nil
}

// Wipe deletes every test-mode key — rings, state, outbox — and, when
// members is true, every tester member too. The revoked list is kept
// (§1.5): a revoked slot stays revoked. It returns how many deletes
// failed (a store error in test mode is counted, never returned).
func Wipe(st Store, members bool) (failed int) {
	if st == nil {
		return 0
	}
	keys, err := st.ListSecretKeys(KeyPrefix)
	if err != nil {
		return 1
	}
	for _, k := range keys {
		if !strings.HasPrefix(k, KeyPrefix) || k == KeyRevoked {
			continue
		}
		if strings.HasPrefix(k, KeyMemberPfx) && !members {
			continue
		}
		if st.DeleteSecret(k) != nil {
			failed++
		}
	}
	return failed
}

// HasLeftovers reports whether rings, an outbox or the state are stored.
func HasLeftovers(st Store) bool {
	if st == nil {
		return false
	}
	for _, p := range []string{KeyRingPrefix, KeyOutPrefix, KeyState} {
		if keys, err := st.ListSecretKeys(p); err == nil && len(keys) > 0 {
			return true
		}
	}
	return false
}

// revokedMu serialises the read-modify-write of the revoked list.
var revokedMu sync.Mutex

// LoadRevoked returns the slot refs (bundle.FieldTestSlotRef, 32 hex)
// the inbox answered `revoked` for (§1.1 rule 7). A list that could not
// be read is an error, never an empty list (Repair 2, RS-2: that would
// evaluate a revoked slot as ON).
func LoadRevoked(st Store) (map[string]bool, error) {
	out := map[string]bool{}
	if st == nil {
		return out, nil
	}
	var refs []string
	found, err := readJSON(st, KeyRevoked, &refs)
	if err != nil {
		return nil, err
	}
	if found {
		for _, r := range refs {
			out[r] = true
		}
	}
	return out, nil
}

// AddRevoked adds a slot's ref to the revoked list (at most 16, the
// oldest dropped first).
func AddRevoked(st Store, slot string) error {
	if st == nil {
		return errors.New("fieldtest: no store")
	}
	revokedMu.Lock()
	defer revokedMu.Unlock()
	ref := bundle.FieldTestSlotRef(slot)
	var refs []string
	if _, err := readJSON(st, KeyRevoked, &refs); err != nil {
		// Never written over: that would un-revoke the older slots.
		return err
	}
	for _, r := range refs {
		if r == ref {
			return nil
		}
	}
	refs = append(refs, ref)
	if len(refs) > maxRevoked {
		refs = refs[len(refs)-maxRevoked:]
	}
	return putJSON(st, KeyRevoked, refs)
}

// sortedKeys returns m's keys in order.
func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
