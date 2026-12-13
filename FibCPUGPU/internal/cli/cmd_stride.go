package cli

import (
	"context"
	"io"
)

func runStride(ctx context.Context, cfg RangeConfig, stdout, stderr io.Writer) int {
	return runRange(ctx, cfg, true, stdout, stderr)
}
