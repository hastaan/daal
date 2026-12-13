//go:build singbox && cgo && linux

package main

import (
	"bufio"
	"io"
	"strings"
	"time"

	"daal/core/abi"
)

// fieldtest.go is the test phone's host half of test mode
// (specs/field-test-v1.md §11): the three calls the Android shell makes,
// and nothing the engine does by itself. The engine decides whether test
// mode is on (the tester member in the person's file and the signed gate
// on the route), records, seals, queues and uploads; the host only
// reports facts and presses the person's button.
//
//	ft-status          engine_fieldtest_status, with the diagnostics'
//	                   field_test block and the automatic connect's state
//	                   beside it (what the Settings marker and a page
//	                   read)
//	ft-report          the person's "Copy a report" button:
//	                   engine_fieldtest_report("person"). The answer is
//	                   passed through whole: armor is sealed text, opened
//	                   only with the publisher's report key
//	ft-event <json>    one host event (§11.3): engine_fieldtest_event
//	ft-mode <mode>     the person's mode setting (engine_set_mode:
//	                   normal | lifeline | lifeline-strict | bulk), for
//	                   the guard that nothing automatic leaves in
//	                   lifeline-strict
//
// On Android these come from other threads than the VPN service's
// connect (the network callback, the activity, the process start), so
// here they are answered on their own goroutine while `auto` and the
// other commands go on through autoLoop: ftFilter takes the ft-* lines
// out of stdin and hands every other line on unchanged.

// ftFilter returns a scanner over every stdin line that is not an ft-*
// command; those it answers itself, in order, as they arrive.
func ftFilter(in *bufio.Scanner) *bufio.Scanner {
	pr, pw := io.Pipe()
	go func() {
		for in.Scan() {
			line := in.Text()
			f := strings.Fields(line)
			if len(f) > 0 && strings.HasPrefix(f[0], "ft-") {
				ftCmd(f[0], strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), f[0])))
				continue
			}
			if _, err := io.WriteString(pw, line+"\n"); err != nil {
				return
			}
		}
		_ = pw.Close()
	}()
	sc := bufio.NewScanner(pr)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	return sc
}

func ftCmd(cmd, arg string) {
	t0 := time.Now()
	switch cmd {
	case "ft-status":
		st, err := abi.FieldTestStatus()
		d, _ := abi.ExportDiagnostics()
		diag, _ := rawJSON(d).(map[string]any)
		ev := map[string]any{"status": rawJSON(st), "error": errString(err)}
		if diag != nil {
			ev["field_test"], ev["auto"], ev["relay_recovery"] = diag["field_test"], diag["auto"], diag["relay_recovery"]
			ev["route_check"], ev["active_route"], ev["route_running"] = diag["route_check"], diag["active_route"], diag["route_running"]
		}
		emit("ft-status", ev)
	case "ft-report":
		out, err := abi.FieldTestReport("person")
		emit("ft-report", map[string]any{"answer": rawJSON(out), "error": errString(err), "ms": time.Since(t0).Milliseconds()})
	case "ft-event":
		rc, err := abi.FieldTestEvent(arg)
		emit("ft-event", map[string]any{"rc": rc, "error": errString(err)})
	case "ft-mode":
		err := abi.SetMode(arg)
		emit("ft-mode", map[string]any{"mode": arg, "error": errString(err)})
	default:
		emit("ft-error", map[string]any{"error": "unknown command " + cmd})
	}
}
