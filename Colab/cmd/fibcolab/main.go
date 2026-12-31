// Command fibcolab is the FibColab v1.0.0 external on-demand Google Colab and
// hardened OpenSSH VM orchestrator for FibCalc (CPU/) and FibTitan (GPU/).
package main

import (
	"context"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/agbruneau/Fib/Colab/internal/cli"
)

func runMain(args []string, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return cli.Run(ctx, args, stdout, stderr)
}

func main() {
	os.Exit(runMain(os.Args[1:], os.Stdout, os.Stderr))
}
