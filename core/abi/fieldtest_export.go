//go:build cshared

package abi

import "C"

import "unsafe"

// Test mode (specs/field-test-v1.md §11.1). These three exports exist in
// BOTH builds (append-only ABI): a release build (nofieldtest) answers
// {"compiled":false,"on":false}, ignores events and refuses reports.

// engine_fieldtest_status writes the test-mode status.
//
//	int engine_fieldtest_status(void* out, int out_len);
//
//	{"compiled","on","until","queued","sent","last_sent","last_try","build"}
//	(a release build: {"compiled":false,"on":false}). -1: not initialised.
//
//export engine_fieldtest_status
func engine_fieldtest_status(out unsafe.Pointer, outLen C.int) (rc C.int) {
	defer exportGuard("engine_fieldtest_status", &rc)
	body, err := FieldTestStatus()
	if err != nil {
		return exportFail("engine_fieldtest_status", err)
	}
	return copyOut(body, out, outLen)
}

// engine_fieldtest_event records one host event (≤ 4 KiB of JSON). It
// parses, hands over and returns; it never waits on the store or the
// network.
//
//	int engine_fieldtest_event(const char* json);
//
//	0 recorded; 1 ignored (test mode off, or not compiled); -1 malformed,
//	unknown kind, or not initialised.
//
//export engine_fieldtest_event
func engine_fieldtest_event(js *C.char) (rc C.int) {
	defer exportGuard("engine_fieldtest_event", &rc)
	if js == nil {
		return exportFailCode("engine_fieldtest_event", -1, "no event")
	}
	n, err := FieldTestEvent(C.GoStringN(js, C.int(cStrLenMax(js, 4<<10+1))))
	if err != nil {
		return exportFail("engine_fieldtest_event", err)
	}
	return C.int(n)
}

// engine_fieldtest_report builds the person's report: a full bundle
// queued for the inbox and the armored short one. trigger must be
// "person". It has side effects, so it never truncates: when the body
// does not fit (or out is null) it returns -2 and writes nothing; the
// armor stays cached and a call within 2 minutes returns the same armor
// without queuing again. Hosts pass 65536 bytes.
//
//	int engine_fieldtest_report(const char* trigger, void* out, int out_len);
//
//	{"queued","armor","chunks"} or {"refused":"off|busy|too_large|error"}.
//	-1: not initialised or another trigger; -2: the buffer is too small.
//
//export engine_fieldtest_report
func engine_fieldtest_report(trigger *C.char, out unsafe.Pointer, outLen C.int) (rc C.int) {
	defer exportGuard("engine_fieldtest_report", &rc)
	t := ""
	if trigger != nil {
		t = C.GoStringN(trigger, C.int(cStrLenMax(trigger, 16)))
	}
	body, err := FieldTestReport(t)
	if err != nil {
		return exportFail("engine_fieldtest_report", err)
	}
	if out == nil || outLen <= 0 || len(body) >= int(outLen) {
		return exportFailCode("engine_fieldtest_report", -2, "output buffer too small")
	}
	dst := unsafe.Slice((*byte)(out), int(outLen))
	copy(dst, body)
	dst[len(body)] = 0
	return C.int(len(body))
}

// cStrLenMax is strlen bounded by max (so an unterminated or huge input
// is read no further than max bytes).
func cStrLenMax(p *C.char, max int) int {
	b := unsafe.Slice((*byte)(unsafe.Pointer(p)), max)
	for i := 0; i < max; i++ {
		if b[i] == 0 {
			return i
		}
	}
	return max
}
