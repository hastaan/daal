package reportdrop

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"daal/bundle-go/bundle"
)

func vectorKey() []byte {
	k := make([]byte, KeySize)
	for i := range k {
		k[i] = byte(i)
	}
	return k
}

// Fixed vectors (checked independently with Python's hmac). Drop.gs's
// token_ is held to the same vectors by TestDropScript_UnderNode.
var tokenVectors = []struct{ slot, tok string }{
	{"AAAAAAAAAAA", "NSkXoNC8Hjb4Z9k8EI0CtQ"},
	{"AAECAwQFBgc", "lR61anzCJw6ubvz6TPzTBQ"},
	{"__________8", "VGdDkWOBH-Vuil8x601ysw"},
}

func TestToken_EqualsBundleAndVectors(t *testing.T) {
	k := vectorKey()
	for _, v := range tokenVectors {
		if got := Token(k, v.slot); got != v.tok {
			t.Errorf("Token(%s) = %s, want %s", v.slot, got, v.tok)
		}
		if got := bundle.FieldTestDropToken(k, v.slot); got != v.tok {
			t.Errorf("bundle.FieldTestDropToken(%s) = %s, want %s", v.slot, got, v.tok)
		}
	}
	for i := 0; i < 50; i++ {
		key, _ := NewKey()
		s, err := NewSlot()
		if err != nil || !SlotOK(s) || s == ReservedSlot {
			t.Fatalf("NewSlot = %q, %v", s, err)
		}
		if Token(key, s) != bundle.FieldTestDropToken(key, s) {
			t.Fatal("Token differs from bundle.FieldTestDropToken")
		}
	}
}

func TestOpMAC_Vectors(t *testing.T) {
	k := vectorKey()
	if got := OpMAC(k, "ping", 1765584000, "AAAAAAAAAAAAAAAA", "{}"); got != "7921ffaf90d1340ac318d6befd68c62afdc154d98c3fc971a4c648df7a3e71e5" {
		t.Errorf("OpMAC = %s", got)
	}
	if got := PongMAC(k, "AAAAAAAAAAAAAAAA"); got != "dc65660b3a9f9f36a53afe1e637d5b0b8bd05d301fb8a0ffcbdbf77364907fc3" {
		t.Errorf("PongMAC = %s", got)
	}
}

func TestVerifyOp_MACAndFreshness(t *testing.T) {
	k := vectorKey()
	now := time.Unix(1765584000, 0)
	body, _, err := BuildOp(k, OpList, map[string]any{"after": "", "max": 10}, now)
	if err != nil {
		t.Fatal(err)
	}
	var r OpRequest
	if err := json.Unmarshal(body, &r); err != nil {
		t.Fatal(err)
	}
	for _, d := range []time.Duration{0, 300 * time.Second, -300 * time.Second} {
		if err := VerifyOp(k, r, now.Add(d)); err != nil {
			t.Errorf("skew %v: %v", d, err)
		}
	}
	for _, d := range []time.Duration{301 * time.Second, -301 * time.Second, time.Hour} {
		if err := VerifyOp(k, r, now.Add(d)); err != ErrOpRefused {
			t.Errorf("skew %v: %v, want refused", d, err)
		}
	}
	other, _ := NewKey()
	if err := VerifyOp(other, r, now); err != ErrOpRefused {
		t.Errorf("another key: %v", err)
	}
	for _, mut := range []func(*OpRequest){
		func(r *OpRequest) { r.A = `{"after":"","max":11}` },
		func(r *OpRequest) { r.T++ },
		func(r *OpRequest) { r.Op = OpDelete },
		func(r *OpRequest) { r.Nonce = strings.Repeat("B", 16) },
	} {
		c := r
		mut(&c)
		if err := VerifyOp(k, c, now); err != ErrOpRefused {
			t.Errorf("mutated op verified: %v", err)
		}
	}
	// The body is exactly the five members, in this order.
	var probe map[string]json.RawMessage
	_ = json.Unmarshal(body, &probe)
	if len(probe) != 5 || !strings.HasPrefix(string(body), `{"op":"list","t":1765584000,"nonce":"`) {
		t.Errorf("op body: %s", body)
	}
}

func TestBuildUpload_Shape(t *testing.T) {
	k := vectorKey()
	rid, _ := NewRID()
	part := make([]byte, 32<<10)
	body, err := BuildUpload("AAECAwQFBgc", Token(k, "AAECAwQFBgc"), rid, 2, 3, part)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) > MaxBody {
		t.Fatalf("a 32 KiB part makes a %d-byte body", len(body))
	}
	var u Upload
	if err := json.Unmarshal(body, &u); err != nil || u.V != 1 || u.I != 2 || u.N != 3 || u.R != rid {
		t.Fatalf("upload %+v %v", u, err)
	}
	if b, _ := base64.StdEncoding.DecodeString(u.B); len(b) != len(part) {
		t.Fatal("part does not round-trip")
	}
	bad := []struct {
		slot, tok, rid string
		i, n           int
		part           []byte
	}{
		{"short", Token(k, "short"), rid, 1, 1, []byte{1}},
		{"AAECAwQFBgc", "x", rid, 1, 1, []byte{1}},
		{"AAECAwQFBgc", Token(k, "AAECAwQFBgc"), "r", 1, 1, []byte{1}},
		{"AAECAwQFBgc", Token(k, "AAECAwQFBgc"), rid, 2, 1, []byte{1}},
		{"AAECAwQFBgc", Token(k, "AAECAwQFBgc"), rid, 1, 9, []byte{1}},
		{"AAECAwQFBgc", Token(k, "AAECAwQFBgc"), rid, 1, 1, nil},
		{"AAECAwQFBgc", Token(k, "AAECAwQFBgc"), rid, 1, 1, make([]byte, MaxPart+3)},
	}
	for i, b := range bad {
		if _, err := BuildUpload(b.slot, b.tok, b.rid, b.i, b.n, b.part); err == nil {
			t.Errorf("bad upload %d accepted", i)
		}
	}
}

func TestParseName(t *testing.T) {
	ok := []string{"AAECAwQFBgc.abcdefghijklmnop.1.1.abc234", "__________8.ABCDEFGHIJKLMNO_.3.8.zzzzzz"}
	for _, n := range ok {
		if _, good := ParseName(n); !good {
			t.Errorf("%s refused", n)
		}
	}
	p, _ := ParseName(ok[1])
	if p.Slot != "__________8" || p.RID != "ABCDEFGHIJKLMNO_" || p.I != 3 || p.N != 8 {
		t.Errorf("parsed %+v", p)
	}
	bad := []string{"", "x", "AAECAwQFBgc.abcdefghijklmnop.0.1.abc234", "AAECAwQFBgc.abcdefghijklmnop.2.1.abc234",
		"AAECAwQFBgc.abcdefghijklmnop.1.9.abc234", "AAECAwQFBgc.abcdefghijklmnop.01.1.abc234",
		"AAECAwQFBgc.abcdefghijklmnop.1.1.ABC234", "../../etc.abcdefghijklmnop.1.1.abc234",
		"AAECAwQFBgc.abcdefghijklmnop.1.1.abc234.x"}
	for _, n := range bad {
		if _, good := ParseName(n); good {
			t.Errorf("%q accepted", n)
		}
	}
}

func TestScript_KeyFilledNoPlaceholder(t *testing.T) {
	k, _ := NewKey()
	code, manifest, err := Script(k)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(code, keyPlaceholder) || strings.Contains(code, "__DAAL") {
		t.Fatal("a placeholder is left in the script")
	}
	if !strings.Contains(code, "var DROP_KEY_B64 = '"+base64.StdEncoding.EncodeToString(k)+"';") {
		t.Fatal("the key is not in the script")
	}
	back, err := KeyFromScript(code)
	if err != nil || string(back) != string(k) {
		t.Fatalf("KeyFromScript: %v", err)
	}
	if _, err := KeyFromScript(scriptTemplate); err == nil {
		t.Fatal("the template's placeholder read as a key")
	}
	if _, _, err := Script(k[:31]); err == nil {
		t.Fatal("a 31-byte key was accepted")
	}
	// Only the services the spec names; never a fetch, mail or full Drive.
	var codeOnly strings.Builder
	for _, line := range strings.Split(code, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "//") {
			codeOnly.WriteString(line + "\n")
		}
	}
	for _, banned := range []string{"UrlFetchApp", "GmailApp", "MailApp", "SpreadsheetApp", "eval(", "new Function", "Drive.Files"} {
		if strings.Contains(codeOnly.String(), banned) {
			t.Errorf("the script uses %s", banned)
		}
	}
	var m struct {
		TimeZone    string   `json:"timeZone"`
		Runtime     string   `json:"runtimeVersion"`
		OAuthScopes []string `json:"oauthScopes"`
		Webapp      struct {
			ExecuteAs string `json:"executeAs"`
			Access    string `json:"access"`
		} `json:"webapp"`
	}
	if err := json.Unmarshal([]byte(manifest), &m); err != nil {
		t.Fatal(err)
	}
	if m.Webapp.ExecuteAs != "USER_DEPLOYING" || m.Webapp.Access != "ANYONE_ANONYMOUS" || m.Runtime != "V8" {
		t.Errorf("manifest webapp %+v runtime %s", m.Webapp, m.Runtime)
	}
	want := []string{"https://www.googleapis.com/auth/drive.file", "https://www.googleapis.com/auth/script.scriptapp"}
	if strings.Join(m.OAuthScopes, ",") != strings.Join(want, ",") {
		t.Errorf("scopes %v", m.OAuthScopes)
	}
}

func TestParseAnswer_RefusesPages(t *testing.T) {
	for _, raw := range []string{"<html>Sign in</html>", "Nothing here.", `{"error":"x"}`, `{"ok":"yes"}`, `[]`} {
		if _, err := ParseAnswer([]byte(raw)); err == nil {
			t.Errorf("%q parsed as an answer", raw)
		}
	}
	if a, err := ParseAnswer([]byte(`{"ok":false,"error":"quota"}`)); err != nil || a.OK || a.Error != AnsQuota {
		t.Errorf("%+v %v", a, err)
	}
}

func TestParseKeyHex(t *testing.T) {
	if k, err := ParseKeyHex(" " + strings.Repeat("ab", 32) + "\n"); err != nil || len(k) != KeySize {
		t.Fatal(err)
	}
	for _, s := range []string{"", strings.Repeat("ab", 31), strings.Repeat("zz", 32)} {
		_, err := ParseKeyHex(s)
		if err == nil {
			t.Errorf("%q accepted", s)
		} else if s != "" && strings.Contains(err.Error(), s) {
			t.Error("the error quotes the input")
		}
	}
}
