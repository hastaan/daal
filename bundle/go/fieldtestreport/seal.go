package fieldtestreport

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"

	"daal/bundle-go/envelope"
	"daal/bundle-go/fieldreport"
)

// FrameMagic starts a bundle's plaintext (a v2 report's starts with '{').
var FrameMagic = []byte{0x00, 'D', 'F', 'T'}

var (
	// ErrTooLarge: the bundle does not fit its caps even after every cut.
	ErrTooLarge = errors.New("fieldtestreport: bundle too large")
	// ErrFrame: the opened plaintext is neither a v2 report nor a
	// well-formed bundle frame.
	ErrFrame = errors.New("fieldtestreport: not a report frame")
)

// frame is 0x00 'D' 'F' 'T' ‖ be32(L) ‖ gzip(JSON) (L bytes) ‖ zero
// padding to the next multiple of pad.
func frame(js []byte, pad int) ([]byte, error) {
	var gz bytes.Buffer
	w, err := gzip.NewWriterLevel(&gz, gzip.DefaultCompression)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(js); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	n := len(FrameMagic) + 4 + gz.Len()
	total := (n + pad - 1) / pad * pad
	out := make([]byte, total)
	copy(out, FrameMagic)
	binary.BigEndian.PutUint32(out[4:8], uint32(gz.Len()))
	copy(out[8:], gz.Bytes())
	return out, nil
}

// unframe checks a frame and returns its JSON (gunzip bounded at MaxPlain).
func unframe(plain []byte) ([]byte, error) {
	if len(plain) < 8 || !bytes.Equal(plain[:4], FrameMagic) || len(plain)%PadShort != 0 {
		return nil, ErrFrame
	}
	l := int(binary.BigEndian.Uint32(plain[4:8]))
	if l <= 0 || l > len(plain)-8 {
		return nil, ErrFrame
	}
	for _, c := range plain[8+l:] {
		if c != 0 {
			return nil, fmt.Errorf("%w: padding is not zero", ErrFrame)
		}
	}
	src := bytes.NewReader(plain[8 : 8+l])
	zr, err := gzip.NewReader(src)
	if err != nil {
		return nil, ErrFrame
	}
	zr.Multistream(false)
	js, err := io.ReadAll(io.LimitReader(zr, MaxPlain+1))
	if err != nil {
		return nil, ErrFrame
	}
	if len(js) > MaxPlain {
		return nil, fmt.Errorf("%w: plaintext over the cap", ErrTooLarge)
	}
	if src.Len() != 0 {
		return nil, fmt.Errorf("%w: data after the gzip stream", ErrFrame)
	}
	return js, nil
}

// caps for a full or a short bundle.
func caps(short bool) (maxPlain, pad, maxSealed int) {
	if short {
		return MaxPlainShort, PadShort, MaxShortSealed
	}
	return MaxPlain, PadFull, MaxSealed
}

// Seal validates b (schema and shapes; the caller has already run
// Validate or Sanitize with the deny set), frames it (gzip, zero padding
// to 4 KiB, or 1 KiB when short) and encrypts it to reportTo (a daal1…
// address, the field-test report key) with envelope.EncryptReport.
// ErrTooLarge when the JSON or the sealed file is over its cap (SealFit
// applies the cuts first).
func Seal(b *Bundle, reportTo string, short bool) ([]byte, error) {
	pub, err := fieldreport.DecodeAddress(reportTo)
	if err != nil {
		return nil, err
	}
	if err := b.Validate(nil); err != nil {
		return nil, err
	}
	return seal(b, pub, short)
}

// seal is Seal without the validation (SealFit validates once, and its
// cuts only remove entries).
func seal(b *Bundle, pub [32]byte, short bool) ([]byte, error) {
	if b.Short != short {
		return nil, schemaErr("short")
	}
	b.normalize()
	js, err := json.Marshal(b)
	if err != nil {
		return nil, schemaErr("(marshal)")
	}
	maxPlain, pad, maxSealed := caps(short)
	if len(js) > maxPlain {
		return nil, ErrTooLarge
	}
	fr, err := frame(js, pad)
	if err != nil {
		return nil, err
	}
	sealed, err := envelope.EncryptReport(fr, pub)
	if err != nil {
		return nil, err
	}
	if len(sealed) > maxSealed {
		return nil, ErrTooLarge
	}
	return sealed, nil
}

// SealFit is Seal after the truncation of §3.4: when the JSON or the
// sealed file is over its cap it cuts, in order, until it fits: the
// oldest log lines (as few as needed); passes beyond the newest 50;
// networks beyond 50; life beyond 100; diagnostics; probe.test.log;
// probe.test.curve. Each cut is counted in b.Cut (b is changed in
// place). Still too large after every cut: ErrTooLarge, and the caller
// records a bundle_refused life entry. Arrays are assumed oldest first.
func SealFit(b *Bundle, reportTo string, short bool) ([]byte, error) {
	pub, err := fieldreport.DecodeAddress(reportTo)
	if err != nil {
		return nil, err
	}
	if err := b.Validate(nil); err != nil {
		return nil, err
	}
	try := func() ([]byte, error) { return seal(b, pub, short) }
	sealed, err := try()
	if !errors.Is(err, ErrTooLarge) {
		return sealed, err
	}
	// 1. The oldest log lines: keep the largest newest tail that fits.
	if n := len(b.Log); n > 0 {
		all, base := b.Log, b.Cut.Log
		keep := func(k int) {
			b.Log = append([]LogLine(nil), all[n-k:]...)
			b.Cut.Log = base + n - k
		}
		keep(0)
		s0, err := try()
		switch {
		case err == nil:
			lo, hi, best := 0, n-1, s0 // keep(lo) fits; keep(hi+1) does not
			for lo < hi {
				mid := (lo + hi + 1) / 2
				keep(mid)
				s, err := try()
				switch {
				case err == nil:
					lo, best = mid, s
				case errors.Is(err, ErrTooLarge):
					hi = mid - 1
				default:
					return nil, err
				}
			}
			keep(lo)
			return best, nil
		case !errors.Is(err, ErrTooLarge):
			return nil, err
		}
	}
	steps := []func() bool{
		func() bool { return cutTail(&b.Passes, 50, &b.Cut.Passes) },
		func() bool { return cutTail(&b.Networks, 50, &b.Cut.Networks) },
		func() bool { return cutTail(&b.Life, 100, &b.Cut.Life) },
		func() bool {
			d := bytes.TrimSpace(b.Diagnostics)
			if len(d) == 0 || bytes.Equal(d, []byte("null")) {
				return false
			}
			b.Diagnostics = json.RawMessage("null")
			b.Cut.Diagnostics = true
			return true
		},
		func() bool { return cutProbeTest(b, "log", &b.Cut.ProbeLog) },
		func() bool { return cutProbeTest(b, "curve", &b.Cut.Curve) },
	}
	for _, step := range steps {
		if !step() {
			continue
		}
		sealed, err := try()
		if !errors.Is(err, ErrTooLarge) {
			return sealed, err
		}
	}
	return nil, ErrTooLarge
}

// cutTail keeps the newest keep entries of *xs, counting what it cut.
func cutTail[T any](xs *[]T, keep int, count *int) bool {
	if len(*xs) <= keep {
		return false
	}
	*count += len(*xs) - keep
	*xs = append([]T(nil), (*xs)[len(*xs)-keep:]...)
	return true
}

// cutProbeTest empties probe.test.<member> (log → [], curve → null)
// through the generic tree, so this package does not depend on the test
// block's Go type.
func cutProbeTest(b *Bundle, member string, flag *bool) bool {
	if b.Probe == nil {
		return false
	}
	raw, err := json.Marshal(b.Probe)
	if err != nil {
		return false
	}
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil {
		return false
	}
	tb, ok := top["test"]
	if !ok || bytes.Equal(bytes.TrimSpace(tb), []byte("null")) {
		return false
	}
	var test map[string]json.RawMessage
	if json.Unmarshal(tb, &test) != nil {
		return false
	}
	cur := bytes.TrimSpace(test[member])
	empty := json.RawMessage("null")
	if member == "log" {
		empty = json.RawMessage("[]")
	}
	if len(cur) == 0 || bytes.Equal(cur, []byte("null")) || bytes.Equal(cur, []byte("[]")) {
		return false
	}
	test[member] = empty
	if top["test"], err = json.Marshal(test); err != nil {
		return false
	}
	again, err := json.Marshal(top)
	if err != nil {
		return false
	}
	var r fieldreport.Report
	if json.Unmarshal(again, &r) != nil {
		return false
	}
	b.Probe = &r
	*flag = true
	return true
}

// Open decrypts a sealed file with a report key and returns what it
// holds: a v2 network-test report (plaintext starts with '{'; at most
// envelope.MaxReportBytes, as today) OR a field-test bundle (the 0x00DFT
// frame; at most MaxSealed sealed, MaxPlain after gunzip, padding all
// zero), strictly parsed and validated with an empty deny set. Exactly
// one of v2 and b is non-nil on success. The caller still treats either
// as untrusted: age does not say who made it.
func Open(sealed []byte, priv [32]byte) (v2 *fieldreport.Report, b *Bundle, err error) {
	plain, err := envelope.DecryptReport(sealed, priv)
	if err != nil {
		return nil, nil, err
	}
	if len(plain) > 0 && plain[0] == '{' {
		r, err := fieldreport.Parse(plain)
		if err != nil {
			return nil, nil, err
		}
		return r, nil, nil
	}
	if len(sealed) > MaxSealed {
		return nil, nil, ErrTooLarge
	}
	js, err := unframe(plain)
	if err != nil {
		return nil, nil, err
	}
	b, err = Parse(js)
	if err != nil {
		return nil, nil, err
	}
	return nil, b, nil
}

// ---- upload parts (§4.4) ----------------------------------------------

// SplitParts cuts a sealed file into parts of PartMax bytes (the last one
// shorter), at most MaxParts.
func SplitParts(sealed []byte) ([][]byte, error) {
	if len(sealed) == 0 {
		return nil, ErrFrame
	}
	if len(sealed) > MaxSealed || (len(sealed)+PartMax-1)/PartMax > MaxParts {
		return nil, ErrTooLarge
	}
	var out [][]byte
	for i := 0; i < len(sealed); i += PartMax {
		j := i + PartMax
		if j > len(sealed) {
			j = len(sealed)
		}
		out = append(out, append([]byte(nil), sealed[i:j]...))
	}
	return out, nil
}

// JoinParts joins parts given in index order (1..n). Every part but the
// last must be exactly PartMax bytes, none empty, at most MaxParts, and
// the result must start with the sealed-report magic.
func JoinParts(parts [][]byte) ([]byte, error) {
	if len(parts) == 0 || len(parts) > MaxParts {
		return nil, fmt.Errorf("%w: part count", ErrFrame)
	}
	var out []byte
	for i, p := range parts {
		if len(p) == 0 || len(p) > PartMax || (i < len(parts)-1 && len(p) != PartMax) {
			return nil, fmt.Errorf("%w: part size", ErrFrame)
		}
		out = append(out, p...)
	}
	if !envelope.SniffReportMagic(out) {
		return nil, fmt.Errorf("%w: not a sealed report", ErrFrame)
	}
	return out, nil
}

// IndexedPart is one received part (I in 1..N).
type IndexedPart struct {
	I, N int
	Data []byte
}

// JoinIndexed orders received parts of one report by index and joins
// them: duplicates of an index are allowed when identical; every index
// 1..N must be present with one N.
func JoinIndexed(parts []IndexedPart) ([]byte, error) {
	if len(parts) == 0 {
		return nil, fmt.Errorf("%w: no parts", ErrFrame)
	}
	n := parts[0].N
	byI := map[int][]byte{}
	for _, p := range parts {
		if p.N != n || p.I < 1 || p.I > n || n > MaxParts {
			return nil, fmt.Errorf("%w: part index", ErrFrame)
		}
		if prev, ok := byI[p.I]; ok && !bytes.Equal(prev, p.Data) {
			return nil, fmt.Errorf("%w: conflicting part", ErrFrame)
		}
		byI[p.I] = p.Data
	}
	idx := make([]int, 0, len(byI))
	for i := range byI {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	if len(idx) != n {
		return nil, fmt.Errorf("%w: missing part", ErrFrame)
	}
	ordered := make([][]byte, n)
	for i := 1; i <= n; i++ {
		ordered[i-1] = byI[i]
	}
	return JoinParts(ordered)
}
