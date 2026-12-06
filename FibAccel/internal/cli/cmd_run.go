package cli

import (
	"context"
	"fmt"
)

func runSubcommand(ctx context.Context, cfg RunConfig, streams IO) int {
	if ctx != nil && ctx.Err() != nil {
		RenderError(streams.Err, ctx.Err().Error())
		return ExitTimeoutOrCanceled
	}
	if cfg.EffectiveEngine == EngineAutoGPU {
		RenderError(streams.Err, fmt.Sprintf("GPU engines are not yet available in J0 (target=%s, accelerator=%s)", cfg.Target, cfg.Accelerator))
		return ExitInfra
	}
	RenderError(streams.Err, fmt.Sprintf("run engine %s execution is not yet implemented", cfg.EffectiveEngine))
	return ExitInfra
}
