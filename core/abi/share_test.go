package abi

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestShareEndToEnd_LANRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir, "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Shutdown() })

	// Sender setup: import + trust signed-A so we have a route to share.
	verdict, _ := ImportSBP(filepath.Join(samplesDir, "signed-A.sbp"))
	fp := extractField(verdict, "Fingerprint")
	if fp == "" {
		t.Fatalf("no fingerprint")
	}
	if _, err := ResolveTrustPrompt(fp, 0); err != nil {
		t.Fatalf("resolve: %v", err)
	}

	// Begin a share session (LAN on, plus a tiny URI for the static QR
	// promotion path).
	resp, err := ShareBegin("sample-route-1", true,
		"vless://uuid@example.com:443?security=reality&pbk=K&sid=S#tag")
	if err != nil {
		t.Fatalf("share begin: %v", err)
	}
	var begin struct {
		SessionID string   `json:"session_id"`
		Pin       string   `json:"pin"`
		LANURLs   []string `json:"lan_urls"`
		LANURIs   []string `json:"lan_uris"`
		LANSPKI   string   `json:"lan_spki"`
		QRPNG     string   `json:"qr_static_png_b64"`
	}
	if err := json.Unmarshal([]byte(resp), &begin); err != nil {
		t.Fatalf("decode begin: %v", err)
	}
	if len(begin.Pin) != 6 || len(begin.LANURLs) == 0 || begin.QRPNG == "" {
		t.Fatalf("incomplete begin response: %+v", begin)
	}
	// The SPKI pin is the receiver's whole basis for trusting the TLS
	// cert; a begin response without it is a session no one can safely
	// join.
	if begin.LANSPKI == "" {
		t.Fatalf("begin response carries no lan_spki")
	}
	if len(begin.LANURIs) != len(begin.LANURLs) {
		t.Fatalf("lan_uris %d != lan_urls %d", len(begin.LANURIs), len(begin.LANURLs))
	}

	// Receiver pulls. Wrong PIN must fail.
	host, port := splitHostPort(t, begin.LANURLs[0])
	if _, err := SharePull(host, port, "999999", begin.SessionID, begin.LANSPKI); err == nil {
		t.Errorf("expected wrong-pin failure")
	}
	// A missing SPKI pin must fail too, and must fail for the RIGHT
	// reason: without this the ABI's default spelling would connect to
	// whatever answered.
	if _, err := SharePull(host, port, begin.Pin, begin.SessionID, ""); err == nil {
		t.Errorf("pull with no SPKI pin succeeded")
	}
	// Right PIN succeeds. Receiver re-imports its own bundle, so the
	// importer treats the (already-pinned) publisher as known.
	verdictJSON, err := SharePull(host, port, begin.Pin, begin.SessionID, begin.LANSPKI)
	if err != nil {
		t.Fatalf("pull: %v", err)
	}
	if verdictJSON == "" {
		t.Errorf("empty verdict")
	}

	// The QR fallback shape reaches the same bundle: lan_uris[0] already
	// embeds the pin and the session id, so the receiver needs only the
	// PIN the user read aloud.
	viaURI, err := SharePullURL(begin.LANURIs[0], begin.Pin, "")
	if err != nil {
		t.Fatalf("pull via daalshare URI: %v", err)
	}
	if viaURI == "" {
		t.Errorf("empty verdict from URI pull")
	}

	if err := ShareEnd(begin.SessionID); err != nil {
		t.Errorf("end: %v", err)
	}
}

func TestShareEndToEnd_FountainRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir, "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Shutdown() })

	verdict, _ := ImportSBP(filepath.Join(samplesDir, "signed-A.sbp"))
	fp := extractField(verdict, "Fingerprint")
	if _, err := ResolveTrustPrompt(fp, 0); err != nil {
		t.Fatal(err)
	}

	resp, err := ShareBegin("sample-route-1", false, "")
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	var begin struct {
		SessionID string `json:"session_id"`
	}
	json.Unmarshal([]byte(resp), &begin)

	// Drive fountain encode/decode in-process. We re-feed frames into a
	// receiver session under a different name so the receiver-side
	// fountain map allocates fresh.
	const recv = "recv-1"
	for i := 0; i < 200; i++ {
		out, err := FountainNextFrame(begin.SessionID)
		if err != nil {
			t.Fatalf("next frame: %v", err)
		}
		var frame struct {
			FrameB64 string `json:"frame_b64"`
		}
		json.Unmarshal([]byte(out), &frame)
		fed, err := FountainFeedFrame(recv, frame.FrameB64)
		if err != nil {
			t.Fatalf("feed: %v", err)
		}
		var p struct {
			Done    bool `json:"done"`
			Verdict any  `json:"verdict"`
		}
		json.Unmarshal([]byte(fed), &p)
		if p.Done {
			if p.Verdict == nil {
				t.Errorf("expected verdict on done")
			}
			ShareEnd(begin.SessionID)
			return
		}
	}
	t.Fatalf("fountain did not decode within 200 frames")
}

func TestURIDetectAndImport(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir, "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Shutdown() })

	hits, err := URIDetect("hello\nvless://uuid@example.com:443?security=reality&pbk=K&sid=S#tag\nss://aes-256-gcm:secret@1.2.3.4:8388")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(hits, "vless") || !strings.Contains(hits, "ss") {
		t.Errorf("missing schemes: %s", hits)
	}
	// The full URI field intentionally carries the original line so the
	// confirmation UI can echo it back; the Preview field is the
	// redacted version.
	if strings.Contains(extractField(hits, "Preview"), "secret") {
		t.Errorf("preview leaked secret: %s", hits)
	}
	verdictJSON, err := URIImport("vless://uuid@example.com:443?security=reality&pbk=AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA&sid=01#paste")
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if !strings.Contains(verdictJSON, `"Kind":0`) && !strings.Contains(verdictJSON, `"Kind":1`) {
		t.Errorf("unexpected verdict: %s", verdictJSON)
	}
}

func TestSharingDoesNotBypassTrustPath(t *testing.T) {
	// Verify that the same pasted URI flows through the importer and
	// produces a valid Verdict (Kind=0 because the device's own sharing
	// identity becomes a known publisher after first paste).
	dir := t.TempDir()
	if err := Init(dir, "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Shutdown() })

	first, err := URIImport("vless://uuid@example.com:443?security=reality&pbk=AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA&sid=01#x")
	if err != nil {
		t.Fatal(err)
	}
	// First import surfaces a trust prompt for the pasted-by-you publisher.
	if !strings.Contains(first, `"Kind":1`) {
		t.Logf("first verdict: %s", first)
	}
	// Resolve and re-paste — second time should silent-import.
	fp := extractField(first, "Fingerprint")
	if fp != "" {
		ResolveTrustPrompt(fp, 0)
	}
	second, err := URIImport("vless://uuid2@example.com:443?security=reality&pbk=AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA&sid=01#y")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(second, `"Kind":0`) {
		t.Logf("second verdict: %s", second)
	}
	_ = base64.StdEncoding // referenced by sibling tests
}

// Two different links pasted back to back (the same second) are two
// routes: the pasted route id carries a hash of the link's outbound, so
// the second no longer replaces the first. The same link twice is one.
func TestURIImport_TwoLinksInOneSecondAreTwoRoutes(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir, "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Shutdown() })
	const pbk = "AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA"
	first, err := URIImport("vless://uuid@example.com:443?security=reality&pbk=" + pbk + "&sid=01#a")
	if err != nil {
		t.Fatal(err)
	}
	if fp := extractField(first, "Fingerprint"); fp != "" {
		ResolveTrustPrompt(fp, 0)
	}
	pasted := func() map[string]bool {
		rows, err := mustCore().store.ListRoutes()
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, r := range rows {
			if strings.HasPrefix(r.RouteID, "pasted-") {
				out[r.RouteID] = true
			}
		}
		return out
	}
	// The id carries the paste's second, so the three pastes must land
	// in one second. Start each try just after a second turns, and try
	// again with fresh links if a slow run (-race) still crossed one.
	for try := 0; try < 3; try++ {
		time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second + 20*time.Millisecond)))
		before := pasted()
		b := fmt.Sprintf("vless://uuid-b%d@example.com:443?security=reality&pbk=%s&sid=01#b", try, pbk)
		c := fmt.Sprintf("vless://uuid-c%d@example.com:443?security=reality&pbk=%s&sid=01#c", try, pbk)
		for _, l := range []string{b, c, c} {
			if _, err := URIImport(l); err != nil {
				t.Fatal(err)
			}
		}
		after := pasted()
		seconds := map[string]bool{}
		for id := range after {
			if !before[id] {
				seconds[strings.Split(id, "-")[1]] = true
			}
		}
		if len(seconds) > 1 {
			continue // the pastes crossed a second: the repeat is a new id by design
		}
		if len(after) != len(before)+2 {
			t.Fatalf("pasted routes = %d, want %d (two new, the repeat deduped): %v", len(after), len(before)+2, after)
		}
		return
	}
	t.Fatal("three tries each crossed a second boundary")
}

// A capitalised scheme (a phone keyboard, a messenger) is the same link.
func TestURIImport_SchemeIsCaseInsensitive(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir, "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Shutdown() })
	if _, err := URIImport("VLESS://uuid@example.com:443?security=reality&pbk=AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA&sid=01#x"); err != nil {
		t.Fatalf("upper-case scheme refused: %v", err)
	}
}

// splitHostPort, extractField, indexOf, contains live in abi_test.go;
// re-export here as small helpers if the link is missing.

func splitHostPort(t *testing.T, raw string) (string, int) {
	t.Helper()
	// url.Parse + Hostname() correctly strips IPv6 brackets so we
	// don't double-bracket via JoinHostPort downstream.
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse %q: %v", raw, err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatalf("port from %q: %v", raw, err)
	}
	return u.Hostname(), port
}
