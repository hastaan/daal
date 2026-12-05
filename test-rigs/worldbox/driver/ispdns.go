package main

import (
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The network's own resolver: what an Iranian ISP hands a phone in DHCP
// or in the mobile network's attach, and the only resolver the update
// ladder's DNS reader asks (core/refresh/carrier_dns.go; the engine
// refuses the well-known public ones). It lives on the censor's side of
// the phone's link, so the phone reaches it with no tunnel and no
// border crossing, as the real one is reached.
//
// What it knows of the world is the lab's Cloudflare account
// (cf-state.json, fakecf_api.go): the zone the note-dns writer fills is
// the "abroad" a recursive resolver fetches from.
//
// Its PROFILES are the behaviours field reports give for national
// resolvers in a shutdown (docs/blackout-evidence and the 2E-DNS item):
//
//	isp       answers A questions only (anything else: REFUSED), refuses
//	          a name longer than 101 characters (FORMERR), and drops a
//	          client's questions beyond a small rate (no answer at all,
//	          as a rate-limited resolver does); recurses abroad
//	domestic  the same, but does not recurse abroad: every name it does
//	          not hold itself is REFUSED (the "national internet" mode)
//
// Every question is logged to ispdns-requests.jsonl with its type, the
// name's length, EDNS present or not, and what was answered. Never the
// name or the answer: the rig's evidence directory is shared, and a
// note's name is what a national resolver logs.
const (
	ISPResolverIP      = "198.51.100.53" // profile isp
	DomesticResolverIP = "198.51.100.54" // profile domestic
	ispDNSReqFile      = "ispdns-requests.jsonl"
	// ispMaxName: the longest name the resolver takes (characters, no
	// trailing dot). Seen in the field: longer names are dropped by
	// middleboxes that cap DNS tunnelling.
	ispMaxName = 101
	// ispRate and ispBurst: questions per second per client address
	// beyond which questions are dropped.
	ispRate  = 2.0
	ispBurst = 4.0
)

// ISPProfile is one resolver's behaviour.
type ISPProfile struct {
	Name    string
	AOnly   bool
	MaxName int
	Rate    float64 // questions per second per client; 0 = no limit
	Burst   float64
	Abroad  bool // recurse to names outside its own data
}

var ispProfiles = map[string]ISPProfile{
	"isp":      {Name: "isp", AOnly: true, MaxName: ispMaxName, Rate: ispRate, Burst: ispBurst, Abroad: true},
	"domestic": {Name: "domestic", AOnly: true, MaxName: ispMaxName, Rate: ispRate, Burst: ispBurst, Abroad: false},
}

// ISPDNSRequest is one line of ispdns-requests.jsonl.
type ISPDNSRequest struct {
	TS      string `json:"ts"`
	Profile string `json:"profile"`
	From    string `json:"from"`
	QType   uint16 `json:"qtype"`
	NameLen int    `json:"name_len"`
	EDNS    bool   `json:"edns"`
	// Result: noerror | nxdomain | refused | formerr | dropped | bad
	Result  string `json:"result"`
	Answers int    `json:"answers"`
}

// ispResolver answers for one profile. lookup returns the A records of
// a name abroad (nil, false: no such name).
type ispResolver struct {
	prof   ISPProfile
	lookup func(name string) ([]string, bool)
	now    func() time.Time

	mu      sync.Mutex
	buckets map[string]*ispBucket
}

type ispBucket struct {
	tokens float64
	at     time.Time
}

func newISPResolver(prof ISPProfile, lookup func(string) ([]string, bool)) *ispResolver {
	return &ispResolver{prof: prof, lookup: lookup, now: time.Now, buckets: map[string]*ispBucket{}}
}

// allow spends one token of the client's bucket.
func (r *ispResolver) allow(client string) bool {
	if r.prof.Rate <= 0 {
		return true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	b := r.buckets[client]
	if b == nil {
		b = &ispBucket{tokens: r.prof.Burst, at: now}
		r.buckets[client] = b
	}
	b.tokens += now.Sub(b.at).Seconds() * r.prof.Rate
	if b.tokens > r.prof.Burst {
		b.tokens = r.prof.Burst
	}
	b.at = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// answer is one question in, one response out (nil: no reply).
func (r *ispResolver) answer(q []byte, client string) ([]byte, ISPDNSRequest) {
	rec := ISPDNSRequest{TS: time.Now().UTC().Format(time.RFC3339Nano), Profile: r.prof.Name, From: client}
	name, qtype, qend, ok := parseDNSQuestion(q)
	if !ok {
		rec.Result = "bad"
		return nil, rec
	}
	rec.QType = qtype
	rec.NameLen = len(strings.TrimSuffix(name, "."))
	rec.EDNS = binary.BigEndian.Uint16(q[10:12]) > 0
	if !r.allow(client) {
		rec.Result = "dropped"
		return nil, rec
	}
	resp := append([]byte{}, q[:qend]...)
	resp[2] = 0x80 | (q[2] & 0x01) // QR, copy RD
	resp[3] = 0x80                 // RA
	binary.BigEndian.PutUint16(resp[6:8], 0)
	binary.BigEndian.PutUint16(resp[8:10], 0)
	binary.BigEndian.PutUint16(resp[10:12], 0)
	rcode := func(code byte, word string) ([]byte, ISPDNSRequest) {
		resp[3] |= code
		rec.Result = word
		return resp, rec
	}
	switch {
	case r.prof.MaxName > 0 && rec.NameLen > r.prof.MaxName:
		return rcode(1, "formerr")
	case r.prof.AOnly && qtype != 1:
		return rcode(5, "refused")
	case !r.prof.Abroad:
		return rcode(5, "refused")
	}
	addrs, found := r.lookup(name)
	if !found {
		return rcode(3, "nxdomain")
	}
	for _, a := range addrs {
		v4 := net.ParseIP(a).To4()
		if v4 == nil {
			continue
		}
		resp = append(resp, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4)
		resp = append(resp, v4...)
		rec.Answers++
	}
	binary.BigEndian.PutUint16(resp[6:8], uint16(rec.Answers))
	rec.Result = "noerror"
	return resp, rec
}

// cfLookup answers from the lab's Cloudflare account: the A records of
// a name in one of its zones, read fresh for each question (the writer
// may have changed them a moment ago; a real resolver's cache is not
// what this world is about).
func cfLookup(run string) func(string) ([]string, bool) {
	return func(name string) ([]string, bool) {
		st, err := LoadCFState(run)
		if err != nil {
			return nil, false
		}
		name = strings.TrimSuffix(strings.ToLower(name), ".")
		z := st.ZoneFor(name)
		if z == nil {
			return nil, false
		}
		var out []string
		found := false
		for _, rec := range z.Records {
			if strings.EqualFold(rec.Name, name) {
				found = true
				if rec.Type == "A" {
					out = append(out, rec.Content)
				}
			}
		}
		return out, found
	}
}

// cmdISPDNS: wb ispdns --run-dir R --serve ADDR=PROFILE[,ADDR=PROFILE]
// UDP only: the ladder's reader asks over UDP, one question at a time.
func cmdISPDNS(args []string) int {
	fs := flag.NewFlagSet("ispdns", flag.ExitOnError)
	run := fs.String("run-dir", "", "")
	serve := fs.String("serve", ISPResolverIP+"=isp,"+DomesticResolverIP+"=domestic", "")
	_ = fs.Parse(args)
	logf, err := os.OpenFile(filepath.Join(*run, ispDNSReqFile), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		log.Fatalf("ispdns: %v", err)
	}
	var lmu sync.Mutex
	for _, pair := range strings.Split(*serve, ",") {
		addr, name, _ := strings.Cut(pair, "=")
		prof, ok := ispProfiles[name]
		if !ok {
			log.Fatalf("ispdns: no profile %q", name)
		}
		pc, err := net.ListenPacket("udp4", net.JoinHostPort(addr, "53"))
		if err != nil {
			log.Fatalf("ispdns: %v", err)
		}
		r := newISPResolver(prof, cfLookup(*run))
		go func() {
			buf := make([]byte, 1500)
			for {
				n, from, err := pc.ReadFrom(buf)
				if err != nil {
					return
				}
				resp, rec := r.answer(append([]byte{}, buf[:n]...), hostOf(from))
				if resp != nil {
					_, _ = pc.WriteTo(resp, from)
				}
				line, _ := json.Marshal(rec)
				lmu.Lock()
				_, _ = logf.Write(append(line, '\n'))
				lmu.Unlock()
			}
		}()
	}
	fmt.Println("ispdns: listening")
	select {}
}

// ISPDNSRequests reads the resolver's log.
func ISPDNSRequests(run string) []ISPDNSRequest {
	var out []ISPDNSRequest
	b, err := os.ReadFile(filepath.Join(run, ispDNSReqFile))
	if err != nil {
		return nil
	}
	for _, l := range strings.Split(string(b), "\n") {
		var q ISPDNSRequest
		if json.Unmarshal([]byte(l), &q) == nil && q.TS != "" {
			out = append(out, q)
		}
	}
	return out
}

// BringUpISPDNS puts the network's resolvers on the censor's side of the
// phone's link. Once per world.
func (rc *RunCtx) BringUpISPDNS() error {
	if out, _ := sh(rc.Ctx, inNS(NSCensor, "ip", "-4", "addr", "show", "dev", CensorDevClient)...); strings.Contains(out, ISPResolverIP+"/") {
		return nil
	}
	for _, ip := range []string{ISPResolverIP, DomesticResolverIP} {
		if _, err := sh(rc.Ctx, inNS(NSCensor, "ip", "addr", "add", ip+"/32", "dev", CensorDevClient)...); err != nil {
			return err
		}
	}
	if _, err := Spawn(rc.P, "ispdns", nil, inNS(NSCensor, filepath.Join(rc.P.Bin, "wb"), "ispdns", "--run-dir", rc.P.Run)...); err != nil {
		return err
	}
	// UDP has no handshake to wait on: wait for both sockets.
	if !waitFor(rc.Ctx, 10*time.Second, func() bool {
		out, err := sh(rc.Ctx, inNS(NSCensor, "ss", "-uln")...)
		return err == nil && strings.Contains(out, ISPResolverIP+":53") && strings.Contains(out, DomesticResolverIP+":53")
	}) {
		return fmt.Errorf("the network's resolver did not come up; see logs/ispdns.log")
	}
	return nil
}
