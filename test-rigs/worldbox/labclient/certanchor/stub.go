//go:build !(singbox && cgo && linux)

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "wb-certanchor: built without the data plane; build with the engine's tags (run.sh does) and cgo on linux")
	os.Exit(2)
}
