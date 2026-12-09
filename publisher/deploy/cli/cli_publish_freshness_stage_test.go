package cli

// A short publish-freshness (exit 1) prints its rows with sent and
// answered (lane 2G, G2). The app reads them to decide whether a moved
// relay's old address must be kept.

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"daal/publisher/deploy/freshness"
	"daal/publisher/deploy/freshness/backends/appsscript"
)

func TestPublishFreshness_ShortPublishRowsSayHowFarTheyGot(t *testing.T) {
	cases := []struct {
		name           string
		setup          func(f interface{ SetFull(string, bool) }, id string)
		block          bool
		sent, answered bool
	}{
		{"script refuses (store full)", func(f interface{ SetFull(string, bool) }, id string) { f.SetFull(id, true) }, false, true, true},
		{"no answer on either route", nil, true, true, false},
	}
	for _, tc := range cases {
		f := withFakeGoogle(t)
		keyPath, key := gKeyFile(t)
		code, _, _ := appsscript.Script(key)
		shown, _ := f.DeployByHand(code)
		base, _ := appsscript.NormalizeExecURL(shown)
		url, err := appsscript.SlotURL(base, key, "AAAAAAAAAAA")
		if err != nil {
			t.Fatal(err)
		}
		id, _, _, _ := freshness.ValidateAppsScriptURL(url)
		if tc.setup != nil {
			tc.setup(f, id)
		}
		if tc.block {
			f.BlockFront, f.BlockPlain = true, true
		}
		pub, priv, _ := ed25519.GenerateKey(rand.Reader)
		privPath := writeTemp(t, "root.key", priv)
		pack := []byte("signed credential-less pack")
		packPath := writeTemp(t, "rp.sbp", pack)
		sum := sha256.Sum256(pack)
		rc, out, errs := runG(t, "publish-freshness",
			"--relay-pack-id", "rp-google-1",
			"--current-bundle-sha256", hex.EncodeToString(sum[:]),
			"--current-signed-url", "https://packs.example.com/rp.sbp",
			"--publisher-pub-hex", hex.EncodeToString(pub),
			"--root-priv-file", privPath,
			"--appsscript-url", url,
			"--appsscript-write-key-file", keyPath,
			"--appsscript-pack-file", packPath)
		if rc != 1 {
			t.Fatalf("%s: rc=%d, want 1; stderr %s", tc.name, rc, errs)
		}
		var res struct {
			Published []map[string]any `json:"published"`
		}
		if err := json.Unmarshal([]byte(out), &res); err != nil || len(res.Published) != 1 {
			t.Fatalf("%s: stdout %q %v", tc.name, out, err)
		}
		row := res.Published[0]
		if row["ok"] != false || row["sent"] != tc.sent || row["answered"] != tc.answered {
			t.Fatalf("%s: row %v, want sent %v answered %v", tc.name, row, tc.sent, tc.answered)
		}
		if !strings.Contains(out, `"sent"`) || !strings.Contains(out, `"answered"`) {
			t.Fatalf("%s: members missing: %s", tc.name, out)
		}
	}
}
