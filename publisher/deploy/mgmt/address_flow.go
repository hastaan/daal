package mgmt

// F19-SWAP-OVER-BUDGET: ONE FIREWALL WINDOW FOR A WHOLE ADDRESS FLOW.
//
// assign-fip used to open a window for its capability probe and a
// second one for the bind. Each window is a provider read-modify-write
// to open and another to close, and each located the relay again: with
// the in-use address dead that was a whole handshake timeout alone, an
// answer elsewhere, and a whole fresh attempt, twice. The L3 swap — the
// rung that exists for a dead address — then ran over its 15 s budget
// every time (the relay-v1.7.1 walk, 22 s and 23 s).
//
// WithAddressFlow opens the window once, locates once (address-flow
// reach: a short head start for the in-use address, every other address
// of the box allowed), and hands fn a session whose calls all travel
// over the address that answered. What stays as it was:
//
//   - the window is closed on every path, on a context the caller
//     cannot cancel (withLocatedClient's defer), whatever fn does;
//   - every call is pinned on the record's certificate, on whichever
//     address carries it, so no token reaches another certificate;
//   - Bind and Unbind run the capability interlock themselves, inside
//     this window, before they send anything;
//   - a call is never delivered over the address it brings up or
//     removes.
//
// WHERE THE 15 SECONDS GO (Hetzner, from a phone, the in-use address
// dropping every packet; a provider API call about 0.3 s, a round trip
// about 0.15 s; the dead address's share in brackets):
//
//	step                                   before        after
//	open the window (4 API calls)          1.2-2         1.2-2
//	locate: in-use alone / head start      5   [5]       1.5 [1.5]
//	locate: another address answers        0.3           0.3
//	locate: fresh attempt on the in-use    5   [5]       1.5 [1.5]
//	capability probe                       0.3           0.3
//	close + reopen for the bind            2.4-4         0
//	reserve + attach                       1.5-3         1.5-3
//	locate again for the bind              10.3 [10]     0
//	bind (re-check + POST)                 0.8           0.8
//	check the new address answers          0.3-1         0.3-1
//	close the window                       1.2-2         1.2-2
//	whole helper run                       ~28-34 [20]   ~8-12 [3]
//
// The wizard adds its key reads and the re-sign (no relay call: the L3
// re-sign reuses the stored identity). A live in-use address answers
// inside its head start and costs nothing extra.

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"net"

	"daal/publisher/deploy/provider"
)

// AddressFlow is the relay as one address flow's window sees it.
type AddressFlow struct {
	cli *Client
	// rec is a copy of the record taken when the window opened: the
	// flow moves the caller's record (the provider adapter rewrites
	// PublicIP on attach), and the located route belongs to this one.
	rec *provider.OperatorRecord
}

// WithAddressFlow runs fn inside one ephemeral firewall window opened
// for callerIP, with the relay located once. fn's own errors (a
// provider call it makes, a refusal) come back as they are; the
// session's calls type their transport failures (E_RELAY_UNREACHABLE,
// E_HELPER_IP_STALE) themselves.
//
// A failure to open the window or to find the relay returns before fn
// runs (a caller that words the two apart notes whether fn ran).
func WithAddressFlow(ctx context.Context, prov provider.Provider, rec *provider.OperatorRecord, callerIP string, fn func(f *AddressFlow) error) error {
	if rec == nil {
		return errors.New("mgmt: nil OperatorRecord")
	}
	snap := copyRecordAddresses(rec)
	return withLocatedClient(ctx, prov, snap, callerIP, addressFlowReach, func(cli *Client) error {
		return fn(&AddressFlow{cli: cli, rec: snap})
	})
}

// copyRecordAddresses is a copy of rec whose addresses are its own.
func copyRecordAddresses(rec *provider.OperatorRecord) *provider.OperatorRecord {
	c := *rec
	c.PublicIP = append(net.IP(nil), rec.PublicIP...)
	c.ServerIPv4 = append(net.IP(nil), rec.ServerIPv4...)
	if rec.Standby != nil {
		sb := *rec.Standby
		sb.IP = append(net.IP(nil), rec.Standby.IP...)
		c.Standby = &sb
	}
	return &c
}

// Route is the address the session reaches the relay on; nil means the
// record's in-use address (a one-address record makes no handshake).
func (f *AddressFlow) Route() net.IP { return f.cli.Route() }

// AddressStates is the per-address picture the locate left.
func (f *AddressFlow) AddressStates() []AddressState { return f.cli.AddressStates() }

// Capabilities is GET /health on the located route.
func (f *AddressFlow) Capabilities(ctx context.Context) (*BoxCapabilities, error) {
	caps, err := f.cli.Capabilities(ctx, f.rec)
	if err != nil {
		return nil, f.cli.reachFailure(ctx, f.rec, addressFlowReach, err)
	}
	return caps, nil
}

// via is the address a call on ctrl is delivered over.
func (f *AddressFlow) via(ctrl *provider.OperatorRecord) net.IP {
	if r := f.cli.Route(); len(r) > 0 {
		return r
	}
	return ctrl.PublicIP
}

// Bind is BindAddressWithFW inside this window: target is brought up,
// controlIP is the address the relay answered on before the flow (the
// record's in-use address; the located route carries the call when the
// locate found another one).
func (f *AddressFlow) Bind(ctx context.Context, privKey ed25519.PrivateKey, controlIP, target net.IP) (*BindAddressResp, error) {
	addr, err := BindableAddress(target)
	if err != nil {
		return nil, err
	}
	ctrl, err := controlRecord(f.rec, controlIP)
	if err != nil {
		return nil, err
	}
	if v := f.via(ctrl); v.Equal(addr) {
		return nil, fmt.Errorf("mgmt: bind-address: the relay was reached on %s, the address being brought up; "+
			"the call cannot be delivered over the address it brings up", v)
	}
	o := reachOpts{exclude: addr, addressFlow: true}
	if err := requireCapability(ctx, f.cli, ctrl, CapBindAddress); err != nil {
		return nil, f.cli.reachFailure(ctx, ctrl, o, err)
	}
	resp, err := f.cli.BindAddress(ctx, ctrl, privKey, addr)
	if err != nil {
		return resp, f.cli.reachFailure(ctx, ctrl, o, err)
	}
	return resp, nil
}

// Unbind is UnbindAddressWithFW inside this window. Never delivered over
// the address being removed.
func (f *AddressFlow) Unbind(ctx context.Context, privKey ed25519.PrivateKey, controlIP, target net.IP) (*UnbindAddressResp, error) {
	addr, err := BindableAddress(target)
	if err != nil {
		return nil, err
	}
	ctrl, err := controlRecord(f.rec, controlIP)
	if err != nil {
		return nil, err
	}
	if v := f.via(ctrl); v.Equal(addr) {
		return nil, fmt.Errorf("mgmt: unbind-address: refusing to reach the relay on %s in order to remove %s — "+
			"detach the address at the provider first so the record falls back to an address that survives the unbind", v, addr)
	}
	o := reachOpts{exclude: addr, addressFlow: true}
	if err := requireCapability(ctx, f.cli, ctrl, CapBindAddress); err != nil {
		return nil, f.cli.reachFailure(ctx, ctrl, o, err)
	}
	resp, err := f.cli.UnbindAddress(ctx, ctrl, privKey, addr)
	if err != nil {
		return resp, f.cli.reachFailure(ctx, ctrl, o, err)
	}
	return resp, nil
}
