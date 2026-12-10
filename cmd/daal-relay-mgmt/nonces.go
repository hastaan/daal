// Spent token nonces survive a restart (relay-v1.7.0, TW-12;
// specs/relay-v1.7.0.md §7).
//
// WHY. Every mutating verb takes a token once (consumeAddressNonce). The
// set of spent nonces used to live in memory only, so a restart of this
// program inside a token's 300-second window let a token captured on
// the wire be used once more. The token signs the whole request, so the
// replay can only repeat the identical request; but for an address verb
// or a revoke that is still a second change nobody asked for.
//
// WHAT. The set is written to /var/lib/daal/mgmt-nonces.json after each
// use (atomic rename, file 0600, directory 0700) and read back at start.
// Entries older than the window are dropped on load, and at most
// maxSeenAddrNonces are kept, oldest first out.
//
// A WRITE FAILURE DOES NOT STOP THE RELAY. A full or read-only disk
// would otherwise refuse every mutating verb, including the address
// verbs that are the publisher's way off a blocked address. The failure
// is written to the log once, without the nonce, and the program keeps
// serving with the set in memory, as before this file.
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
)

// defaultNonceStatePath is where a relay keeps its spent nonces. Set by
// run, never by newServer, so a unit test never writes outside its
// temporary folder.
const defaultNonceStatePath = "/var/lib/daal/mgmt-nonces.json"

// nonceWindowSeconds is how long a nonce must be remembered: a token
// older than this is refused by its timestamp anyway (verifyToken).
const nonceWindowSeconds = 300

// nonceFileVersion is the "v" member of the file.
const nonceFileVersion = 1

type nonceFile struct {
	V      int              `json:"v"`
	Nonces map[string]int64 `json:"nonces"`
}

// loadNonces reads the file at path and returns the nonces still inside
// the window at now, at most maxSeenAddrNonces of them. A missing file is
// an empty set. A broken file is an empty set and an error, so the
// caller can say so once; it is never a reason to refuse to start.
func loadNonces(path string, now int64) (map[string]int64, error) {
	out := map[string]int64{}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return out, err
	}
	var f nonceFile
	if err := json.Unmarshal(b, &f); err != nil {
		return out, err
	}
	cutoff := now - nonceWindowSeconds
	for k, v := range f.Nonces {
		if k != "" && v >= cutoff {
			out[k] = v
		}
	}
	trimNonces(out, maxSeenAddrNonces)
	return out, nil
}

// trimNonces drops the oldest entries until at most max are left.
func trimNonces(set map[string]int64, max int) {
	if len(set) <= max {
		return
	}
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if set[keys[i]] != set[keys[j]] {
			return set[keys[i]] < set[keys[j]]
		}
		return keys[i] < keys[j]
	})
	for _, k := range keys[:len(keys)-max] {
		delete(set, k)
	}
}

// saveNonces writes set to path by rename. The folder is made 0700 if it
// is missing; the file is 0600.
func saveNonces(path string, set map[string]int64) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(nonceFile{V: nonceFileVersion, Nonces: set})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".mgmt-nonces-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// loadNonceState fills the in-memory set from s.nonceStatePath. Called
// once, before the listener starts (run), and by tests that build a
// second server on the same folder.
func (s *server) loadNonceState() {
	if s.nonceStatePath == "" {
		return
	}
	set, err := loadNonces(s.nonceStatePath, s.now().Unix())
	if err != nil {
		// No nonce, no path content: the error says what went wrong
		// with the file, nothing about any request.
		s.logf("daal-relay-mgmt: the file of used tokens could not be read and starts empty: %v", err)
	}
	s.nonceMu.Lock()
	defer s.nonceMu.Unlock()
	if s.seenAddrNonces == nil {
		s.seenAddrNonces = make(map[string]int64)
	}
	for k, v := range set {
		s.seenAddrNonces[k] = v
	}
	trimNonces(s.seenAddrNonces, maxSeenAddrNonces)
}

// persistNoncesLocked writes the set after a change. Called with nonceMu
// held. A failure is logged once and then only after a success, so a
// full disk does not fill the journal.
func (s *server) persistNoncesLocked() {
	if s.nonceStatePath == "" {
		return
	}
	if err := saveNonces(s.nonceStatePath, s.seenAddrNonces); err != nil {
		if !s.nonceSaveFailed {
			s.nonceSaveFailed = true
			s.logf("daal-relay-mgmt: the file of used tokens could not be written; they are kept in memory only: %v", err)
		}
		return
	}
	s.nonceSaveFailed = false
}
