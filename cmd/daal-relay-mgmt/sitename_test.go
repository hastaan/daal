package main

import (
	"os"
	"reflect"
	"testing"
)

func TestValidSiteName(t *testing.T) {
	good := []string{
		"quietmaple.net", "quiet-maple.io", "www.quietmaple.app", "a1.co",
		"cdn.brightriver.online",
	}
	bad := []string{
		"", "localhost", "QuietMaple.net", "quiet_maple.net", "-quiet.net",
		"quiet-.net", "quiet..net", ".quiet.net", "quiet.net.", "10.0.0.1",
		"203.0.113.10", "quiet maple.net", "quiet.net\nevil.org", "[::1]",
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.net", // 67 > 64
	}
	for _, n := range good {
		if !validSiteName(n) {
			t.Errorf("%q refused", n)
		}
	}
	for _, n := range bad {
		if validSiteName(n) {
			t.Errorf("%q accepted", n)
		}
	}
}

func TestReadSiteName(t *testing.T) {
	withSiteName(t, "")
	if n, ok := readSiteName(); ok || n != "" {
		t.Errorf("no file: %q %v", n, ok)
	}
	withSiteName(t, "quietmaple.net")
	if n, ok := readSiteName(); !ok || n != "quietmaple.net" {
		t.Errorf("file: %q %v", n, ok)
	}
	// Broken content counts as absent.
	if err := os.WriteFile(siteNamePath, []byte("203.0.113.10\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if n, ok := readSiteName(); ok {
		t.Errorf("an address was read as a site name: %q", n)
	}
}

// wsTLS returns ws-in's tls block.
func wsTLS(t *testing.T, doc map[string]any) map[string]any {
	t.Helper()
	in := findInboundByTag(doc, tagWS)
	if in == nil {
		t.Fatal("no ws-in")
	}
	tb, _ := in["tls"].(map[string]any)
	if tb == nil {
		t.Fatal("ws-in has no tls block")
	}
	return tb
}

func coverOnlyDoc() map[string]any {
	return map[string]any{
		"inbounds": []any{
			map[string]any{"type": "vless", "tag": tagVLESS, "listen_port": 443,
				"users": []any{},
				"tls": map[string]any{"enabled": true, "server_name": "www.cover.example",
					"reality": map[string]any{"enabled": true, "handshake": map[string]any{"server": "www.cover.example", "server_port": 443}}}},
		},
	}
}

// SITE-NAME and WS-FACE: ws-in is created with the site name and the
// http/1.1 ALPN on a relay with a site name; with the cover host (as
// before) and the ALPN on a relay without.
func TestAppendWSUser_SiteNameAndALPN(t *testing.T) {
	withSiteName(t, "quietmaple.net")
	doc := coverOnlyDoc()
	if err := appendWSUser(doc, userCreds{Name: "r1", VLESSUUID: "u1", WSPath: "/r0/abcd"}); err != nil {
		t.Fatal(err)
	}
	tb := wsTLS(t, doc)
	if tb["server_name"] != "quietmaple.net" {
		t.Errorf("ws-in server_name = %v, want the site name", tb["server_name"])
	}
	if !reflect.DeepEqual(tb["alpn"], []any{"http/1.1"}) {
		t.Errorf("ws-in alpn = %v, want [http/1.1]", tb["alpn"])
	}

	withSiteName(t, "")
	doc = coverOnlyDoc()
	if err := appendWSUser(doc, userCreds{Name: "r1", VLESSUUID: "u1", WSPath: "/r0/abcd"}); err != nil {
		t.Fatal(err)
	}
	tb = wsTLS(t, doc)
	if tb["server_name"] != "www.cover.example" {
		t.Errorf("old relay: ws-in server_name = %v, want vless-in's cover host", tb["server_name"])
	}
	if !reflect.DeepEqual(tb["alpn"], []any{"http/1.1"}) {
		t.Errorf("old relay: ws-in alpn = %v", tb["alpn"])
	}
}

// An existing ws-in without an ALPN list (made by an older program) is
// healed by the next user add; one somebody set is left alone.
func TestAppendWSUser_HealsALPNOnAnExistingInbound(t *testing.T) {
	withSiteName(t, "")
	doc := coverOnlyDoc()
	doc["inbounds"] = append(doc["inbounds"].([]any), map[string]any{
		"type": "vless", "tag": tagWS, "listen_port": 8445,
		"users":     []any{map[string]any{"uuid": "u1", "name": "r1"}},
		"transport": map[string]any{"type": "ws", "path": "/r0/abcd"},
		"tls":       map[string]any{"enabled": true, "server_name": "www.cover.example"},
	})
	if err := appendWSUser(doc, userCreds{Name: "r2", VLESSUUID: "u2"}); err != nil {
		t.Fatal(err)
	}
	if got := wsTLS(t, doc)["alpn"]; !reflect.DeepEqual(got, []any{"http/1.1"}) {
		t.Errorf("alpn after heal = %v", got)
	}
	// Re-adding an existing user heals too (it is still a provision).
	wsTLS(t, doc)["alpn"] = []any{"h2", "http/1.1"}
	if err := appendWSUser(doc, userCreds{Name: "r2", VLESSUUID: "u2"}); err != nil {
		t.Fatal(err)
	}
	if got := wsTLS(t, doc)["alpn"]; !reflect.DeepEqual(got, []any{"h2", "http/1.1"}) {
		t.Errorf("a set alpn was changed: %v", got)
	}
}

// On a relay with a site name an existing ws-in's name is healed to it.
func TestAppendWSUser_HealsTheNameOnASiteNameRelay(t *testing.T) {
	withSiteName(t, "quietmaple.net")
	doc := coverOnlyDoc()
	doc["inbounds"] = append(doc["inbounds"].([]any), map[string]any{
		"type": "vless", "tag": tagWS, "listen_port": 8445,
		"users": []any{map[string]any{"uuid": "u1", "name": "r1"}},
		"tls":   map[string]any{"enabled": true, "server_name": "www.cover.example"},
	})
	if err := appendWSUser(doc, userCreds{Name: "r2", VLESSUUID: "u2"}); err != nil {
		t.Fatal(err)
	}
	if got := wsTLS(t, doc)["server_name"]; got != "quietmaple.net" {
		t.Errorf("ws-in server_name = %v", got)
	}
}

// surgicalSetSNI moves vless-in and, on an old relay, ws-in; on a relay
// with a site name ws-in keeps its name.
func TestSurgicalSetSNI_LeavesWSInOnASiteNameRelay(t *testing.T) {
	mk := func() map[string]any {
		doc := coverOnlyDoc()
		doc["inbounds"] = append(doc["inbounds"].([]any), map[string]any{
			"type": "vless", "tag": tagWS, "listen_port": 8445,
			"users": []any{map[string]any{"uuid": "u1", "name": "r1"}},
			"tls":   map[string]any{"enabled": true, "server_name": "quietmaple.net"},
		})
		return doc
	}
	withSiteName(t, "quietmaple.net")
	doc := mk()
	if err := surgicalSetSNI(doc, "new.cover.example", nil); err != nil {
		t.Fatal(err)
	}
	if coverSNI(doc) != "new.cover.example" {
		t.Errorf("vless-in = %q", coverSNI(doc))
	}
	if got := wsTLS(t, doc)["server_name"]; got != "quietmaple.net" {
		t.Errorf("site-name relay: ws-in = %v, want the site name kept", got)
	}

	withSiteName(t, "")
	doc = mk()
	if err := surgicalSetSNI(doc, "new.cover.example", nil); err != nil {
		t.Fatal(err)
	}
	if got := wsTLS(t, doc)["server_name"]; got != "new.cover.example" {
		t.Errorf("old relay: ws-in = %v, want the cover host mirrored as before", got)
	}
}
