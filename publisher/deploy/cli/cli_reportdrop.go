// The report inbox's verbs (specs/field-test-v1.md §7.5):
//
//	daal-deploy report-drop-keygen --out -|<file>
//	daal-deploy report-drop-script --drop-key-file F
//	daal-deploy report-drop-slot --drop-key-file F [--slot S]
//	daal-deploy report-drop-slot --drop-key-file F --url U --revoke S | --unrevoke S
//	daal-deploy reports-pull --url U --drop-key-file F --ping | --selftest |
//	                         --out-dir D [--max N] | --ack-ids-file I
//
// The drop key reaches this binary only as a 0600 file (64 hex) the app
// writes and deletes after the call: never argv, never a log line. No
// verb prints the key or a token except report-drop-keygen --out - (the
// key, for the app's custody), report-drop-script (the script the owner
// pastes, which must carry it) and report-drop-slot without --url (the
// slot and its token, for the tester's file).
//
// And the field-test gate file of bind-and-sign --field-test-gate-file
// (§1.3, §7.7), read here.
package cli

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"daal/bundle-go/bundle"
	"daal/publisher/deploy/reportdrop"
)

// reportDropNetwork is how reports-pull and report-drop-slot reach the
// inbox; tests point it at a fake.
var reportDropNetwork = func() reportdrop.Network { return reportdrop.Network{} }

// Exit codes of reports-pull (and report-drop-slot --revoke, which
// answers 1 for every failure).
const (
	exitDropUnreachable = 3
	exitDropNotDrop     = 4
	exitDropDrive       = 5
)

// readDropKeyFile reads the drop key (64 hex). The error never quotes
// the file.
func readDropKeyFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("cannot read the drop key file")
	}
	defer f.Close()
	buf, err := io.ReadAll(io.LimitReader(f, 257))
	defer zeroBytes(buf)
	if err != nil || len(buf) > 256 {
		return nil, errors.New("the drop key file is not 64 hex characters")
	}
	return reportdrop.ParseKeyHex(string(buf))
}

func writeJSONLine(w io.Writer, v any) int {
	if err := json.NewEncoder(w).Encode(v); err != nil {
		return 1
	}
	return 0
}

func runReportDropKeygen(_ context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("report-drop-keygen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outPath := fs.String("out", "", "\"-\": print the drop key in the JSON (drop_key_hex), for the app's custody; "+
		"else a file to write it to (64 hex, mode 0600, must not exist)")
	if rc := parseFlags(fs, args); rc >= 0 {
		return rc
	}
	if err := requireAll(stderr, map[string]string{"--out": *outPath}); err != nil {
		return 2
	}
	key, err := reportdrop.NewKey()
	if err != nil {
		fmt.Fprintf(stderr, "report-drop-keygen: %v\n", err)
		return 1
	}
	defer zeroBytes(key)
	keyHex := []byte(hex.EncodeToString(key))
	defer zeroBytes(keyHex)
	if *outPath == "-" {
		return writeJSONLine(stdout, map[string]any{"drop_key_hex": string(keyHex)})
	}
	f, err := os.OpenFile(*outPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		fmt.Fprintf(stderr, "report-drop-keygen: write key: %v\n", err)
		return 1
	}
	if _, err := f.Write(append(keyHex, '\n')); err != nil {
		_ = f.Close()
		fmt.Fprintf(stderr, "report-drop-keygen: write key: %v\n", err)
		return 1
	}
	if err := f.Close(); err != nil {
		fmt.Fprintf(stderr, "report-drop-keygen: write key: %v\n", err)
		return 1
	}
	return writeJSONLine(stdout, map[string]any{"key_path": *outPath})
}

func runReportDropScript(_ context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("report-drop-script", flag.ContinueOnError)
	fs.SetOutput(stderr)
	keyFile := fs.String("drop-key-file", "", "the drop key (64 hex, a 0600 file)")
	if rc := parseFlags(fs, args); rc >= 0 {
		return rc
	}
	if err := requireAll(stderr, map[string]string{"--drop-key-file": *keyFile}); err != nil {
		return 2
	}
	key, err := readDropKeyFile(*keyFile)
	if err != nil {
		fmt.Fprintf(stderr, "report-drop-script: %v\n", err)
		return 2
	}
	defer zeroBytes(key)
	code, manifest, err := reportdrop.Script(key)
	if err != nil {
		fmt.Fprintf(stderr, "report-drop-script: %v\n", err)
		return 1
	}
	// The script is what the owner pastes: it carries the key.
	return writeJSONLine(stdout, map[string]any{"script": code, "manifest": manifest})
}

func runReportDropSlot(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("report-drop-slot", flag.ContinueOnError)
	fs.SetOutput(stderr)
	keyFile := fs.String("drop-key-file", "", "the drop key (64 hex, a 0600 file)")
	slotFlag := fs.String("slot", "", "an existing slot (11 base64url); a new random one when empty")
	urlFlag := fs.String("url", "", "the inbox address (https://script.google.com/macros/s/<id>/exec), with --revoke/--unrevoke")
	revoke := fs.String("revoke", "", "put this slot on the inbox's revoked list")
	unrevoke := fs.String("unrevoke", "", "take this slot off the inbox's revoked list (a mistaken revoke only)")
	if rc := parseFlags(fs, args); rc >= 0 {
		return rc
	}
	if err := requireAll(stderr, map[string]string{"--drop-key-file": *keyFile}); err != nil {
		return 2
	}
	if *revoke != "" && *unrevoke != "" || (*revoke != "" || *unrevoke != "") && *slotFlag != "" {
		fmt.Fprintln(stderr, "report-drop-slot: --slot, --revoke and --unrevoke go one at a time")
		return 2
	}
	key, err := readDropKeyFile(*keyFile)
	if err != nil {
		fmt.Fprintf(stderr, "report-drop-slot: %v\n", err)
		return 2
	}
	defer zeroBytes(key)

	if *revoke != "" || *unrevoke != "" {
		slot, op := *revoke, "revoke"
		if slot == "" {
			slot, op = *unrevoke, "unrevoke"
		}
		if !reportdrop.SlotOK(slot) {
			fmt.Fprintln(stderr, "report-drop-slot: a slot is 11 base64url characters")
			return 2
		}
		c, err := reportdrop.NewClient(*urlFlag, key, reportDropNetwork())
		if err != nil {
			fmt.Fprintf(stderr, "report-drop-slot: %v\n", err)
			return 2
		}
		defer c.Close()
		if op == "revoke" {
			err = c.Revoke(ctx, slot)
		} else {
			err = c.Unrevoke(ctx, slot)
		}
		if err != nil {
			fmt.Fprintf(stderr, "report-drop-slot: %v\n", err)
			writeJSONLine(stdout, map[string]any{"error": reportdrop.WordOf(err)})
			return 1
		}
		return writeJSONLine(stdout, map[string]any{"ok": true})
	}
	if *urlFlag != "" {
		fmt.Fprintln(stderr, "report-drop-slot: --url goes with --revoke or --unrevoke")
		return 2
	}
	slot := *slotFlag
	if slot == "" {
		if slot, err = reportdrop.NewSlot(); err != nil {
			fmt.Fprintf(stderr, "report-drop-slot: %v\n", err)
			return 1
		}
	}
	if !reportdrop.SlotOK(slot) || slot == reportdrop.ReservedSlot {
		fmt.Fprintln(stderr, "report-drop-slot: a slot is 11 base64url characters, never the reserved self-test slot")
		return 2
	}
	return writeJSONLine(stdout, map[string]any{"slot": slot, "tok": reportdrop.Token(key, slot)})
}

// pulledPart is one entry of reports-pull --out-dir's answer.
type pulledPart struct {
	ID   string `json:"id"`
	Slot string `json:"slot"`
	RID  string `json:"rid"`
	I    int    `json:"i"`
	N    int    `json:"n"`
	Size int    `json:"size"`
}

// dropFailure prints the failure and returns its exit code.
func dropFailure(stdout, stderr io.Writer, verb string, err error) int {
	fmt.Fprintf(stderr, "%s: %v\n", verb, err)
	switch reportdrop.KindOf(err) {
	case reportdrop.KindUnreachable:
		writeJSONLine(stdout, map[string]any{"error": "unreachable"})
		return exitDropUnreachable
	case reportdrop.KindNotDrop:
		writeJSONLine(stdout, map[string]any{"error": "not_drop"})
		return exitDropNotDrop
	case reportdrop.SelftestDrive:
		writeJSONLine(stdout, map[string]any{"error": "drive"})
		return exitDropDrive
	}
	writeJSONLine(stdout, map[string]any{"error": reportdrop.WordOf(err)})
	return 1
}

func runReportsPull(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("reports-pull", flag.ContinueOnError)
	fs.SetOutput(stderr)
	urlFlag := fs.String("url", "", "the inbox address (https://script.google.com/macros/s/<id>/exec)")
	keyFile := fs.String("drop-key-file", "", "the drop key (64 hex, a 0600 file)")
	ping := fs.Bool("ping", false, "check that the address is this inbox (exit 3 unreachable, 4 not the inbox)")
	selftest := fs.Bool("selftest", false, "write, read back and delete one test part (exit 5 when Drive does not keep it)")
	outDir := fs.String("out-dir", "", "fetch every stored part into this directory as <file id>.part (0600)")
	maxParts := fs.Int("max", 200, "with --out-dir: at most this many parts (1–2000)")
	ackFile := fs.String("ack-ids-file", "", "a JSON list of file ids to delete from the inbox")
	skipFile := fs.String("skip-ids-file", "", "with --out-dir: a JSON list of file ids already held (not fetched, not counted)")
	if rc := parseFlags(fs, args); rc >= 0 {
		return rc
	}
	if err := requireAll(stderr, map[string]string{"--url": *urlFlag, "--drop-key-file": *keyFile}); err != nil {
		return 2
	}
	modes := 0
	for _, on := range []bool{*ping, *selftest, *outDir != "", *ackFile != ""} {
		if on {
			modes++
		}
	}
	if modes != 1 {
		fmt.Fprintln(stderr, "reports-pull: give exactly one of --ping, --selftest, --out-dir, --ack-ids-file")
		return 2
	}
	if *maxParts < 1 || *maxParts > 2000 {
		fmt.Fprintln(stderr, "reports-pull: --max is 1–2000")
		return 2
	}
	if *skipFile != "" && *outDir == "" {
		fmt.Fprintln(stderr, "reports-pull: --skip-ids-file goes with --out-dir")
		return 2
	}
	skip := map[string]bool{}
	if *skipFile != "" {
		raw, err := os.ReadFile(*skipFile)
		if err != nil {
			fmt.Fprintf(stderr, "reports-pull: read --skip-ids-file: %v\n", err)
			return 2
		}
		var ids []string
		if err := json.Unmarshal(raw, &ids); err != nil || len(ids) > maxSkipIDs {
			fmt.Fprintln(stderr, "reports-pull: --skip-ids-file is not a JSON list of at most 20000 file ids")
			return 2
		}
		for _, id := range ids {
			if !reportdrop.IDRe.MatchString(id) {
				fmt.Fprintln(stderr, "reports-pull: --skip-ids-file holds something that is not a file id")
				return 2
			}
			skip[id] = true
		}
	}
	var ackIDs []string
	if *ackFile != "" {
		raw, err := os.ReadFile(*ackFile)
		if err != nil {
			fmt.Fprintf(stderr, "reports-pull: read --ack-ids-file: %v\n", err)
			return 2
		}
		if err := json.Unmarshal(raw, &ackIDs); err != nil {
			fmt.Fprintln(stderr, "reports-pull: --ack-ids-file is not a JSON list of strings")
			return 2
		}
		for _, id := range ackIDs {
			if !reportdrop.IDRe.MatchString(id) {
				fmt.Fprintln(stderr, "reports-pull: --ack-ids-file holds something that is not a file id")
				return 2
			}
		}
	}
	key, err := readDropKeyFile(*keyFile)
	if err != nil {
		fmt.Fprintf(stderr, "reports-pull: %v\n", err)
		return 2
	}
	defer zeroBytes(key)
	c, err := reportdrop.NewClient(*urlFlag, key, reportDropNetwork())
	if err != nil {
		fmt.Fprintf(stderr, "reports-pull: %v\n", err)
		return 2
	}
	defer c.Close()

	switch {
	case *ping:
		if err := c.Ping(ctx); err != nil {
			return dropFailure(stdout, stderr, "reports-pull", err)
		}
		return writeJSONLine(stdout, map[string]any{"ok": true})
	case *selftest:
		if err := c.Selftest(ctx); err != nil {
			return dropFailure(stdout, stderr, "reports-pull", err)
		}
		return writeJSONLine(stdout, map[string]any{"ok": true})
	case *ackFile != "":
		n, err := c.Delete(ctx, ackIDs)
		if err != nil {
			return dropFailure(stdout, stderr, "reports-pull", err)
		}
		return writeJSONLine(stdout, map[string]any{"deleted": n})
	}

	if err := os.MkdirAll(*outDir, 0o700); err != nil {
		fmt.Fprintf(stderr, "reports-pull: --out-dir: %v\n", err)
		return 1
	}
	parts := []pulledPart{}
	more := false
	// A call that fails after some parts are here hands those over and
	// says there is more: a big inbox on a weak line comes in over several
	// calls, instead of starting from nothing each time.
	failed := func(err error) int {
		if len(parts) == 0 {
			return dropFailure(stdout, stderr, "reports-pull", err)
		}
		fmt.Fprintf(stderr, "reports-pull: stopped after %d parts: %v\n", len(parts), err)
		return writeJSONLine(stdout, map[string]any{"parts": parts, "more": true})
	}
	after := ""
	for pages := 0; ; pages++ {
		if pages >= maxPullPages {
			// Every page was parts already held: the rest next time.
			more = true
			break
		}
		page := min(reportdrop.ListMax, *maxParts-len(parts))
		files, next, err := c.List(ctx, after, page)
		if err != nil {
			return failed(err)
		}
		for _, f := range files {
			pn, ok := reportdrop.ParseName(f.Name)
			if !ok || !reportdrop.IDRe.MatchString(f.ID) || pn.Slot == reportdrop.ReservedSlot {
				// Not a part a phone made (or a selftest's leftover):
				// left for the inbox's 30-day sweep.
				continue
			}
			if skip[f.ID] {
				// Already on the Publisher's phone (a report still
				// waiting for its other parts): not fetched again, not
				// counted against --max.
				continue
			}
			data, err := c.Fetch(ctx, f.ID)
			if err != nil {
				if reportdrop.WordOf(err) == reportdrop.AnsNotFound {
					continue // deleted between list and fetch
				}
				return failed(err)
			}
			if err := writePart(filepath.Join(*outDir, f.ID+".part"), data); err != nil {
				fmt.Fprintf(stderr, "reports-pull: write part: %v\n", err)
				return 1
			}
			parts = append(parts, pulledPart{ID: f.ID, Slot: pn.Slot, RID: pn.RID, I: pn.I, N: pn.N, Size: len(data)})
		}
		if next == "" {
			break
		}
		if len(parts) >= *maxParts {
			more = true
			break
		}
		after = next
	}
	return writeJSONLine(stdout, map[string]any{"parts": parts, "more": more})
}

// maxSkipIDs bounds --skip-ids-file; maxPullPages bounds the list pages
// one --out-dir call walks (each is one script run under its lock).
const (
	maxSkipIDs   = 20000
	maxPullPages = 20
)

func writePart(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// ---- bind-and-sign --field-test-gate-file ------------------------

// readFieldTestGateFile reads {"until","report_to","drop_ref","slots":[…]}
// (a "v":1 member is allowed): exactly those members, no duplicate, the
// slots in any order (the binder sorts them). Shape rules are the
// binder's (relaypack.CheckFieldTestGate). Errors name no value.
func readFieldTestGateFile(path string) (*bundle.FieldTestGate, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("cannot read the gate file")
	}
	if len(raw) > 4096 {
		return nil, errors.New("the gate file is too long")
	}
	top, err := strictJSONObject(raw)
	if err != nil {
		return nil, errors.New("the gate file is not one JSON object without duplicate members")
	}
	want := map[string]bool{"until": true, "report_to": true, "drop_ref": true, "slots": true}
	for k := range top {
		if k == "v" {
			if strings.TrimSpace(string(top[k])) != "1" {
				return nil, errors.New("the gate file's v is not 1")
			}
			continue
		}
		if !want[k] {
			return nil, fmt.Errorf("the gate file has an unknown member %q", k)
		}
	}
	g := &bundle.FieldTestGate{}
	for k, dst := range map[string]*string{"until": &g.Until, "report_to": &g.ReportTo, "drop_ref": &g.DropRef} {
		r, ok := top[k]
		t := bytes.TrimSpace(r)
		if !ok || len(t) == 0 || t[0] != '"' || json.Unmarshal(t, dst) != nil {
			return nil, fmt.Errorf("the gate file's %s is missing or not a string", k)
		}
	}
	sl := bytes.TrimSpace(top["slots"])
	if len(sl) == 0 || sl[0] != '[' || json.Unmarshal(sl, &g.Slots) != nil {
		return nil, errors.New("the gate file's slots is missing or not a list of strings")
	}
	return g, nil
}

// strictJSONObject decodes one JSON object with no duplicate top-level
// member and nothing after it.
func strictJSONObject(raw []byte) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		return nil, errors.New("not an object")
	}
	out := map[string]json.RawMessage{}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		k, ok := kt.(string)
		if !ok {
			return nil, errors.New("key")
		}
		if _, dup := out[k]; dup {
			return nil, errors.New("duplicate member")
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return nil, errors.New("not an object")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("trailing data")
	}
	return out, nil
}
