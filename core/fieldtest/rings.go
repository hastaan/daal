//go:build !nofieldtest

package fieldtest

// rings.go — the durable rings (§3.6) and the persisted state.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"

	ftr "daal/bundle-go/fieldtestreport"
)

// ring is one bounded list of records, oldest first, kept in one
// secrets_kv value.
type ring[T any] struct {
	key      string
	max      int
	maxBytes int
	at       func(*T) string // the record's time (fieldtestreport.TimeFormat)
	items    []T
	dirty    bool
}

func (r *ring[T]) load(st Store) error {
	var xs []T
	found, err := readJSON(st, r.key, &xs)
	if err != nil {
		return err
	}
	if found {
		r.items = xs
	}
	r.trim(time.Time{})
	return nil
}

func (r *ring[T]) add(x T) {
	r.items = append(r.items, x)
	if len(r.items) > r.max {
		r.items = append([]T(nil), r.items[len(r.items)-r.max:]...)
	}
	r.dirty = true
}

// trim drops records older than the TTL (relative to now; a zero now
// skips that) and keeps the count cap.
func (r *ring[T]) trim(now time.Time) {
	if !now.IsZero() {
		cut := ftr.Time(now.Add(-ttlDays * 24 * time.Hour))
		i := 0
		for i < len(r.items) && r.at(&r.items[i]) < cut {
			i++
		}
		if i > 0 {
			r.items = append([]T(nil), r.items[i:]...)
			r.dirty = true
		}
	}
	if len(r.items) > r.max {
		r.items = append([]T(nil), r.items[len(r.items)-r.max:]...)
		r.dirty = true
	}
}

// encode marshals the ring, dropping the oldest records until it fits
// its byte cap.
func (r *ring[T]) encode() []byte {
	for {
		b, err := json.Marshal(r.items)
		if err != nil {
			return []byte("[]")
		}
		if len(b) <= r.maxBytes || len(r.items) == 0 {
			return b
		}
		over := len(b) - r.maxBytes
		avg := len(b)/len(r.items) + 1
		drop := over/avg + 1
		if drop > len(r.items) {
			drop = len(r.items)
		}
		r.items = append([]T(nil), r.items[drop:]...)
	}
}

// flush stores the ring when it changed. A store error is counted by
// the caller (the ring stays dirty and is tried again).
func (r *ring[T]) flush(st Store, now time.Time) error {
	r.trim(now)
	if !r.dirty {
		return nil
	}
	if err := st.PutSecret(r.key, r.encode()); err != nil {
		return err
	}
	r.dirty = false
	return nil
}

// since returns a copy of the records at or after t (all when t is "").
func (r *ring[T]) since(t string) []T {
	i := 0
	if t != "" {
		for i < len(r.items) && r.at(&r.items[i]) < t {
			i++
		}
	}
	return append([]T(nil), r.items[i:]...)
}

// passSeg is how many passes one stored segment of the pass ring holds
// (§3.6). The pass ring is written after EVERY pass, so it is kept as
// segments (`fieldtest-ring:pass:<n>`, n = (pass n − 1) / passSeg): a
// pass rewrites its own segment (a few KiB), never the whole ring
// (512 KiB at its cap) — the route store has one connection, and the
// connect path's own store calls queue behind every write.
const passSeg = 8

// segRing is a ring stored as segments of seg records each, keyed by
// the record's sequence number. Only the segments that changed are
// written; a segment no record is left in is deleted.
type segRing[T any] struct {
	ring[T]
	seq      func(*T) int
	seg      int
	stored   map[int]int // segment → records it held when last written
	sizes    map[int]int // segment → its bytes when last written
	dirtySeg map[int]bool
	legacy   bool // the old single-value key is present (deleted at the next flush)
}

func (r *segRing[T]) segOf(x *T) int {
	n := r.seq(x)
	if n < 1 {
		return 0
	}
	return (n - 1) / r.seg
}

func (r *segRing[T]) segKey(i int) string { return r.key + ":" + strconv.Itoa(i) }

// load reads the ring. A store read that fails (not "absent") is an
// error and nothing is taken as loaded (Repair 2, RR-4): the next flush
// would otherwise delete the segment it could not read, or number new
// passes from 1 over kept ones.
func (r *segRing[T]) load(st Store) error {
	r.stored, r.sizes, r.dirtySeg = map[int]int{}, map[int]int{}, map[int]bool{}
	var all []T
	var xs []T
	found, err := readJSON(st, r.key, &xs)
	if err != nil {
		return err
	}
	if found {
		all = append(all, xs...)
		r.legacy = true
	}
	keys, err := st.ListSecretKeys(r.key + ":")
	if err != nil {
		return err
	}
	for _, k := range keys {
		i, err := strconv.Atoi(strings.TrimPrefix(k, r.key+":"))
		if err != nil || i < 0 {
			continue
		}
		var part []T
		b, err := st.GetSecret(k)
		if Absent(err) {
			continue // deleted since it was listed
		}
		if err != nil {
			return err
		}
		if json.Unmarshal(b, &part) != nil {
			// Not JSON of a segment's shape (lost already): rewritten
			// (or deleted) at the next flush.
			r.stored[i] = -1
			continue
		}
		r.stored[i], r.sizes[i] = len(part), len(b)
		all = append(all, part...)
	}
	sort.SliceStable(all, func(i, j int) bool { return r.seq(&all[i]) < r.seq(&all[j]) })
	r.items = all
	if r.legacy {
		for i := range r.items {
			r.dirtySeg[r.segOf(&r.items[i])] = true
		}
	}
	r.trim(time.Time{})
	return nil
}

func (r *segRing[T]) add(x T) {
	if r.dirtySeg == nil {
		r.dirtySeg = map[int]bool{}
	}
	r.dirtySeg[r.segOf(&x)] = true
	r.ring.add(x)
}

// flush writes the segments that changed and deletes the ones left
// empty; over the byte cap the oldest records go first.
func (r *segRing[T]) flush(st Store, now time.Time) error {
	r.trim(now)
	if r.stored == nil {
		r.stored, r.sizes = map[int]int{}, map[int]int{}
	}
	if r.dirtySeg == nil {
		r.dirtySeg = map[int]bool{}
	}
	for {
		groups := map[int][]T{}
		for i := range r.items {
			k := r.segOf(&r.items[i])
			groups[k] = append(groups[k], r.items[i])
		}
		// Encode what changed; count the rest at its stored size.
		enc := map[int][]byte{}
		total := 0
		for k, g := range groups {
			if r.dirtySeg[k] || r.stored[k] != len(g) {
				b, err := json.Marshal(g)
				if err != nil {
					return err
				}
				enc[k] = b
				total += len(b)
			} else {
				total += r.sizes[k]
			}
		}
		if total > r.maxBytes && len(r.items) > 1 {
			// Drop the oldest segment's records (at least one record).
			first := r.segOf(&r.items[0])
			n := 0
			for n < len(r.items)-1 && r.segOf(&r.items[n]) == first {
				n++
			}
			r.items = append([]T(nil), r.items[n:]...)
			continue
		}
		var firstErr error
		for k, b := range enc {
			size := len(b)
			if err := st.PutSecret(r.segKey(k), b); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			r.stored[k], r.sizes[k] = len(groups[k]), size
			delete(r.dirtySeg, k)
		}
		for k := range r.stored {
			if _, ok := groups[k]; ok {
				continue
			}
			if err := st.DeleteSecret(r.segKey(k)); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			delete(r.stored, k)
			delete(r.sizes, k)
			delete(r.dirtySeg, k)
		}
		if r.legacy && firstErr == nil {
			if err := st.DeleteSecret(r.key); err != nil {
				firstErr = err
			} else {
				r.legacy = false
			}
		}
		r.dirty = firstErr != nil
		return firstErr
	}
}

// rings is every ring of §3.6.
type rings struct {
	pass   segRing[ftr.Pass]
	net    ring[ftr.Net]
	life   ring[ftr.Life]
	ladder ring[ftr.Walk]
	upload ring[ftr.Upload]
	log    ring[ftr.LogLine]
}

func newRings() *rings {
	return &rings{
		pass: segRing[ftr.Pass]{ring: ring[ftr.Pass]{key: KeyRingPrefix + "pass", max: 200, maxBytes: 512 << 10, at: func(p *ftr.Pass) string { return p.Start }},
			seq: func(p *ftr.Pass) int { return p.N }, seg: passSeg},
		net:    ring[ftr.Net]{key: KeyRingPrefix + "net", max: 200, maxBytes: 128 << 10, at: func(p *ftr.Net) string { return p.At }},
		life:   ring[ftr.Life]{key: KeyRingPrefix + "life", max: 300, maxBytes: 128 << 10, at: func(p *ftr.Life) string { return p.At }},
		ladder: ring[ftr.Walk]{key: KeyRingPrefix + "ladder", max: 200, maxBytes: 128 << 10, at: func(p *ftr.Walk) string { return p.At }},
		upload: ring[ftr.Upload]{key: KeyRingPrefix + "upload", max: 200, maxBytes: 128 << 10, at: func(p *ftr.Upload) string { return p.At }},
		log:    ring[ftr.LogLine]{key: KeyRingPrefix + "log", max: 2000, maxBytes: 256 << 10, at: func(p *ftr.LogLine) string { return p.T }},
	}
}

// load reads every ring; the first store read that failed is returned
// (Start then refuses: test mode pauses, nothing is overwritten).
func (rs *rings) load(st Store) error {
	for _, f := range []func(Store) error{rs.pass.load, rs.net.load, rs.life.load, rs.ladder.load, rs.upload.load, rs.log.load} {
		if err := f(st); err != nil {
			return err
		}
	}
	return nil
}

// flush stores every changed ring; withLog includes the log ring.
// Returns the number of store errors.
func (rs *rings) flush(st Store, now time.Time, withLog bool) (errs int) {
	for _, f := range []func() error{
		func() error { return rs.pass.flush(st, now) },
		func() error { return rs.net.flush(st, now) },
		func() error { return rs.life.flush(st, now) },
		func() error { return rs.ladder.flush(st, now) },
		func() error { return rs.upload.flush(st, now) },
	} {
		if f() != nil {
			errs++
		}
	}
	if withLog && rs.log.flush(st, now) != nil {
		errs++
	}
	return errs
}

// ---- the state value ------------------------------------------------------

// outEntry is the outbox index entry of one queued report (the sealed
// bytes are in fieldtest-out:<rid>).
type outEntry struct {
	RID     string `json:"rid"`
	Trigger string `json:"trigger"`
	Made    string `json:"made"`
	N       int    `json:"n"`
	Acked   []int  `json:"acked"`
	Size    int    `json:"size"`
}

func (e *outEntry) acked(i int) bool {
	for _, a := range e.Acked {
		if a == i {
			return true
		}
	}
	return false
}

// outValue is one fieldtest-out:<rid> value (§4.4).
type outValue struct {
	RID     string `json:"rid"`
	Trigger string `json:"trigger"`
	Made    string `json:"made"`
	N       int    `json:"n"`
	Acked   []int  `json:"acked"`
	Sealed  []byte `json:"sealed"` // base64 in JSON
}

// relayEntry maps a relay host's hash to its phone-stable index (§3.4).
// The host itself is never stored.
type relayEntry struct {
	K    string `json:"k"` // first 16 hex of SHA-256(host)
	I    int    `json:"i"`
	Seen string `json:"seen"`
}

// state is fieldtest-state (§3.6): seq, trigger clocks, outbox index,
// relay map, counters, last sent.
type state struct {
	V   int `json:"v"`
	Seq int `json:"seq"`
	// Last: per trigger, when its last report was made.
	Last map[string]string `json:"last"`
	// Day / DayN / DayPerson: the UTC day and how many reports were made
	// on it (person reports counted apart: they may add 6).
	Day       string `json:"day"`
	DayN      int    `json:"day_n"`
	DayPerson int    `json:"day_p"`
	// LastReport: when the last report of any trigger was made (daily).
	LastReport string `json:"last_report"`
	// LastRecorded: when anything was last recorded (daily: "something
	// was recorded since").
	LastRecorded string `json:"last_rec"`
	// Outbox: the queued reports, in the order they were queued.
	Outbox []outEntry `json:"outbox"`
	// Relays / RelayNext: the relay index map.
	Relays    []relayEntry `json:"relays"`
	RelayNext int          `json:"relay_next"`
	// Dropped: what the outbox dropped since the last delivered report.
	Dropped ftr.Dropped `json:"dropped"`
	// Delivered: per UTC day, reports delivered (last 14 days).
	Delivered map[string]int `json:"delivered"`
	// LastSent: when a report was last delivered (the hour, for the
	// status); LastDeliveredMade: the made time of the newest report
	// delivered (a bundle covers the rings since then, less an hour).
	LastSent          string `json:"last_sent"`
	LastDeliveredMade string `json:"last_delivered_made"`
	// LastTry: ok | failed | skipped.
	LastTry string `json:"last_try"`
	// Attempts: when upload attempts were made (the 6/h and 48/day limits).
	Attempts []string `json:"attempts"`
	// FailedPasses / WantSince: the outage the `reconnected` trigger ends.
	FailedPasses int    `json:"failed_passes"`
	WantSince    string `json:"want_since"`
	// NetTestEnd: when a network test last ended (after_net_test).
	NetTestEnd string `json:"net_test_end"`
	// Device: from the last process_start event.
	Device *ftr.Device `json:"device"`
	// Lost: records dropped by a full hand-off channel; StoreErrs: store
	// errors (counted, never returned).
	Lost      int `json:"lost"`
	StoreErrs int `json:"store_errs"`

	// written: the hash of the bytes last stored (memory only): an
	// unchanged state is not written again.
	written [32]byte
}

func newState() *state {
	return &state{V: 1, Last: map[string]string{}, Delivered: map[string]int{}}
}

// loadState reads fieldtest-state; had is false when none was stored.
// err: the store could not be read (never taken for "none stored").
func loadState(st Store) (s *state, had bool, err error) {
	s = newState()
	found, err := readJSON(st, KeyState, s)
	if err != nil {
		return newState(), false, err
	}
	if found {
		had = true
		if s.Last == nil {
			s.Last = map[string]string{}
		}
		if s.Delivered == nil {
			s.Delivered = map[string]int{}
		}
		s.V = 1
	}
	return s, had, nil
}

// prune keeps the state inside its bounds.
func (s *state) prune(now time.Time) {
	cut14 := ftr.Time(now.Add(-ttlDays * 24 * time.Hour))
	day14 := now.UTC().AddDate(0, 0, -ttlDays).Format("2006-01-02")
	for d := range s.Delivered {
		if d < day14 {
			delete(s.Delivered, d)
		}
	}
	kept := s.Relays[:0]
	for _, r := range s.Relays {
		if r.Seen >= cut14 {
			kept = append(kept, r)
		}
	}
	s.Relays = kept
	if len(s.Relays) > relayMapMax {
		s.Relays = append([]relayEntry(nil), s.Relays[len(s.Relays)-relayMapMax:]...)
	}
	cut24 := ftr.Time(now.Add(-24 * time.Hour))
	at := s.Attempts[:0]
	for _, a := range s.Attempts {
		if a >= cut24 {
			at = append(at, a)
		}
	}
	s.Attempts = at
	if len(s.Attempts) > attemptsKeepMax {
		s.Attempts = append([]string(nil), s.Attempts[len(s.Attempts)-attemptsKeepMax:]...)
	}
}

func (s *state) store(st Store, now time.Time) error {
	s.prune(now)
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	for len(b) > maxStateBytes && len(s.Relays) > 0 {
		s.Relays = s.Relays[len(s.Relays)/2:]
		if b, err = json.Marshal(s); err != nil {
			return err
		}
	}
	h := sha256.Sum256(b)
	if h == s.written {
		return nil
	}
	if err := st.PutSecret(KeyState, b); err != nil {
		return err
	}
	s.written = h
	return nil
}

// relayIndex is the phone-stable index of a relay host's hash (§3.4):
// 1, 2, … first seen first, kept 14 days.
func (s *state) relayIndex(key string, now time.Time) int {
	if key == "" {
		return 0
	}
	t := ftr.Time(now)
	for i := range s.Relays {
		if s.Relays[i].K == key {
			s.Relays[i].Seen = t
			return s.Relays[i].I
		}
	}
	if s.RelayNext < 1 {
		s.RelayNext = 1
	}
	for _, r := range s.Relays {
		if r.I >= s.RelayNext {
			s.RelayNext = r.I + 1
		}
	}
	e := relayEntry{K: key, I: s.RelayNext, Seen: t}
	s.RelayNext++
	s.Relays = append(s.Relays, e)
	return e.I
}

// RelayKey is the hash a hook hands over instead of a relay host: the
// first 16 hex of SHA-256(host). "" for no host.
func RelayKey(host string) string {
	if host == "" {
		return ""
	}
	h := sha256.Sum256([]byte("daal-ft-relay\n" + host))
	return hex.EncodeToString(h[:8])
}

// NetRef is a network's ref8: the first 8 hex of SHA-256 of the
// engine's hashed network id.
func NetRef(netID string) string {
	h := sha256.Sum256([]byte(netID))
	return hex.EncodeToString(h[:4])
}
