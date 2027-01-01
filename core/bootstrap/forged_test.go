package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"testing"
	"time"
)

func TestForgedAnswer(t *testing.T) {
	for s, want := range map[string]bool{
		"10.10.34.34": true, "10.10.34.35": true, "10.10.34.36": true,
		"192.168.1.1": true, "172.16.0.1": true, "127.0.0.1": true, "0.0.0.0": true, "0.1.2.3": true,
		"169.254.1.1": true, "224.0.0.1": true, "255.255.255.255": true,
		"::": true, "::1": true, "d0::11": true, "fe80::1%eth0": true, "ff02::1": true,
		"::ffff:10.10.34.34": true, "64:ff9b::a0a:2222": true,
		"216.239.38.120": false, "140.82.121.6": false, "2a00:1450:4001:800::2004": false,
		"::ffff:140.82.121.6": false, "64:ff9b::8c52:7906": false,
		// Another VPN's own answers.
		"198.18.0.5": false, "fc00::5": false,
	} {
		if got := forgedAnswer(netip.MustParseAddr(s)); got != want {
			t.Errorf("%s: forged %v, want %v", s, got, want)
		}
	}
}

// "localhost" stands in for a name whose every answer is not a public
// address: nothing connects, and the error is a failed lookup.
func TestDirectDialer_ForgedAnswerIsAFailedLookup(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	accepted := make(chan struct{}, 4)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
			accepted <- struct{}{}
		}
	}()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	d := NewDirectDialer(2 * time.Second)

	c, err := d.DialContext(context.Background(), "tcp", net.JoinHostPort("localhost", port))
	var dnsErr *net.DNSError
	if err == nil || !errors.As(err, &dnsErr) {
		if c != nil {
			c.Close()
		}
		t.Fatalf("a forged answer: %v", err)
	}
	if got := classifyDialErr(err); got != "dns" {
		t.Fatalf("classified %q", got)
	}
	select {
	case <-accepted:
		t.Fatal("the forged address was dialled")
	case <-time.After(100 * time.Millisecond):
	}

	// The same address as a literal is dialled.
	c, err = d.DialContext(context.Background(), "tcp", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
}

// forgingDialer is the real direct dialer on a network that answers
// every name with a private address; literals go to the fake front.
type forgingDialer struct {
	target string
	addrs  []string
}

func (d *forgingDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	d.addrs = append(d.addrs, address)
	host, port, _ := net.SplitHostPort(address)
	if net.ParseIP(host) == nil {
		return NewDirectDialer(time.Second).DialContext(ctx, network, net.JoinHostPort("localhost", port))
	}
	var nd net.Dialer
	return nd.DialContext(ctx, network, d.target)
}

func TestFetchAppsScript_ShippedAddressWhenTheAnswerIsForged(t *testing.T) {
	f := newFakeFront(t)
	d := &forgingDialer{target: f.srv.Listener.Addr().String()}
	res, err := FetchAppsScript(context.Background(), testExecURL, d, 5*time.Second, FrontOptions{RootCAs: f.pool})
	if err != nil {
		t.Fatal(err)
	}
	if !res.ViaFront || res.Connections != 1 || fmt.Sprint(d.addrs) != "[www.google.com:443 216.239.38.120:443]" {
		t.Fatalf("got %+v, dialled %v", res, d.addrs)
	}
}
