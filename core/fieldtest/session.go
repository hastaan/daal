//go:build !nofieldtest

package fieldtest

// session.go — one ON period of test mode (§1.5): the recorder
// goroutine, the hooks it is fed through, the triggers of §4.1, the
// outbox of §4.4 (the uploader's Queue) and the uploader's lifecycle
// (§5.1). core/abi makes a Session when test mode turns ON and stops it
// at OFF (wiping what it kept) or at engine_shutdown (keeping it).

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"daal/bundle-go/fieldreport"
	ftr "daal/bundle-go/fieldtestreport"
	"daal/core/bootstrap"
	"daal/core/engine"
	"daal/core/refresh"
)

// Host is what the engine gives the builder. Its methods are called on
// the recorder goroutine (or the person's report call), never from a
// hook, and never with the session's lock held.
type Host interface {
	// Diagnostics is the engine_export_diagnostics JSON object (already
	// redacted), or nil.
	Diagnostics() json.RawMessage
	// Deny is the deny set of §3.5 rule 4: everything the engine can
	// read about where held routes go (hosts, IPs, host:port pairs,
	// SNIs, cover names, CDN hosts, the Test relay address). The drop
	// URL, its deployment id, the slot and the tok are added here. An
	// error: the store could not be read in full; no bundle is built
	// then (Repair 2, RS-1: a partial deny set would let addresses and
	// route credentials through).
	Deny() ([]string, error)
	// PackOf maps held route ids to their relay pack ids.
	PackOf() map[string]string
	// NetMem is the network memory on the network the device is on.
	NetMem() []ftr.NetMem
	// LastProbe is the newest kept network test result and when it was
	// made (nil when none).
	LastProbe() (*fieldreport.Report, time.Time)
	// Engine is engine_version.
	Engine() string
}

// Config makes a Session.
type Config struct {
	Store  Store
	Host   Host
	Active Active
	// Env is the uploader's view of the engine (§5.2; core/abi).
	Env Env
	// OnOff is called (on its own goroutine) when the session asks for
	// test mode to end: why is "revoked" (the inbox said so) or "panic"
	// (§3.10). It must re-evaluate §1.5 / stop the session.
	OnOff func(why string)
	// AtInit: the session starts with the engine (an engine_init life
	// entry is recorded).
	AtInit bool
	// Now is the clock (tests); nil means time.Now.
	Now func() time.Time
	// NoUploader: tests drive the Queue themselves.
	NoUploader bool
	// FrontOptions, when set, replaces the uploader's front options
	// (tests and the rig).
	FrontOptions *bootstrap.FrontOptions
	// Busy: the engine is connecting, checking its route or looking for
	// a new address (§3.10). The periodic flushes and the report a
	// failed pass fires wait while it says so (at most reportDeferMax),
	// so test mode's store writes do not queue the connect path's own.
	// Nil: never busy. Called on the recorder goroutine, never with the
	// session's lock held.
	Busy func() bool
	// Carrying: a route is active and its check says it carries. A VPN
	// start while the engine already carries is not the beginning of
	// an outage (`reconnected`, §4.1). Nil: never carrying. Called as
	// Busy is.
	Carrying func() bool
}

// DownIn is the liveness check's failing observation of the connected
// route (route_check.go), as the hook copies it: closed words and
// numbers. The next fall-over pass's `was_connected` try of that route
// carries it (§3.3), so a dead daily route is recorded with how it
// failed, not with its category alone.
type DownIn struct {
	RouteID                         string
	Phase, Stop                     string
	Progress, TLS                   bool
	DialMs, ConnectMs               int
	FastReset, ServerStop, NoEgress bool
	Msg                             string // raw; scrubbed by the recorder
}

// TryIn is one try of a pass as the pass-end hook copies it (§3.3 Try):
// closed words and numbers. The relay's host is never handed over:
// RelayKey is its hash (RelayKey), for the relay index alone.
type TryIn struct {
	RouteID, Family, Variant, Why, Result, Category, Refined, Refused, RacedWith string
	RelayKey                                                                     string
	SideOnly                                                                     bool
	Off, Took                                                                    time.Duration
	SetupMs                                                                      int
	Phase, Stop                                                                  string
	Progress, UDP, TLS                                                           bool
	DialMs, ConnectMs                                                            int
	FastReset, ServerStop, NoEgress                                              bool
	Msg                                                                          string // raw; scrubbed by the recorder
}

// PassIn is one finished connect pass.
type PassIn struct {
	Start   time.Time
	Dur     time.Duration
	Origin  string
	Verdict string
	// Derived: the verdict the pass came to when the verdict it
	// returned is looking_for_address (the walk for a new address
	// began, and gives this one back if it finds nothing). "" otherwise.
	Derived     string
	Candidates  int
	NetID       string // the engine's hashed network id
	Carried     bool
	NoCandidate bool
	Tries       []TryIn
}

// Status is engine_fieldtest_status's view (§11.1).
type Status struct {
	On       bool
	Until    string
	Queued   int
	Sent     int
	LastSent string
	LastTry  string
}

// Channel sizes (§3.6, §3.10).
const (
	passChanSize = 32
	evChanSize   = 256
	logChanSize  = 512
)

// Times (§3.6, §4.1, §5.1).
var (
	flushEvery    = 60 * time.Second
	logFlushEvery = 5 * time.Minute
	tickEvery     = 5 * time.Minute
	kickAfter     = 30 * time.Second
	capPassFailed = 20 * time.Minute
	capRestart    = 30 * time.Minute
	capDaily      = 24 * time.Hour
	capPerson     = 2 * time.Minute
	reconnectWant = 5 * time.Minute
	netTestAfter  = 6 * time.Hour
	probeMaxAge   = 24 * time.Hour
	overlap       = time.Hour
	dayCap        = 24
	dayCapPerson  = 30
	stopWait      = 3 * time.Second
	// reportDeferEvery / reportDeferMax: a report a pass fired while the
	// engine is busy is retried this often, and made anyway after this
	// long (§3.10).
	reportDeferEvery = 15 * time.Second
	reportDeferMax   = 5 * time.Minute
	// downKeep: how long the liveness check's failing observation is
	// kept for the next fall-over pass.
	downKeep = 30 * time.Minute
	// carriedKeysMax bounds the route → relay key memory.
	carriedKeysMax = 64
)

// failVerdictsNot: the verdicts of a pass that did not carry that are
// not a failure of the network or the relay.
var failVerdictsNot = map[string]bool{"cancelled": true, "no_data_plane": true, "refused": true, "": true}

// Session is one ON period.
type Session struct {
	cfg  Config
	st   Store
	host Host
	now  func() time.Time
	act  Active

	passCh chan PassIn
	evCh   chan func()
	logCh  chan ftr.LogLine
	stopCh chan struct{}
	done   chan struct{}

	lost atomic.Int64 // hand-offs dropped by a full channel (§3.10)
	dead atomic.Bool  // stopped, or panicked
	snap atomic.Pointer[Status]

	up *Uploader

	// mu guards everything below. Never held across a Host call.
	mu     sync.Mutex
	rs     *rings
	s      *state
	cur    ftr.Net // the merged host facts
	curSet bool
	// hostAt: when HostFacts last ran; phoneAt: when the last `net`
	// event (the phone's facts) was recorded. Android tells the engine
	// and the phone side of one change separately; whichever comes
	// first is not fixed (phoneAhead).
	hostAt, phoneAt time.Time
	walkStash       map[string]map[string]string // pack → ladder classes of a walk not ended yet
	standby         int                          // standby keys accepted, for the next walk's record
	partCache       struct {
		rid   string
		parts [][]byte
	}
	// down / downAt: the liveness check's last failing observation of
	// the connected route (memory only). carriedKey: per route, the relay
	// key of its last carrying try (memory only), for the relay index of
	// a `was_connected` try.
	down       *DownIn
	downAt     time.Time
	carriedKey map[string]string
	// deferred: a report a pass fired while the engine was busy, and
	// since when it waits.
	deferred      string
	deferredSince time.Time

	personMu   sync.Mutex
	personAt   time.Time
	personText string
	personN    int
	personQ    bool

	stopOnce sync.Once
}

// Start makes and starts a Session (the recorder goroutine and, unless
// cfg.NoUploader, the uploader). It refuses, starting nothing and
// writing nothing, when what is kept could not be read (Repair 2, RR-4:
// a failed read is not "nothing kept"; core/abi then pauses test mode
// and evaluates again later, as for any store error, §1.5).
func Start(cfg Config) (*Session, error) {
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	s := &Session{
		cfg: cfg, st: cfg.Store, host: cfg.Host, now: now, act: cfg.Active,
		passCh:     make(chan PassIn, passChanSize),
		evCh:       make(chan func(), evChanSize),
		logCh:      make(chan ftr.LogLine, logChanSize),
		stopCh:     make(chan struct{}),
		done:       make(chan struct{}),
		rs:         newRings(),
		s:          newState(),
		walkStash:  map[string]map[string]string{},
		carriedKey: map[string]string{},
	}
	had := false
	if s.st != nil {
		if err := s.rs.load(s.st); err != nil {
			return nil, err
		}
		var err error
		if s.s, had, err = loadState(s.st); err != nil {
			return nil, err
		}
	}
	t := s.now()
	s.mu.Lock()
	// "on" only when test mode was off before (no state kept); a session
	// that takes over kept rings (an app start, another member or end
	// date) records "resume".
	why := "on"
	if had {
		why = "resume"
	}
	s.recordLifeLocked(ftr.Life{At: ftr.Time(t), Kind: ftr.LifeKindTestMode, TestMode: &ftr.LifeTestMode{On: true, Why: why}})
	if cfg.AtInit {
		s.recordLifeLocked(ftr.Life{At: ftr.Time(t), Kind: ftr.LifeKindEngineInit})
	}
	s.pruneOutboxLocked(t)
	s.publishLocked()
	s.mu.Unlock()
	if !cfg.NoUploader {
		s.up = NewUploader(cfg.Env, s, DropTarget{URL: cfg.Active.Member.Drop, Slot: cfg.Active.Member.Slot, Tok: cfg.Active.Member.Tok}, s.recordAttempt)
		if cfg.FrontOptions != nil {
			s.up.SetFrontOptions(*cfg.FrontOptions)
		}
		s.up.OnPanic(func() { s.panicked() })
		s.up.Start()
		s.up.Kick(kickAfter)
	}
	go s.loop()
	return s, nil
}

// Active is the member this session runs under.
func (s *Session) Active() Active { return s.act }

// Alive: the session is recording.
func (s *Session) Alive() bool { return !s.dead.Load() }

// How a session stops.
type StopHow int

const (
	// StopWipe is the OFF transition (§1.5): rings, state and outbox
	// are deleted.
	StopWipe StopHow = iota
	// StopShutdown is engine_shutdown: an engine_shutdown entry is
	// recorded and everything flushed.
	StopShutdown
	// StopKeep hands over to a new session (another member or end
	// date): everything flushed, nothing recorded.
	StopKeep
)

// Stop ends the session: the uploader first (an attempt in flight is
// cancelled), then the recorder, then what how says. Members are
// core/abi's to delete.
func (s *Session) Stop(how StopHow) {
	wipe := how == StopWipe
	s.stopOnce.Do(func() {
		s.dead.Store(true)
		if s.up != nil {
			s.up.Stop()
		}
		if how == StopShutdown {
			s.mu.Lock()
			s.recordLifeLocked(ftr.Life{At: ftr.Time(s.now()), Kind: ftr.LifeKindEngineShutdown})
			s.mu.Unlock()
		}
		close(s.stopCh)
		select {
		case <-s.done:
		case <-time.After(stopWait):
		}
		// A panic may have left the lock held (§3.10): never wait for it
		// past stopWait; then nothing more is written.
		if !s.lockWithin(stopWait) {
			s.snap.Store(&Status{})
			return
		}
		defer s.mu.Unlock()
		if wipe {
			if s.st != nil {
				Wipe(s.st, false)
			}
			s.rs = newRings()
			s.s = newState()
		} else if s.st != nil {
			s.flushAllLocked(s.now())
		}
		s.snap.Store(&Status{})
	})
}

// lockWithin takes s.mu, giving up after d.
func (s *Session) lockWithin(d time.Duration) bool {
	end := time.Now().Add(d)
	for {
		if s.mu.TryLock() {
			return true
		}
		if time.Now().After(end) {
			return false
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// panicked turns the session inert for the rest of the process (§3.10):
// nothing more is recorded or uploaded; nothing is wiped.
func (s *Session) panicked() {
	if s.dead.Swap(true) {
		return
	}
	engine.LogError("fieldtest: stopped after an internal error")
	if s.up != nil {
		go s.up.Stop()
	}
	if f := s.cfg.OnOff; f != nil {
		go func() {
			defer func() { _ = recover() }()
			f("panic")
		}()
	}
}

// guard runs f; a panic makes the session inert.
func (s *Session) guard(f func()) {
	defer func() {
		if p := recover(); p != nil {
			s.panicked()
		}
	}()
	f()
}

// post hands f to the recorder goroutine without waiting (§3.10).
func (s *Session) post(f func()) {
	if s.dead.Load() {
		return
	}
	select {
	case s.evCh <- f:
	default:
		s.lost.Add(1)
	}
}

func (s *Session) loop() {
	defer close(s.done)
	defer func() {
		if p := recover(); p != nil {
			s.panicked()
		}
	}()
	flushT := time.NewTicker(flushEvery)
	logT := time.NewTicker(logFlushEvery)
	tickT := time.NewTicker(tickEvery)
	defer flushT.Stop()
	defer logT.Stop()
	defer tickT.Stop()
	for {
		select {
		case <-s.stopCh:
			// Drain what is already handed over, so a pass that ended a
			// moment before shutdown is kept.
			for {
				select {
				case p := <-s.passCh:
					s.guard(func() { s.handlePass(p) })
				case f := <-s.evCh:
					s.guard(f)
				case l := <-s.logCh:
					s.guard(func() { s.addLog(l) })
				default:
					return
				}
			}
		case p := <-s.passCh:
			s.guard(func() { s.handlePass(p) })
		case f := <-s.evCh:
			s.guard(f)
		case l := <-s.logCh:
			s.guard(func() { s.addLog(l) })
		case <-flushT.C:
			s.guard(func() {
				if s.busy() {
					return // the next tick (a pass is never more than a few minutes)
				}
				s.mu.Lock()
				s.flushLocked(s.now(), false)
				s.mu.Unlock()
			})
		case <-logT.C:
			s.guard(func() {
				if s.busy() {
					return
				}
				s.mu.Lock()
				s.flushLocked(s.now(), true)
				s.mu.Unlock()
			})
		case <-tickT.C:
			s.guard(s.tick)
		}
	}
}

// busy asks Config.Busy (never with s.mu held).
func (s *Session) busy() bool {
	if f := s.cfg.Busy; f != nil {
		return f()
	}
	return false
}

// carrying asks Config.Carrying (never with s.mu held).
func (s *Session) carrying() bool {
	if f := s.cfg.Carrying; f != nil {
		return f()
	}
	return false
}

// fire makes the report a pass or a route check fired — now, or, while
// the engine is busy, a little later (§3.10): building and storing a
// report is several store writes, and the route store has one
// connection. A `reconnected` waiting replaces a `pass_failed`.
// Recorder goroutine only.
func (s *Session) fire(trigger string) {
	if !s.busy() {
		s.makeReport(trigger, nil)
		return
	}
	s.mu.Lock()
	first := s.deferred == ""
	if first {
		s.deferredSince = s.now()
	}
	if s.deferred != "reconnected" {
		s.deferred = trigger
	}
	s.mu.Unlock()
	if first {
		s.retryDeferred()
	}
}

// retryDeferred arms the deferred report's next try.
func (s *Session) retryDeferred() {
	time.AfterFunc(reportDeferEvery, func() {
		s.post(func() {
			s.mu.Lock()
			trigger, since := s.deferred, s.deferredSince
			s.mu.Unlock()
			if trigger == "" {
				return
			}
			if s.busy() && s.now().Sub(since) < reportDeferMax {
				s.retryDeferred()
				return
			}
			s.mu.Lock()
			s.deferred = ""
			s.mu.Unlock()
			s.makeReport(trigger, nil)
		})
	})
}

// tick is the 5-minute wake: the daily trigger.
func (s *Session) tick() {
	now := s.now()
	s.mu.Lock()
	due := s.dailyDueLocked(now)
	s.mu.Unlock()
	if due {
		s.makeReport("daily", nil)
	}
}

// ---- hooks (non-blocking) ---------------------------------------------------

// PassEnd hands a finished pass to the recorder (§3.6: a non-blocking
// send on a channel of 32; full: dropped and counted). It also kicks
// the uploader 30 s on.
func (s *Session) PassEnd(p PassIn) {
	if s.dead.Load() {
		return
	}
	select {
	case s.passCh <- p:
	default:
		s.lost.Add(1)
	}
	if s.up != nil {
		s.up.Kick(kickAfter)
	}
}

// HostFacts records a change of the host's network facts
// (engine_network_facts): kind, validated, metered, the hashed id.
func (s *Session) HostFacts(kind string, validated, metered *bool, netID string) {
	at := s.now()
	s.post(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		switch kind {
		case "wifi", "cellular", "ethernet", "vpn", "none":
		default:
			kind = "unknown"
		}
		ref := NetRef(netID)
		var n ftr.Net
		switch {
		case s.curSet && (s.cur.NetRef == ref || s.cur.NetRef == noNetRef || s.phoneAheadLocked(at)):
			// The same network; or phone facts that came before the
			// engine named any network, or just ahead of this change
			// (they are the new network's).
			n = s.cur
		default:
			// Another network (or a new session): the phone's facts of
			// the newest kept row of THIS network, else none until the
			// phone's next `net` event. Never another network's.
			n = ftr.Net{Src: "host", PrivateDNS: "unknown", DNSServers: []string{}}
			if k, ok := s.lastHostRowLocked(ref); ok {
				n = k
			}
		}
		n.DNSServers = append([]string(nil), n.DNSServers...)
		n.Kind, n.Validated, n.Metered, n.NetRef = kind, validated, metered, ref
		s.hostAt = at
		s.addNetLocked(n, at)
	})
	if validated != nil && *validated && s.up != nil {
		s.up.Kick(kickAfter)
	}
}

// Event records one parsed host event (§11.3).
func (s *Session) Event(ev Event) {
	s.post(func() {
		carrying := false
		if ev.Life != nil && ev.Life.Kind == ftr.LifeKindVPN {
			carrying = s.carrying()
		}
		s.mu.Lock()
		switch {
		case ev.Net != nil:
			n := *ev.Net
			n.DNSServers = append([]string(nil), ev.Net.DNSServers...)
			if s.curSet {
				n.NetRef = s.cur.NetRef
			} else {
				n.NetRef = noNetRef
			}
			s.phoneAt = s.now()
			s.addNetLocked(n, s.phoneAt)
			s.mu.Unlock()
			return
		case ev.Life != nil:
			s.recordLifeLocked(*ev.Life)
		}
		if ev.Device != nil {
			d := *ev.Device
			s.s.Device = &d
		}
		restart := false
		if ev.Life != nil {
			switch ev.Life.Kind {
			case ftr.LifeKindProcessStart:
				s.flushAllLocked(s.now())
				restart = ev.Restart
			case ftr.LifeKindVPN:
				switch ev.Life.VPN.What {
				case "start", "established":
					// Wanted from now — unless the engine already carries
					// (an AlreadyConnected answer): no outage begins.
					if s.s.WantSince == "" && !carrying {
						s.s.WantSince = ev.Life.At
					}
				case "stop", "revoke":
					s.s.WantSince, s.s.FailedPasses = "", 0
					s.flushAllLocked(s.now())
				}
			}
		}
		s.mu.Unlock()
		if restart {
			s.makeReport("restart", nil)
		}
	})
}

// Ladder records a walk (refresh.SetLadderObserver). recovery: the
// engine's own walk for a new relay address (relaypack_recover.go).
func (s *Session) Ladder(e refresh.LadderEvent, recovery bool) {
	at := s.now()
	s.post(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !e.End {
			if len(e.Classes) > 0 {
				s.walkStash[e.RelayPackID] = e.Classes
			}
			return
		}
		classes := e.Classes
		if len(classes) == 0 {
			classes = s.walkStash[e.RelayPackID]
		}
		delete(s.walkStash, e.RelayPackID)
		w := ftr.Walk{
			At: ftr.Time(at), Trigger: walkTrigger(e.Kind, recovery), PackRef: ftr.PackRef(e.RelayPackID),
			ViaTunnel: e.ViaTunnel, ElapsedMs: int(e.Elapsed.Milliseconds()), Classes: walkClasses(classes),
			GoogleConns: e.GoogleConns, Applied: e.Applied,
		}
		if w.ElapsedMs < 0 {
			w.ElapsedMs = 0
		}
		if e.Standby && s.standby == 0 {
			s.standby = 1
		}
		w.StandbyAccepted, s.standby = s.standby, 0
		s.rs.ladder.add(w)
		s.s.LastRecorded = w.At
	})
}

// StandbyAccepted counts standby keys the store kept (a count only,
// never a key). fromWalk: during a walk (its record carries the count);
// otherwise the person's code, recorded as a walk of its own.
func (s *Session) StandbyAccepted(n int, fromWalk bool) {
	at := s.now()
	s.post(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if fromWalk {
			s.standby += n
			return
		}
		w := ftr.Walk{At: ftr.Time(at), Trigger: "standby", PackRef: ftr.PackRef(""), Classes: map[string]string{}, StandbyAccepted: n}
		s.rs.ladder.add(w)
		s.s.LastRecorded = w.At
	})
}

// Recovery records the end of a recovery walk (life `recovery`).
func (s *Session) Recovery(state, outcome string) {
	at := s.now()
	s.post(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.recordLifeLocked(ftr.Life{At: ftr.Time(at), Kind: ftr.LifeKindRecovery,
			Recovery: &ftr.LifeRecovery{State: word(state), Outcome: word(outcome)}})
	})
}

// RouteUp: a proof OUTSIDE a pass found a route carrying that was not
// (the liveness check after an outage healed by itself, a route picked
// by hand). It ends the outage as a carried pass does: `reconnected`
// when a pass failed or the VPN was wanted for 5 minutes or more, and
// the outage's clocks are cleared either way (§4.1).
func (s *Session) RouteUp() {
	at := s.now()
	s.post(func() {
		s.mu.Lock()
		want := s.s.WantSince != "" && at.Sub(parseT(s.s.WantSince)) >= reconnectWant
		fire := s.s.FailedPasses >= 1 || want
		s.s.FailedPasses, s.s.WantSince = 0, ""
		s.down = nil
		s.mu.Unlock()
		if fire {
			s.fire("reconnected")
		}
	})
}

// RouteDown keeps the liveness check's failing observation of the
// connected route for the next fall-over pass (memory only).
func (s *Session) RouteDown(d DownIn) {
	at := s.now()
	s.post(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.down, s.downAt = &d, at
	})
}

// Log is the production log sink (§3.7): an already-scrubbed engine
// line.
func (s *Session) Log(level int, line string) {
	if s.dead.Load() {
		return
	}
	l := ftr.LogLine{T: ftr.Time(s.now()), E: engine.IsErrorLevel(level), M: line}
	select {
	case s.logCh <- l:
	default:
		s.lost.Add(1)
	}
}

// NetTestDone queues the network_test bundle (§2.5) and records the
// trace row (§3.3 Net, src trace).
func (s *Session) NetTestDone(r *fieldreport.Report, netKind string) {
	if r == nil {
		return
	}
	rep := copyReport(r)
	at := s.now()
	s.post(func() {
		s.mu.Lock()
		s.s.NetTestEnd = ftr.Time(at)
		if rep != nil && rep.Test != nil && rep.Test.Trace != nil {
			tr := rep.Test.Trace
			n := ftr.Net{At: ftr.Time(at), Src: "trace", Kind: netKindWord(netKind), PrivateDNS: "unknown", DNSServers: []string{},
				PublicIP: ipOrEmpty(tr.IP), Colo: matchOr(reColo, tr.Colo), Loc: matchOr(reLoc, tr.Loc)}
			if s.curSet {
				n.NetRef = s.cur.NetRef
			} else {
				n.NetRef = noNetRef
			}
			s.rs.net.add(n)
		}
		s.s.LastRecorded = ftr.Time(at)
		s.mu.Unlock()
		s.makeReport("network_test", rep)
	})
}

// Kick asks the uploader for a wake after d.
func (s *Session) Kick(d time.Duration) {
	if s.up != nil && !s.dead.Load() {
		s.up.Kick(d)
	}
}

// Quiesce cancels an upload in flight (a pass or a network test starts);
// returns within 2 s.
func (s *Session) Quiesce() {
	if s.up != nil {
		s.up.Quiesce()
	}
}

// RecoverySlot is the recovery-window upload (§5.2): one RunOnce on
// path `recovery` with the given dialer and budget, under ctx. First it
// makes the report that waits for the engine to stop being busy
// (MakeWaiting): the open window is what kept it waiting, and the slot
// is the only moment it may leave while the route is failed-but-running.
// It returns a skipped Attempt (unrecorded) when none was made.
func (s *Session) RecoverySlot(ctx context.Context, d bootstrap.Dialer, conns int) Attempt {
	if s.up == nil || s.dead.Load() {
		return Attempt{Path: "skipped", Why: "stopped"}
	}
	s.MakeWaiting(ctx)
	if !s.HasDue() {
		return Attempt{Path: "skipped", Why: "nothing_due"}
	}
	return s.up.RunOnce(ctx, Route{Dialer: d, Path: "recovery", Conns: conns})
}

// MakeWaiting makes, now, the report a pass or a route check fired while
// the engine was busy (§3.10), and returns once it is queued (or ctx
// ends). It runs on the recorder goroutine, as every report is made; a
// pass handed over a moment ago is taken first, so the report it fires
// is the one made. The recovery slot calls it (§5.2): the recovery
// window counts as busy, so without it the outage's own pass_failed
// report would wait for the window to close and the slot would find
// nothing due — the slot is the deliberate exception to the busy rule.
func (s *Session) MakeWaiting(ctx context.Context) {
	if s.dead.Load() {
		return
	}
	done := make(chan struct{})
	f := func() {
		defer close(done)
		for drained := false; !drained; {
			select {
			case p := <-s.passCh:
				s.handlePass(p)
			default:
				drained = true
			}
		}
		s.mu.Lock()
		trigger := s.deferred
		s.deferred = ""
		s.mu.Unlock()
		if trigger != "" {
			s.makeReport(trigger, nil)
		}
	}
	select {
	case s.evCh <- f:
	default:
		s.lost.Add(1)
		return
	}
	select {
	case <-done:
	case <-ctx.Done():
	case <-s.done:
	}
}

// HasDue: a part waits in the outbox.
func (s *Session) HasDue() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.s.Outbox {
		if len(e.Acked) < e.N {
			return true
		}
	}
	return false
}

// Status is the current status (lock-free).
func (s *Session) Status() Status {
	if p := s.snap.Load(); p != nil {
		st := *p
		st.On = !s.dead.Load()
		return st
	}
	return Status{}
}

// ---- recorder work (recorder goroutine, s.mu taken inside) -----------------

func (s *Session) addLog(l ftr.LogLine) {
	l.M = ftr.Cap(engine.Scrub(l.M), ftr.MaxLogLine)
	s.mu.Lock()
	s.rs.log.add(l)
	s.mu.Unlock()
}

func (s *Session) recordLifeLocked(l ftr.Life) {
	s.rs.life.add(l)
	s.s.LastRecorded = l.At
}

// noNetRef is the net_ref of rows recorded before the engine named any
// network (the empty id).
var noNetRef = NetRef("")

// phoneAheadMax: how long before a change of network a `net` event
// can come and still be taken as the new network's (phoneAheadLocked).
// The phone side settles 2 s after Android's last word, the engine side
// 0.75 to 5 s (NetworkWatch); either can be first.
const phoneAheadMax = 5 * time.Second

// phoneAheadLocked: the last `net` event came after the last host
// facts, at most phoneAheadMax before at.
func (s *Session) phoneAheadLocked(at time.Time) bool {
	return !s.phoneAt.IsZero() && s.phoneAt.After(s.hostAt) && at.Sub(s.phoneAt) <= phoneAheadMax
}

// lastHostRowLocked is the newest kept host row with net_ref ref (from
// this session or one before it).
func (s *Session) lastHostRowLocked(ref string) (ftr.Net, bool) {
	for i := len(s.rs.net.items) - 1; i >= 0; i-- {
		if n := s.rs.net.items[i]; n.Src == "host" && n.NetRef == ref {
			return n, true
		}
	}
	return ftr.Net{}, false
}

func (s *Session) addNetLocked(n ftr.Net, at time.Time) {
	n.Src = "host"
	if n.DNSServers == nil {
		n.DNSServers = []string{}
	}
	if s.curSet && netEqual(s.cur, n) {
		s.cur = n
		return
	}
	s.cur, s.curSet = n, true
	n.At = ftr.Time(at)
	s.rs.net.add(n)
	s.s.LastRecorded = n.At
}

func netEqual(a, b ftr.Net) bool {
	a.At, b.At = "", ""
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// handlePass records a pass, writes the pass ring at once (§3.6), and
// fires pass_failed / reconnected.
func (s *Session) handlePass(in PassIn) {
	now := s.now()
	s.mu.Lock()
	p := ftr.Pass{
		N: 0, Start: ftr.Time(in.Start), DurMs: msOf(in.Dur), Origin: originWord(in.Origin),
		Verdict: word(in.Verdict), Candidates: max(in.Candidates, 0), NetRef: NetRef(in.NetID),
	}
	if d := word(in.Derived); d != "" && d != p.Verdict && p.Verdict == "looking_for_address" {
		p.Derived = d
	}
	if last := s.rs.pass.items; len(last) > 0 {
		p.N = last[len(last)-1].N + 1
	} else {
		p.N = 1
	}
	if e := s.s.NetTestEnd; e != "" && e <= p.Start && e >= ftr.Time(in.Start.Add(-netTestAfter)) {
		p.AfterNetTest = true
	}
	for i, t := range in.Tries {
		if i >= ftr.MaxTries {
			break
		}
		if t.Why == whyWasConnected {
			t = s.placeLostLocked(t, now)
		} else if t.Result == resultCarried && t.RelayKey != "" {
			s.rememberCarriedLocked(t.RouteID, t.RelayKey)
		}
		p.Tries = append(p.Tries, s.tryLocked(t, now))
	}
	if p.Tries == nil {
		p.Tries = []ftr.Try{}
	}
	s.rs.pass.add(p)
	s.s.LastRecorded = p.Start
	if s.st != nil && s.rs.pass.flush(s.st, now) != nil {
		s.s.StoreErrs++
	}
	failed := !in.Carried && !failVerdictsNot[in.Verdict]
	if in.NoCandidate && in.Verdict != "cancelled" {
		failed = true
	}
	if in.Origin == "route" {
		// A route picked by hand is not an automatic connect pass: one
		// that did not carry fires nothing and starts no outage (§4.1,
		// Repair 2, RR-2). One that carried may still end an outage.
		failed = false
	}
	trigger := ""
	switch {
	case in.Carried:
		want := s.s.WantSince != "" && now.Sub(parseT(s.s.WantSince)) >= reconnectWant
		if s.s.FailedPasses >= 1 || want {
			trigger = "reconnected"
		}
		s.s.FailedPasses, s.s.WantSince = 0, ""
		s.down = nil
	case failed:
		s.s.FailedPasses++
		if s.s.WantSince == "" {
			s.s.WantSince = p.Start
		}
		trigger = "pass_failed"
	}
	s.mu.Unlock()
	if trigger != "" {
		s.fire(trigger)
	}
}

// The AutoTried words placeLostLocked and rememberCarriedLocked read
// (core/abi AutoWhyWasConnected, AutoResultCarried).
const (
	whyWasConnected = "was_connected"
	resultCarried   = "carried"
)

// placeLostLocked fills a `was_connected` try (the route that stopped
// carrying, which the pass itself never tried) from the liveness
// check's failing observation of that route, and its relay key from
// the route's last carrying try.
func (s *Session) placeLostLocked(t TryIn, now time.Time) TryIn {
	if t.RelayKey == "" {
		t.RelayKey = s.carriedKey[t.RouteID]
	}
	d := s.down
	if d == nil || d.RouteID != t.RouteID || t.Phase != "" || now.Sub(s.downAt) > downKeep || now.Before(s.downAt) {
		return t
	}
	t.Phase, t.Stop, t.Progress, t.TLS = d.Phase, d.Stop, d.Progress, d.TLS
	t.DialMs, t.ConnectMs = d.DialMs, d.ConnectMs
	t.FastReset, t.ServerStop, t.NoEgress = d.FastReset, d.ServerStop, d.NoEgress
	if t.Msg == "" {
		t.Msg = d.Msg
	}
	return t
}

func (s *Session) rememberCarriedLocked(routeID, key string) {
	if routeID == "" {
		return
	}
	if _, ok := s.carriedKey[routeID]; !ok && len(s.carriedKey) >= carriedKeysMax {
		for k := range s.carriedKey {
			delete(s.carriedKey, k)
			break
		}
	}
	s.carriedKey[routeID] = key
}

func (s *Session) tryLocked(t TryIn, now time.Time) ftr.Try {
	out := ftr.Try{
		Route: ftr.RouteRef(t.RouteID), PackRef: "00000000", Family: word(t.Family),
		Relay: s.s.relayIndex(t.RelayKey, now), Variant: variantWord(t.Variant), Why: word(t.Why),
		Result: word(t.Result), Category: word(t.Category), Refined: word(t.Refined), Refused: word(t.Refused),
		SideOnly: t.SideOnly, OffMs: msOf(t.Off), TookMs: msOf(t.Took), SetupMs: max(t.SetupMs, 0),
		Phase: oneOf(t.Phase, ftr.TryPhases), Stop: oneOf(t.Stop, ftr.TryStops), Progress: t.Progress,
		UDP: t.UDP, TLS: t.TLS, DialMs: max(t.DialMs, 0), ConnectMs: max(t.ConnectMs, 0),
		FastReset: t.FastReset, ServerStop: t.ServerStop, NoEgress: t.NoEgress,
	}
	if t.RacedWith != "" {
		out.RacedWith = ftr.RouteRef(t.RacedWith)
	}
	if t.Msg != "" {
		out.Msg = ftr.Cap(engine.Scrub(t.Msg), ftr.MaxMsg)
	}
	// The pack ref is filled at build time (PackOf); the route id is
	// kept only as its ref.
	return out
}

func (s *Session) dailyDueLocked(now time.Time) bool {
	if s.s.LastRecorded == "" || s.s.LastRecorded <= s.s.LastReport {
		return false
	}
	if s.s.LastReport == "" {
		// The first report of an ON period that saw nothing else: a day
		// after the period began.
		first := ""
		if len(s.rs.life.items) > 0 {
			first = s.rs.life.items[0].At
		}
		return first != "" && now.Sub(parseT(first)) >= capDaily
	}
	return now.Sub(parseT(s.s.LastReport)) >= capDaily
}

// capOK is §4.1's caps for trigger at now (s.mu held).
func (s *Session) capOKLocked(trigger string, now time.Time) bool {
	day := now.UTC().Format("2006-01-02")
	if s.s.Day != day {
		s.s.Day, s.s.DayN, s.s.DayPerson = day, 0, 0
	}
	if trigger == "person" {
		if s.s.DayN+s.s.DayPerson >= dayCapPerson {
			return false
		}
	} else if s.s.DayN >= dayCap {
		return false
	}
	last := parseT(s.s.Last[trigger])
	switch trigger {
	case "pass_failed":
		return last.IsZero() || now.Sub(last) >= capPassFailed
	case "restart":
		return last.IsZero() || now.Sub(last) >= capRestart
	case "daily":
		return s.dailyDueLocked(now)
	case "person":
		return last.IsZero() || now.Sub(last) >= capPerson
	}
	return true
}

// ---- flush ----------------------------------------------------------------

func (s *Session) flushLocked(now time.Time, withLog bool) {
	if s.st == nil {
		return
	}
	s.s.StoreErrs += s.rs.flush(s.st, now, withLog)
	s.s.Lost += int(s.lost.Swap(0))
	if s.s.store(s.st, now) != nil {
		s.s.StoreErrs++
	}
	s.publishLocked()
}

func (s *Session) flushAllLocked(now time.Time) { s.flushLocked(now, true) }

// publishLocked refreshes the lock-free status.
func (s *Session) publishLocked() {
	sent := 0
	for _, n := range s.s.Delivered {
		sent += n
	}
	queued := 0
	for _, e := range s.s.Outbox {
		if len(e.Acked) < e.N {
			queued++
		}
	}
	lastSent := ""
	if t := parseT(s.s.LastSent); !t.IsZero() {
		lastSent = t.UTC().Truncate(time.Hour).Format(time.RFC3339)
	}
	s.snap.Store(&Status{On: true, Until: s.act.UntilDay(), Queued: queued, Sent: sent, LastSent: lastSent, LastTry: s.s.LastTry})
}

// ---- outbox (the uploader's Queue) ---------------------------------------

var _ Queue = (*Session)(nil)

// Due returns the parts to send, in the §5.3 order: reconnected reports
// first, then the oldest report first, parts in index order.
func (s *Session) Due(maxParts, maxBytes int) []Part {
	if s.dead.Load() {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.pruneOutboxLocked(now)
	order := append([]outEntry(nil), s.s.Outbox...)
	sort.SliceStable(order, func(i, j int) bool {
		ri, rj := order[i].Trigger == "reconnected", order[j].Trigger == "reconnected"
		if ri != rj {
			return ri
		}
		return order[i].Made < order[j].Made
	})
	var out []Part
	size := 0
	for _, e := range order {
		if len(e.Acked) >= e.N {
			continue
		}
		parts := s.partsLocked(e.RID)
		if parts == nil || len(parts) != e.N {
			s.dropLocked(e.RID, "malformed", now)
			continue
		}
		for i := 1; i <= e.N; i++ {
			if e.acked(i) {
				continue
			}
			if len(out) >= maxParts || size+len(parts[i-1]) > maxBytes {
				return out
			}
			size += len(parts[i-1])
			out = append(out, Part{RID: e.RID, I: i, N: e.N, Data: parts[i-1]})
		}
	}
	return out
}

// partsLocked reads and splits one queued report (one entry cached).
func (s *Session) partsLocked(rid string) [][]byte {
	if s.partCache.rid == rid && s.partCache.parts != nil {
		return s.partCache.parts
	}
	if s.st == nil {
		return nil
	}
	var v outValue
	if !getJSON(s.st, KeyOutPrefix+rid, &v) || v.RID != rid {
		return nil
	}
	parts, err := ftr.SplitParts(v.Sealed)
	if err != nil {
		return nil
	}
	s.partCache.rid, s.partCache.parts = rid, parts
	return parts
}

// Acked marks one part delivered; a report with every part acked is
// deleted and counts as delivered.
func (s *Session) Acked(rid string, i int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for k := range s.s.Outbox {
		e := &s.s.Outbox[k]
		if e.RID != rid || e.acked(i) || i < 1 || i > e.N {
			continue
		}
		e.Acked = append(e.Acked, i)
		if len(e.Acked) >= e.N {
			s.s.Outbox = append(s.s.Outbox[:k], s.s.Outbox[k+1:]...)
			if s.st != nil {
				_ = s.st.DeleteSecret(KeyOutPrefix + rid)
			}
			if s.partCache.rid == rid {
				s.partCache.rid, s.partCache.parts = "", nil
			}
			day := now.UTC().Format("2006-01-02")
			s.s.Delivered[day]++
			s.s.LastSent = ftr.Time(now)
			if e.Made > s.s.LastDeliveredMade {
				s.s.LastDeliveredMade = e.Made
			}
			s.s.Dropped = ftr.Dropped{}
		} else if s.st != nil {
			s.rewriteAckedLocked(*e)
		}
		break
	}
	if s.st != nil && s.s.store(s.st, now) != nil {
		s.s.StoreErrs++
	}
	s.publishLocked()
}

func (s *Session) rewriteAckedLocked(e outEntry) {
	var v outValue
	if getJSON(s.st, KeyOutPrefix+e.RID, &v) {
		v.Acked = append([]int(nil), e.Acked...)
		_ = putJSON(s.st, KeyOutPrefix+e.RID, v)
	}
}

// Drop removes a report the inbox would refuse.
func (s *Session) Drop(rid, why string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.dropLocked(rid, why, now)
	if s.st != nil && s.s.store(s.st, now) != nil {
		s.s.StoreErrs++
	}
	s.publishLocked()
}

func (s *Session) dropLocked(rid, why string, now time.Time) {
	for k, e := range s.s.Outbox {
		if e.RID != rid {
			continue
		}
		s.s.Outbox = append(s.s.Outbox[:k], s.s.Outbox[k+1:]...)
		if s.st != nil {
			_ = s.st.DeleteSecret(KeyOutPrefix + rid)
		}
		if s.partCache.rid == rid {
			s.partCache.rid, s.partCache.parts = "", nil
		}
		s.s.Dropped.Reports++
		s.s.Dropped.Parts += e.N - len(e.Acked)
		s.recordLifeLocked(ftr.Life{At: ftr.Time(now), Kind: ftr.LifeKindOutboxDropped,
			OutboxDropped: &ftr.LifeOutboxDropped{Reports: 1, Why: word(why)}})
		return
	}
}

// Revoked: the inbox answered `revoked` (§5.4). The slot goes on the
// local revoked list and test mode ends now.
func (s *Session) Revoked() {
	if s.st != nil {
		_ = AddRevoked(s.st, s.act.Member.Slot)
	}
	s.dead.Store(true)
	if f := s.cfg.OnOff; f != nil {
		f("revoked")
	}
}

// NoteAttempt records an upload attempt (persisted at once: the limits
// survive a restart).
func (s *Session) NoteAttempt(at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.s.Attempts = append(s.s.Attempts, ftr.Time(at))
	if s.st != nil && s.s.store(s.st, s.now()) != nil {
		s.s.StoreErrs++
	}
}

// AttemptsSince counts the attempts at or after t.
func (s *Session) AttemptsSince(t time.Time) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	cut := ftr.Time(t)
	n := 0
	for _, a := range s.s.Attempts {
		if a >= cut {
			n++
		}
	}
	return n
}

// recordAttempt is the uploader's rec: a non-blocking hand-off.
func (s *Session) recordAttempt(a Attempt) {
	s.post(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.rs.upload.add(a)
		switch {
		case a.Path == "skipped":
			s.s.LastTry = "skipped"
		case a.Answer == AnswerOK || a.PartsOK > 0:
			s.s.LastTry = "ok"
		default:
			s.s.LastTry = "failed"
		}
		s.publishLocked()
	})
}

// pruneOutboxLocked drops queued reports older than 14 days and keeps
// the bounds (30 reports, 4 MiB): the oldest first, never a reconnected
// report while another is droppable.
func (s *Session) pruneOutboxLocked(now time.Time) {
	cut := ftr.Time(now.Add(-outboxTTLDays * 24 * time.Hour))
	for {
		dropped := false
		for _, e := range s.s.Outbox {
			if e.Made < cut {
				s.dropLocked(e.RID, "expired", now)
				dropped = true
				break
			}
		}
		if !dropped {
			break
		}
	}
	for {
		total := 0
		for _, e := range s.s.Outbox {
			total += e.Size
		}
		if len(s.s.Outbox) <= outboxMax && total <= outboxMaxBytes {
			return
		}
		victim := -1
		for k, e := range s.s.Outbox {
			if e.Trigger != "reconnected" {
				victim = k
				break
			}
		}
		if victim < 0 {
			victim = 0
		}
		s.dropLocked(s.s.Outbox[victim].RID, "full", now)
	}
}

// queueLocked puts a sealed report in the outbox (written before it
// counts as queued).
func (s *Session) queueLocked(trigger string, made time.Time, sealed []byte) error {
	parts, err := ftr.SplitParts(sealed)
	if err != nil {
		return err
	}
	if s.st == nil {
		return errors.New("fieldtest: no store")
	}
	rid, err := newRID()
	if err != nil {
		return err
	}
	v := outValue{RID: rid, Trigger: trigger, Made: ftr.Time(made), N: len(parts), Acked: []int{}, Sealed: sealed}
	if err := putJSON(s.st, KeyOutPrefix+rid, v); err != nil {
		s.s.StoreErrs++
		return err
	}
	s.s.Outbox = append(s.s.Outbox, outEntry{RID: rid, Trigger: trigger, Made: v.Made, N: len(parts), Acked: []int{}, Size: len(sealed)})
	s.pruneOutboxLocked(made)
	return nil
}
