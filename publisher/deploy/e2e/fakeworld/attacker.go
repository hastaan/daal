package fakeworld

// TW-15c: a machine in the middle of a provision (design note 7.8).
//
// The helper talks to a new server twice before it holds any pin: the
// optional cloud-init log viewer (SSH) and the bootstrap health answer
// that hands over the management certificate's fingerprint. A machine
// between the helper and the server can answer both. This file plays
// that machine for the boxes of one world:
//
//   - an SSH listener on every box's address, on the port the test
//     passes to `provision --ssh-port`, presenting the ATTACKER's host
//     key. It records every connection and every authentication the
//     viewer offers (a password would be the worst: the rebuild path
//     used to send the root password).
//   - the first ForgedHealth health answers carry the attacker's
//     management fingerprint instead of the box's. The attacker sees
//     the URL (the path token) but not the health token, so it cannot
//     make the fingerprint's MAC: it keeps the box's MAC, as a real
//     machine in the middle would have to.
//
// The test then asks: did the viewer refuse, was no password offered,
// and does the record name nothing of the attacker's.

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"

	"golang.org/x/crypto/ssh"
)

// Attacker is what the machine in the middle presents and what it saw.
type Attacker struct {
	SSHPort      int
	ForgedHealth int

	// What it presents (public values only).
	HostKey    string // authorized_keys line of the attacker's SSH host key
	MgmtFP     string // hex sha256 of the attacker's management certificate
	hostSigner ssh.Signer

	// What it saw.
	SSHConns        int
	PasswordsOffers int
	KeyOffers       int
	ForgedAnswers   int
}

// Attack turns the machine in the middle on for every box booted from
// now on. sshPort is where its SSH listener answers (the test passes the
// same port to provision --ssh-port); forgedHealth is how many health
// answers carry its fingerprint before the box's own get through.
func (w *World) Attack(sshPort, forgedHealth int) (*Attacker, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		return nil, err
	}
	_, der, err := selfSigned("daal-relay-mgmt")
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(der)
	a := &Attacker{
		SSHPort: sshPort, ForgedHealth: forgedHealth,
		HostKey:    string(bytes.TrimSpace(ssh.MarshalAuthorizedKey(signer.PublicKey()))),
		MgmtFP:     hex.EncodeToString(sum[:]),
		hostSigner: signer,
	}
	w.mu.Lock()
	w.attacker = a
	w.mu.Unlock()
	return a, nil
}

// AttackerSaw is a copy of what the attacker saw so far.
func (w *World) AttackerSaw() Attacker {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.attacker == nil {
		return Attacker{}
	}
	a := *w.attacker
	a.hostSigner = nil
	return a
}

// attackBox starts the attacker's SSH listener on b's address.
func (w *World) attackBox(b *box, a *Attacker) error {
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) {
			w.mu.Lock()
			a.PasswordsOffers++
			w.mu.Unlock()
			return nil, errDenied
		},
		PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) {
			w.mu.Lock()
			a.KeyOffers++
			w.mu.Unlock()
			return nil, errDenied
		},
	}
	cfg.AddHostKey(a.hostSigner)
	return b.listen(strconv.Itoa(a.SSHPort), func(ln net.Listener) {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			w.mu.Lock()
			a.SSHConns++
			w.mu.Unlock()
			go func() {
				defer c.Close()
				if sc, chans, reqs, err := ssh.NewServerConn(c, cfg); err == nil {
					go ssh.DiscardRequests(reqs)
					for ch := range chans {
						_ = ch.Reject(ssh.Prohibited, "no")
					}
					sc.Close()
				}
			}()
		}
	})
}

type deniedError struct{}

func (deniedError) Error() string { return "denied" }

var errDenied = deniedError{}

// forgeHealth wraps the box's health handler: while the attacker has
// forged answers left, it swaps the management fingerprint in a healthy
// answer for its own and keeps the box's MAC.
func (w *World) forgeHealth(h http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		a := w.attacker
		forge := a != nil && a.ForgedAnswers < a.ForgedHealth
		w.mu.Unlock()
		if !forge {
			h.ServeHTTP(rw, r)
			return
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		var body map[string]any
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &body) != nil || body["mgmt_tls_fingerprint"] == nil {
			for k, v := range rec.Header() {
				rw.Header()[k] = v
			}
			rw.WriteHeader(rec.Code)
			_, _ = rw.Write(rec.Body.Bytes())
			return
		}
		body["mgmt_tls_fingerprint"] = a.MgmtFP
		w.mu.Lock()
		a.ForgedAnswers++
		w.mu.Unlock()
		writeJSON(rw, http.StatusOK, body)
	})
}

// StopAttack takes the machine in the middle away for boxes booted from
// now on (the listeners of boxes already booted stay until they stop).
func (w *World) StopAttack() {
	w.mu.Lock()
	w.attacker = nil
	w.mu.Unlock()
}
