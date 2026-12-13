package reportdrop

// The request bodies of the inbox (specs/field-test-v1.md §7.2, §7.3)
// and its answers. No network here: client.go sends what this builds,
// and a fake inbox checks it with the same functions.

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Protocol is the inbox's protocol word (token, MACs, ping answer).
const Protocol = "daal-drop-v1"

// Limits of the script (Drop.gs) the publisher side keeps too.
const (
	MaxBody   = 48000 // characters of one request body
	MaxB      = 44000 // characters of one part's base64
	MaxParts  = 8     // parts of one report
	ListMax   = 200   // files in one list answer
	DeleteMax = 100   // ids in one delete op
	MaxPart   = MaxB / 4 * 3
	// OpSkew is how far an op's time may be from the script's clock.
	OpSkew = 300 * time.Second
	// NonceTTL is how long the script remembers a nonce.
	NonceTTL = 10 * time.Minute
)

// The ops of §7.3.
const (
	OpPing     = "ping"
	OpList     = "list"
	OpFetch    = "fetch"
	OpDelete   = "delete"
	OpRevoke   = "revoke"
	OpUnrevoke = "unrevoke"
	OpSweep    = "sweep"
)

// Ops lists every op the script knows.
var Ops = []string{OpPing, OpList, OpFetch, OpDelete, OpRevoke, OpUnrevoke, OpSweep}

// Answer words (the script's "error").
const (
	AnsTooLarge  = "too_large"
	AnsMalformed = "malformed"
	AnsRefused   = "refused"
	AnsRevoked   = "revoked"
	AnsBusy      = "busy"
	AnsQuota     = "quota"
	AnsFull      = "full"
	AnsDrive     = "drive"     // Drive refused the write or the folder is gone (setup not run, scope)
	AnsNotFound  = "not_found" // fetch: no such file of this inbox
)

var (
	nonceRe  = regexp.MustCompile(`^[A-Za-z0-9_-]{16}$`)
	ridRe    = regexp.MustCompile(`^[A-Za-z0-9_-]{16}$`)
	tokRe    = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)
	slotRe   = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	macRe    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	stdB64Re = regexp.MustCompile(`^[A-Za-z0-9+/]+={0,2}$`)
	// IDRe is the shape of a Drive file id this side accepts (a file
	// name on disk is made from it).
	IDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{10,128}$`)
)

// RIDOK: 16 base64url characters.
func RIDOK(s string) bool { return ridRe.MatchString(s) }

// ---- the phone's upload (§7.2) ------------------------------------

// Upload is the anonymous upload body. Member order is the wire order.
type Upload struct {
	V int    `json:"v"`
	S string `json:"s"`
	K string `json:"k"`
	R string `json:"r"`
	I int    `json:"i"`
	N int    `json:"n"`
	B string `json:"b"`
}

// BuildUpload makes one part's upload body, as a phone sends it.
func BuildUpload(slot, tok, rid string, i, n int, part []byte) ([]byte, error) {
	u := Upload{V: 1, S: slot, K: tok, R: rid, I: i, N: n, B: base64.StdEncoding.EncodeToString(part)}
	if err := u.Check(); err != nil {
		return nil, err
	}
	body, err := json.Marshal(u)
	if err != nil {
		return nil, err
	}
	if len(body) > MaxBody {
		return nil, errors.New("reportdrop: upload body too large")
	}
	return body, nil
}

// Check is the shape rule 2 of §7.2 (the token is not checked here).
func (u Upload) Check() error {
	switch {
	case u.V != 1:
		return errors.New("reportdrop: upload v")
	case !slotRe.MatchString(u.S):
		return errors.New("reportdrop: upload slot")
	case !tokRe.MatchString(u.K):
		return errors.New("reportdrop: upload token shape")
	case !ridRe.MatchString(u.R):
		return errors.New("reportdrop: upload rid")
	case u.N < 1 || u.N > MaxParts || u.I < 1 || u.I > u.N:
		return errors.New("reportdrop: upload part index")
	case len(u.B) > MaxB || !stdB64Re.MatchString(u.B):
		return errors.New("reportdrop: upload part")
	}
	return nil
}

// ---- the publisher's ops (§7.3) -----------------------------------

// OpRequest is an authenticated op body. Member order is the wire order.
type OpRequest struct {
	Op    string `json:"op"`
	T     int64  `json:"t"`
	Nonce string `json:"nonce"`
	A     string `json:"a"`
	MAC   string `json:"mac"`
}

// OpMAC is hex(HMAC-SHA256(drop key, "daal-drop-v1-op\n" + op + "\n" +
// t + "\n" + nonce + "\n" + a)).
func OpMAC(dropKey []byte, op string, t int64, nonce, args string) string {
	m := hmac.New(sha256.New, dropKey)
	m.Write([]byte(Protocol + "-op\n" + op + "\n" + strconv.FormatInt(t, 10) + "\n" + nonce + "\n" + args))
	return hex.EncodeToString(m.Sum(nil))
}

// PongMAC is the ping answer's m: hex(HMAC-SHA256(drop key,
// "daal-drop-v1-pong\n" + nonce)). Only the script holding this drop key
// can make it, so a good one proves the address is this inbox.
func PongMAC(dropKey []byte, nonce string) string {
	m := hmac.New(sha256.New, dropKey)
	m.Write([]byte(Protocol + "-pong\n" + nonce))
	return hex.EncodeToString(m.Sum(nil))
}

// NewNonce returns 12 random bytes as 16 base64url characters.
func NewNonce() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// BuildOp makes an op body at time now with a fresh nonce. args is
// marshalled to the args JSON text a.
func BuildOp(dropKey []byte, op string, args any, now time.Time) (body []byte, nonce string, err error) {
	if len(dropKey) != KeySize {
		return nil, "", errors.New("reportdrop: the drop key must be 32 bytes")
	}
	if !knownOp(op) {
		return nil, "", fmt.Errorf("reportdrop: unknown op %q", op)
	}
	a, err := json.Marshal(args)
	if err != nil {
		return nil, "", err
	}
	nonce, err = NewNonce()
	if err != nil {
		return nil, "", err
	}
	t := now.Unix()
	req := OpRequest{Op: op, T: t, Nonce: nonce, A: string(a), MAC: OpMAC(dropKey, op, t, nonce, string(a))}
	body, err = json.Marshal(req)
	if err != nil {
		return nil, "", err
	}
	if len(body) > MaxBody {
		return nil, "", errors.New("reportdrop: op body too large")
	}
	return body, nonce, nil
}

func knownOp(op string) bool {
	for _, o := range Ops {
		if o == op {
			return true
		}
	}
	return false
}

// ErrOpRefused is an op whose MAC is wrong or whose time is stale.
var ErrOpRefused = errors.New("reportdrop: op refused")

// VerifyOp checks an op's shape, MAC and freshness the way the script
// does (§7.3; the nonce cache is the caller's). An ErrOpRefused for a
// wrong MAC or |now − t| > OpSkew; another error for a bad shape.
func VerifyOp(dropKey []byte, r OpRequest, now time.Time) error {
	if !knownOp(r.Op) || !nonceRe.MatchString(r.Nonce) || !macRe.MatchString(r.MAC) {
		return errors.New("reportdrop: op shape")
	}
	if !hmac.Equal([]byte(r.MAC), []byte(OpMAC(dropKey, r.Op, r.T, r.Nonce, r.A))) {
		return ErrOpRefused
	}
	d := now.Unix() - r.T
	if d < 0 {
		d = -d
	}
	if d > int64(OpSkew/time.Second) {
		return ErrOpRefused
	}
	return nil
}

// ---- answers ------------------------------------------------------

// File is one entry of a list answer.
type File struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	T    int64  `json:"t"`
}

// Answer is any answer of the script; which members are set depends on
// the request.
type Answer struct {
	OK    bool    `json:"ok"`
	Error string  `json:"error,omitempty"`
	P     string  `json:"p,omitempty"`     // ping
	M     string  `json:"m,omitempty"`     // ping
	Files []File  `json:"files,omitempty"` // list
	Next  *string `json:"next,omitempty"`  // list
	B     string  `json:"b,omitempty"`     // fetch
	N     int     `json:"n,omitempty"`     // delete, sweep
}

// ParseAnswer reads an answer. An error when it is not a JSON object
// with a boolean ok (a sign-in page, an error page, another script).
func ParseAnswer(raw []byte) (Answer, error) {
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		return Answer{}, errors.New("reportdrop: the answer is not from the inbox script")
	}
	ok, has := probe["ok"]
	if !has || (string(ok) != "true" && string(ok) != "false") {
		return Answer{}, errors.New("reportdrop: the answer is not from the inbox script")
	}
	var a Answer
	if err := json.Unmarshal(raw, &a); err != nil {
		return Answer{}, errors.New("reportdrop: the answer is not from the inbox script")
	}
	return a, nil
}

// ---- part names ---------------------------------------------------

// PartName is what a stored file's name says:
// <slot>.<rid>.<i>.<n>.<6 random base32>.
type PartName struct {
	Slot string `json:"slot"`
	RID  string `json:"rid"`
	I    int    `json:"i"`
	N    int    `json:"n"`
}

var suffixRe = regexp.MustCompile(`^[a-z2-7]{6}$`)

// ParseName reads a stored file's name; false for any other name.
func ParseName(name string) (PartName, bool) {
	f := strings.Split(name, ".")
	if len(f) != 5 || !slotRe.MatchString(f[0]) || !ridRe.MatchString(f[1]) || !suffixRe.MatchString(f[4]) {
		return PartName{}, false
	}
	i, err1 := strconv.Atoi(f[2])
	n, err2 := strconv.Atoi(f[3])
	if err1 != nil || err2 != nil || strconv.Itoa(i) != f[2] || strconv.Itoa(n) != f[3] ||
		n < 1 || n > MaxParts || i < 1 || i > n {
		return PartName{}, false
	}
	return PartName{Slot: f[0], RID: f[1], I: i, N: n}, true
}
