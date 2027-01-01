package relaypack

import (
	"bytes"
	"errors"
	"reflect"
	"testing"

	"daal/bundle-go/bundle"
	"daal/publisher/deploy/sni"
)

func parsedRoutes(t *testing.T, res *BindResult) []bundle.RouteManifestEntry {
	t.Helper()
	b, err := bundle.ParseSBP(bytes.NewReader(res.SBPBytes), int64(len(res.SBPBytes)))
	if err != nil {
		t.Fatalf("ParseSBP: %v", err)
	}
	return b.Manifest.Routes
}

// The spare names go on the two families whose relay needs no change,
// are ones the phone's parser accepts, never repeat a name the address
// shows already, and stay the same when the relay is signed again.
func TestBindAndSign_SpareNames(t *testing.T) {
	pub, priv := fixedKey(t, 0x51)
	rec, params := allFamilyRelay(t, pub)
	rec.CoverSNI = sni.Pick("a relay", rec.Region)
	params.CoverSNI = rec.CoverSNI
	live := EndpointMaterialFromParams(params)
	res := bindAll(t, rec, priv, &live)
	again := bindAll(t, rec, priv, &live)

	zone := map[string]int{}
	for _, e := range sni.InZone(sni.ZoneFor(rec.Region)) {
		zone[e.Host] = e.ID
	}
	carried := 0
	for i, r := range parsedRoutes(t, res) {
		cn, err := bundle.CoverNamesFromFamilyConfig(r.FamilySpecificConfig)
		switch r.TransportFamily {
		case "websocket-tls", "anytls":
			carried++
			if err != nil || len(cn.Names) != sni.SpareNames {
				t.Fatalf("%s: %+v, %v", r.TransportFamily, cn, err)
			}
			for _, n := range cn.Names {
				if zone[n.Name] != n.ID || n.Name == rec.CoverSNI || n.Reality || n.Class != bundle.CoverClassMirror {
					t.Errorf("%s: entry %+v (cover %s)", r.TransportFamily, n, rec.CoverSNI)
				}
			}
			ep, err := bundle.ParseEndpoint(r.FamilySpecificConfig)
			if err != nil || ep.ServerName != rec.PublicIP.String() {
				t.Errorf("%s: the endpoint moved: %+v, %v", r.TransportFamily, ep, err)
			}
			cn2, err := bundle.CoverNamesFromFamilyConfig(parsedRoutes(t, again)[i].FamilySpecificConfig)
			if err != nil || !reflect.DeepEqual(cn, cn2) {
				t.Errorf("%s: signed again: %+v, then %+v (%v)", r.TransportFamily, cn, cn2, err)
			}
		default:
			if !errors.Is(err, bundle.ErrNoCoverNames) {
				t.Errorf("%s carries spare names: %+v, %v", r.TransportFamily, cn, err)
			}
		}
	}
	if carried != 2 {
		t.Fatalf("%d routes carry the list, want 2", carried)
	}
}
