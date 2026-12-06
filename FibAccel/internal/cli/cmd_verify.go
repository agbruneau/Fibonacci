package cli

import (
	"context"
	"fmt"
	"os"
)

func verifySubcommand(ctx context.Context, cfg VerifyConfig, streams IO) int {
	if ctx != nil && ctx.Err() != nil {
		RenderError(streams.Err, ctx.Err().Error())
		return ExitTimeoutOrCanceled
	}

	f, err := os.Open(cfg.File)
	if err != nil {
		RenderError(streams.Err, fmt.Sprintf("cannot open %q: %v", cfg.File, err))
		return ExitUsage
	}
	info, statErr := f.Stat()
	_ = f.Close()
	if statErr != nil {
		RenderError(streams.Err, fmt.Sprintf("cannot stat %q: %v", cfg.File, statErr))
		return ExitUsage
	}
	if info.IsDir() {
		RenderError(streams.Err, fmt.Sprintf("verify path %q is a directory", cfg.File))
		return ExitUsage
	}

	RenderError(streams.Err, "verify FIBC verification is not yet implemented")
	return ExitInfra
}
