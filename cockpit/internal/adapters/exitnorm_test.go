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
		wantHasActions []string
	}{
		// FibCPU matrix (§3.5)
		{name: "fibcpu_ok", module: ModuleFibCPU, exitCode: 0, wantCode: ""},
		{name: "fibcpu_io", module: ModuleFibCPU, exitCode: 1, stderr: "write failed", wantCode: config.ErrRuntimeIO},
		{name: "fibcpu_timeout", module: ModuleFibCPU, exitCode: 2, stderr: "timeout reached", wantCode: config.ErrTimeout},
		{name: "fibcpu_mismatch", module: ModuleFibCPU, exitCode: 3, stderr: "algorithm mismatch", wantCode: config.ErrMismatch},
		{name: "fibcpu_ram", module: ModuleFibCPU, exitCode: 4, stderr: "Estimated memory 11.2 GiB exceeds limit 8G.", wantCode: config.ErrPreflightRAM, wantHasActions: []string{"reduce_n"}},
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
		{name: "gpu_ext024_exit0", module: ModuleFibGPU, exitCode: 0, subcmd: "colab status", stderr: "No valid default credentials found", wantCode: config.ErrColabAuth, wantHasActions: []string{"open_colab_doctor"}},
		{name: "gpu_usage", module: ModuleFibGPU, exitCode: 2, subcmd: "run", stderr: "invalid flag", wantCode: config.ErrUsage},
		{name: "gpu_slow_fp64_exit2", module: ModuleFibGPU, exitCode: 2, subcmd: "run", stderr: "cuda-cufft on T4 requires --allow-slow-fp64", wantCode: config.ErrSlowFP64, wantHasActions: []string{"enable_allow_slow_fp64", "switch_cuda_ntt"}},
		{name: "gpu_verify_failed", module: ModuleFibGPU, exitCode: 3, subcmd: "run", stderr: "max_roe 0.45 >= 0.40", wantCode: config.ErrVerifyFailed},
		{
			name:           "gpu_oom_cuda_ntt_k15",
			module:         ModuleFibGPU,
			exitCode:       4,
			subcmd:         "run",
			stderr:         "fib_cuda: VRAM pre-allocation exceeded; max_supported_n=55000000000",
			wantCode:       config.ErrPreflightVRAM,
			wantMaxN:       "55000000000",
			wantHasActions: []string{"apply_max_supported_n"},
		},
		{
			name:           "gpu_oom_cuda_cufft_k15",
			module:         ModuleFibGPU,
			exitCode:       4,
			subcmd:         "run",
			stderr:         "VRAM pre-allocation guard exceeded (N_fft=536870912, requested_bytes=21000000000, free_bytes=16940000000, total_bytes=17179869184)",
			wantCode:       config.ErrPreflightVRAM,
			wantMaxN:       "",
			wantHasActions: []string{"switch_cuda_ntt"},
		},
		{
			name:           "gpu_missing_fibcpu_k14",
			module:         ModuleFibGPU,
			exitCode:       4,
			subcmd:         "run",
			stderr:         "fibgpu: ../FibCPU/fibcalc not found",
			wantCode:       config.ErrBinaryMissing,
			wantHasActions: []string{"build_fibcpu", "enable_no_fibcpu"},
		},
		{
			name:           "gpu_ram_flint",
			module:         ModuleFibGPU,
			exitCode:       4,
			subcmd:         "run",
			stderr:         "fib_flint: RAM guard exceeded (10.5*S > 0.90*MemAvailable)",
			wantCode:       config.ErrPreflightRAM,
			wantHasActions: []string{"reduce_n"},
		},
		{
			name:           "gpu_colab_rate_limit",
			module:         ModuleFibGPU,
			exitCode:       4,
			subcmd:         "run",
			stderr:         "colab API returned HTTP 503: active GPU already running",
			wantCode:       config.ErrColabRateLimit,
			wantHasActions: []string{"colab_stop_all"},
		},
		{name: "gpu_timeout_exit5", module: ModuleFibGPU, exitCode: 5, subcmd: "run", stderr: "context deadline exceeded", wantCode: config.ErrTimeout},
		{name: "gpu_canceled_exit5", module: ModuleFibGPU, exitCode: 5, subcmd: "run", stderr: "received SIGINT, canceled", wantCode: config.ErrCanceled},
	}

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
		})
	}

	// Verify secret redaction in NormalizedError.Message (SEC-LOG-01).
	secretErr := NormalizeExit(ModuleFibGPU, 4, "Authorization: Bearer ya29.supersecretvalue failed", "colab status")
	if strings.Contains(secretErr.Message, "supersecretvalue") {
		t.Fatalf("NormalizeExit leaked secret in Message: %q", secretErr.Message)
	}
}
