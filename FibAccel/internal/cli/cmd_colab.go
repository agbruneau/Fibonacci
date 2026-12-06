package cli

import (
	"context"
	"fmt"
)

func colabSubcommand(ctx context.Context, cfg ColabConfig, streams IO) int {
	if ctx != nil && ctx.Err() != nil {
		RenderError(streams.Err, ctx.Err().Error())
		return ExitTimeoutOrCanceled
	}
	if cfg.Action == ColabActionStopAll && !cfg.Yes && !streams.IsTTY {
		RenderError(streams.Err, "colab stop-all requires --yes in non-interactive mode")
		return ExitUsage
	}
	RenderError(streams.Err, fmt.Sprintf("colab %s is not yet implemented", cfg.Action))
	return ExitInfra
}
