package cli

// The pack look (pack-seen design, D-P1).
//
//	pack-look --url U
//
// Fetch the download address U once, the way a phone does, and say what is
// there. Stdout, one JSON object:
//
//	{"ok":true,"sha256":"<64 lower hex>","size":4711}
//	{"ok":false,"reason":"not_found"}
//
// reason is one of bad_address, not_found, redirect, wrong_answer, too_big,
// network (freshness/backends/packlook). Exit 0 whenever the address was
// judged or fetched; exit 2 only for a flag error.
//
// The address is never printed, on stdout or stderr, and no error value is
// printed either: Go's network errors can carry the host name. The wizard
// compares the hash with the pack it signed.

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"

	"daal/publisher/deploy/freshness/backends/packlook"
)

// packLookNet is the seam tests use to point the look at a local host.
var packLookNet = packlook.Net{}

func runPackLook(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("pack-look", flag.ContinueOnError)
	// Flag errors from the flag package echo the bad value, which may be
	// the address. Print our own fixed line instead.
	fs.SetOutput(io.Discard)
	address := fs.String("url", "", "the download address to look at (https only)")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || *address == "" {
		fmt.Fprintln(stderr, "usage: daal-deploy pack-look --url <https address>")
		return 2
	}
	r := packLookNet.Look(ctx, *address)
	body, _ := json.Marshal(r)
	fmt.Fprintln(stdout, string(body))
	return 0
}
