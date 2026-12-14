package preflight

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/discovery"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

// PreflightWarning describes a non-fatal (or overrideable) diagnostic emitted before execution.
type PreflightWarning struct {
	Code                    string          `json:"code"`
	Message                 string          `json:"message"`
	BlockingWithoutOverride bool            `json:"blocking_without_override"`
	TargetID                runner.TargetID `json:"target_id,omitempty"`
}

// PreflightResult summarizes static and dynamic validation, resource estimates, and required locks.
type PreflightResult struct {
	OK             bool                  `json:"ok"`
	HTTPStatus     int                   `json:"http_status"`
	Error          *config.ErrorEnvelope `json:"error,omitempty"`
	Warnings       []PreflightWarning    `json:"warnings,omitempty"`
	EstFIBCBytes   string                `json:"est_fibc_bytes"`
	EstMaxRAMBytes string                `json:"est_max_ram_bytes"`
	EstVRAMBytes   string                `json:"est_vram_bytes"`
	RequiredLocks  []string              `json:"required_locks"`
}

// BenchmarkPreflightInput carries the benchmark parameters validated by EvaluateBenchmark
// without introducing an import dependency on internal/scheduler.
type BenchmarkPreflightInput struct {
	Targets          []runner.TargetID        `json:"targets"`
	Scales           []string                 `json:"scales"`
	Format           string                   `json:"format,omitempty"`
	Precision        int                      `json:"precision,omitempty"`
	TimeoutSec       int                      `json:"timeout_sec,omitempty"`
	OverrideWarnings bool                     `json:"override_warnings,omitempty"`
	FibGPU           *config.FibGPUOptions    `json:"fibgpu,omitempty"`
	FibCPU           *config.FibCPUOptions    `json:"fibcpu,omitempty"`
	FibPoly          *config.FibPolyOptions   `json:"fibpoly,omitempty"`
	FibCPUGPU        *config.FibCPUGPUOptions `json:"fibcpugpu,omitempty"`
}

// EvaluateBenchmark performs full static + dynamic preflight validation for a multi-scale
// benchmark campaign (max(scales), binary availability, K14, WSL RAM, GPU VRAM/FP64,
// MaxPolyTermN, K08/K11 override_warnings, SEC-CU-01, CU budget, and fail-fast mixed Colab options).
func EvaluateBenchmark(
	in BenchmarkPreflightInput,
	env discovery.EnvSnapshot,
	cfg config.Config,
	cumulatedCU float64,
) PreflightResult {
	if len(in.Scales) == 0 {
		return reject(http.StatusUnprocessableEntity, config.ErrUsage, "scales",
			"au moins une échelle N doit être fournie")
	}
	var maxN uint64
	for _, raw := range in.Scales {
		n, _, err := ParseBenchmarkScale(raw)
		if err != nil {
			return reject(http.StatusUnprocessableEntity, config.ErrUsage, "scales",
				fmt.Sprintf("échelle N invalide %q : %v", raw, err))
		}
		if n > maxN {
			maxN = n
		}
	}
	for _, id := range in.Targets {
		if id == config.TargetHybridFibCPUGPU {
			return reject(http.StatusUnprocessableEntity, config.ErrUsage, "targets",
				"bench est interdit avec fibcpugpu:hybrid (utilisez fibcpugpu:colab:cpu ou fibcpugpu:colab:cuda)")
		}
	}

	req := config.RunRequest{
		Mode:             "single",
		N:                config.FormatUint64Decimal(maxN),
		Targets:          in.Targets,
		Format:           in.Format,
		Precision:        in.Precision,
		TimeoutSec:       in.TimeoutSec,
		OverrideWarnings: in.OverrideWarnings,
		FibCPU:           in.FibCPU,
		FibPoly:          in.FibPoly,
		FibGPU:           in.FibGPU,
		FibCPUGPU:        in.FibCPUGPU,
	}
	return EvaluateDynamic(req, env, cfg, cumulatedCU)
}

// EvaluateStatic performs synchronous static validation (grammars, D2 rules, K02/K05/K06/K08/K11/K13,
// and SEC-CU-01 double barrier) without querying live host telemetry.
func EvaluateStatic(req config.RunRequest, cfg config.Config) PreflightResult {
	if len(req.Targets) == 0 {
		return reject(http.StatusUnprocessableEntity, config.ErrUsage, "targets",
			"au moins une cible doit être sélectionnée")
	}

	var (
		hasFibCPU        bool
		hasPoly          bool
		hasPolyPy        bool
		hasLocalGPU      bool
		hasLocalFlint    bool
		hasFibCPUGPU     bool
		hasFibCPUGPUCUDA bool
		hasColab         bool
		hasCudaNTT       bool
		hasCudaCuFFT     bool
		hasLocal         bool
	)

	seenTargets := make(map[runner.TargetID]bool, len(req.Targets))
	for _, id := range req.Targets {
		if !config.IsKnownTarget(id) {
			return reject(http.StatusUnprocessableEntity, config.ErrUsage, "targets",
				fmt.Sprintf("cible inconnue %q", id))
		}
		if seenTargets[id] {
			continue
		}
		seenTargets[id] = true

		switch id {
		case runner.FibCPUFast, runner.FibCPUMatrix, runner.FibCPUFFT, runner.FibCPUAll, config.TargetFibCPUGMP:
			hasFibCPU, hasLocal = true, true
		case runner.PolyGo, runner.PolyRust, runner.PolyTS:
			hasPoly, hasLocal = true, true
		case runner.PolyPy:
			hasPoly, hasPolyPy, hasLocal = true, true, true
		case runner.FibGPUFlint:
			hasLocalFlint, hasLocal = true, true
		case runner.FibGPUCudaNTT:
			hasCudaNTT, hasLocalGPU, hasLocal = true, true, true
		case runner.FibGPUCudaCuFFT:
			hasCudaCuFFT, hasLocalGPU, hasLocal = true, true, true
		case runner.FibCPUGPUCPU:
			hasFibCPUGPU, hasLocal = true, true
		case runner.FibCPUGPUCUDA:
			hasFibCPUGPU, hasFibCPUGPUCUDA, hasLocalGPU, hasLocal = true, true, true, true
		case config.TargetColabFibCPUGPUCPU, config.TargetColabFibCPUGPUCUDA:
			hasFibCPUGPU, hasColab = true, true
		case config.TargetHybridFibCPUGPU:
			hasFibCPUGPU, hasColab, hasLocal = true, true, true
		case config.TargetColabFlint:
			hasColab = true
		case config.TargetColabCudaNTT:
			hasCudaNTT, hasColab = true, true
		case config.TargetColabCudaCuFFT:
			hasCudaCuFFT, hasColab = true, true
		}
	}
	if (req.FibGPU != nil && req.FibGPU.Colab != nil) || (req.FibCPUGPU != nil && req.FibCPUGPU.Colab != nil) {
		hasColab = true
	}

	// Validate mode and N / list_spec.
	var maxN uint64
	switch req.Mode {
	case "single":
		n, err := ParseUint64Strict(req.N)
		if err != nil {
			return reject(http.StatusUnprocessableEntity, config.ErrUsage, "n", err.Error())
		}
		maxN = n
	case "list":
		_, parsedMaxN, err := ValidateListSpec(req.ListSpec)
		if err != nil {
			return reject(http.StatusUnprocessableEntity, config.ErrUsage, "list_spec", err.Error())
		}
		maxN = parsedMaxN
	default:
		return reject(http.StatusUnprocessableEntity, config.ErrUsage, "mode",
			fmt.Sprintf("mode invalide %q (attendu single ou list)", req.Mode))
	}

	// Validate format & precision.
	switch req.Format {
	case "", "bin", "sci", "none":
	default:
		return reject(http.StatusUnprocessableEntity, config.ErrUsage, "format",
			fmt.Sprintf("format invalide %q (attendu bin, sci ou none)", req.Format))
	}
	if req.Precision != 0 && (req.Precision < 1 || req.Precision > 34) {
		return reject(http.StatusUnprocessableEntity, config.ErrUsage, "precision",
			fmt.Sprintf("precision doit être dans [1, 34], reçu %d", req.Precision))
	}
	if req.TimeoutSec < 0 {
		return reject(http.StatusUnprocessableEntity, config.ErrUsage, "timeout_sec",
			"timeout_sec doit être >= 0")
	}

	// Validate FibGPU D2 rules and SEC-CU-01 double barrier first so 403 ERR_COLAB_DISABLED takes precedence.
	if errRes, gpuWarns := validateFibGPURulesD2(req, cfg); errRes != nil {
		return *errRes
	} else {
		var warnings []PreflightWarning
		warnings = append(warnings, gpuWarns...)

		// Validate FibCPU K05/K06 options.
		if errCPU := validateFibCPUOptions(req.FibCPU); errCPU != nil {
			return *errCPU
		}

		// Validate FibCPUGPU options.
		errFG, fgWarns := validateFibCPUGPUOptions(req, hasFibCPUGPU)
		warnings = append(warnings, fgWarns...)
		if errFG != nil {
			errFG.Warnings = warnings
			return *errFG
		}

		// Validate FibPoly K08/K11 rules.
		errPoly, polyWarns := validateFibPolyRules(req, maxN, hasPoly, hasPolyPy)
		warnings = append(warnings, polyWarns...)
		if errPoly != nil {
			errPoly.Warnings = warnings
			return *errPoly
		}

		// Resource estimates.
		estFIBC := EstimateFIBCBytes(maxN)
		var estMaxRAM uint64
		if hasFibCPU {
			estMaxRAM = max(estMaxRAM, EstimateFibCPURAMBytes(maxN))
		}
		if hasPoly {
			estMaxRAM = max(estMaxRAM, EstimatePolyRAMBytes(maxN))
		}
		if hasLocalFlint {
			threads := 0
			if req.FibGPU != nil && req.FibGPU.Threads != nil {
				threads = *req.FibGPU.Threads
			}
			estMaxRAM = max(estMaxRAM, EstimateFlintRAMBytes(maxN, threads))
		}
		if hasFibCPUGPU {
			spill := ""
			if req.FibCPUGPU != nil {
				spill = req.FibCPUGPU.Spill
			}
			estMaxRAM = max(estMaxRAM, EstimateFibCPUGPURAMBytes(maxN, spill))
		}

		var estVRAM uint64
		if hasCudaNTT {
			estVRAM = max(estVRAM, EstimateCudaNTTVRAMBytes(maxN))
		}
		if hasCudaCuFFT {
			estVRAM = max(estVRAM, EstimateCudaCuFFTVRAMBytes(maxN))
		}
		if hasFibCPUGPUCUDA {
			estVRAM = max(estVRAM, EstimateFibCPUGPUVRAMBytes(maxN))
		}

		// Canonical lock order (§4.6A): gpuColabMu -> heavyRamMu -> gpuLocalMu -> cpuPool.
		var locks []string
		if hasColab {
			locks = append(locks, "gpuColabMu")
		}
		if hasLocal && (maxN >= 1_000_000_000 || estMaxRAM >= 2<<30) {
			locks = append(locks, "heavyRamMu")
		}
		if hasLocalGPU {
			locks = append(locks, "gpuLocalMu")
		}
		if hasLocal {
			locks = append(locks, "cpuPool")
		}

		return PreflightResult{
			OK:             true,
			HTTPStatus:     http.StatusOK,
			Warnings:       warnings,
			EstFIBCBytes:   config.FormatUint64Decimal(estFIBC),
			EstMaxRAMBytes: config.FormatUint64Decimal(estMaxRAM),
			EstVRAMBytes:   config.FormatUint64Decimal(estVRAM),
			RequiredLocks:  locks,
		}
	}
}

// EvaluateDynamic extends EvaluateStatic with live environment checks: binary availability,
// TARGET_STALE policy (Q21), K14 FibCPU cross-check availability, WSL MemAvailable vs cpu-flint,
// local GPU VRAM free vs cuda-ntt/cuda-cufft, and Colab CU budget thresholds (Q12).
func EvaluateDynamic(req config.RunRequest, env discovery.EnvSnapshot, cfg config.Config, cumulatedCU float64) PreflightResult {
	res := EvaluateStatic(req, cfg)
	if !res.OK {
		return res
	}

	var maxN uint64
	if req.Mode == "single" {
		maxN, _ = ParseUint64Strict(req.N)
	} else {
		_, maxN, _ = ValidateListSpec(req.ListSpec)
	}

	statusByID := make(map[runner.TargetID]discovery.TargetStatus, len(env.Targets))
	fibCPUReadyOrStale := false
	for _, ts := range env.Targets {
		statusByID[ts.Info.ID] = ts
		if ts.Info.Approach == runner.ApproachFibCPU && (ts.State == discovery.StateReady || ts.State == discovery.StateStale) {
			fibCPUReadyOrStale = true
		}
	}

	hasLocalFibGPU := false
	hasLocalFlint := false
	hasLocalCudaNTT := false
	hasLocalCudaCuFFT := false
	hasFibCPUGPUCUDA := false
	hasColab := false

	for _, id := range req.Targets {
		if config.IsColabTarget(id) {
			hasColab = true
			continue
		}
		switch id {
		case runner.FibGPUFlint:
			hasLocalFibGPU, hasLocalFlint = true, true
		case runner.FibGPUCudaNTT:
			hasLocalFibGPU, hasLocalCudaNTT = true, true
		case runner.FibGPUCudaCuFFT:
			hasLocalFibGPU, hasLocalCudaCuFFT = true, true
		case runner.FibCPUGPUCUDA:
			hasFibCPUGPUCUDA = true
		}

		ts, ok := statusByID[id]
		if !ok {
			r := reject(http.StatusUnprocessableEntity, config.ErrBinaryMissing, "targets",
				fmt.Sprintf("cible locale %q absente de l'environnement découvert", id),
				config.ErrorActionBuildMissingTarget)
			r.Warnings = res.Warnings
			return r
		}
		switch ts.State {
		case discovery.StateMissing, discovery.StateUnavailable:
			msg := fmt.Sprintf("cible %q indisponible (%s)", id, ts.State)
			if ts.SkipReason != "" {
				msg += " : " + ts.SkipReason
			}
			r := reject(http.StatusUnprocessableEntity, config.ErrBinaryMissing, "targets", msg, config.ErrorActionBuildMissingTarget)
			r.Warnings = res.Warnings
			return r
		case discovery.StateStale:
			// Q21: stale target remains executable with TARGET_STALE warning.
			res.Warnings = append(res.Warnings, PreflightWarning{
				Code:     "TARGET_STALE",
				Message:  fmt.Sprintf("Q21: le binaire de %q est périmé par rapport aux sources (reconstruction recommandée)", id),
				TargetID: id,
			})
		}
	}

	// K14: For N <= 10^8, FibGPU defaults to cross-checking against ../FibCPU/fibcalc unless --no-fibcpu is set.
	if hasLocalFibGPU && maxN <= 100_000_000 && !(req.FibGPU != nil && req.FibGPU.NoFibCPU) && !fibCPUReadyOrStale {
		r := reject(http.StatusUnprocessableEntity, config.ErrBinaryMissing, "fibgpu.no_fibcpu",
			"K14: FibGPU vérifie contre FibCPU/fibcalc pour N <= 10^8, mais FibCPU est absent (compilez FibCPU ou activez --no-fibcpu)",
			config.ErrorActionBuildMissingTarget, config.ErrorActionEnableNoFibCPU)
		r.Warnings = res.Warnings
		return r
	}

	// Dynamic WSL MemAvailable check for cpu-flint (0.90 * MemAvailable guard, PRD §3.2).
	if hasLocalFlint && env.WSLMemAvailBytes != "" {
		if memAvail, err := strconv.ParseUint(env.WSLMemAvailBytes, 10, 64); err == nil && memAvail > 0 {
			threads := 0
			if req.FibGPU != nil && req.FibGPU.Threads != nil {
				threads = *req.FibGPU.Threads
			}
			flintNeed := EstimateFlintRAMBytes(maxN, threads)
			limit := uint64(float64(memAvail) * 0.90)
			if flintNeed > limit {
				r := reject(http.StatusUnprocessableEntity, config.ErrPreflightRAM, "n",
					fmt.Sprintf("RAM WSL insuffisante pour cpu-flint : estimé %d o > 90%% de MemAvailable (%d o)", flintNeed, limit),
					config.ErrorActionReduceN, config.ErrorActionAdjustThreads)
				r.Warnings = res.Warnings
				return r
			}
		}
	}

	// Dynamic local GPU VRAM & FP64 ratio check for cuda-cufft / cuda-ntt (K15).
	if env.GPU != nil {
		if hasLocalCudaCuFFT {
			if env.GPU.VRAMFreeMiB > 0 {
				freeBytes := uint64(env.GPU.VRAMFreeMiB) << 20
				need := EstimateCudaCuFFTVRAMBytes(maxN)
				if need > freeBytes {
					r := reject(http.StatusUnprocessableEntity, config.ErrPreflightVRAM, "n",
						fmt.Sprintf("VRAM insuffisante pour cuda-cufft : estimé %d Mio > %d Mio libres", need>>20, env.GPU.VRAMFreeMiB),
						config.ErrorActionSwitchCudaNTT, config.ErrorActionUseColabGPU)
					r.Warnings = res.Warnings
					return r
				}
			}
			if env.GPU.FP64Ratio > 8 && !(req.FibGPU != nil && req.FibGPU.AllowSlowFP64) {
				r := reject(http.StatusUnprocessableEntity, config.ErrSlowFP64, "fibgpu.allow_slow_fp64",
					fmt.Sprintf("GPU %s a un ratio FP64 de 1:%d (> 8) : activez --allow-slow-fp64 ou basculez vers cuda-ntt", env.GPU.Name, env.GPU.FP64Ratio),
					config.ErrorActionEnableAllowSlowFP64, config.ErrorActionSwitchCudaNTT)
				r.Warnings = res.Warnings
				return r
			}
		}
		if hasLocalCudaNTT && env.GPU.VRAMFreeMiB > 0 {
			freeBytes := uint64(env.GPU.VRAMFreeMiB) << 20
			need := EstimateCudaNTTVRAMBytes(maxN)
			if need > freeBytes {
				r := reject(http.StatusUnprocessableEntity, config.ErrPreflightVRAM, "n",
					fmt.Sprintf("VRAM insuffisante pour cuda-ntt : estimé %d Mio > %d Mio libres", need>>20, env.GPU.VRAMFreeMiB),
					config.ErrorActionReduceN, config.ErrorActionUseColabGPU)
				r.Warnings = res.Warnings
				return r
			}
		}
		// FibCPUGPU CUDA uses C(iii) Bailey fallback down to ~2.20 GiB VRAM at >= 10B.
		if hasFibCPUGPUCUDA && maxN >= 10_000_000_000 && env.GPU.VRAMFreeMiB > 0 && env.GPU.VRAMFreeMiB < 2300 {
			r := reject(http.StatusUnprocessableEntity, config.ErrPreflightVRAM, "n",
				fmt.Sprintf("VRAM CUDA insuffisante pour fibcpugpu:cuda (inclus C(iii) Bailey ~2.20 Gio) : %d Mio libres", env.GPU.VRAMFreeMiB),
				config.ErrorActionReduceN)
			r.Warnings = res.Warnings
			return r
		}
	}

	// FibCPUGPU CUDA requires >= 23 GiB host/WSL RAM at >= 50B (20.72 GiB O_DIRECT floor).
	if hasFibCPUGPUCUDA && maxN >= 50_000_000_000 && env.WSLMemAvailBytes != "" {
		if memAvail, err := strconv.ParseUint(env.WSLMemAvailBytes, 10, 64); err == nil && memAvail > 0 && memAvail < (23<<30) {
			r := reject(http.StatusUnprocessableEntity, config.ErrPreflightRAM, "n",
				fmt.Sprintf("RAM WSL insuffisante pour fibcpugpu:cuda >= 50B (minimum 23 Gio requis, disponible %d Mio)", memAvail>>20),
				config.ErrorActionReduceN)
			r.Warnings = res.Warnings
			return r
		}
	}

	// Colab CU budget governance (FR-GPU-03, Q12).
	if hasColab {
		override := (req.FibGPU != nil && req.FibGPU.Colab != nil && req.FibGPU.Colab.BudgetOverrideConfirmed) ||
			(req.FibCPUGPU != nil && req.FibCPUGPU.Colab != nil && req.FibCPUGPU.Colab.BudgetOverrideConfirmed)
		if cumulatedCU >= cfg.SoftBlockCU && !override {
			r := reject(http.StatusUnprocessableEntity, config.ErrColabBudget, "fibgpu.colab.budget_override_confirmed",
				fmt.Sprintf("seuil budgétaire Colab atteint (%.2f CU >= %.2f CU) : confirmation budget_override_confirmed requise", cumulatedCU, cfg.SoftBlockCU),
				config.ErrorActionConfirmBudgetOverride)
			r.Warnings = res.Warnings
			return r
		}
		if cumulatedCU >= cfg.WarnCU {
			res.Warnings = append(res.Warnings, PreflightWarning{
				Code:    "COLAB_BUDGET_WARNING",
				Message: fmt.Sprintf("cumul Colab %.2f CU >= seuil d'alerte %.2f CU", cumulatedCU, cfg.WarnCU),
			})
		}
	}

	return res
}
