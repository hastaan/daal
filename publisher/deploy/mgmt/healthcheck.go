package mgmt

import (
	"context"
	"crypto/ed25519"
	"errors"
	"net"
	"net/http"
	"time"

	"daal/publisher/deploy/provider"
)

// Management states relay-health reports (contract D3).
const (
	MgmtAnswers    = "answers"
	MgmtNoAnswer   = "no_answer"
	MgmtRefused    = "refused"
	MgmtTooOld     = "too_old"
	MgmtNotChecked = "not_checked"
	MgmtError      = "error"
)

// MgmtHealth is what the relay's management service said to the health
// check. Read-only on the box: the only change anywhere is the usual
// temporary firewall rule, which is removed on the way out.
type MgmtHealth struct {
	State    string         `json:"state"`
	Error    string         `json:"error"`
	Identity *RelayIdentity `json:"identity"`
	Users    []string       `json:"users"`

	// F19/F18: which address the relay answered on, whether the
	// failure fits a firewall that does not know this caller's address
	// (something answers on 443, nothing on the management port), and
	// one state per address. CallerSuspect is always present so the
	// app can tell "false" from an older helper that never said.
	AnsweredOn    string         `json:"answered_on,omitempty"`
	CallerSuspect bool           `json:"caller_suspect"`
	Addresses     []AddressState `json:"addresses,omitempty"`

	// W3-11: whether the relay advertises bind-address (an address
	// change needs it), from the same window's unauthenticated GET
	// /health. Absent when that read failed: unknown, never "no".
	CanBindAddress *bool `json:"can_bind_address,omitempty"`
}

// HealthWithFW asks the relay two signed questions inside ONE firewall
// window, on ONE pinned client: who are you (GET /identity) and whom do
// you serve (GET /users/list). No new port and no new endpoint — these
// are the calls the app already makes.
//
// It never returns an error: every outcome is a state. A relay whose
// software predates /identity but lists its users "answers" with no
// identity. A certificate that is not the pinned one, or a token the box
// refuses, is "refused" — the address answers, but not as this relay.
func HealthWithFW(ctx context.Context, prov provider.Provider, rec *provider.OperatorRecord, privKey ed25519.PrivateKey, callerIP string, timeout time.Duration) *MgmtHealth {
	return HealthWithFWOpts(ctx, prov, rec, privKey, callerIP, timeout, false)
}

// HealthWithFWOpts is HealthWithFW that also checks the standby when
// probeStandby is set ("Check now"; decisions.md: an automatic check
// leaves a sealed standby alone). Every other known address is probed
// on the management port and the data port, and the result is one
// state per address (Addresses).
func HealthWithFWOpts(ctx context.Context, prov provider.Provider, rec *provider.OperatorRecord, privKey ed25519.PrivateKey, callerIP string, timeout time.Duration, probeStandby bool) *MgmtHealth {
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	out := &MgmtHealth{}
	var lerr error
	located := false
	// window: an address gets the per-probe timeout before it is called
	// dead, so a firewall rule that applies late is not "no answer".
	o := reachOpts{full: true, skipStandby: !probeStandby, window: timeout, onLocate: func(c *Client, err error) {
		located = true
		lerr = err
		out.Addresses = c.AddressStates()
		if r := c.Route(); len(r) > 0 {
			out.AnsweredOn = r.String()
		}
	}}
	_, werr := withFirewallWindowOpts(ctx, prov, rec, callerIP, o, func(cli *Client) (struct{}, error) {
		cli.httpClient.Timeout = timeout
		id, idErr := cli.Identity(ctx, rec, privKey)
		users, uErr := cli.ListUsers(ctx, rec, privKey)
		if isNetError(idErr) && isNetError(uErr) {
			// Both read-only calls lost on the link (the only case that
			// reads no_answer): ask once more, Identity first, and the
			// list only if the relay answered it, so a silent relay
			// costs one more timeout, not two. Each request is signed
			// afresh.
			if id2, e2 := cli.Identity(ctx, rec, privKey); !isNetError(e2) {
				id, idErr = id2, e2
				users, uErr = cli.ListUsers(ctx, rec, privKey)
			}
		}
		if idErr == nil {
			out.Identity = id
		}
		if uErr == nil {
			out.Users = []string{}
			for _, u := range users {
				out.Users = append(out.Users, u.Name)
			}
		}
		out.State, out.Error = classifyMgmt(idErr, uErr)
		// Only from a relay that answered as itself: a refusal or a
		// silence says nothing about its software.
		if out.State == MgmtAnswers || out.State == MgmtTooOld {
			if caps, cerr := cli.Capabilities(ctx, rec); cerr == nil {
				b := caps.Has(CapBindAddress)
				out.CanBindAddress = &b
			}
		}
		return struct{}{}, nil
	})
	switch {
	case located && errors.Is(lerr, ErrFingerprintMismatch):
		out.State, out.Error = MgmtRefused, lerr.Error()
	case located && lerr != nil:
		// No address answered on the management port (F19). Whether
		// something answers people decides between a dead relay and a
		// firewall that does not know this caller. A management port
		// that refused while people are served is a relay still starting
		// (ErrRelayStarting): not caller_suspect, and health does not
		// wait for it.
		out.State, out.Error = MgmtNoAnswer, lerr.Error()
		out.CallerSuspect = errors.Is(lerr, ErrCallerNotAllowed)
	case werr != nil:
		// The window could not be opened (or the record cannot be
		// talked to at all): nothing was asked.
		out.State, out.Error = MgmtError, werr.Error()
	}
	if out.Identity != nil {
		out.Addresses = JoinBoundAddresses(out.Addresses, out.Identity)
	}
	return out
}

func classifyMgmt(idErr, uErr error) (string, string) {
	idOK := idErr == nil
	idOld := errors.Is(idErr, ErrIdentityUnsupported)
	uOK := uErr == nil
	uOld := isOldRoute(uErr)
	errText := ""
	for _, e := range []error{idErr, uErr} {
		if e != nil && !errors.Is(e, ErrIdentityUnsupported) {
			if errText != "" {
				errText += "; "
			}
			errText += e.Error()
		}
	}
	switch {
	case isRefusal(idErr) || isRefusal(uErr):
		return MgmtRefused, errText
	case idOK || uOK:
		return MgmtAnswers, errText
	case idOld && uOld:
		return MgmtTooOld, errText
	case isNetError(idErr) && isNetError(uErr):
		return MgmtNoAnswer, errText
	}
	if errText == "" && idErr != nil {
		errText = idErr.Error()
	}
	return MgmtError, errText
}

func isOldRoute(err error) bool {
	s := HTTPStatus(err)
	return s == http.StatusNotFound || s == http.StatusMethodNotAllowed
}

// isRefusal: the relay answered, but would not authenticate this call
// or did not prove itself to be the relay this record pins.
func isRefusal(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrFingerprintMismatch) {
		return true
	}
	s := HTTPStatus(err)
	return s == http.StatusUnauthorized || s == http.StatusForbidden
}

// isNetError: nothing answered (refused connection, timeout, reset).
func isNetError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ne net.Error
	if errors.As(err, &ne) {
		return true
	}
	var oe *net.OpError
	return errors.As(err, &oe)
}
