// Command wb-quicface is the stranger's QUIC handshake (PROBER-QUIC,
// PROBER-5): what anyone on the phone's network learns from the relay's
// UDP port with no secret. It is the UDP half of `wb tlsface`
// (driver/prober.go), which speaks TCP only; it lives in this module
// because the driver's has no QUIC stack and the engine's (sing-box's
// quic-go) is already here.
//
//	wb-quicface --host IP   <  [{"port":443,"snis":["", "cover", …]}]
//	                        >  [{"port":443,"proto":"udp","open":…,"tls":[…]}]
//
// Per name: a full QUIC handshake offering ALPN h3 (what a browser or a
// scanner offers), the certificate it is shown, and, when the handshake
// completes, the answer to an HTTP/3 GET /. "open" is true when the port
// answered at all (a completed handshake, or a QUIC or TLS refusal); a
// port that says nothing within the timeout is closed to a stranger.
// Nothing here is judged: the driver reads the JSON.
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	quic "github.com/sagernet/quic-go"
	"github.com/sagernet/quic-go/http3"
)

type target struct {
	Port int      `json:"port"`
	SNIs []string `json:"snis"`
}

type face struct {
	SNI       string   `json:"sni"`
	OK        bool     `json:"ok"`
	Error     string   `json:"error,omitempty"`
	Version   string   `json:"version,omitempty"`
	ALPN      string   `json:"alpn,omitempty"`
	Subject   string   `json:"subject,omitempty"`
	Issuer    string   `json:"issuer,omitempty"`
	SANs      []string `json:"sans,omitempty"`
	SelfSig   bool     `json:"self_signed,omitempty"`
	NotBefore string   `json:"not_before,omitempty"`
	NotAfter  string   `json:"not_after,omitempty"`
	HTTP      string   `json:"http,omitempty"`
	// Answered: the server sent something back (a completed handshake
	// or a refusal), as opposed to silence.
	Answered bool `json:"answered"`
}

type result struct {
	Port  int    `json:"port"`
	Proto string `json:"proto"`
	Open  bool   `json:"open"`
	TLS   []face `json:"tls,omitempty"`
}

func main() {
	host := flag.String("host", "", "relay address")
	flag.Parse()
	var targets []target
	if err := json.NewDecoder(os.Stdin).Decode(&targets); err != nil {
		fmt.Fprintln(os.Stderr, "quicface: stdin:", err)
		os.Exit(2)
	}
	out := []result{}
	for _, t := range targets {
		r := result{Port: t.Port, Proto: "udp"}
		for _, sni := range t.SNIs {
			f := one(*host, t.Port, sni)
			r.Open = r.Open || f.Answered
			r.TLS = append(r.TLS, f)
		}
		out = append(out, r)
	}
	_ = json.NewEncoder(os.Stdout).Encode(out)
}

func one(host string, port int, sni string) face {
	f := face{SNI: sni}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	addr := net.JoinHostPort(host, fmt.Sprint(port))
	conn, err := quic.DialAddr(ctx, addr, &tls.Config{ServerName: sni, InsecureSkipVerify: true, NextProtos: []string{"h3"}},
		&quic.Config{HandshakeIdleTimeout: 3 * time.Second})
	if err != nil {
		f.Error = err.Error()
		// A refusal is an answer; silence is not.
		var te *quic.TransportError
		var ae *quic.ApplicationError
		f.Answered = errors.As(err, &te) || errors.As(err, &ae)
		var idle *quic.IdleTimeoutError
		var hs *quic.HandshakeTimeoutError
		if errors.As(err, &idle) || errors.As(err, &hs) || errors.Is(err, context.DeadlineExceeded) {
			f.Answered = false
		}
		return f
	}
	defer conn.CloseWithError(0, "")
	f.OK, f.Answered = true, true
	st := conn.ConnectionState().TLS
	f.Version = tls.VersionName(st.Version)
	f.ALPN = st.NegotiatedProtocol
	if len(st.PeerCertificates) > 0 {
		c := st.PeerCertificates[0]
		f.Subject, f.Issuer = c.Subject.String(), c.Issuer.String()
		f.SANs = append(append([]string(nil), c.DNSNames...), ips(c)...)
		f.SelfSig = c.CheckSignatureFrom(c) == nil
		f.NotBefore, f.NotAfter = c.NotBefore.UTC().Format(time.RFC3339), c.NotAfter.UTC().Format(time.RFC3339)
	}
	if st.NegotiatedProtocol == "h3" {
		f.HTTP = get(ctx, conn, sni, host)
	}
	return f
}

// get asks GET / over HTTP/3 on the connection the handshake made, as a
// browser that got this far would. The first line and the headers.
func get(ctx context.Context, conn *quic.Conn, sni, host string) string {
	h := sni
	if h == "" {
		h = host
	}
	tr := &http3.Transport{}
	cc := tr.NewClientConn(conn)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+h+"/", nil)
	if err != nil {
		return "request: " + err.Error()
	}
	resp, err := cc.RoundTrip(req)
	if err != nil {
		return "no answer: " + err.Error()
	}
	defer resp.Body.Close()
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", resp.Status)
	for k, v := range resp.Header {
		fmt.Fprintf(&b, "%s: %s\n", k, strings.Join(v, ", "))
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
	b.Write(body)
	return b.String()
}

func ips(c *x509.Certificate) []string {
	var out []string
	for _, ip := range c.IPAddresses {
		out = append(out, ip.String())
	}
	return out
}
