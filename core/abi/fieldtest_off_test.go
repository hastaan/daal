//go:build nofieldtest

package abi

import (
	"encoding/json"
	"testing"
)

// A release build (nofieldtest): the exports answer "not compiled" and
// Init deletes whatever a field-test build left (specs/field-test-v1.md
// §1.5, §9).
func TestFieldTestOff_InitWipesLeftoversAndExportsSayNotCompiled(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir, "warn"); err != nil {
		t.Fatal(err)
	}
	c := mustCore()
	for _, k := range []string{"fieldtest-ring:pass", "fieldtest-out:abc", "fieldtest-state", "fieldtest-member:r1"} {
		if err := c.store.PutSecret(k, []byte(`[]`)); err != nil {
			t.Fatal(err)
		}
	}
	_ = Shutdown()
	if err := Init(dir, "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Shutdown() })
	c = mustCore()
	for _, p := range []string{"fieldtest-ring:", "fieldtest-out:", "fieldtest-state"} {
		if keys, _ := c.store.ListSecretKeys(p); len(keys) != 0 {
			t.Fatalf("left after Init: %v", keys)
		}
	}
	if body, err := FieldTestStatus(); err != nil || body != `{"compiled":false,"on":false}` {
		t.Fatalf("status: %s %v", body, err)
	}
	if n, _ := FieldTestEvent(`{"kind":"power"}`); n != 1 {
		t.Fatalf("event: %d", n)
	}
	if body, _ := FieldTestReport("person"); body != `{"refused":"off"}` {
		t.Fatalf("report: %s", body)
	}
	if fieldTestOn() || len(fieldTestMemberRoutes()) != 0 {
		t.Fatal("on in a release build")
	}
	var blob map[string]any
	body, _ := ExportDiagnostics()
	_ = json.Unmarshal([]byte(body), &blob)
	ft, _ := blob["field_test"].(map[string]any)
	if ft["compiled"] != false || ft["on"] != false {
		t.Fatalf("diagnostics: %v", ft)
	}
}
