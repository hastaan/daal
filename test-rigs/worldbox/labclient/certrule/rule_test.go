package certrule

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"math/big"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// relayDir is the relay program's source, relative to this package.
var relayDir = filepath.Join("..", "..", "..", "..", "cmd", "daal-relay-mgmt")

// decls returns every top-level func, and every single-name var and const,
// of the Go files given, printed without comments.
func decls(t *testing.T, files ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	fset := token.NewFileSet()
	for _, f := range files {
		file, err := parser.ParseFile(fset, f, nil, 0) // no comments
		if err != nil {
			t.Fatal(err)
		}
		pr := func(n any) string {
			var b bytes.Buffer
			if err := printer.Fprint(&b, fset, n); err != nil {
				t.Fatal(err)
			}
			return b.String()
		}
		for _, d := range file.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					out[d.Name.Name] = pr(d)
				}
			case *ast.GenDecl:
				for _, sp := range d.Specs {
					if vs, ok := sp.(*ast.ValueSpec); ok && len(vs.Names) == 1 && len(vs.Values) == 1 {
						out[vs.Names[0].Name] = pr(vs.Values[0])
					}
				}
			}
		}
	}
	return out
}

// Every copied declaration is the relay's, token for token.
func TestCopiesMatchTheRelay(t *testing.T) {
	relay := decls(t, filepath.Join(relayDir, "certrenew.go"), filepath.Join(relayDir, "tlscert.go"),
		filepath.Join(relayDir, "main.go"))
	here := decls(t, "rule.go")
	own := map[string]bool{"Renewal": true, "Redate": true, "renew": true}
	if len(here) < 10 {
		t.Fatalf("only %d declarations found here", len(here))
	}
	for name, body := range here {
		if own[name] {
			continue
		}
		want, ok := relay[name]
		if !ok {
			t.Errorf("%s: not in the relay any more; copy the rule again", name)
			continue
		}
		if want != body {
			t.Errorf("%s differs from the relay's; copy it again from cmd/daal-relay-mgmt", name)
		}
	}
}

// What the probe gets: a first-boot certificate shaped like openssl's (with
// an authority key id, as `openssl req -x509` writes),
// then the renewal and the re-date the relay's rule makes of it.
func TestRenewalFollowsTheRelayRule(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "quietharbor.net"},
		NotBefore: now.Add(-24 * time.Hour), NotAfter: now.Add(60 * 24 * time.Hour), DNSNames: []string{"quietharbor.net"},
		BasicConstraintsValid: true, IsCA: true, SubjectKeyId: []byte{1, 2, 3, 4}, AuthorityKeyId: []byte{1, 2, 3, 4}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	root, _ := x509.ParseCertificate(der)

	rd, err := Renewal(root, key, now, 90*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	ren, _ := x509.ParseCertificate(rd)
	if !reflect.DeepEqual(ren.DNSNames, []string{"quietharbor.net", "www.quietharbor.net"}) {
		t.Errorf("names %v", ren.DNSNames)
	}
	if !bytes.Equal(ren.RawSubject, root.RawSubject) || !bytes.Equal(ren.RawIssuer, root.RawSubject) {
		t.Error("subject or issuer is not the root's")
	}
	if !ren.NotBefore.Equal(now.Add(-time.Hour)) || ren.NotAfter.Sub(ren.NotBefore) != 90*24*time.Hour {
		t.Errorf("dates %s .. %s", ren.NotBefore, ren.NotAfter)
	}
	if n := len(ren.SerialNumber.Bytes()); n < 15 || n > 20 {
		t.Errorf("serial of %d bytes, want openssl's 20-byte kind", n)
	}
	if len(ren.Extensions) != len(root.Extensions) {
		t.Fatalf("%d extensions, root has %d", len(ren.Extensions), len(root.Extensions))
	}
	for i := range root.Extensions {
		if !ren.Extensions[i].Id.Equal(root.Extensions[i].Id) {
			t.Errorf("extension %d is %v, root's is %v: not the root's order", i, ren.Extensions[i].Id, root.Extensions[i].Id)
		}
	}

	rdd, err := Redate(root, key, now, 90*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	re, _ := x509.ParseCertificate(rdd)
	if !reflect.DeepEqual(re.DNSNames, root.DNSNames) {
		t.Errorf("re-date names %v, want the root's %v", re.DNSNames, root.DNSNames)
	}
}
