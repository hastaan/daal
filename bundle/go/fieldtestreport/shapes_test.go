package fieldtestreport

import (
	"math/rand"
	"strings"
	"testing"
)

// The fast scanners say exactly what the regular expressions say, on
// crafted strings and on many random ones drawn from alphabets that make
// every shape likely.
func TestShapesMatchTheOracle(t *testing.T) {
	crafted := []string{
		"", "x", "AGE-SECRET-KEY-1", "age-secret-key-", "-----BEGIN X", "-----begin", "xvless://a", "VLESS://",
		"ss:/", "naive+https", "NAIVE+", "//u:p@h", "//u:@h", "//:p@h", "// u:p@h", "///u:p@", "https://a/b@c",
		strings.Repeat("a", 32), strings.Repeat("f", 31) + "g", strings.Repeat("Z", 40), strings.Repeat("Z", 39) + ".",
		"77777777-2222-3333-4444-555555555555", "77777777-2222-3333-4444-55555555555", "x7777777-2222-3333-44444-555555555555",
		"ghp_", "GITHUB_PAT_x", "AKIA", "akia", "7K2M9Q XR4TV B8N3P WH6JC Z5D1A", "7k2m-9qxr-4tvb-8n3p-wh6j",
		"7k2m-9qxr-4tvb-8n3p-wh6jk7", "7k2m-9qxr-4tvb-8n3p-wh6i", "7k2m  9qxr 4tvb 8n3p wh6j", "test pass sent after wait",
		"abandon ability able about above absent absorb abstract absurd abuse access accident",
		"abandon ability able about above absent absorb abstract absurd abuse access Accident",
		"key=", "key= x", "key=x", "monkey=1", "Token=a", "pass=\"x", "sid=,", "uuid=é",
		"1.2.3.4", "1.2.3", "1234.1.2.3", "1.2.3.4.5", "a1.2.3.4b", "01.002.3.4", "fe80::1", "::1", "a:b:c:d",
		"2001:db8::53", "10:04:05", "dead:beef", "x.example.com", "x.example.com.", "e.g.", "file.json",
		"daal-core-0.9.0+v3-share", "2026-11-20.1", "..com", "-a.bc-", "a..bc", "relay.example.c0m",
	}
	check := func(s string) {
		if got, want := secretShape(s), oracleSecret(s); got != want {
			t.Errorf("secret %q: scanner %d, oracle %d", s, got, want)
		}
		for _, hosts := range []bool{false, true} {
			if got, want := addressShape(s, hosts), oracleAddress(s, hosts); got != want {
				t.Errorf("address(hosts=%v) %q: scanner %v, oracle %v", hosts, s, got, want)
			}
		}
	}
	for _, s := range crafted {
		check(s)
	}
	rng := rand.New(rand.NewSource(1))
	alphabets := []string{
		"0123456789abcdefABCDEF:.-", "0123456789.", "abc ", "abcdefghjkmnpqrstvwxyz0123456789 -",
		"keypasstoknsid=\"', ", "/:@ab ", "abcdefghijklmnop ", "AaZz09+/_-", "ab.-c0m", "0123456789abcdef-",
	}
	for i := 0; i < 60000; i++ {
		a := alphabets[i%len(alphabets)]
		n := rng.Intn(80)
		b := make([]byte, n)
		for j := range b {
			b[j] = a[rng.Intn(len(a))]
		}
		check(string(b))
	}
}

func BenchmarkShapes(b *testing.B) {
	s := randomText(300)
	for i := 0; i < b.N; i++ {
		secretShape(s)
		addressShape(s, true)
	}
}
