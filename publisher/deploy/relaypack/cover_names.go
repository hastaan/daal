package relaypack

import (
	"encoding/json"
	"fmt"

	"daal/bundle-go/bundle"
	"daal/publisher/deploy/provider"
	"daal/publisher/deploy/sni"
)

// The spare names (`_cover_names`, specs/relaypack-v1.md): other names a
// route's first flight may carry on a network that stops its usual one.
//
// Written for websocket-tls and anytls only. Their relay is proved by the
// key pin in the signed endpoint and answers whatever name it is asked
// for, so this needs nothing from the relay. vless-reality is left out:
// its relay authenticates a client only under a name in its own REALITY
// server names, which today is the cover host alone. Adding names there
// is a relay change, and then those entries need `reality: true`.

// coverNamesEligible reports whether a route may carry the list, and the
// name it presents already. The engine ignores the list on a route
// without a signed, key-pinned endpoint (core/abi coverNamesLocked).
func coverNamesEligible(route bundle.RouteManifestEntry) (string, bool) {
	switch route.TransportFamily {
	case string(bundle.TransportWebSocketTLS), string(bundle.TransportAnyTLS):
	default:
		return "", false
	}
	if bundle.HasCDNEndpoint(route.FamilySpecificConfig) {
		return "", false // the edge answers, and only for its own name
	}
	ep, err := bundle.ParseEndpoint(route.FamilySpecificConfig)
	if err != nil || ep == nil || ep.TLSSPKISHA256 == "" {
		return "", false
	}
	return ep.ServerName, true
}

// setCoverNames writes the spare names into every eligible route (and the
// matching profile, which starts as the same bytes). cover is the relay's
// REALITY cover host, which its address already shows on 443.
func (r *renderedCandidates) setCoverNames(rec *provider.OperatorRecord, cover string) error {
	for i := range r.routes {
		own, ok := coverNamesEligible(r.routes[i])
		if !ok {
			continue
		}
		list := bundle.CoverNames{V: 1}
		for _, e := range sni.Spare(rec.ServerID, rec.Region, sni.SpareNames, cover, own) {
			list.Names = append(list.Names, bundle.CoverName{ID: e.ID, Name: e.Host, Class: bundle.CoverClassMirror})
		}
		if len(list.Names) == 0 {
			continue
		}
		raw, err := json.Marshal(list)
		if err != nil {
			return fmt.Errorf("route %s: spare names: %w", r.routes[i].ID, err)
		}
		// The reader's own rules: a list it would refuse is not signed.
		if _, err := bundle.ParseCoverNames(raw); err != nil {
			return fmt.Errorf("route %s: spare names: %w", r.routes[i].ID, err)
		}
		fc := map[string]json.RawMessage{}
		if err := json.Unmarshal(r.routes[i].FamilySpecificConfig, &fc); err != nil {
			return fmt.Errorf("route %s: family_specific_config: %w", r.routes[i].ID, err)
		}
		fc[bundle.CoverNamesKey] = raw
		b, err := json.Marshal(fc)
		if err != nil {
			return fmt.Errorf("route %s: marshal family_specific_config: %w", r.routes[i].ID, err)
		}
		r.routes[i].FamilySpecificConfig = b
		r.profiles[r.routes[i].ConfigPath] = b
	}
	return nil
}
