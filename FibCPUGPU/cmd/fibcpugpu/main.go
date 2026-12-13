// Package main is the entry point for the fibcpugpu CLI.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/cli"
)

func main() {
	signal.Ignore(syscall.SIGPIPE)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.Run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
