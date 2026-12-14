package preflight

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

func reject(httpStatus int, code config.ErrorCode, field, msg string, actions ...config.ErrorActionID) PreflightResult {
	env := config.ErrorEnvelope{
		Error: config.ErrorDetail{
			Code:             code,
			Message:          msg,
			Field:            field,
			SuggestedActions: actions,
		},
	}
	return PreflightResult{
		OK:         false,
		HTTPStatus: httpStatus,
		Error:      &env,
	}
}

func validateFibCPUOptions(opts *config.FibCPUOptions) *PreflightResult {
	if opts == nil {
		return nil
	}
	if opts.Threshold != nil && *opts.Threshold < -1 {
		r := reject(http.StatusUnprocessableEntity, config.ErrConfig, "fibcpu.threshold",
			"threshold doit être >= -1 (0=auto, -1=désactivé, >0 bits)")
		return &r
	}
	if opts.FFTThreshold != nil && *opts.FFTThreshold < -1 {
		r := reject(http.StatusUnprocessableEntity, config.ErrConfig, "fibcpu.fft_threshold",
			"fft_threshold doit être >= -1 (0=auto, -1=désactivé, >0 bits)")
		return &r
	}
	// K05: StrassenThreshold rejects -1 (unlike Threshold / FFTThreshold).
	if opts.StrassenThreshold != nil && *opts.StrassenThreshold < 0 {
		r := reject(http.StatusUnprocessableEntity, config.ErrConfig, "fibcpu.strassen_threshold",
			"K05: strassen_threshold refuse -1 (attendu 0=auto ou entier strictement positif en bits)")
		return &r
	}
	if opts.GCControl != "" {
		switch opts.GCControl {
		case "auto", "aggressive", "disabled":
		default:
			r := reject(http.StatusUnprocessableEntity, config.ErrConfig, "fibcpu.gc_control",
				fmt.Sprintf("gc_control invalide %q (attendu auto, aggressive ou disabled)", opts.GCControl))
			return &r
		}
	}
	if opts.GOMAXPROCS != nil && *opts.GOMAXPROCS < 1 {
		r := reject(http.StatusUnprocessableEntity, config.ErrConfig, "fibcpu.gomaxprocs",
			"gomaxprocs doit être >= 1")
		return &r
	}
	// K06: --memory-limit unsigned integer + optional K/M/G/T suffix only.
	if opts.MemoryLimit != "" {
		if _, err := ValidateMemoryLimit(opts.MemoryLimit); err != nil {
			r := reject(http.StatusUnprocessableEntity, config.ErrConfig, "fibcpu.memory_limit", err.Error())
			return &r
		}
	}
	if opts.ProfileMaxAge != "" {
		d, err := time.ParseDuration(opts.ProfileMaxAge)
		if err != nil || d < 0 {
			r := reject(http.StatusUnprocessableEntity, config.ErrConfig, "fibcpu.profile_max_age",
				fmt.Sprintf("profile_max_age invalide %q (durée Go >= 0 attendue, ex. 168h)", opts.ProfileMaxAge))
			return &r
		}
	}
	if opts.LogLevel != "" {
		switch opts.LogLevel {
		case "off", "error", "warn", "warning", "info", "debug":
		default:
			r := reject(http.StatusUnprocessableEntity, config.ErrConfig, "fibcpu.log_level",
				fmt.Sprintf("log_level invalide %q", opts.LogLevel))
			return &r
		}
	}
	return nil
}

func validateFibPolyRules(req config.RunRequest, maxN uint64, hasPoly, hasPolyPy bool) (*PreflightResult, []PreflightWarning) {
	var warnings []PreflightWarning
	if !hasPoly {
		return nil, nil
	}

	if maxN > MaxPolyTermN {
		r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "n",
			fmt.Sprintf("FibPolyglotte plafonne N à %d (reçu %d)", MaxPolyTermN, maxN))
		return &r, nil
	}

	if req.FibPoly != nil && req.FibPoly.Algo != "" {
		switch req.FibPoly.Algo {
		case "fast", "matrix", "iterative", "all":
		default:
			r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibpoly.algo",
				fmt.Sprintf("algorithme FibPolyglotte invalide %q (attendu fast, matrix, iterative ou all)", req.FibPoly.Algo))
			return &r, nil
		}
		// --algo is mutually exclusive with --list in FibPolyglotte.
		if req.Mode == "list" {
			r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibpoly.algo",
				"fibpoly.algo est mutuellement exclusif avec le mode list")
			return &r, nil
		}
		// K11: iterative and all (O(n^2)) require confirmation above 200,000.
		if (req.FibPoly.Algo == "iterative" || req.FibPoly.Algo == "all") && maxN > 200_000 {
			w := PreflightWarning{
				Code:                    "POLY_QUADRATIC_ALGO",
				Message:                 fmt.Sprintf("K11: l'algorithme %q est O(n^2) et peut bloquer au-delà de N=200 000", req.FibPoly.Algo),
				BlockingWithoutOverride: true,
			}
			warnings = append(warnings, w)
			if !req.OverrideWarnings {
				r := reject(http.StatusUnprocessableEntity, config.ErrWarningConfirmRequired, "override_warnings",
					w.Message+" (confirmez avec override_warnings=true)",
					config.ErrorActionConfirmOverrideWarnings)
				r.Warnings = warnings
				return &r, warnings
			}
		}
	}

	// K08: poly:py uses pure CPython Karatsuba (slow above 10M).
	if hasPolyPy && maxN > 10_000_000 {
		w := PreflightWarning{
			Code:                    "POLY_PY_SLOW",
			Message:                 "K08: poly:py utilise Karatsuba CPython monothread et devient très lent au-delà de N=10M",
			BlockingWithoutOverride: true,
			TargetID:                runner.PolyPy,
		}
		warnings = append(warnings, w)
		if !req.OverrideWarnings {
			r := reject(http.StatusUnprocessableEntity, config.ErrWarningConfirmRequired, "override_warnings",
				w.Message+" (confirmez avec override_warnings=true)",
				config.ErrorActionConfirmOverrideWarnings)
			r.Warnings = warnings
			return &r, warnings
		}
	}

	return nil, warnings
}

// ValidateBenchmarkFibGPU enforces FibGPU D2 rules, SEC-CU-01 double barrier, and Colab CU budget
// governance (soft_block_cu + budget_override_confirmed) for POST /api/v1/benchmarks.
func ValidateBenchmarkFibGPU(
	targets []runner.TargetID,
	fibgpu *config.FibGPUOptions,
	cfg config.Config,
	cumulatedCU float64,
) PreflightResult {
	return ValidateBenchmarkColab(targets, fibgpu, nil, cfg, cumulatedCU)
}

// ValidateBenchmarkColab enforces FibGPU + FibCPUGPU D2 rules, SEC-CU-01 double barrier, and Colab CU budget
// governance (soft_block_cu + budget_override_confirmed) for POST /api/v1/benchmarks.
func ValidateBenchmarkColab(
	targets []runner.TargetID,
	fibgpu *config.FibGPUOptions,
	fibcpugpu *config.FibCPUGPUOptions,
	cfg config.Config,
	cumulatedCU float64,
) PreflightResult {
	hasAnyFibCPUGPU := false
	for _, id := range targets {
		if id == config.TargetHybridFibCPUGPU {
			return reject(http.StatusUnprocessableEntity, config.ErrUsage, "targets",
				"bench est interdit avec fibcpugpu:hybrid (utilisez fibcpugpu:colab:cpu ou fibcpugpu:colab:cuda)")
		}
		if id == runner.FibCPUGPUCPU || id == runner.FibCPUGPUCUDA || config.IsFibCPUGPUColabTarget(id) {
			hasAnyFibCPUGPU = true
		}
	}
	req := config.RunRequest{
		Mode:      "single",
		Targets:   targets,
		FibGPU:    fibgpu,
		FibCPUGPU: fibcpugpu,
	}
	errRes, warns := validateFibGPURulesD2(req, cfg)
	if errRes != nil {
		errRes.Warnings = warns
		return *errRes
	}
	fgErr, fgWarns := validateFibCPUGPUOptions(req, hasAnyFibCPUGPU)
	warns = append(warns, fgWarns...)
	if fgErr != nil {
		fgErr.Warnings = warns
		return *fgErr
	}
	hasColab := (fibgpu != nil && fibgpu.Colab != nil) || (fibcpugpu != nil && fibcpugpu.Colab != nil)
	for _, id := range targets {
		if config.IsColabTarget(id) {
			hasColab = true
			break
		}
	}
	if hasColab {
		override := (fibgpu != nil && fibgpu.Colab != nil && fibgpu.Colab.BudgetOverrideConfirmed) ||
			(fibcpugpu != nil && fibcpugpu.Colab != nil && fibcpugpu.Colab.BudgetOverrideConfirmed)
		if cumulatedCU >= cfg.SoftBlockCU && !override {
			r := reject(http.StatusUnprocessableEntity, config.ErrColabBudget, "fibgpu.colab.budget_override_confirmed",
				fmt.Sprintf("seuil budgétaire Colab atteint (%.2f CU >= %.2f CU) : confirmation budget_override_confirmed requise", cumulatedCU, cfg.SoftBlockCU),
				config.ErrorActionConfirmBudgetOverride)
			r.Warnings = warns
			return r
		}
		if cumulatedCU >= cfg.WarnCU {
			warns = append(warns, PreflightWarning{
				Code:    "COLAB_BUDGET_WARNING",
				Message: fmt.Sprintf("cumul Colab %.2f CU >= seuil d'alerte %.2f CU", cumulatedCU, cfg.WarnCU),
			})
		}
	}
	return PreflightResult{
		OK:         true,
		HTTPStatus: http.StatusOK,
		Warnings:   warns,
	}
}

func validateFibGPURulesD2(req config.RunRequest, cfg config.Config) (*PreflightResult, []PreflightWarning) {
	var (
		hasAnyFibGPU          bool
		hasAnyFibCPUGPU       bool
		hasFlint              bool
		hasCudaCuFFT          bool
		hasColabFibGPU        bool
		hasColabFibCPUGPU     bool
		hasColabTarget        bool
		hasColabFlint         bool
		hasColabCudaNTT       bool
		hasColabCudaCuFFT     bool
		hasFibGPUColabOpts    = req.FibGPU != nil && req.FibGPU.Colab != nil
		hasFibCPUGPUColabOpts = req.FibCPUGPU != nil && req.FibCPUGPU.Colab != nil
		warnings              []PreflightWarning
	)

	for _, id := range req.Targets {
		switch id {
		case runner.FibGPUFlint:
			hasAnyFibGPU, hasFlint = true, true
		case runner.FibGPUCudaNTT:
			hasAnyFibGPU = true
		case runner.FibGPUCudaCuFFT:
			hasAnyFibGPU, hasCudaCuFFT = true, true
		case runner.FibCPUGPUCPU, runner.FibCPUGPUCUDA:
			hasAnyFibCPUGPU = true
		case config.TargetColabFibCPUGPUCPU, config.TargetColabFibCPUGPUCUDA, config.TargetHybridFibCPUGPU:
			hasAnyFibCPUGPU, hasColabFibCPUGPU, hasColabTarget = true, true, true
		case config.TargetColabFlint:
			hasAnyFibGPU, hasColabFibGPU, hasColabTarget, hasFlint, hasColabFlint = true, true, true, true, true
		case config.TargetColabCudaNTT:
			hasAnyFibGPU, hasColabFibGPU, hasColabTarget, hasColabCudaNTT = true, true, true, true
		case config.TargetColabCudaCuFFT:
			hasAnyFibGPU, hasColabFibGPU, hasColabTarget, hasCudaCuFFT, hasColabCudaCuFFT = true, true, true, true, true
		}
	}

	// SEC-CU-01 double barrier: Colab requires config.colab_enabled AND request confirmed_cu_optin.
	if hasColabTarget || hasFibGPUColabOpts || hasFibCPUGPUColabOpts {
		fibGPUOK := !hasColabFibGPU && !hasFibGPUColabOpts
		if hasColabFibGPU || hasFibGPUColabOpts {
			fibGPUOK = hasFibGPUColabOpts && req.FibGPU.Colab.ConfirmedCUOptIn
		}
		fibCPUGPUOK := !hasColabFibCPUGPU && !hasFibCPUGPUColabOpts
		if hasColabFibCPUGPU || hasFibCPUGPUColabOpts {
			fibCPUGPUOK = (hasFibCPUGPUColabOpts && req.FibCPUGPU.Colab.ConfirmedCUOptIn) ||
				(hasFibGPUColabOpts && req.FibGPU.Colab.ConfirmedCUOptIn)
		}
		if !cfg.ColabEnabled || !fibGPUOK || !fibCPUGPUOK {
			field := "fibgpu.colab"
			if hasColabFibCPUGPU || hasFibCPUGPUColabOpts {
				field = "fibcpugpu.colab"
			}
			r := reject(http.StatusForbidden, config.ErrColabDisabled, field,
				"Google Colab est désactivé (garantie 0 CU) : activez colab_enabled et confirmed_cu_optin",
				config.ErrorActionOpenColabOptIn)
			return &r, nil
		}
	}

	if req.ExportZstd {
		if !req.ExportBin {
			r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "export_zstd",
				"export_zstd exige export_bin=true")
			return &r, nil
		}
		allowedSingle := req.Mode == "single" && (hasAnyFibGPU || hasAnyFibCPUGPU)
		allowedList := req.Mode == "list" && (hasAnyFibCPUGPU && !hasAnyFibGPU)
		if !allowedSingle && !allowedList {
			r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "export_zstd",
				"export_zstd requiert FibGPU/FibCPUGPU en mode single, ou FibCPUGPU seul (sans FibGPU) en mode list")
			return &r, nil
		}
	}

	// K02: cuda-cufft does not support list mode (worker omits --allow-slow-fp64).
	if req.Mode == "list" && hasCudaCuFFT {
		r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "targets",
			"K02: fibgpu:cuda-cufft ne supporte pas le mode list (utilisez cuda-ntt ou cpu-flint)",
			config.ErrorActionSwitchCudaNTT)
		return &r, nil
	}

	// Colab does not support list mode.
	if req.Mode == "list" && hasColabTarget {
		r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "mode",
			"le mode list n'est pas supporté sur Google Colab (local uniquement)")
		return &r, nil
	}

	if req.FibGPU != nil {
		if req.FibGPU.Threads != nil {
			if !hasFlint {
				r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibgpu.threads",
					"--threads est réservé au moteur cpu-flint")
				return &r, nil
			}
			if *req.FibGPU.Threads < 1 {
				r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibgpu.threads",
					"fibgpu.threads doit être >= 1")
				return &r, nil
			}
			// Fail-fast on mixed Colab targets: CUDA Colab targets reject --threads.
			if hasColabCudaNTT || hasColabCudaCuFFT {
				r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibgpu.threads",
					"--threads est incompatible avec les cibles Colab CUDA (cpu-flint uniquement)")
				return &r, nil
			}
		}

		if req.FibGPU.AllowSlowFP64 {
			if !hasCudaCuFFT {
				r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibgpu.allow_slow_fp64",
					"--allow-slow-fp64 est réservé au moteur cuda-cufft")
				return &r, nil
			}
			// Fail-fast on mixed Colab targets: non-cuFFT Colab targets reject --allow-slow-fp64.
			if hasColabFlint || hasColabCudaNTT {
				r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibgpu.allow_slow_fp64",
					"--allow-slow-fp64 est incompatible avec fibgpu:colab:cpu-flint ou fibgpu:colab:cuda-ntt (cuda-cufft uniquement)")
				return &r, nil
			}
		}

		if hasFibGPUColabOpts && (hasColabFibGPU || !hasColabFibCPUGPU) {
			if !hasColabFibGPU {
				r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibgpu.colab",
					"les options Colab exigent au moins une cible fibgpu:colab:*")
				return &r, nil
			}
			col := req.FibGPU.Colab
			switch col.Accelerator {
			case "cpu", "T4", "L4", "A100", "G4", "H100":
			default:
				r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibgpu.colab.accelerator",
					fmt.Sprintf("accélérateur Colab invalide %q (sensible à la casse : cpu, T4, L4, A100, G4 ou H100)", col.Accelerator))
				return &r, nil
			}
			if col.Session != "" {
				if err := ValidateSessionName(col.Session); err != nil {
					r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibgpu.colab.session", err.Error())
					return &r, nil
				}
			}
			// CUDA engines forbidden on Colab accelerator=cpu.
			if col.Accelerator == "cpu" && (hasColabCudaNTT || hasColabCudaCuFFT) {
				r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibgpu.colab.accelerator",
					"les moteurs CUDA (cuda-ntt/cuda-cufft) sont incompatibles avec --accelerator cpu")
				return &r, nil
			}
			// Fail-fast: --remote-build forbidden whenever fibgpu:colab:cpu-flint is present (including mixed campaigns).
			if col.RemoteBuild && hasColabFlint {
				r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibgpu.colab.remote_build",
					"--remote-build est interdit avec le moteur cpu-flint (CUDA uniquement)")
				return &r, nil
			}
			// FR-GPU-01: --allow-slow-fp64 is statically required on Colab T4, L4, G4 for cuda-cufft.
			if hasColabCudaCuFFT && (col.Accelerator == "T4" || col.Accelerator == "L4" || col.Accelerator == "G4") && !req.FibGPU.AllowSlowFP64 {
				r := reject(http.StatusUnprocessableEntity, config.ErrSlowFP64, "fibgpu.allow_slow_fp64",
					fmt.Sprintf("cuda-cufft sur Colab %s exige --allow-slow-fp64 (ratio FP64 > 8)", col.Accelerator),
					config.ErrorActionEnableAllowSlowFP64, config.ErrorActionSwitchCudaNTT)
				return &r, nil
			}
			// K13: --high-mem ignored/disabled with warning on L4, G4, H100.
			if col.HighMem && (col.Accelerator == "L4" || col.Accelerator == "G4" || col.Accelerator == "H100") {
				code := "COLAB_HIGH_MEM_IGNORED"
				if col.Accelerator == "L4" {
					code = "COLAB_HIGH_MEM_IGNORED_L4"
				}
				warnings = append(warnings, PreflightWarning{
					Code:    code,
					Message: fmt.Sprintf("K13: l'option --high-mem est ignorée sur accélérateur Colab %s", col.Accelerator),
				})
			}
		}
	}

	return nil, warnings
}

func validateFibCPUGPUOptions(req config.RunRequest, hasAnyFibCPUGPU bool) (*PreflightResult, []PreflightWarning) {
	var warnings []PreflightWarning
	hasColabFibCPUGPU := false
	hasCPUColab := false
	hasCUDAColab := false
	hasHybrid := false
	for _, id := range req.Targets {
		switch id {
		case config.TargetColabFibCPUGPUCPU:
			hasColabFibCPUGPU, hasCPUColab = true, true
		case config.TargetColabFibCPUGPUCUDA:
			hasColabFibCPUGPU, hasCUDAColab = true, true
		case config.TargetHybridFibCPUGPU:
			hasColabFibCPUGPU, hasHybrid = true, true
		}
	}

	if req.FibCPUGPU == nil {
		return nil, nil
	}
	if !hasAnyFibCPUGPU && !hasColabFibCPUGPU {
		r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibcpugpu",
			"les options fibcpugpu exigent au moins une cible fibcpugpu:*")
		return &r, nil
	}
	if req.FibCPUGPU.Threads != nil && *req.FibCPUGPU.Threads < 1 {
		r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibcpugpu.threads",
			"fibcpugpu.threads doit être >= 1")
		return &r, nil
	}
	switch req.FibCPUGPU.Spill {
	case "", "auto", "off", "on":
	default:
		r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibcpugpu.spill",
			fmt.Sprintf("politique spill invalide %q (attendu auto, off ou on)", req.FibCPUGPU.Spill))
		return &r, nil
	}
	if req.FibCPUGPU.Colab != nil {
		if !hasColabFibCPUGPU {
			r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibcpugpu.colab",
				"les options fibcpugpu.colab exigent une cible fibcpugpu:colab:* ou fibcpugpu:hybrid")
			return &r, nil
		}
		col := req.FibCPUGPU.Colab
		if col.MaxCU != nil && *col.MaxCU <= 0 {
			r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibcpugpu.colab.max_cu",
				"max_cu doit être > 0")
			return &r, nil
		}
		if hasHybrid {
			gpu := strings.ToLower(strings.TrimSpace(col.ColabGPU))
			if gpu == "" {
				gpu = "none"
			}
			if gpu == "tpu" || gpu == "cpu" {
				r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibcpugpu.colab.colab_gpu",
					fmt.Sprintf("--colab-gpu invalide %q (tpu/cpu interdits)", col.ColabGPU))
				return &r, nil
			}
			switch gpu {
			case "none", "auto", "t4", "l4", "a100", "g4", "h100":
			default:
				r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibcpugpu.colab.colab_gpu",
					fmt.Sprintf("accélérateur hybrid invalide %q", col.ColabGPU))
				return &r, nil
			}
			cpuW := 0
			if col.ColabCPUWorkers != nil {
				cpuW = *col.ColabCPUWorkers
				if cpuW < 0 || cpuW > 3 {
					r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibcpugpu.colab.colab_cpu_workers",
						fmt.Sprintf("colab_cpu_workers=%d hors limites (0..3)", cpuW))
					return &r, nil
				}
			} else if gpu == "none" {
				cpuW = 1
			}
			if cpuW == 0 && gpu == "none" {
				r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibcpugpu.colab",
					"mode hybrid exige colab_cpu_workers > 0 ou colab_gpu != none")
				return &r, nil
			}
			if col.RemoteBuild && gpu == "none" {
				r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibcpugpu.colab.remote_build",
					"--remote-build exige un GPU Colab en mode hybrid")
				return &r, nil
			}
			totalVMs := cpuW
			if gpu != "none" {
				totalVMs++
			}
			if col.Keep && totalVMs > 1 {
				r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibcpugpu.colab.keep",
					"--keep est limité à 1 VM Colab active")
				return &r, nil
			}
			if col.HighMem && (gpu == "l4" || gpu == "g4" || gpu == "h100") {
				warnings = append(warnings, PreflightWarning{
					Code:    "COLAB_HIGH_MEM_IGNORED",
					Message: fmt.Sprintf("l'option --high-mem est désactivée/ignorée sur Colab %s", strings.ToUpper(gpu)),
				})
			}
		}
		if hasCPUColab || hasCUDAColab {
			acc := strings.ToLower(strings.TrimSpace(col.Accelerator))
			if acc == "tpu" {
				r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibcpugpu.colab.accelerator",
					"les TPU Google Colab ne sont pas supportés")
				return &r, nil
			}
			switch acc {
			case "", "cpu", "auto", "t4", "l4", "a100", "g4", "h100":
			default:
				r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibcpugpu.colab.accelerator",
					fmt.Sprintf("accélérateur Colab FibCPUGPU invalide %q", col.Accelerator))
				return &r, nil
			}
			if hasCPUColab && acc != "" && acc != "cpu" && acc != "auto" {
				r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibcpugpu.colab.accelerator",
					fmt.Sprintf("fibcpugpu:colab:cpu incompatible avec l'accélérateur %q", col.Accelerator))
				return &r, nil
			}
			if hasCUDAColab && acc == "cpu" {
				r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibcpugpu.colab.accelerator",
					"fibcpugpu:colab:cuda incompatible avec --accelerator cpu")
				return &r, nil
			}
			if hasCPUColab && col.RemoteBuild {
				r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibcpugpu.colab.remote_build",
					"--remote-build est interdit avec fibcpugpu:colab:cpu")
				return &r, nil
			}
			if col.Workers != nil && (*col.Workers < 1 || *col.Workers > 3) {
				r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibcpugpu.colab.workers",
					fmt.Sprintf("workers=%d hors limites (1..3)", *col.Workers))
				return &r, nil
			}
			if col.Keep && col.Workers != nil && *col.Workers > 1 {
				r := reject(http.StatusUnprocessableEntity, config.ErrUsage, "fibcpugpu.colab.keep",
					"--keep est limité à 1 VM Colab active")
				return &r, nil
			}
			if col.HighMem && (acc == "l4" || acc == "g4" || acc == "h100") {
				warnings = append(warnings, PreflightWarning{
					Code:    "COLAB_HIGH_MEM_IGNORED",
					Message: fmt.Sprintf("l'option --high-mem est désactivée/ignorée sur Colab %s", strings.ToUpper(acc)),
				})
			}
		}
	}
	return nil, warnings
}
