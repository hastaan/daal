package abi

// standby.go — the standby-address add-on, recipient side (optional
// add-ons item S7; docs/optional-addons-plan.md §1.5,
// specs/optional-addons-v1.md §3, specs/relaypack-v1.md "`_standby`
// key").
//
// A relay may have a second address, signed into its pack as
// `_standby`: open (the address itself) or sealed (only
// SHA-256("daal/standby-v1" ‖ salt ‖ ipv4)). The 16-byte standby key
// (salt ‖ ipv4) opens a sealed one. It needs no signature of its own —
// the pack already committed to it, so a forged or mistyped key matches
// nothing and is refused here. This file is where a key is ACCEPTED:
//
//   - typed by the person (engine_standby_key: StandbyKey below);
//   - the `standby_key` member of a `daal-refresh-v2` container fetched
//     by the refresh walk (core/refresh, lane L-fetch:
//     AcceptStandbyKeyBytes / StandbyKeySink).
//
// Either form of the code is accepted (specs/update-ladder-v2.md §3):
// the plain key, or the key wrapped under the update secret of the
// person's file (bundle/go/bundle/standby_wrap.go). Each held route
// tries the code as typed, then unwrapped with its own file's secret;
// the signed commitment decides.
//
// An accepted key is kept on every held route whose commitment it
// opens, as its 16 raw bytes under bundle.StandbyKeyStoreKey (encrypted
// secrets_kv). Nothing else is written: the set-route guard
// (endpoint_guard.go routeStandby) re-checks the match at every connect
// and the ladder's address variant (connect_ladder.go) reads the
// address from there. The key and the address are never logged,
// returned or reported — the answer is a closed word and a count.
//
// A key the PERSON typed (StandbyKey, not the refresh walk's hook) also
// leaves an in-memory note of the routes it opened
// (autoState.standbyOpened): the next pass tries one of those standbys
// first and alone (connect_standby.go standbyOpenedFront). And when the
// automatic connect is in charge and not carrying — an outage holding
// on its back-off, a dead route paused for the address walk, a TUN held
// with nothing behind it — that pass is started at once, off the
// host's call (standbyKickLocked; wave 11, STANDBY-CODE-NO-KICK: the
// code is the person's act, and the fix for exactly this outage). A
// connection that carries is never torn down for it, and nothing starts
// after a Disconnect: the note waits for the next pass.

import (
	"encoding/json"
	"errors"
	"fmt"

	"daal/bundle-go/bundle"
	"daal/core/engine"
	"daal/core/refresh"
)

// Outcomes of StandbyKey (the `outcome` member).
const (
	// StandbyKeyAccepted: the key opens the sealed standby of `routes`
	// held routes and is kept on each.
	StandbyKeyAccepted = "accepted"
	// StandbyKeyNoMatch: held routes have a sealed standby, and this key
	// opens none of them (a mistyped key, a key for another relay, or
	// one whose address could never be dialled).
	StandbyKeyNoMatch = "no_match"
	// StandbyKeyMalformed: not a standby key (bundle.ParseStandbyKeyText).
	StandbyKeyMalformed = "malformed"
	// StandbyKeyNoStandby: no held route (of that file) has a sealed
	// standby a key could open.
	StandbyKeyNoStandby = "no_standby"
	// StandbyKeyNoMatchOrNoStandby: the key opens none of the sealed
	// standbys held, AND some held file has no standby at all (a file
	// made before the standby was turned on). A code carries no mark of
	// the file it was made for — the plain form is salt and address, the
	// wrapped form is that under a pad of the file's own secret — so the
	// engine cannot tell "mistyped" from "meant for the older file". The
	// page says both in one line (COLD-CODE-WORDING, walk 2026-12-12).
	StandbyKeyNoMatchOrNoStandby = "no_match_or_no_standby"
)

// StandbyKeyResult is engine_standby_key's JSON body.
type StandbyKeyResult struct {
	Outcome string `json:"outcome"`
	Routes  int    `json:"routes"`
	// opened: the routes the key opened, for the person's note
	// (standbyOpenedNote). Never serialised or logged.
	opened []string
}

// StandbyKey is engine_standby_key(relay_pack_id, key): check the text
// form of a standby key against the sealed `_standby` of the held
// routes of one file ("" = every held file) and keep it on each route
// it opens. Error only when the engine is not initialised or the store
// cannot be written.
func StandbyKey(relayPackID, key string) (string, error) {
	c := loadedCore()
	if c == nil {
		return "", errors.New("abi: not initialized")
	}
	res := StandbyKeyResult{Outcome: StandbyKeyMalformed}
	if k, err := bundle.ParseStandbyKeyText(key); err == nil {
		var serr error
		res, serr = c.acceptStandbyKey(relayPackID, k)
		if serr != nil {
			return "", serr
		}
		if res.Outcome == StandbyKeyAccepted {
			// The person's code: the standby it opened goes first in the
			// next pass, and that pass starts now when the phone wants to
			// be connected and is not carrying.
			c.standbyOpenedNote(res.opened)
			// Test mode: a count only, never the key or the code.
			fieldTestStandbyAccepted(res.Routes, false)
		}
	}
	body, _ := json.Marshal(res)
	return string(body), nil
}

// standbyKickRun runs the kick of an accepted code (standbyOpenedNote)
// off the host's call; tests make it synchronous.
var standbyKickRun = func(f func()) { go f() }

// standbyOpenedNote keeps, in memory, the routes whose sealed standby
// the person's code just opened (autoState.standbyOpened), and starts
// the kick that decides whether a pass begins now (standbyKickLocked).
// The ABI call returns its outcome at once; a pass runs off it.
func (c *Core) standbyOpenedNote(ids []string) {
	c.mu.Lock()
	if c.shuttingDown || len(ids) == 0 {
		c.mu.Unlock()
		return
	}
	if c.auto.standbyOpened == nil {
		c.auto.standbyOpened = map[string]bool{}
	}
	for _, id := range ids {
		c.auto.standbyOpened[id] = true
	}
	c.mu.Unlock()
	standbyKickRun(func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		// The word is logged as soon as it is decided: before the pass
		// a "pass" starts, so the log reads kick=pass, auto start, ….
		c.standbyKickLocked(func(w string) { engine.LogInfo("standby key kick=" + w) })
	})
}

// Words of the kick's log line ("standby key kick=<word>").
const (
	// standbyKickNone: nothing to do (no note left, no opened standby a
	// pass may try, no data plane, no store, shutting down, or nothing
	// connected and no TUN held).
	standbyKickNone = "none"
	// standbyKickOff: the automatic connect is not in charge (the person
	// pressed Disconnect, or chose a way by hand). The note waits for
	// their next Connect.
	standbyKickOff = "off"
	// standbyKickPass: a pass was started now, the opened standby first.
	standbyKickPass = "pass"
	// standbyKickInPass: a pass is in flight; it takes the note at its
	// next step (autoPassLocked's loop). It is never cancelled for it.
	standbyKickInPass = "in_pass"
	// standbyKickNoNetwork: the host says the device is on no network.
	// The note waits for the fall-over the next network brings.
	standbyKickNoNetwork = "no_network"
	// standbyKickCarrying: the route in use carries. Nothing is torn
	// down; the next fall-over takes the note.
	standbyKickCarrying = "carrying"
	// standbyKickHeld: the route in use failed in a way the automatic
	// connect does not move for (autoFallsOverFor: too slow, the relay
	// has no egress, the device is offline).
	standbyKickHeld = "held"
)

// standbyKickLocked decides what an accepted code starts and starts it
// (a pass, with Core.mu held while it runs, released for each check).
// The person's act, like a tap: the pass is not held to the outage's
// back-off, which it ends (a pass that then finds nothing starts it
// again from autoRetryAfter). Never a teardown of a route that carries,
// never a pass after a Disconnect, never a route connected with no TUN
// held to carry it. Returns the log word, and hands it to `decided`
// (when not nil) before any pass starts. Called with Core.mu held.
func (c *Core) standbyKickLocked(decided func(string)) string {
	say := func(w string) string {
		if decided != nil {
			decided(w)
		}
		return w
	}
	pass := func(lost *autoLost) string {
		say(standbyKickPass)
		c.auto.resetFallLocked()
		c.ftOrigin = "standby"
		c.autoPassLocked(lost, true)
		return standbyKickPass
	}
	if c.shuttingDown || !dataPlaneLinked || c.store == nil || len(c.auto.standbyOpened) == 0 {
		// (An empty note: a pass already took it.)
		return say(standbyKickNone)
	}
	as, mode := c.auto.snapshot()
	if !mode {
		return say(standbyKickOff)
	}
	if !c.standbyOpenedAnyLocked() {
		// No opened standby a pass may try (already the variant in use,
		// lifeline-strict and never carried here, blocked here, outside
		// the file in scope): the code changes nothing a pass would try,
		// so nothing is cut short for it — the address walk included.
		return say(standbyKickNone)
	}
	if c.recoverPausedLocked() && c.auto.lost.routeID != "" {
		// The engine paused the dead route for the walk for its new
		// address. The code IS a new address: the pass ends the walk.
		lost := c.auto.lost
		return pass(&lost)
	}
	if as == AutoStateTrying {
		return say(standbyKickInPass)
	}
	if hostFacts().noNetwork() {
		return say(standbyKickNoNetwork)
	}
	st, cat, running := c.check.snapshot()
	switch {
	case c.activeRoute != "" && running && (st == RouteCheckOK || st == RouteCheckDegraded):
		return say(standbyKickCarrying)
	case c.activeRoute != "" && running && st == RouteCheckFailed:
		if !autoFallsOverFor(cat) {
			return say(standbyKickHeld)
		}
		return pass(&autoLost{routeID: c.activeRoute, family: c.activeFamily, cat: cat})
	case c.activeRoute != "" && running:
		// Being checked right now (a connect, or a hand-over): its own
		// answer comes first; a fall-over from it takes the note.
		return say(standbyKickInPass)
	case engine.CurrentTunFD() >= 0 || engine.ProxyModeOn():
		// The host holds its TUN with nothing behind it (Android's
		// "Reconnecting…" after the route was lost) — or, on the
		// desktop, proxy mode is on: the shell keeps it on from its
		// connect to its disconnect, which is the desktop's "the person
		// wants a connection".
		return pass(nil)
	}
	return say(standbyKickNone)
}

// AcceptStandbyKeyBytes is the store hook for a standby key that did
// not come from a person: the 16 raw bytes, as the `standby_key` member
// of a `daal-refresh-v2` container carries them once decoded. Same
// checks and the same writes as StandbyKey; a key that is not 16 bytes
// is malformed.
func AcceptStandbyKeyBytes(relayPackID string, raw []byte) (StandbyKeyResult, error) {
	c := loadedCore()
	if c == nil {
		return StandbyKeyResult{}, errors.New("abi: not initialized")
	}
	k, err := bundle.StandbyKeyFromBytes(raw)
	if err != nil {
		return StandbyKeyResult{Outcome: StandbyKeyMalformed}, nil
	}
	return c.acceptStandbyKey(relayPackID, k)
}

// StandbyKeySink is AcceptStandbyKeyBytes as a value, for a package
// that cannot import this one (core/refresh is imported BY core/abi):
// the refresh walk is handed one through an interface of its own with
// this method set and calls it when a container carries a key.
// accepted = the number of routes the key opened (0: refused).
type StandbyKeySink struct{}

var _ refresh.StandbyKeySink = StandbyKeySink{}

// AcceptStandbyKey implements the refresh walk's standby-key hook.
func (StandbyKeySink) AcceptStandbyKey(relayPackID string, key []byte) (accepted int, err error) {
	res, err := AcceptStandbyKeyBytes(relayPackID, key)
	if res.Routes > 0 {
		// Test mode: a count only, never the key (the walk's record).
		fieldTestStandbyAccepted(res.Routes, true)
	}
	return res.Routes, err
}

// acceptStandbyKey keeps k on every held route (of relayPackID, or of
// every file when "") whose stored sealed `_standby` it opens. A key
// whose address is not a public IPv4 address is never kept, even when
// it matches (bundle.StandbyAddressOK). Shadowsocks routes have no
// standby (the store holds none for them; skipped anyway), nor do
// revoked or expired ones.
func (c *Core) acceptStandbyKey(relayPackID string, k bundle.StandbyKeyBytes) (StandbyKeyResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.store == nil {
		return StandbyKeyResult{}, errors.New("abi: no store")
	}
	rows, err := c.store.ListRoutes()
	if err != nil {
		return StandbyKeyResult{}, fmt.Errorf("abi: list routes: %w", err)
	}
	sealed, n := 0, 0
	var opened []string
	// Per file in scope: does it hold any standby at all? A file none of
	// whose routes holds one was made before the standby (it cannot use
	// a code). An open standby counts as held: that file needs no code.
	fileHasStandby := map[string]bool{}
	for _, row := range rows {
		if row.RelayPackID == "" || (relayPackID != "" && row.RelayPackID != relayPackID) {
			continue
		}
		// Nor a quarantined row (core/trust owner_repair.go): its
		// owner, and so whose key this is, is not proven.
		if row.TransportFamily == string(bundle.TransportShadowsocks) || row.TrustState == "revoked" || row.TrustState == "expired" || row.NeedsReimport {
			continue
		}
		if _, seen := fileHasStandby[row.RelayPackID]; !seen {
			fileHasStandby[row.RelayPackID] = false
		}
		raw, err := c.store.GetSecret(bundle.StandbyStoreKey(row.RouteID))
		if err != nil || len(raw) == 0 {
			continue
		}
		sb, err := bundle.ParseStandbyJSON(raw)
		if err != nil {
			continue
		}
		fileHasStandby[row.RelayPackID] = true
		if sb.Mode != bundle.StandbyModeSealed {
			continue
		}
		sealed++
		// Try the code as typed, then unwrapped with the update secret
		// of this route's file (bundle Standby.MatchStandbyCode): the
		// signed commitment decides which, if either, is the key. An
		// Everyone secret, or none (an older file), means the plain
		// form only.
		// Every secret held for the route is tried (newest first); with
		// none, the plain form only.
		secrets := c.routeUpdateSecrets(row.RouteID)
		if len(secrets) == 0 {
			secrets = []*bundle.UpdateSecret{nil}
		}
		var key bundle.StandbyKeyBytes
		ok := false
		for _, s := range secrets {
			if key, ok = sb.MatchStandbyCode(k, s); ok {
				break
			}
		}
		if !ok || !bundle.StandbyAddressOK(key.Address()) {
			continue
		}
		kb := key // PutSecret wipes what it is handed
		if err := c.store.PutSecret(bundle.StandbyKeyStoreKey(row.RouteID), kb[:]); err != nil {
			return StandbyKeyResult{}, fmt.Errorf("abi: keep standby key: %w", err)
		}
		n++
		opened = append(opened, row.RouteID)
	}
	coldFiles := 0
	for _, has := range fileHasStandby {
		if !has {
			coldFiles++
		}
	}
	res := StandbyKeyResult{Outcome: StandbyKeyNoStandby}
	switch {
	case n > 0:
		res = StandbyKeyResult{Outcome: StandbyKeyAccepted, Routes: n, opened: opened}
	case sealed > 0 && coldFiles > 0:
		res.Outcome = StandbyKeyNoMatchOrNoStandby
	case sealed > 0:
		res.Outcome = StandbyKeyNoMatch
	}
	engine.LogInfo(fmt.Sprintf("standby key outcome=%s routes=%d", res.Outcome, res.Routes))
	return res, nil
}

// routeUpdateSecrets are the update secrets held for a route's files
// (bundle.UpdateSecretStoreKey, written by core/trust SaveImport),
// newest first, or none. Never logged.
func (c *Core) routeUpdateSecrets(routeID string) []*bundle.UpdateSecret {
	raw, err := c.store.GetSecret(bundle.UpdateSecretStoreKey(routeID))
	if err != nil || len(raw) == 0 {
		return nil
	}
	return bundle.ParseHeldUpdateSecrets(raw)
}
