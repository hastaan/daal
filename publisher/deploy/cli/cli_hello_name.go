package cli

// --hello-name: the hello switch (specs/relay-v1.7.0.md §5). Every verb
// that signs an endpoint (bind-and-sign) or mints a client outbound
// (users-pack-sbp, users-pack-sbpx, users-share-links) takes it. The
// value is the relay's site name; absent or empty means the address,
// which is what every verb did before wave 3. The helper does not check
// that the name is this relay's: the wizard passes only the record's
// site_name.
//
// Only bind-and-sign acts on the value. The minting verbs check it and
// then present what the signed endpoint says (withSignedHello in
// relaypack), so a record that disagrees with the last signature does
// not stop a publisher handing out files. Old callers may keep passing it.
//
// A bad value exits 2 with the first stderr line starting
// "E_HELLO_NAME_INVALID:". The wizard never sends one, so seeing it is
// a bug to report. The value is not echoed.

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"daal/publisher/deploy/sni"
)

const helloNameUsage = "the relay's site name, presented by websocket-tls, hysteria2, anytls and tuic " +
	"(the hello switch on); absent or empty presents the address"

func addHelloNameFlag(fs *flag.FlagSet) *string {
	return fs.String("hello-name", "", helloNameUsage)
}

// checkHelloName returns the trimmed name ("" for the address) and true,
// or writes the refusal and returns false.
func checkHelloName(verb, raw string, stderr io.Writer) (string, bool) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", true
	}
	if err := sni.ValidHelloName(name); err != nil {
		fmt.Fprintf(stderr, "E_HELLO_NAME_INVALID: %s: --hello-name must be a host name of at most %d characters, "+
			"not an address; nothing was written\n", verb, sni.MaxHelloNameLen)
		return "", false
	}
	return name, true
}
