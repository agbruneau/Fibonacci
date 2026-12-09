package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/cli"
)

func TestParseRootHelpAndVersionPriority(t *testing.T) {
	t.Parallel()

	helpCases := []struct {
		name     string
		args     []string
		wantHelp string
	}{
		{"root --help", []string{"--help"}, cli.RootUsage},
		{"root -h", []string{"-h"}, cli.RootUsage},
		{"root --help ignores trailing", []string{"--help", "--bogus", "foo"}, cli.RootUsage},
		{"run --help", []string{"run", "--help"}, cli.RunUsage},
		{"run -h after bogus", []string{"run", "--bogus", "-h"}, cli.RunUsage},
		{"list --help", []string{"list", "--help"}, cli.ListUsage},
		{"verify -h", []string{"verify", "-h"}, cli.VerifyUsage},
		{"bench --help", []string{"bench", "--help"}, cli.BenchUsage},
		{"colab badaction --help", []string{"colab", "badaction", "--help"}, cli.ColabUsage},
	}

	for _, tc := range helpCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cmd, err := cli.Parse(tc.args)
			if err != nil {
				t.Fatalf("Parse(%v) unexpected error: %v", tc.args, err)
			}
			if cmd.Action != cli.ActionHelp || cmd.HelpText != tc.wantHelp {
				t.Fatalf("Parse(%v) = action %v, want ActionHelp with expected text", tc.args, cmd.Action)
			}
		})
	}

	for _, args := range [][]string{{"--version"}, {"-V"}} {
		cmd, err := cli.Parse(args)
		if err != nil {
			t.Fatalf("Parse(%v) unexpected error: %v", args, err)
		}
		if cmd.Action != cli.ActionVersion {
			t.Fatalf("Parse(%v) = %v, want ActionVersion", args, cmd.Action)
		}
	}

	invalidRootCases := [][]string{
		nil,
		{},
		{"--version", "extra"},
		{"-V", "--help"},
		{"--bogus", "--help"},
		{"bad", "--help"},
		{"unknown"},
		{"run", "--", "--help"},
		{"run", "--", "-h"},
	}
	for _, args := range invalidRootCases {
		if _, err := cli.Parse(args); err == nil {
			t.Errorf("Parse(%v) expected error, got nil", args)
		}
	}
}

func TestParseUint64Strict(t *testing.T) {
	t.Parallel()

	valid := []struct {
		raw  string
		want uint64
	}{
		{"0", 0},
		{"1", 1},
		{"2", 2},
		{"007", 7},
		{"100000000", 100000000},
		{"18446744073709551615", ^uint64(0)},
	}
	for _, tc := range valid {
		got, err := cli.ParseUint64Strict(tc.raw)
		if err != nil {
			t.Errorf("ParseUint64Strict(%q) unexpected error: %v", tc.raw, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseUint64Strict(%q) = %d, want %d", tc.raw, got, tc.want)
		}
	}

	invalid := []string{
		"",
		"+5",
		"-1",
		"1_000",
		"1,000",
		"0x10",
		"1e8",
		" 5",
		"5 ",
		" 5 ",
		"5\n",
		"\u0663",
		"18446744073709551616",
		"99999999999999999999999",
	}
	for _, raw := range invalid {
		if got, err := cli.ParseUint64Strict(raw); err == nil {
			t.Errorf("ParseUint64Strict(%q) = %d, expected error", raw, got)
		}
	}
}

func TestParseRunD2Constraints(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	binA := filepath.Join(tmpDir, "out.fibc")

	validCases := []struct {
		name        string
		args        []string
		wantEngine  string
		wantAccel   string
		wantHighMem bool
		wantWarn    int
	}{
		{
			name:       "default local auto resolves to cpu-flint",
			args:       []string{"run", "100"},
			wantEngine: cli.EngineCPUFlint,
		},
		{
			name:       "local explicit cuda-cufft allowed by parser",
			args:       []string{"run", "--target", "local", "--engine", "cuda-cufft", "100"},
			wantEngine: cli.EngineCUDACuFFT,
		},
		{
			name:       "local explicit cuda-ntt allowed by parser",
			args:       []string{"run", "--target=local", "--engine=cuda-ntt", "100"},
			wantEngine: cli.EngineCUDANTT,
		},
		{
			name:       "colab default accelerator cpu resolves auto to cpu-flint",
			args:       []string{"run", "--target", "colab", "--threads", "8", "100"},
			wantEngine: cli.EngineCPUFlint,
			wantAccel:  cli.AccelCPU,
		},
		{
			name:       "colab GPU auto resolves to cuda-ntt on A100",
			args:       []string{"run", "--target", "colab", "--accelerator", "A100", "--remote-build", "100"},
			wantEngine: cli.EngineCUDANTT,
			wantAccel:  cli.AccelA100,
		},
		{
			name:       "colab T4 auto resolves to cuda-ntt without allow-slow-fp64",
			args:       []string{"run", "--target", "colab", "--accelerator", "T4", "--remote-build", "100"},
			wantEngine: cli.EngineCUDANTT,
			wantAccel:  cli.AccelT4,
		},
		{
			name:        "colab L4 auto resolves to cuda-ntt and warns on high-mem",
			args:        []string{"run", "--target", "colab", "--accelerator", "L4", "--high-mem", "100"},
			wantEngine:  cli.EngineCUDANTT,
			wantAccel:   cli.AccelL4,
			wantHighMem: false,
			wantWarn:    1,
		},
		{
			name:        "colab L4 explicit cuda-cufft high-mem with allow-slow-fp64 warns and is ignored",
			args:        []string{"run", "--target", "colab", "--accelerator", "L4", "--engine", "cuda-cufft", "--high-mem", "--allow-slow-fp64", "100"},
			wantEngine:  cli.EngineCUDACuFFT,
			wantAccel:   cli.AccelL4,
			wantHighMem: false,
			wantWarn:    1,
		},
		{
			name:       "colab T4 cuda-cufft with allow-slow-fp64",
			args:       []string{"run", "--target", "colab", "--accelerator", "T4", "--engine", "cuda-cufft", "--allow-slow-fp64", "100"},
			wantEngine: cli.EngineCUDACuFFT,
			wantAccel:  cli.AccelT4,
		},
		{
			name:       "colab A100 explicit cuda-cufft with allow-slow-fp64 passes static parse",
			args:       []string{"run", "--target", "colab", "--accelerator", "A100", "--engine", "cuda-cufft", "--allow-slow-fp64", "100"},
			wantEngine: cli.EngineCUDACuFFT,
			wantAccel:  cli.AccelA100,
		},
		{
			name:       "repeated valid options last wins",
			args:       []string{"run", "--engine", "cuda-ntt", "--engine", "cpu-flint", "--threads", "4", "--timeout", "10s", "--timeout", "30s", "007"},
			wantEngine: cli.EngineCPUFlint,
		},
		{
			name:       "flags and positionals interleaved plus -- separator",
			args:       []string{"run", "-q", "--json", "--export-bin", binA, "--zstd", "--precision", "15", "--", "42"},
			wantEngine: cli.EngineCPUFlint,
		},
	}

	for _, tc := range validCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cmd, err := cli.Parse(tc.args)
			if err != nil {
				t.Fatalf("Parse(%v) unexpected error: %v", tc.args, err)
			}
			if cmd.Run.EffectiveEngine != tc.wantEngine {
				t.Errorf("EffectiveEngine = %q, want %q", cmd.Run.EffectiveEngine, tc.wantEngine)
			}
			if cmd.Run.Accelerator != tc.wantAccel {
				t.Errorf("Accelerator = %q, want %q", cmd.Run.Accelerator, tc.wantAccel)
			}
			if cmd.Run.HighMem != tc.wantHighMem {
				t.Errorf("HighMem = %t, want %t", cmd.Run.HighMem, tc.wantHighMem)
			}
			if len(cmd.Warnings) != tc.wantWarn {
				t.Errorf("Warnings = %v (len %d), want len %d", cmd.Warnings, len(cmd.Warnings), tc.wantWarn)
			}
		})
	}

	invalidCases := []struct {
		name string
		args []string
	}{
		{"missing N", []string{"run"}},
		{"extra positional", []string{"run", "10", "20"}},
		{"invalid N negative", []string{"run", "-1"}},
		{"invalid N after --", []string{"run", "--", "-1"}},
		{"local forbids accelerator cpu", []string{"run", "--target", "local", "--accelerator", "cpu", "10"}},
		{"local forbids high-mem", []string{"run", "--target", "local", "--high-mem", "10"}},
		{"local forbids session", []string{"run", "--target", "local", "--session", "s1", "10"}},
		{"local forbids keep", []string{"run", "--target", "local", "--keep", "10"}},
		{"local forbids remote-build", []string{"run", "--target", "local", "--remote-build", "10"}},
		{"local forbids colab-config", []string{"run", "--target", "local", "--colab-config", "/tmp/c", "10"}},
		{"case sensitive accelerator t4", []string{"run", "--target", "colab", "--accelerator", "t4", "10"}},
		{"case sensitive accelerator a100", []string{"run", "--target", "colab", "--accelerator", "a100", "10"}},
		{"invalid session char", []string{"run", "--target", "colab", "--session", "bad/name", "10"}},
		{"invalid session leading dot", []string{"run", "--target", "colab", "--session", ".bad", "10"}},
		{"invalid session too long", []string{"run", "--target", "colab", "--session", strings.Repeat("a", 65), "10"}},
		{"cuda-cufft on cpu accelerator", []string{"run", "--target", "colab", "--accelerator", "cpu", "--engine", "cuda-cufft", "10"}},
		{"cuda-ntt on cpu accelerator", []string{"run", "--target", "colab", "--accelerator", "cpu", "--engine", "cuda-ntt", "10"}},
		{"remote-build on auto+cpu", []string{"run", "--target", "colab", "--accelerator", "cpu", "--engine", "auto", "--remote-build", "10"}},
		{"cuda-cufft on T4 without allow-slow-fp64", []string{"run", "--target", "colab", "--accelerator", "T4", "--engine", "cuda-cufft", "10"}},
		{"cuda-cufft on L4 without allow-slow-fp64", []string{"run", "--target", "colab", "--accelerator", "L4", "--engine", "cuda-cufft", "10"}},
		{"cuda-cufft on G4 without allow-slow-fp64", []string{"run", "--target", "colab", "--accelerator", "G4", "--engine", "cuda-cufft", "10"}},
		{"threads on cuda-ntt", []string{"run", "--target", "colab", "--accelerator", "A100", "--engine", "cuda-ntt", "--threads", "4", "10"}},
		{"threads 0 on auto GPU", []string{"run", "--target", "colab", "--accelerator", "A100", "--threads", "0", "10"}},
		{"threads negative", []string{"run", "--threads", "-1", "10"}},
		{"allow-slow-fp64 on cpu-flint", []string{"run", "--engine", "cpu-flint", "--allow-slow-fp64", "10"}},
		{"allow-slow-fp64 on auto GPU (cuda-ntt)", []string{"run", "--target", "colab", "--accelerator", "A100", "--allow-slow-fp64", "10"}},
		{"allow-slow-fp64 on cuda-ntt", []string{"run", "--target", "colab", "--accelerator", "A100", "--engine", "cuda-ntt", "--allow-slow-fp64", "10"}},
		{"fibcpu-bin and no-fibcpu", []string{"run", "--fibcpu-bin", "/tmp/fibcalc", "--no-fibcpu", "10"}},
		{"timeout zero", []string{"run", "--timeout", "0s", "10"}},
		{"timeout negative", []string{"run", "--timeout", "-5s", "10"}},
		{"timeout invalid", []string{"run", "--timeout", "bad", "10"}},
		{"zstd without export-bin", []string{"run", "--zstd", "10"}},
		{"unknown export flag rejected", []string{"run", "--export-unknown", "out.txt", "10"}},
		{"precision zero rejected", []string{"run", "--precision", "0", "10"}},
		{"precision 35 rejected", []string{"run", "--precision", "35", "10"}},
		{"precision non-numeric rejected", []string{"run", "--precision", "abc", "10"}},
		{"repeated option invalid first", []string{"run", "--engine", "bogus", "--engine", "cpu-flint", "10"}},
		{"missing option value", []string{"run", "10", "--engine"}},
		{"empty option value", []string{"run", "--engine=", "10"}},
		{"empty space option value", []string{"run", "--export-bin", "", "10"}},
		{"bool flag with value", []string{"run", "--json=true", "10"}},
		{"unknown flag", []string{"run", "--bogus", "10"}},
		{"invalid target", []string{"run", "--target", "aws", "10"}},
		{"out flag rejected on run", []string{"run", "--out", "r.txt", "10"}},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := cli.Parse(tc.args); err == nil {
				t.Errorf("Parse(%v) expected error, got nil", tc.args)
			}
		})
	}
}

func TestParseBenchVerifyColab(t *testing.T) {
	t.Parallel()

	cmd, err := cli.Parse([]string{"bench", "--target", "colab", "--accelerator", "H100", "--warmup", "0", "--runs", "3", "--timeout", "5m", "--out", "audit.txt", "-q", "--json", "100", "1000"})
	if err != nil {
		t.Fatalf("bench valid parse failed: %v", err)
	}
	if cmd.Bench.Warmup != 0 || cmd.Bench.Runs != 3 || cmd.Bench.Timeout != 5*time.Minute || len(cmd.Bench.Ns) != 2 {
		t.Fatalf("unexpected bench config: %+v", cmd.Bench)
	}

	for _, bad := range [][]string{
		{"bench"},
		{"bench", "--export-bin", "x", "10"},
		{"bench", "--zstd", "10"},
		{"bench", "--export-unknown", "x", "10"},
		{"bench", "--warmup", "-1", "10"},
		{"bench", "--runs", "0", "10"},
		{"bench", "--out", "", "10"},
		{"bench", "--runs", "bad", "10"},
		{"bench", "10", "bad"},
	} {
		if _, pErr := cli.Parse(bad); pErr == nil {
			t.Errorf("bench Parse(%v) expected error", bad)
		}
	}

	vCmd, err := cli.Parse([]string{"verify", "--parity", "--fibcpu-bin", "/tmp/fibcalc", "--json", "-q", "test.fibc"})
	if err != nil {
		t.Fatalf("verify valid parse failed: %v", err)
	}
	if !vCmd.Verify.Parity || vCmd.Verify.File != "test.fibc" || !vCmd.Quiet || !vCmd.JSON {
		t.Fatalf("unexpected verify config: %+v", vCmd.Verify)
	}

	for _, bad := range [][]string{
		{"verify"},
		{"verify", "a.fibc", "b.fibc"},
		{"verify", "--parity", "--no-fibcpu", "a.fibc"},
		{"verify", "--fibcpu-bin", "/tmp/f", "--no-fibcpu", "a.fibc"},
		{"verify", "--precision", "0", "a.fibc"},
		{"verify", "--precision", "35", "a.fibc"},
		{"verify", "--parity=true", "a.fibc"},
		{"verify", "--bogus", "a.fibc"},
		{"verify", "--", ""},
	} {
		if _, pErr := cli.Parse(bad); pErr == nil {
			t.Errorf("verify Parse(%v) expected error", bad)
		}
	}

	listCases := []struct {
		name     string
		args     []string
		wantMode string
		wantFmt  string
		wantPrec int
	}{
		{"single N defaults to 0..N none", []string{"list", "100"}, cli.ListModeRange, cli.ListFormatNone, 7},
		{"explicit range bin export", []string{"list", "--format", "bin", "--export-bin", "out.fibc", "--json", "10..20"}, cli.ListModeRange, cli.ListFormatBin, 7},
		{"explicit values with --sci and precision", []string{"list", "--sci", "--precision", "12", "10,100,1000"}, cli.ListModeValues, cli.ListFormatSci, 12},
		{"export-bin implies bin", []string{"list", "--export-bin", "seq.fibc", "0..5"}, cli.ListModeRange, cli.ListFormatBin, 7},
		{"raw bin stdout", []string{"list", "--format=bin", "5"}, cli.ListModeRange, cli.ListFormatBin, 7},
	}
	for _, tc := range listCases {
		lCmd, lErr := cli.Parse(tc.args)
		if lErr != nil {
			t.Errorf("list Parse(%v) unexpected error: %v", tc.args, lErr)
			continue
		}
		if lCmd.Action != cli.ActionList || lCmd.List.Mode != tc.wantMode || lCmd.List.Format != tc.wantFmt || lCmd.List.Precision != tc.wantPrec {
			t.Errorf("list Parse(%v) = %+v", tc.args, lCmd.List)
		}
	}
	for _, bad := range [][]string{
		{"list"},
		{"list", "10", "20"},
		{"list", ""},
		{"list", "20..10"},
		{"list", "1..2..3"},
		{"list", "1..2,3"},
		{"list", "1,,2"},
		{"list", "a..b"},
		{"list", "1..b"},
		{"list", "--format", "dec", "10"},
		{"list", "--sci=true", "10"},
		{"list", "--sci", "--format", "bin", "10"},
		{"list", "--export-bin", "out.fibc", "--sci", "10"},
		{"list", "--export-bin", "out.fibc", "--format", "none", "10"},
		{"list", "--json", "--sci", "10"},
		{"list", "--json", "--format", "bin", "10"},
		{"list", "--precision", "0", "10"},
		{"list", "--bogus", "10"},
	} {
		if _, pErr := cli.Parse(bad); pErr == nil {
			t.Errorf("list Parse(%v) expected error", bad)
		}
	}

	for _, okColab := range [][]string{
		{"colab", "status", "--json", "-q"},
		{"colab", "--colab-config", "/tmp/c", "usage"},
		{"colab", "--yes", "stop-all"},
		{"colab", "doctor", "--check-mcp", "--json"},
	} {
		if _, pErr := cli.Parse(okColab); pErr != nil {
			t.Errorf("colab Parse(%v) unexpected error: %v", okColab, pErr)
		}
	}

	for _, bad := range [][]string{
		{"colab"},
		{"colab", "unknown"},
		{"colab", "status", "extra"},
		{"colab", "status", "--yes"},
		{"colab", "status", "--check-mcp"},
		{"colab", "stop-all", "--check-mcp"},
		{"colab", "doctor", "--yes"},
		{"colab", "--yes=true", "stop-all"},
		{"colab", "--bogus", "status"},
	} {
		if _, pErr := cli.Parse(bad); pErr == nil {
			t.Errorf("colab Parse(%v) expected error", bad)
		}
	}

	if os.PathSeparator == '\\' {
		t.Log("windows separator active")
	}
}
