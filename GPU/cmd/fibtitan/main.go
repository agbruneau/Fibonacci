// Command fibtitan is the universal autonomous Fibonacci CLI orchestrator.
package main

import (
	"context"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/agbruneau/Fibonacci/FibTitan/internal/cli"
)

var exitFunc = os.Exit

func main() {
	exitFunc(runWithSignals(os.Args[1:], os.Stdout, os.Stderr))
}

func runWithSignals(args []string, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return run(ctx, args, stdout, stderr)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return cli.Run(ctx, args, stdout, stderr)
}
