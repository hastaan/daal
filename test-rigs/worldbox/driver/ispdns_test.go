package main

import (
	"encoding/binary"
	"testing"
	"time"
)

// The resolver profiles are what the 2E-DNS world rests on: test them
// without a network.

func ispQuery(t *testing.T, name string, qtype uint16, edns bool) []byte {
	t.Helper()
	q := dnsQuery(7, name)
	binary.BigEndian.PutUint16(q[len(q)-4:len(q)-2], qtype)
	if edns {
		binary.BigEndian.PutUint16(q[10:12], 1)
		q = append(q, 0, 0, 41, 4, 208, 0, 0, 0, 0, 0, 0)
	}
	return q
}

func ispRcode(resp []byte) byte { return resp[3] & 0x0f }

func TestISPProfiles(t *testing.T) {
	lookup := func(n string) ([]string, bool) {
		if n == "abcdefghijkl0.otherzone.example." {
			return []string{"10.1.2.3"}, true
		}
		return nil, false
	}
	isp := newISPResolver(ispProfiles["isp"], lookup)
	clock := time.Unix(1000, 0)
	isp.now = func() time.Time { return clock }

	resp, rec := isp.answer(ispQuery(t, "abcdefghijkl0.otherzone.example", 1, false), "198.51.100.2")
	if resp == nil || ispRcode(resp) != 0 || rec.Answers != 1 || rec.Result != "noerror" {
		t.Fatalf("A question abroad: rcode=%d rec=%+v", ispRcode(resp), rec)
	}
	if ip, err := dnsAnswerA(resp, 7); err != nil || ip != "10.1.2.3" {
		t.Fatalf("answer: %q %v", ip, err)
	}
	clock = clock.Add(10 * time.Second)
	if resp, rec := isp.answer(ispQuery(t, "abcdefghijkl0.otherzone.example", 28, false), "198.51.100.3"); ispRcode(resp) != 5 || rec.Result != "refused" {
		t.Fatalf("AAAA: rcode=%d rec=%+v", ispRcode(resp), rec)
	}
	long := ""
	for len(long) < 102 {
		long += "a"
	}
	long = long[:60] + "." + long[61:102] // 102 characters, labels under 64
	if resp, rec := isp.answer(ispQuery(t, long, 1, false), "198.51.100.4"); ispRcode(resp) != 1 || rec.Result != "formerr" {
		t.Fatalf("102-character name: rcode=%d rec=%+v", ispRcode(resp), rec)
	}
	if resp, _ := isp.answer(ispQuery(t, long[:101], 1, false), "198.51.100.4"); ispRcode(resp) != 3 {
		t.Fatalf("101-character name: rcode=%d, want nxdomain", ispRcode(resp))
	}
	if _, rec := isp.answer(ispQuery(t, "x.otherzone.example", 1, true), "198.51.100.5"); !rec.EDNS {
		t.Fatalf("EDNS not seen: %+v", rec)
	}

	// The rate: a burst of ispBurst, then drops, then one more after
	// 1/ispRate seconds.
	from := "198.51.100.9"
	for i := 0; i < int(ispBurst); i++ {
		if resp, _ := isp.answer(ispQuery(t, "x.otherzone.example", 1, false), from); resp == nil {
			t.Fatalf("question %d of the burst dropped", i)
		}
	}
	if resp, rec := isp.answer(ispQuery(t, "x.otherzone.example", 1, false), from); resp != nil || rec.Result != "dropped" {
		t.Fatalf("over the rate: answered (%+v)", rec)
	}
	if resp, _ := isp.answer(ispQuery(t, "x.otherzone.example", 1, false), "198.51.100.10"); resp == nil {
		t.Fatal("another client was dropped: the rate is per client")
	}
	clock = clock.Add(time.Duration(float64(time.Second) / ispRate))
	if resp, _ := isp.answer(ispQuery(t, "x.otherzone.example", 1, false), from); resp == nil {
		t.Fatal("still dropped after the bucket refilled")
	}

	dom := newISPResolver(ispProfiles["domestic"], lookup)
	if resp, rec := dom.answer(ispQuery(t, "abcdefghijkl0.otherzone.example", 1, false), "198.51.100.2"); ispRcode(resp) != 5 || rec.Result != "refused" {
		t.Fatalf("domestic abroad: rcode=%d rec=%+v", ispRcode(resp), rec)
	}
}
