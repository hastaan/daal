package hetzner

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"

	"daal/publisher/deploy/provider"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"
)

var _ provider.AddressReleaser = (*Provider)(nil)

// ReleaseRelayAddresses gives back every floating IP Daal reserved for
// rec's relay once its server is gone (decommission --release-addresses).
//
// Which addresses: rec.FloatingIPID when it carries both ownership
// labels for this relay, plus every floating IP on the account carrying
// both labels for this relay. An address without them is the person's
// own and is kept (not_daal). One attached to a server OTHER than the
// one just deleted is kept (still_attached). Unbinding on the relay is
// skipped: the relay is gone. A failed list or delete is release_failed,
// so the caller knows something may still be billing and can retry.
func (p *Provider) ReleaseRelayAddresses(ctx context.Context, rec *provider.OperatorRecord, deletedServerID string) []provider.AddressOutcome {
	out := []provider.AddressOutcome{}
	if rec == nil || len(rec.PublisherPubKey) == 0 || rec.Region == "" {
		return out
	}
	relay := derivedServerName(rec.PublisherPubKey, rec.Region)
	seen := map[string]bool{}
	release := func(f *FloatingIPInfo) {
		seen[f.ID] = true
		o := provider.AddressOutcome{ID: f.ID, IP: ipv4String(f.IP)}
		switch {
		case !ownsFloatingIP(f, rec):
			o.Code = provider.AddrNotDaal
		case f.ServerID != "" && f.ServerID != deletedServerID:
			o.Code = provider.AddrStillAttached
			o.Error = "attached to server " + f.ServerID
		default:
			if err := p.c.FloatingIPDelete(ctx, f.ID); err != nil {
				o.Code, o.Error = provider.AddrReleaseFailed, plainReleaseError(err)
			} else {
				o.Code, o.Released = provider.AddrReleased, true
			}
		}
		out = append(out, o)
	}
	if rec.FloatingIPID != "" {
		f, err := p.c.FloatingIPByID(ctx, rec.FloatingIPID)
		switch {
		case errors.Is(err, errFloatingIPNotFound):
			seen[rec.FloatingIPID] = true
			out = append(out, provider.AddressOutcome{ID: rec.FloatingIPID, Released: true, Code: provider.AddrReleased})
		case err != nil:
			seen[rec.FloatingIPID] = true
			out = append(out, provider.AddressOutcome{ID: rec.FloatingIPID, Code: provider.AddrReleaseFailed,
				Error: fmt.Sprintf("could not read it: %v", err)})
		default:
			release(f)
		}
	}
	fips, err := p.c.FloatingIPList(ctx)
	if err != nil {
		out = append(out, provider.AddressOutcome{Code: provider.AddrReleaseFailed,
			Error: fmt.Sprintf("could not list the account's floating IPs, so an address reserved for this relay may still be billing: %v", err)})
		return out
	}
	for _, f := range fips {
		if f == nil || seen[f.ID] {
			continue
		}
		if r, ok := markedRelay(f.Labels); !ok || r != relay {
			continue
		}
		release(f)
	}
	return out
}

// plainReleaseError puts a plain reason in front of the provider's text
// for a delete that was refused because the address was still busy
// (F20), keeping the raw error after it for Details.
func plainReleaseError(err error) string {
	if hcloud.IsError(err, hcloud.ErrorCodeLocked) || hcloud.IsError(err, hcloud.ErrorCodeConflict) ||
		strings.Contains(err.Error(), "(locked)") {
		if strings.HasPrefix(err.Error(), "the hosting company was still busy") {
			return err.Error() + "; try again in a minute"
		}
		return "the hosting company was still busy with this address (locked); try again in a minute: " + err.Error()
	}
	return err.Error()
}

var _ provider.AddressLister = (*Provider)(nil)

// RelayAddresses lists the addresses Hetzner routes to rec's server
// (F19): its own IPv4 and every floating IP attached to it. Read-only.
func (p *Provider) RelayAddresses(ctx context.Context, rec *provider.OperatorRecord) ([]net.IP, error) {
	if rec == nil || rec.ServerID == "" {
		return nil, errors.New("hetzner: record names no server")
	}
	srv, err := p.c.ServerByID(ctx, rec.ServerID)
	if err != nil {
		return nil, fmt.Errorf("hetzner: read server: %w", err)
	}
	var out []net.IP
	if len(srv.PublicIP) > 0 {
		out = append(out, srv.PublicIP)
	}
	fips, err := p.c.FloatingIPList(ctx)
	if err != nil {
		return out, fmt.Errorf("hetzner: list floating ips: %w", err)
	}
	for _, f := range fips {
		if f != nil && f.ServerID == rec.ServerID && len(f.IP) > 0 {
			out = append(out, f.IP)
		}
	}
	return out, nil
}

var _ provider.ServerStater = (*Provider)(nil)

// ServerState reports whether the record's server exists and runs
// (relay-health). Read-only. A record without a server id is looked up
// by the derived name, which is proof of ownership (see resolveServerID).
func (p *Provider) ServerState(ctx context.Context, rec *provider.OperatorRecord) (string, error) {
	if rec == nil {
		return "", errors.New("hetzner: nil record")
	}
	var (
		srv *ServerInfo
		err error
	)
	switch {
	case rec.ServerID != "":
		srv, err = p.c.ServerByID(ctx, rec.ServerID)
	case len(rec.PublisherPubKey) > 0 && rec.Region != "":
		srv, err = p.c.ServerByName(ctx, derivedServerName(rec.PublisherPubKey, rec.Region))
	default:
		return "", errors.New("hetzner: record names no server and no relay")
	}
	if errors.Is(err, errServerNotFound) {
		return provider.ServerMissing, nil
	}
	if err != nil {
		return "", fmt.Errorf("hetzner: read server: %w", err)
	}
	return hetznerServerState(srv.Status), nil
}

// hetznerServerState maps Hetzner's server status vocabulary onto the
// four states the app words. Unknown values read as "starting": the
// server exists, and saying "switched off" about it would be a guess.
func hetznerServerState(status string) string {
	switch status {
	case "running":
		return provider.ServerRunning
	case "off", "stopping":
		return provider.ServerStopped
	case "deleting":
		return provider.ServerMissing
	}
	return provider.ServerStarting
}

var _ provider.SingleAddressReleaser = (*Provider)(nil)

// ReleaseOneAddress gives back one floating IP left reserved for rec's
// live relay (PA-1). See provider.SingleAddressReleaser for the rules.
// The account list is read once and the address matched by id or by
// IP; the record's own address and anything attached are never
// deleted.
func (p *Provider) ReleaseOneAddress(ctx context.Context, rec *provider.OperatorRecord, idOrIP string) provider.AddressOutcome {
	o := provider.AddressOutcome{}
	if ip := net.ParseIP(idOrIP); ip != nil {
		o.IP = ipv4String(ip)
	} else {
		o.ID = idOrIP
	}
	if rec == nil || idOrIP == "" {
		o.Code, o.Error = provider.AddrReleaseFailed, "no relay or no address named"
		return o
	}
	fips, err := p.c.FloatingIPList(ctx)
	if err != nil {
		o.Code, o.Error = provider.AddrReleaseFailed, fmt.Sprintf("could not list the account's floating IPs: %v", err)
		return o
	}
	var f *FloatingIPInfo
	for _, c := range fips {
		if c != nil && (c.ID == idOrIP || (o.IP != "" && ipv4String(c.IP) == o.IP)) {
			f = c
			break
		}
	}
	if f == nil {
		o.Code, o.Released = provider.AddrReleased, true
		return o
	}
	o.ID, o.IP = f.ID, ipv4String(f.IP)
	switch {
	case (rec.FloatingIPID != "" && f.ID == rec.FloatingIPID) || (len(rec.PublicIP) > 0 && o.IP == ipv4String(rec.PublicIP)):
		o.Code = provider.AddrInUse
	case !ownsFloatingIP(f, rec):
		o.Code = provider.AddrNotDaal
	case f.ServerID != "":
		o.Code = provider.AddrStillAttached
		o.Error = "attached to server " + f.ServerID
	default:
		if err := p.c.FloatingIPDelete(ctx, f.ID); err != nil {
			o.Code, o.Error = provider.AddrReleaseFailed, plainReleaseError(err)
		} else {
			o.Code, o.Released = provider.AddrReleased, true
		}
	}
	return o
}
