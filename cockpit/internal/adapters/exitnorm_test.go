package adapters

import (
	"slices"
	"strings"
	"testing"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
)

func TestNormalizeExitCodesAllModulesAndOOMSplit(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name           string
		module         string
		exitCode       int
		stderr         string
		subcmd         string
		wantCode       config.ErrorCode
		wantMaxN       string
		wantHasActions []config.ErrorActionID
	}{
		// FibCPU matrix (§3.5)
		{name: "fibcpu_ok", module: ModuleFibCPU, exitCode: 0, wantCode: ""},
		{name: "fibcpu_io", module: ModuleFibCPU, exitCode: 1, stderr: "write failed", wantCode: config.ErrRuntimeIO},
		{name: "fibcpu_timeout", module: ModuleFibCPU, exitCode: 2, stderr: "timeout reached", wantCode: config.ErrTimeout},
		{name: "fibcpu_mismatch", module: ModuleFibCPU, exitCode: 3, stderr: "algorithm mismatch", wantCode: config.ErrMismatch},
		{name: "fibcpu_ram", module: ModuleFibCPU, exitCode: 4, stderr: "Estimated memory 11.2 GiB exceeds limit 8G.", wantCode: config.ErrPreflightRAM, wantHasActions: []config.ErrorActionID{config.ErrorActionReduceN}},
		{name: "fibcpu_config", module: ModuleFibCPU, exitCode: 4, stderr: "Invalid --memory-limit: bad suffix", wantCode: config.ErrConfig},
		{name: "fibcpu_canceled", module: ModuleFibCPU, exitCode: 130, wantCode: config.ErrCanceled},

		// FibPolyglotte matrix (§3.5, RF-BE-07)
		{name: "poly_ok", module: ModuleFibPolyglotte, exitCode: 0, wantCode: ""},
		{name: "poly_io", module: ModuleFibPolyglotte, exitCode: 1, subcmd: "fib", stderr: "broken pipe", wantCode: config.ErrRuntimeIO},
		{name: "poly_echelle_fail", module: ModuleFibPolyglotte, exitCode: 1, subcmd: "echelle", stderr: "FAIL", wantCode: config.ErrSuiteFailed},
		{name: "poly_usage", module: ModuleFibPolyglotte, exitCode: 2, subcmd: "fib", stderr: "bad flag", wantCode: config.ErrUsage},
		{name: "poly_fib_mismatch", module: ModuleFibPolyglotte, exitCode: 3, subcmd: "fib", stderr: "mismatch", wantCode: config.ErrMismatch},
		{name: "poly_diff_exit3_suite", module: ModuleFibPolyglotte, exitCode: 3, subcmd: "differentiel", stderr: "witness red", wantCode: config.ErrSuiteFailed},

		// FibGPU matrix (§3.5, K13, K14, K15, RF-BE-07)
		{name: "gpu_ok", module: ModuleFibGPU, exitCode: 0, subcmd: "run", wantCode: ""},
		{name: "gpu_ext024_exit0", module: ModuleFibGPU, exitCode: 0, subcmd: "colab status", stderr: "No valid default credentials found", wantCode: config.ErrColabAuth, wantHasActions: []config.ErrorActionID{config.ErrorActionOpenColabDoctor}},
		{name: "gpu_usage", module: ModuleFibGPU, exitCode: 2, subcmd: "run", stderr: "invalid flag", wantCode: config.ErrUsage},
		{name: "gpu_slow_fp64_exit2", module: ModuleFibGPU, exitCode: 2, subcmd: "run", stderr: "cuda-cufft on T4 requires --allow-slow-fp64", wantCode: config.ErrSlowFP64, wantHasActions: []config.ErrorActionID{config.ErrorActionEnableAllowSlowFP64, config.ErrorActionSwitchCudaNTT}},
		{name: "gpu_verify_failed", module: ModuleFibGPU, exitCode: 3, subcmd: "run", stderr: "max_roe 0.45 >= 0.40", wantCode: config.ErrVerifyFailed},
		{
			name:           "gpu_oom_cuda_ntt_k15",
			module:         ModuleFibGPU,
			exitCode:       4,
			subcmd:         "run",
			stderr:         "fib_cuda: VRAM pre-allocation exceeded; max_supported_n=55000000000",
			wantCode:       config.ErrPreflightVRAM,
			wantMaxN:       "55000000000",
			wantHasActions: []config.ErrorActionID{config.ErrorActionApplyMaxSupportedN},
		},
		{
			name:           "gpu_oom_cuda_cufft_k15",
			module:         ModuleFibGPU,
			exitCode:       4,
			subcmd:         "run",
			stderr:         "VRAM pre-allocation guard exceeded (N_fft=536870912, requested_bytes=21000000000, free_bytes=16940000000, total_bytes=17179869184)",
			wantCode:       config.ErrPreflightVRAM,
			wantMaxN:       "",
			wantHasActions: []config.ErrorActionID{config.ErrorActionSwitchCudaNTT},
		},
		{
			name:           "gpu_missing_fibcpu_k14",
			module:         ModuleFibGPU,
			exitCode:       4,
			subcmd:         "run",
			stderr:         "fibgpu: ../FibCPU/fibcalc not found",
			wantCode:       config.ErrBinaryMissing,
			wantHasActions: []config.ErrorActionID{config.ErrorActionBuildMissingTarget, config.ErrorActionEnableNoFibCPU},
		},
		{
			name:           "gpu_missing_fibcuda",
			module:         ModuleFibGPU,
			exitCode:       4,
			subcmd:         "run",
			stderr:         "fibgpu: fib_cuda not found",
			wantCode:       config.ErrBinaryMissing,
			wantHasActions: []config.ErrorActionID{config.ErrorActionBuildMissingTarget},
		},
		{
			name:           "gpu_ram_flint",
			module:         ModuleFibGPU,
			exitCode:       4,
			subcmd:         "run",
			stderr:         "fib_flint: RAM guard exceeded (10.5*S > 0.90*MemAvailable)",
			wantCode:       config.ErrPreflightRAM,
			wantHasActions: []config.ErrorActionID{config.ErrorActionReduceN},
		},
		{
			name:           "gpu_colab_rate_limit",
			module:         ModuleFibGPU,
			exitCode:       4,
			subcmd:         "run",
			stderr:         "colab API returned HTTP 503: active GPU already running",
			wantCode:       config.ErrColabRateLimit,
			wantHasActions: []config.ErrorActionID{config.ErrorActionColabStopAll},
		},
		{name: "gpu_timeout_exit5", module: ModuleFibGPU, exitCode: 5, subcmd: "run", stderr: "context deadline exceeded", wantCode: config.ErrTimeout},
		{name: "gpu_canceled_exit5", module: ModuleFibGPU, exitCode: 5, subcmd: "run", stderr: "received SIGINT, canceled", wantCode: config.ErrCanceled},

		// FibCPUGPU matrix (PRD §5.3, T15)
		{name: "fibcpugpu_ok", module: ModuleFibCPUGPU, exitCode: 0, subcmd: "calc", wantCode: ""},
		{name: "fibcpugpu_io", module: ModuleFibCPUGPU, exitCode: 1, subcmd: "stream", stderr: "short write", wantCode: config.ErrRuntimeIO},
		{name: "fibcpugpu_usage", module: ModuleFibCPUGPU, exitCode: 2, subcmd: "calc", stderr: "invalid --precision", wantCode: config.ErrUsage},
		{name: "fibcpugpu_verify_failed", module: ModuleFibCPUGPU, exitCode: 3, subcmd: "calc", stderr: "tail_zero check failed (exit 3)", wantCode: config.ErrVerifyFailed},
		{
			name:           "fibcpugpu_ram_mem_available_bytes",
			module:         ModuleFibCPUGPU,
			exitCode:       4,
			subcmd:         "calc",
			stderr:         "host RAM insufficient (mem_available_bytes=20000000000, required_bytes=24000000000, max_supported_n=10000000000, requested_bytes=24000000000, free_bytes=20000000000)",
			wantCode:       config.ErrPreflightRAM,
			wantMaxN:       "10000000000",
			wantHasActions: []config.ErrorActionID{config.ErrorActionApplyMaxSupportedN, config.ErrorActionReduceN},
		},
		{
			name:           "fibcpugpu_vram_guard",
			module:         ModuleFibCPUGPU,
			exitCode:       4,
			subcmd:         "calc",
			stderr:         "CUDA VRAM insufficient even for C(iii) Bailey fallback (max_supported_n=50000000000, requested_bytes=2500000000, free_bytes=1200000000)",
			wantCode:       config.ErrPreflightVRAM,
			wantMaxN:       "50000000000",
			wantHasActions: []config.ErrorActionID{config.ErrorActionApplyMaxSupportedN},
		},
		{
			name:           "fibcpugpu_disk_required_bytes_fat32",
			module:         ModuleFibCPUGPU,
			exitCode:       4,
			subcmd:         "range",
			stderr:         "quadratic range guard: disk_required_bytes=12000000000 exceeds 10 GB safety cap",
			wantCode:       config.ErrConfig,
			wantHasActions: []config.ErrorActionID{config.ErrorActionReduceN},
		},
		{
			name:           "fibcpugpu_worker_missing",
			module:         ModuleFibCPUGPU,
			exitCode:       4,
			subcmd:         "calc",
			stderr:         "fibcpugpu-cuda not found in build/",
			wantCode:       config.ErrBinaryMissing,
			wantHasActions: []config.ErrorActionID{config.ErrorActionBuildMissingTarget},
		},
		{name: "fibcpugpu_timeout_exit5", module: ModuleFibCPUGPU, exitCode: 5, subcmd: "calc", stderr: "timeout 15m exceeded", wantCode: config.ErrTimeout, wantHasActions: []config.ErrorActionID{config.ErrorActionIncreaseTimeout, config.ErrorActionReduceN}},
		{name: "fibcpugpu_canceled_exit5", module: ModuleFibCPUGPU, exitCode: 5, subcmd: "calc", stderr: "received SIGINT, canceled", wantCode: config.ErrCanceled},
	}

	canonical := config.AllErrorActionIDs()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := NormalizeExit(tc.module, tc.exitCode, tc.stderr, tc.subcmd)
			if got.Code != tc.wantCode {
				t.Errorf("Code=%q, want %q (msg=%q)", got.Code, tc.wantCode, got.Message)
			}
			if got.MaxSupportedN != tc.wantMaxN {
				t.Errorf("MaxSupportedN=%q, want %q", got.MaxSupportedN, tc.wantMaxN)
			}
			for _, act := range tc.wantHasActions {
				if !slices.Contains(got.SuggestedActions, act) {
					t.Errorf("SuggestedActions=%v missing %q", got.SuggestedActions, act)
				}
			}
			for _, act := range got.SuggestedActions {
				if !slices.Contains(canonical, act) {
					t.Errorf("non-canonical ErrorActionID %q emitted", act)
				}
			}
			if len(got.StderrExcerpt) > 1024 {
				t.Errorf("StderrExcerpt exceeded 1024 bytes: len=%d", len(got.StderrExcerpt))
			}
		})
	}

	// Verify secret redaction in NormalizedError.Message and StderrExcerpt (SEC-LOG-01).
	secretErr := NormalizeExit(ModuleFibGPU, 4, "Authorization: Bearer ya29.supersecretvalue failed", "colab status")
	if strings.Contains(secretErr.Message, "supersecretvalue") || strings.Contains(secretErr.StderrExcerpt, "supersecretvalue") {
		t.Fatalf("NormalizeExit leaked secret: msg=%q excerpt=%q", secretErr.Message, secretErr.StderrExcerpt)
	}
	if secretErr.StderrExcerpt == "" {
		t.Fatalf("expected non-empty StderrExcerpt on error")
	}
}

func TestNormalizeFibCPUGPUExit(t *testing.T) {
	t.Parallel()
	if got := NormalizeExit(ModuleFibCPUGPU, 0, "", "calc"); got.Code != "" {
		t.Fatalf("exit 0 Code=%q, want empty", got.Code)
	}
	if got := NormalizeExit(ModuleFibCPUGPU, 2, "unknown flag", "stream"); got.Code != config.ErrUsage {
		t.Fatalf("exit 2 Code=%q, want %q", got.Code, config.ErrUsage)
	}
	if got := NormalizeExit(ModuleFibCPUGPU, 3, "cassini_ok=false", "calc"); got.Code != config.ErrVerifyFailed {
		t.Fatalf("exit 3 Code=%q, want %q", got.Code, config.ErrVerifyFailed)
	}
	if got := NormalizeExit(ModuleFibCPUGPU, 4, "host ram guard (mem_available_bytes=21474836480)", "calc"); got.Code != config.ErrPreflightRAM {
		t.Fatalf("exit 4 mem_available_bytes Code=%q, want %q", got.Code, config.ErrPreflightRAM)
	}
	if got := NormalizeExit(ModuleFibCPUGPU, 4, "fat32 reject disk_required_bytes=8589934592", "range"); got.Code != config.ErrConfig {
		t.Fatalf("exit 4 disk_required_bytes Code=%q, want %q", got.Code, config.ErrConfig)
	}
	if got := NormalizeExit(ModuleFibCPUGPU, 5, "deadline exceeded", "calc"); got.Code != config.ErrTimeout {
		t.Fatalf("exit 5 Code=%q, want %q", got.Code, config.ErrTimeout)
	}
}

func TestNormalizeFibCPUGPUExitZeroAuth(t *testing.T) {
	t.Parallel()
	got := NormalizeExit(ModuleFibCPUGPU, 0, "ERROR: No valid default credentials found.", "colab")
	if got.Code != config.ErrColabAuth {
		t.Fatalf("EXT-02.4 exit 0 Code=%q, want %q", got.Code, config.ErrColabAuth)
	}
	if len(got.SuggestedActions) == 0 || got.SuggestedActions[0] != config.ErrorActionOpenColabDoctor {
		t.Fatalf("expected SuggestedActions OpenColabDoctor, got %v", got.SuggestedActions)
	}
	if ok := NormalizeExit(ModuleFibCPUGPU, 0, "[fibcpugpu] done", "calc"); ok.Code != "" {
		t.Fatalf("benign exit 0 Code=%q, want empty", ok.Code)
	}
}
