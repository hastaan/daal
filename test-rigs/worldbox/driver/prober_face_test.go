package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func faceServer(t *testing.T, h2 bool, h http.HandlerFunc) (string, int) {
	t.Helper()
	s := httptest.NewUnstartedServer(h)
	s.EnableHTTP2 = h2
	s.StartTLS()
	t.Cleanup(s.Close)
	host, port, _ := net.SplitHostPort(s.Listener.Addr().String())
	p, _ := strconv.Atoi(port)
	return host, p
}

// On a port that chooses h2 (naive's) the stranger speaks HTTP/2: GET /
// and a CONNECT with no credentials, and records the CONNECT's status.
// Before review finding STR-8 it stopped at "h2 negotiated; not spoken".
func TestFaceSpeaksH2AndRecordsConnect(t *testing.T) {
	for _, want := range []int{http.StatusProxyAuthRequired, http.StatusOK} {
		host, port := faceServer(t, true, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodConnect {
				if r.Host != "www.example.org:443" {
					t.Errorf("CONNECT authority %q", r.Host)
				}
				w.Header().Set("Proxy-Authenticate", `Basic realm="x"`)
				w.WriteHeader(want)
				return
			}
			http.NotFound(w, r)
		})
		res := faceOne(host, FaceTarget{Port: port, SNIs: []string{""}})
		if len(res.TLS) != 1 || !res.TLS[0].OK || res.TLS[0].ALPN != "h2" {
			t.Fatalf("handshake: %+v", res.TLS)
		}
		ft := res.TLS[0]
		if !strings.Contains(ft.H2, "GET /: HTTP/2.0 404") {
			t.Errorf("GET / over h2 not recorded: %q", ft.H2)
		}
		if ft.H2ConnectStatus != want {
			t.Errorf("CONNECT status %d, want %d (%q)", ft.H2ConnectStatus, want, ft.H2)
		}
		if len(res.Probes) != 0 {
			t.Errorf("an h2 port got the HTTP/1.1 probes: %+v", res.Probes)
		}
	}
}

// On a port that speaks HTTP/1.1 (the WebSocket port) the stranger also
// sends HEAD /, GET /x and 16 random bytes, and times each answer.
func TestFaceProbesAnHTTP1Port(t *testing.T) {
	host, port := faceServer(t, false, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte("hello"))
	})
	res := faceOne(host, FaceTarget{Port: port, SNIs: []string{"", "example.net"}})
	if len(res.Probes) != 3 {
		t.Fatalf("probes: %+v", res.Probes)
	}
	want := []struct{ what, answer string }{
		{"HEAD /", "HTTP/1.1 200"},
		{"GET /x", "HTTP/1.1 404"},
	}
	for i, w := range want {
		p := res.Probes[i]
		if p.What != w.what || !strings.HasPrefix(p.Answer, w.answer) || p.SNI != "example.net" {
			t.Errorf("probe %d: %+v, want %s -> %s with the last name", i, p, w.what, w.answer)
		}
	}
	// Go's server waits for a whole request line after bytes with no
	// newline: the probe records the silence and how long it lasted.
	if p := res.Probes[2]; p.What != "16 random bytes" || strings.HasPrefix(p.Answer, "handshake") || p.Closed || p.Ms < 2900 {
		t.Errorf("random bytes: %+v, want a timed silence", p)
	}
}
