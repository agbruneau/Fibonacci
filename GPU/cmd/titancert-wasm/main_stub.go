//go:build !(js && wasm)

package main

import (
	"fmt"
	"os"
)

func main() {
	_, _ = fmt.Fprintln(os.Stderr, "titancert-wasm is a WebAssembly module; build with GOOS=js GOARCH=wasm (make build-wasm).")
	os.Exit(2)
}
