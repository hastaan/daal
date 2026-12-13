package fieldtestreport

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"daal/bundle-go/envelope"
	"daal/bundle-go/fieldreport"
)

// Golden vectors for the other lanes' tests (the deploy helper's
// report-open, the wizard's inbox and viewer): a full bundle, a short
// bundle, its armor, and the TEST report key that opens them. Sealing is
// randomised (age), so the sealed files are fixed artefacts written once:
//
//	DAAL_FIELDTEST_GOLDEN=write go test ./fieldtestreport/ -run TestGolden
//
// and checked on every run: they open with the key to exactly the JSON
// beside them, and the armor dearmors to the short sealed file.

const goldenDir = "testdata"

func goldenPath(name string) string { return filepath.Join(goldenDir, name) }

// goldenFull is the full sample as a `person` bundle: every section,
// diagnostics and the v2 probe included.
func goldenFull(t *testing.T) *Bundle {
	b := sampleBundle(t)
	b.Trigger = "person"
	b.Probe = sampleV2(t)
	return b
}

func TestGolden(t *testing.T) {
	if os.Getenv("DAAL_FIELDTEST_GOLDEN") == "write" {
		writeGolden(t)
	}
	keyHex, err := os.ReadFile(goldenPath("report-key.hex"))
	if err != nil {
		t.Fatalf("golden vectors missing (write them with DAAL_FIELDTEST_GOLDEN=write): %v", err)
	}
	raw, err := hex.DecodeString(strings.TrimSpace(string(keyHex)))
	if err != nil || len(raw) != 32 {
		t.Fatal("report-key.hex")
	}
	var priv [32]byte
	copy(priv[:], raw)
	pub, _ := envelope.ReportPublicKey(priv)
	addr, _ := os.ReadFile(goldenPath("report-address.txt"))
	if strings.TrimSpace(string(addr)) != fieldreport.EncodeAddress(pub) {
		t.Fatal("report-address.txt does not match the key")
	}
	for _, name := range []string{"full", "short"} {
		sealed, err := os.ReadFile(goldenPath(name + ".sealed"))
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(goldenPath(name + ".json"))
		if err != nil {
			t.Fatal(err)
		}
		_, b, err := Open(sealed, priv)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := mustJSON(t, b); !bytes.Equal(got, bytes.TrimSpace(want)) {
			t.Fatalf("%s: opened bundle differs from %s.json", name, name)
		}
		if b.Short != (name == "short") {
			t.Fatalf("%s: short=%v", name, b.Short)
		}
	}
	armor, err := os.ReadFile(goldenPath("short.armor.txt"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := Dearmor(string(armor))
	short, _ := os.ReadFile(goldenPath("short.sealed"))
	if err != nil || len(got) != 1 || !bytes.Equal(got[0], short) {
		t.Fatalf("short.armor.txt: %v", err)
	}
	// The parts of the full file join back.
	full, _ := os.ReadFile(goldenPath("full.sealed"))
	parts, err := SplitParts(full)
	if err != nil {
		t.Fatal(err)
	}
	if j, err := JoinParts(parts); err != nil || !bytes.Equal(j, full) {
		t.Fatal("full.sealed parts")
	}
}

func writeGolden(t *testing.T) {
	t.Helper()
	pub, priv, err := envelope.NewReportKey()
	if err != nil {
		t.Fatal(err)
	}
	addr := fieldreport.EncodeAddress(pub)
	if err := os.MkdirAll(goldenDir, 0o755); err != nil {
		t.Fatal(err)
	}
	put := func(name string, data []byte) {
		if err := os.WriteFile(goldenPath(name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("report-key.hex", []byte(hex.EncodeToString(priv[:])+"\n"))
	put("report-address.txt", []byte(addr+"\n"))
	for name, b := range map[string]*Bundle{"full": goldenFull(t), "short": sampleShort(t)} {
		put(name+".json", append(mustJSON(t, b), '\n'))
		sealed, err := Seal(b, addr, b.Short)
		if err != nil {
			t.Fatal(err)
		}
		put(name+".sealed", sealed)
		if b.Short {
			text, _, err := Armor(sealed)
			if err != nil {
				t.Fatal(err)
			}
			put("short.armor.txt", []byte(text+"\n"))
		}
	}
}
