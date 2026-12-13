package fieldtestreport

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
)

// ---- helpers for builders ------------------------------------------------

// TimeFormat is the bundle's `time`: RFC 3339 UTC with milliseconds.
const TimeFormat = "2006-01-02T15:04:05.000Z"

// Time formats t as a bundle `time`.
func Time(t time.Time) string { return t.UTC().Format(TimeFormat) }

// NewReportID is 16 random lowercase hex characters.
func NewReportID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// PackRef is the first 8 hex of SHA-256(relay_pack_id), as the v2
// report's relay_ref.
func PackRef(relayPackID string) string {
	h := sha256.Sum256([]byte(relayPackID))
	return hex.EncodeToString(h[:4])
}

var (
	reRouteRefRaw = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,32}$`)
	reHex12       = regexp.MustCompile(`[0-9A-Fa-f]{12}`)
)

// RouteRef is a route's name in a bundle (§3.4): the store route id when
// it matches ^[A-Za-z0-9._:-]{1,32}$, has no run of 12 or more hex
// digits and no address or secret shape (§3.5 rules 2 and 3); otherwise
// "h:" + the first 10 hex of SHA-256("daal-ft-route\n" + id).
func RouteRef(id string) string {
	if reRouteRefRaw.MatchString(id) && !reHex12.MatchString(id) && secretShape(id) == 0 && !addressShape(id, true) {
		return id
	}
	h := sha256.Sum256([]byte("daal-ft-route\n" + id))
	return "h:" + hex.EncodeToString(h[:5])
}

// NormLabel is the capture-time label rule (§3.5): every character
// outside [A-Za-z0-9 _+-] becomes a space, runs of spaces collapse, the
// ends are trimmed, then the cap (in characters) applies.
func NormLabel(s string, max int) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		ok := r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '+' || r == '-'
		if !ok {
			if !space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = true
			continue
		}
		space = false
		b.WriteRune(r)
	}
	out := strings.TrimRight(b.String(), " ")
	if len(out) > max {
		out = strings.TrimRight(out[:max], " ")
	}
	return out
}

// Cap cuts s to at most max Unicode characters.
func Cap(s string, max int) string {
	n := 0
	for i := range s {
		if n == max {
			return s[:i]
		}
		n++
	}
	return s
}

// ---- encoding --------------------------------------------------------------

// normalize turns every nil array into an empty one, so a bundle always
// marshals with arrays (Parse refuses null where the schema has an array).
func (b *Bundle) normalize() {
	if b.Networks == nil {
		b.Networks = []Net{}
	}
	for i := range b.Networks {
		if b.Networks[i].DNSServers == nil {
			b.Networks[i].DNSServers = []string{}
		}
	}
	if b.Passes == nil {
		b.Passes = []Pass{}
	}
	for i := range b.Passes {
		if b.Passes[i].Tries == nil {
			b.Passes[i].Tries = []Try{}
		}
	}
	if b.Ladder == nil {
		b.Ladder = []Walk{}
	}
	for i := range b.Ladder {
		if b.Ladder[i].Classes == nil {
			b.Ladder[i].Classes = map[string]string{}
		}
	}
	if b.Life == nil {
		b.Life = []Life{}
	}
	if b.Uploads == nil {
		b.Uploads = []Upload{}
	}
	if b.NetMem == nil {
		b.NetMem = []NetMem{}
	}
	if b.Log == nil {
		b.Log = []LogLine{}
	}
	if len(bytes.TrimSpace(b.Diagnostics)) == 0 {
		b.Diagnostics = json.RawMessage("null")
	}
}

// Marshal validates b (schema and shapes, no deny set: the caller runs
// Validate(deny) or Sanitize(deny) first) and returns its JSON.
func (b *Bundle) Marshal() ([]byte, error) {
	b.normalize()
	if err := b.Validate(nil); err != nil {
		return nil, err
	}
	return json.Marshal(b)
}

// Parse decodes a bundle strictly — no unknown member anywhere, no
// missing member, no duplicate key, no null where the schema has an
// array or object, nothing after the object — and validates it with an
// empty deny set (the Publisher's opener). At most MaxPlain bytes.
func Parse(body []byte) (*Bundle, error) {
	fail := func(what string) (*Bundle, error) { return nil, fmt.Errorf("%w: parse: %s", ErrInvalid, what) }
	if len(body) > MaxPlain {
		return fail("too large")
	}
	if err := noDuplicateKeys(body); err != nil {
		return fail("structure")
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var b Bundle
	if err := dec.Decode(&b); err != nil {
		return fail("members or types")
	}
	if _, err := dec.Token(); err != io.EOF {
		return fail("trailing data")
	}
	var in any
	if err := decodeGeneric(body, &in); err != nil {
		return fail("structure")
	}
	b.normalize() // so a null where an array belongs shows as a difference
	again, err := json.Marshal(&b)
	if err != nil {
		return fail("members or types")
	}
	var out any
	if err := decodeGeneric(again, &out); err != nil {
		return fail("structure")
	}
	if !sameShape(in, out, "") {
		return fail("member set")
	}
	if err := b.Validate(nil); err != nil {
		return nil, err
	}
	return &b, nil
}

// decodeGeneric decodes JSON into interface values, numbers as json.Number.
func decodeGeneric(raw []byte, v *any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	return dec.Decode(v)
}

// sameShape compares the input's tree with the re-marshalled one: the
// same members in every object, the same array lengths, null exactly
// where null was. probe (strict by its own decoder and fieldreport's
// rules) and diagnostics (a free object) are not compared below their top.
func sameShape(in, out any, path string) bool {
	switch a := in.(type) {
	case map[string]any:
		b, ok := out.(map[string]any)
		if !ok || len(a) != len(b) {
			return false
		}
		for k, av := range a {
			bv, ok := b[k]
			if !ok {
				return false
			}
			p := k
			if path != "" {
				p = path + "." + k
			}
			if p == "probe" || p == "diagnostics" {
				if (av == nil) != (bv == nil) {
					return false
				}
				continue
			}
			if !sameShape(av, bv, p) {
				return false
			}
		}
		return true
	case []any:
		b, ok := out.([]any)
		if !ok || len(a) != len(b) {
			return false
		}
		for i := range a {
			if !sameShape(a[i], b[i], path+"[]") {
				return false
			}
		}
		return true
	case nil:
		return out == nil
	default:
		switch out.(type) {
		case map[string]any, []any, nil:
			return false
		}
		return true
	}
}

// noDuplicateKeys walks the document's tokens and refuses a repeated
// member name in any object.
func noDuplicateKeys(raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var walk func() error
	walk = func() error {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		d, ok := tok.(json.Delim)
		if !ok {
			return nil
		}
		switch d {
		case '{':
			seen := map[string]bool{}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return err
				}
				k, ok := kt.(string)
				if !ok || seen[k] {
					return errors.New("duplicate key")
				}
				seen[k] = true
				if err := walk(); err != nil {
					return err
				}
			}
		case '[':
			for dec.More() {
				if err := walk(); err != nil {
					return err
				}
			}
		default:
			return errors.New("unexpected delimiter")
		}
		_, err = dec.Token() // the closing delimiter
		return err
	}
	return walk()
}

// strictObject decodes one JSON object into its raw members, refusing
// duplicate keys, a null, and anything after the object.
func strictObject(raw []byte) (map[string]json.RawMessage, error) {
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
			return nil, errors.New("duplicate key")
		}
		var m json.RawMessage
		if err := dec.Decode(&m); err != nil {
			return nil, err
		}
		out[k] = m
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return nil, errors.New("not an object")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("trailing data")
	}
	return out, nil
}
