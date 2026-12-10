package main

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
)

// addAnyTLSIn puts an anytls-in with a known padding scheme into the
// test relay's config.
func addAnyTLSIn(t *testing.T, configPath string) []any {
	t.Helper()
	doc := readDoc(t, configPath)
	scheme := []any{"stop=8", "0=30-30", "1=100-400"}
	doc["inbounds"] = append(doc["inbounds"].([]any), map[string]any{
		"type": "anytls", "tag": tagAnyTLS, "listen_port": anytlsListenPort,
		"users":          []any{map[string]any{"name": "r1", "password": "pw"}},
		"padding_scheme": scheme,
		"tls":            map[string]any{"enabled": true},
	})
	b, _ := json.Marshal(doc)
	if err := os.WriteFile(configPath, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return scheme
}

func anyTLSScheme(t *testing.T, configPath string) any {
	t.Helper()
	in := findInboundByTag(readDoc(t, configPath), tagAnyTLS)
	if in == nil {
		t.Fatal("no anytls-in")
	}
	return in["padding_scheme"]
}

// ANYTLS-padding: a rotation that changes something draws a new padding
// scheme and says so.
func TestRotateTLS_RedrawsTheAnyTLSPadding(t *testing.T) {
	srv, _, priv, configPath := newTestServer(t)
	old := addAnyTLSIn(t, configPath)
	ts := httptest.NewServer(srv.routes())
	defer ts.Close()

	resp := rotateTLS(t, ts, priv, `{"new_sni":"mirror.example.net"}`, 200)
	if !contains(resp.Changed, "anytls_padding") {
		t.Errorf("changed = %v, want anytls_padding", resp.Changed)
	}
	got := anyTLSScheme(t, configPath)
	if reflect.DeepEqual(got, old) {
		t.Fatal("the padding scheme did not change")
	}
	lines, _ := got.([]any)
	if len(lines) < 3 {
		t.Fatalf("new scheme %v", got)
	}
	// The user rows are untouched.
	if rows := findInboundByTag(readDoc(t, configPath), tagAnyTLS)["users"]; !reflect.DeepEqual(rows, []any{map[string]any{"name": "r1", "password": "pw"}}) {
		t.Errorf("users = %v", rows)
	}

	// An empty body (rotates the ws path) also redraws it.
	before := anyTLSScheme(t, configPath)
	resp = rotateTLS(t, ts, priv, `{}`, 200)
	if !contains(resp.Changed, "anytls_padding") || reflect.DeepEqual(anyTLSScheme(t, configPath), before) {
		t.Errorf("empty-body rotation: changed %v, scheme moved %v", resp.Changed, !reflect.DeepEqual(anyTLSScheme(t, configPath), before))
	}
}

// No anytls-in: nothing to redraw, nothing said.
func TestRotateTLS_NoAnyTLSNoPadding(t *testing.T) {
	srv, _, priv, _ := newTestServer(t)
	ts := httptest.NewServer(srv.routes())
	defer ts.Close()
	resp := rotateTLS(t, ts, priv, `{"new_sni":"mirror.example.net"}`, 200)
	if contains(resp.Changed, "anytls_padding") {
		t.Errorf("changed = %v on a relay with no anytls-in", resp.Changed)
	}
}

// A failed reload puts the old scheme back with the rest of the config.
func TestRotateTLS_FailedReloadKeepsTheOldPadding(t *testing.T) {
	srv, _, priv, configPath := newTestServer(t)
	old := addAnyTLSIn(t, configPath)
	calls := 0
	srv.singboxControl = func(string) error {
		calls++
		if calls == 1 {
			return errors.New("reload refused")
		}
		return nil
	}
	ts := httptest.NewServer(srv.routes())
	defer ts.Close()
	rotateTLS(t, ts, priv, `{"new_sni":"mirror.example.net"}`, 500)
	if got := anyTLSScheme(t, configPath); !reflect.DeepEqual(got, old) {
		t.Errorf("scheme after a failed reload = %v, want the old %v", got, old)
	}
}

func TestPaddingSchemeKey(t *testing.T) {
	if paddingSchemeKey([]string{"a", "b"}) != paddingSchemeKey([]any{"a", "b"}) {
		t.Error("the written and the read-back forms differ")
	}
	if paddingSchemeKey([]any{"a", "b"}) == paddingSchemeKey([]any{"a", "c"}) {
		t.Error("two schemes compare equal")
	}
}
