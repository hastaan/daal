package fieldtestreport

// Armored text (specs/field-test-v1.md §8): a sealed short bundle as
// plain text a tester can paste into a messenger when the inbox cannot be
// reached. Neutral on purpose: no prefix word, no app name, no constant
// pattern. Every byte after the 4 random rid bytes is masked with a
// keystream drawn from the rid, so neither the sealed file's DSBR magic,
// age's ASCII header nor the chunk header shows as a fixed pattern.
//
// Binary chunk:
//
//	rid (4 random bytes)
//	‖ (hdr ‖ i ‖ n) XOR SHA-256("daal-armor-v1-h" ‖ rid)[0:3]
//	    hdr: high nibble = version 1, low nibble 0; 1 ≤ i ≤ n ≤ 4
//	‖ payload: the next ≤ 2,176 bytes of the masked stream
//	‖ crc32c (4, Castagnoli, big-endian, over every preceding byte)
//
// The stream is the sealed file WITHOUT its 6-byte DSBR magic, XOR
// keystream SHA-256("daal-armor-v1" ‖ rid ‖ be32(j)), j = 0, 1, … (32
// bytes per block, counted over the whole stream). Text: RFC 4648 base32,
// lowercase, no padding, lines of 64 characters; one chunk is at most
// 3,500 characters plus line breaks; chunks are separated by one blank
// line.

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"strings"

	"daal/bundle-go/envelope"
)

const (
	armorVersion   = 1
	armorLineChars = 64
	armorHeadLen   = 4 + 3 // rid ‖ masked header
	armorMinChunk  = armorHeadLen + 4
)

var (
	armorEnc  = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)
	castagnol = crc32.MakeTable(crc32.Castagnoli)

	// ErrNoArmor: the text holds no complete armored report.
	ErrNoArmor = errors.New("fieldtestreport: no complete armored report in the text")
	// ErrArmorIncomplete: chunks were found but a report misses one.
	ErrArmorIncomplete = errors.New("fieldtestreport: an armored report is missing a chunk")
)

// armorStream XORs data with the rid's keystream in place.
func armorStream(rid []byte, data []byte) {
	var blk [4 + 13 + 4]byte
	copy(blk[:], "daal-armor-v1")
	copy(blk[13:], rid)
	for j := 0; j*32 < len(data); j++ {
		binary.BigEndian.PutUint32(blk[17:], uint32(j))
		ks := sha256.Sum256(blk[:])
		for k := 0; k < 32 && j*32+k < len(data); k++ {
			data[j*32+k] ^= ks[k]
		}
	}
}

// armorHeadMask is the 3-byte mask of (hdr ‖ i ‖ n).
func armorHeadMask(rid []byte) [3]byte {
	h := sha256.Sum256(append([]byte("daal-armor-v1-h"), rid...))
	return [3]byte{h[0], h[1], h[2]}
}

// Armor turns a sealed file (≤ MaxShortSealed bytes) into armored text:
// the text and its number of chunks (≤ MaxArmorChunks). ErrTooLarge when
// it needs more chunks (the caller rebuilds the short bundle with only
// the last pass, then gives up with `too_large`).
func Armor(sealed []byte) (string, int, error) {
	if !envelope.SniffReportMagic(sealed) {
		return "", 0, ErrFrame
	}
	stream := append([]byte(nil), sealed[len(envelope.ReportMagic):]...)
	n := (len(stream) + ArmorPayloadMax - 1) / ArmorPayloadMax
	if n == 0 {
		return "", 0, ErrFrame
	}
	if n > MaxArmorChunks {
		return "", 0, ErrTooLarge
	}
	rid := make([]byte, 4)
	if _, err := rand.Read(rid); err != nil {
		return "", 0, err
	}
	armorStream(rid, stream)
	mask := armorHeadMask(rid)
	var paras []string
	for i := 0; i < n; i++ {
		lo, hi := i*ArmorPayloadMax, (i+1)*ArmorPayloadMax
		if hi > len(stream) {
			hi = len(stream)
		}
		chunk := make([]byte, 0, armorHeadLen+hi-lo+4)
		chunk = append(chunk, rid...)
		chunk = append(chunk, armorVersion<<4^mask[0], byte(i+1)^mask[1], byte(n)^mask[2])
		chunk = append(chunk, stream[lo:hi]...)
		chunk = binary.BigEndian.AppendUint32(chunk, crc32.Checksum(chunk, castagnol))
		text := armorEnc.EncodeToString(chunk)
		if len(text) > ArmorChunkChars {
			return "", 0, ErrTooLarge
		}
		var lines []string
		for len(text) > armorLineChars {
			lines = append(lines, text[:armorLineChars])
			text = text[armorLineChars:]
		}
		lines = append(lines, text)
		paras = append(paras, strings.Join(lines, "\n"))
	}
	return strings.Join(paras, "\n\n"), n, nil
}

type armorChunk struct {
	i, n    int
	payload []byte
}

// Dearmor finds every complete armored report in pasted text and returns
// their sealed files (DSBR magic restored), in the order their first
// chunk appears. The text is split into paragraphs (blank lines); in
// each, only [a-z2-7] is kept (case folded); a paragraph is a chunk when
// it decodes, is at least 11 bytes, has a valid CRC and version 1 (also
// tried: each run of lines inside a paragraph that are all armor).
// Chunks group by rid and order by i; any paste order works, extra text
// is ignored, a corrupted chunk is ignored. ErrArmorIncomplete when
// chunks were found but no report is complete, ErrNoArmor when none was.
func Dearmor(text string) ([][]byte, error) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	// Candidates: every paragraph with only [a-z2-7] kept (the rule), and
	// every run of consecutive lines inside a paragraph that hold nothing
	// but armor characters (a messenger's copy of several messages puts a
	// "Name, [date time]" line above each one without a blank line).
	var cands []string
	var para, block strings.Builder
	flushBlock := func() {
		if block.Len() > 0 {
			cands = append(cands, block.String())
			block.Reset()
		}
	}
	flushPara := func() {
		flushBlock()
		if para.Len() > 0 {
			cands = append(cands, para.String())
			para.Reset()
		}
	}
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			flushPara()
			continue
		}
		pure := true
		for _, r := range strings.ToLower(line) {
			if r >= 'a' && r <= 'z' || r >= '2' && r <= '7' {
				para.WriteRune(r)
			} else if r != ' ' && r != '\t' {
				pure = false
			}
		}
		if pure {
			block.WriteString(strings.ToLower(strings.Join(strings.Fields(trimmed), "")))
		} else {
			flushBlock()
		}
	}
	flushPara()

	groups := map[string]map[int]armorChunk{}
	var order []string
	found := false
	for _, p := range cands {
		raw, err := armorEnc.DecodeString(p)
		if err != nil || len(raw) < armorMinChunk {
			continue
		}
		body, sum := raw[:len(raw)-4], binary.BigEndian.Uint32(raw[len(raw)-4:])
		if crc32.Checksum(body, castagnol) != sum {
			continue
		}
		rid := body[:4]
		mask := armorHeadMask(rid)
		hdr, i, n := body[4]^mask[0], int(body[5]^mask[1]), int(body[6]^mask[2])
		if hdr != armorVersion<<4 || i < 1 || n < 1 || i > n || n > MaxArmorChunks {
			continue
		}
		found = true
		key := string(rid)
		g, ok := groups[key]
		if !ok {
			g = map[int]armorChunk{}
			groups[key] = g
			order = append(order, key)
		}
		if _, dup := g[i]; !dup {
			g[i] = armorChunk{i: i, n: n, payload: append([]byte(nil), body[armorHeadLen:]...)}
		}
	}
	var out [][]byte
	for _, key := range order {
		g := groups[key]
		n := 0
		for _, c := range g {
			n = c.n
			break
		}
		ok := len(g) == n
		var stream []byte
		for i := 1; ok && i <= n; i++ {
			c, has := g[i]
			if !has || c.n != n || (i < n && len(c.payload) != ArmorPayloadMax) {
				ok = false
				break
			}
			stream = append(stream, c.payload...)
		}
		if !ok {
			continue
		}
		armorStream([]byte(key), stream)
		sealed := append(append([]byte(nil), envelope.ReportMagic...), stream...)
		out = append(out, sealed)
	}
	switch {
	case len(out) > 0:
		return out, nil
	case found:
		return nil, ErrArmorIncomplete
	}
	return nil, ErrNoArmor
}
