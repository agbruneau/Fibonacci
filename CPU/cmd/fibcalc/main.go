// Package main is the entry point for the fibcalc CLI.
package main

import (
	"os"

	"github.com/agbruneau/Fib/CPU/internal/cli"
)

// Build metadata injected via -ldflags="-X main.*=...".
var (
	Version   = "dev"
	Commit    = "unknown"
	BuildDate = "unknown"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], cli.BuildInfo{
		Version:   Version,
		Commit:    Commit,
		BuildDate: BuildDate,
	}))
}
