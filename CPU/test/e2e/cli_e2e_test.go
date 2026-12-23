package e2e

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// sharedBinPath holds the path to the binary compiled by TestMain, and
// sharedBuildErr the failure if it could not be built.
var (
	sharedBinPath  string
	sharedBuildErr error
)

// TestMain compiles the binary once, into a directory of its own, and removes
// it afterwards.
//
// This is the case the book allows TestMain for (ch. 7, p. 212): genuine shared
// setup that every test in the package needs and that must not run twice. The
// directory is what changed (audit TST-06). The build used to go to a FIXED
// path — os.TempDir()/fibcalc_e2e_test — so two concurrent `go test` runs, two
// terminals or two working trees, raced to write and execute the same file. The
// book's rule is unqualified: do not write to /tmp or fixed locations.
//
// t.TempDir() is not available here because the directory has to outlive any
// single test and be created before the first one runs.
func TestMain(m *testing.M) {
	flag.Parse()
	if testing.Short() {
		os.Exit(m.Run())
	}

	dir, err := os.MkdirTemp("", "fibcalc-e2e-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "e2e: cannot create a build directory: %v\n", err)
		os.Exit(1)
	}

	binName := "fibcalc_e2e_test"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	sharedBinPath = filepath.Join(dir, binName)

	cmd := exec.Command("go", "build", "-o", sharedBinPath, "./cmd/fibcalc")
	cmd.Dir = "../.."
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	sharedBuildErr = cmd.Run()

	code := m.Run()

	// Remove the whole directory, not just the binary: os.MkdirTemp made it,
	// nothing else writes into it.
	if err := os.RemoveAll(dir); err != nil {
		fmt.Fprintf(os.Stderr, "e2e: cannot remove %s: %v\n", dir, err)
	}
	os.Exit(code)
}

// buildBinary returns the path to the binary TestMain compiled.
func buildBinary(t *testing.T) string {
	t.Helper()
	if sharedBuildErr != nil {
		t.Fatalf("Failed to build fibcalc: %v", sharedBuildErr)
	}
	return sharedBinPath
}

// skipShortE2E skips heavy end-to-end tests under `go test -short`.
// A-15: these tests compile the binary and spawn subprocesses; running them
// in -short (used by fast CI smoke and `make test-short`) is wasteful and
// makes the short suite sensitive to build/disk latency.
func skipShortE2E(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("e2e: heavy build+subprocess test skipped in -short mode (A-15)")
	}
}

// TestCLI_E2E verifies the built binary functions correctly
func TestCLI_E2E(t *testing.T) {
	t.Parallel()
	skipShortE2E(t)
	binPath := buildBinary(t)

	tests := []struct {
		name     string
		args     []string
		wantOut  string // substring match (case-insensitive)
		wantCode int
	}{
		{
			name:     "Basic Calculation",
			args:     []string{"-n", "10", "-c"}, // -c to show O(1) scientific result
			wantOut:  "5.500000e+01",
			wantCode: 0,
		},
		{
			name:     "Help",
			args:     []string{"--help"},
			wantOut:  "usage", // Case-insensitive pattern
			wantCode: 0,
		},
		{
			name:     "All Algorithms Comparison",
			args:     []string{"-n", "100", "--algo", "all", "-c"},
			wantOut:  "F(100)",
			wantCode: 0,
		},
		{
			name:     "Quiet Mode",
			args:     []string{"-n", "10", "--quiet", "-c"},
			wantOut:  "5.500000e+01",
			wantCode: 0,
		},
		{
			name:     "Very Short Timeout",
			args:     []string{"-n", "10000000", "--timeout", "1ms"},
			wantOut:  "", // may produce error output on stderr
			wantCode: 2,  // non-zero exit code expected (timeout error)
		},
		{
			name:     "Invalid N Zero",
			args:     []string{"-n", "0", "-c"},
			wantOut:  "F(0)",
			wantCode: 0,
		},
		{
			name:     "Large N",
			args:     []string{"-n", "1000", "-c"},
			wantOut:  "F(1000)",
			wantCode: 0,
		},
		{
			name:     "Version Flag",
			args:     []string{"--version"},
			wantOut:  "fibcalc",
			wantCode: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cmd := exec.Command(binPath, tt.args...)
			cmd.Env = append(os.Environ(), "NO_COLOR=1")
			output, err := cmd.CombinedOutput()

			outStr := string(output)

			if tt.wantCode == 0 {
				if err != nil {
					t.Errorf("Command failed unexpectedly: %v\nOutput: %s", err, outStr)
				}
			} else {
				// Expect a non-zero exit code
				if err == nil {
					t.Errorf("Expected non-zero exit code, but command succeeded.\nOutput: %s", outStr)
				} else if exitErr, ok := err.(*exec.ExitError); ok {
					// A-15: exit codes are a stable contract (internal/apperrors:
					// ExitErrorTimeout=2). Assert exactly instead of accepting
					// any non-zero, so a mapping regression is caught.
					if exitErr.ExitCode() != tt.wantCode {
						t.Errorf("Exit code mismatch: got %d, want %d\nOutput: %s",
							exitErr.ExitCode(), tt.wantCode, outStr)
					}
				}
				// err != nil but not ExitError is also acceptable (e.g., signal kill)
			}

			// Check output substring (skip check if wantOut is empty)
			if tt.wantOut != "" {
				if !strings.Contains(strings.ToLower(outStr), strings.ToLower(tt.wantOut)) {
					t.Errorf("Output missing expected string.\nExpected: %q\nGot:\n%s", tt.wantOut, outStr)
				}
			}
		})
	}
}

// TestCLI_InvalidFlags verifies that invalid flags produce non-zero exit codes.
func TestCLI_InvalidFlags(t *testing.T) {
	t.Parallel()
	skipShortE2E(t)
	binPath := buildBinary(t)

	tests := []struct {
		name string
		args []string
	}{
		{
			name: "Invalid Algorithm",
			args: []string{"-n", "10", "--algo", "nonexistent"},
		},
		{
			name: "Negative Timeout",
			args: []string{"-n", "10", "--timeout", "-1s"},
		},
		{
			name: "Unknown Flag",
			args: []string{"--not-a-real-flag"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cmd := exec.Command(binPath, tt.args...)
			cmd.Env = append(os.Environ(), "NO_COLOR=1")
			output, err := cmd.CombinedOutput()
			outStr := string(output)

			if err == nil {
				t.Errorf("Expected non-zero exit code for invalid flags, but command succeeded.\nOutput: %s", outStr)
				return
			}
			// Verify it's a non-zero exit code (config errors should be non-zero)
			if exitErr, ok := err.(*exec.ExitError); ok {
				if exitErr.ExitCode() == 0 {
					t.Errorf("Expected non-zero exit code, got 0.\nOutput: %s", outStr)
				}
			} else {
				t.Fatalf("Expected *exec.ExitError, got %T: %v\nOutput: %s", err, err, outStr)
			}
		})
	}
}

// TestCLI_OutputFile verifies that --output creates a file containing the result.
func TestCLI_OutputFile(t *testing.T) {
	t.Parallel()
	skipShortE2E(t)
	binPath := buildBinary(t)

	tmpDir := t.TempDir()
	outFile := filepath.Join(tmpDir, "result.txt")

	cmd := exec.Command(binPath, "-n", "50", "--output", outFile, "-c")
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Command failed: %v\nOutput: %s", err, string(output))
	}

	// Verify the output file was created
	info, err := os.Stat(outFile)
	if err != nil {
		t.Fatalf("Output file was not created: %v", err)
	}
	if info.Size() == 0 {
		t.Fatal("Output file is empty")
	}

	// Read file contents and verify it contains the result
	content, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("Failed to read output file: %v", err)
	}
	contentStr := string(content)

	// F(50) is 1.258627e+10
	if !strings.Contains(contentStr, "1.258627e+10") {
		t.Errorf("Output file does not contain expected O(1) scientific result.\nGot:\n%s", contentStr)
	}
	if !strings.Contains(contentStr, "F(50)") {
		t.Errorf("Output file does not contain F(50) header.\nGot:\n%s", contentStr)
	}
}

// TestCLI_TimeoutLargeN verifies that a very short timeout with a huge N triggers timeout behavior.
func TestCLI_TimeoutLargeN(t *testing.T) {
	t.Parallel()
	skipShortE2E(t)
	binPath := buildBinary(t)

	// Use an extremely large N with a very short timeout to guarantee timeout.
	// On a 32-bit target F(999999999) is refused before it starts (exit 4):
	// its memory estimate exceeds the 4 GiB address space. F(10^8) still fits.
	n := "999999999"
	if strconv.IntSize == 32 {
		n = "100000000"
	}
	cmd := exec.Command(binPath, "-n", n, "--timeout", "1ms")
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	_, err := cmd.CombinedOutput()

	if err == nil {
		t.Error("Expected non-zero exit code for timeout, but command succeeded")
		return
	}

	if exitErr, ok := err.(*exec.ExitError); ok {
		// A-15: timeout maps to ExitErrorTimeout=2 (internal/apperrors). Assert it.
		if exitErr.ExitCode() != 2 {
			t.Errorf("Timeout exit code: got %d, want 2 (ExitErrorTimeout)", exitErr.ExitCode())
		}
	} else {
		t.Fatalf("Expected *exec.ExitError on timeout, got %T: %v", err, err)
	}
}

// TestCLI_Completion verifies that shell completion scripts are generated for all supported shells.
func TestCLI_Completion(t *testing.T) {
	t.Parallel()
	skipShortE2E(t)
	binPath := buildBinary(t)

	shells := []struct {
		name    string
		shell   string
		wantOut string // substring to verify in the completion output
	}{
		{
			name:    "Bash",
			shell:   "bash",
			wantOut: "complete",
		},
		{
			name:    "Zsh",
			shell:   "zsh",
			wantOut: "compdef",
		},
		{
			name:    "Fish",
			shell:   "fish",
			wantOut: "complete -c fibcalc",
		},
		{
			name:    "PowerShell",
			shell:   "powershell",
			wantOut: "Register-ArgumentCompleter",
		},
	}

	for _, tt := range shells {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cmd := exec.Command(binPath, "--completion", tt.shell)
			cmd.Env = append(os.Environ(), "NO_COLOR=1")
			output, err := cmd.CombinedOutput()
			outStr := string(output)

			if err != nil {
				t.Errorf("Completion generation failed for %s: %v\nOutput: %s", tt.shell, err, outStr)
				return
			}

			if strings.TrimSpace(outStr) == "" {
				t.Errorf("Completion output for %s is empty", tt.shell)
				return
			}

			if !strings.Contains(outStr, tt.wantOut) {
				t.Errorf("Completion output for %s missing expected string %q.\nGot:\n%s", tt.shell, tt.wantOut, outStr)
			}
		})
	}
}

// TestCLI_FormatsAndLists verifies canonical FIBC v1 binary output, O(1)
// scientific notation with configurable precision, and list/range streaming.
func TestCLI_FormatsAndLists(t *testing.T) {
	t.Parallel()
	skipShortE2E(t)
	binPath := buildBinary(t)

	t.Run("Single FIBC v1 binary frame", func(t *testing.T) {
		t.Parallel()
		cmd := exec.Command(binPath, "-n", "100", "-algo", "fast", "-format", "bin", "-q")
		cmd.Env = append(os.Environ(), "NO_COLOR=1")
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("command failed: %v", err)
		}
		if len(out) != 40 || string(out[:4]) != "FIBC" {
			t.Fatalf("unexpected FIBC v1 frame for F(100): len=%d magic=%q", len(out), string(out[:min(4, len(out))]))
		}
	})

	t.Run("List contiguous 0..5 sci", func(t *testing.T) {
		t.Parallel()
		cmd := exec.Command(binPath, "-list", "5", "-format", "sci", "-q")
		cmd.Env = append(os.Environ(), "NO_COLOR=1")
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("command failed: %v", err)
		}
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		want := []string{"0", "1.000000e+00", "1.000000e+00", "2.000000e+00", "3.000000e+00", "5.000000e+00"}
		if len(lines) != len(want) {
			t.Fatalf("got %d lines, want %d: %q", len(lines), len(want), lines)
		}
		for i := range want {
			if strings.TrimSpace(lines[i]) != want[i] {
				t.Errorf("line %d = %q, want %q", i, lines[i], want[i])
			}
		}
	})

	t.Run("Range A..B and arbitrary list", func(t *testing.T) {
		t.Parallel()
		cmd := exec.Command(binPath, "-range", "10..12", "-format", "sci", "-precision", "3", "-q")
		cmd.Env = append(os.Environ(), "NO_COLOR=1")
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("range failed: %v", err)
		}
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		if len(lines) != 3 || strings.TrimSpace(lines[0]) != "5.50e+01" || strings.TrimSpace(lines[2]) != "1.44e+02" {
			t.Errorf("unexpected range output: %q", lines)
		}

		cmd2 := exec.Command(binPath, "-list", "0,10,93", "-format", "bin", "-q")
		cmd2.Env = append(os.Environ(), "NO_COLOR=1")
		binOut, err := cmd2.Output()
		if err != nil {
			t.Fatalf("arbitrary list bin failed: %v", err)
		}
		// F(0): 24B, F(10): 32B, F(93): 32B => 88 bytes total
		if len(binOut) != 88 || string(binOut[:4]) != "FIBC" {
			t.Errorf("unexpected concatenated FIBC stream len=%d, want 88", len(binOut))
		}
	})

	t.Run("Invalid precision and list rejected", func(t *testing.T) {
		t.Parallel()
		for _, args := range [][]string{
			{"-n", "10", "-precision", "0"},
			{"-n", "10", "-precision", "35"},
			{"-n", "010", "-algo", "fast", "-q"},
			{"-n", "0x10", "-algo", "fast", "-q"},
			{"-n", "+5", "-algo", "fast", "-q"},
			{"-n", " 5 ", "-algo", "fast", "-q"},
			{"-n", "1_000", "-algo", "fast", "-q"},
			{"-n", "1e9", "-algo", "fast", "-q"},
			{"-list", "10..5"},
			{"-list", "010"},
			{"-list", " 5 , 6 "},
			{"-list", "5,5,10"},
			{"-list", "10", "-range", "0..10"},
		} {
			cmd := exec.Command(binPath, args...)
			cmd.Env = append(os.Environ(), "NO_COLOR=1")
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Errorf("expected config error for %v, got exit 0 (out=%q)", args, string(out))
				continue
			}
			if exitErr, ok := err.(*exec.ExitError); !ok || exitErr.ExitCode() != 4 {
				t.Errorf("args %v: expected exit code 4, got %v (out=%q)", args, err, string(out))
			}
		}
	})
}

// TestCLI_EnvOverrides verifies the documented configuration priority
// (CLI flags > FIBCALC_* environment variables > defaults) through the real
// binary, and that a malformed override is rejected loudly rather than
// silently falling back to the default.
func TestCLI_EnvOverrides(t *testing.T) {
	t.Parallel()
	skipShortE2E(t)
	binPath := buildBinary(t)

	t.Run("Env N Applies When Flag Absent", func(t *testing.T) {
		t.Parallel()
		cmd := exec.Command(binPath, "--quiet", "-c")
		cmd.Env = append(os.Environ(), "NO_COLOR=1", "FIBCALC_N=12")
		output, err := cmd.CombinedOutput()
		outStr := strings.TrimSpace(string(output))
		if err != nil {
			t.Fatalf("Command failed unexpectedly: %v\nOutput: %s", err, outStr)
		}
		if outStr != "1.440000e+02" { // F(12) = 144
			t.Errorf("Expected F(12)=1.440000e+02 from FIBCALC_N override, got: %q", outStr)
		}
	})

	t.Run("CLI Flag Wins Over Env", func(t *testing.T) {
		t.Parallel()
		cmd := exec.Command(binPath, "-n", "10", "--quiet", "-c")
		cmd.Env = append(os.Environ(), "NO_COLOR=1", "FIBCALC_N=12")
		output, err := cmd.CombinedOutput()
		outStr := strings.TrimSpace(string(output))
		if err != nil {
			t.Fatalf("Command failed unexpectedly: %v\nOutput: %s", err, outStr)
		}
		if outStr != "5.500000e+01" { // F(10) = 55: CLI takes priority
			t.Errorf("Expected F(10)=5.500000e+01 (CLI > env), got: %q", outStr)
		}
		if strings.Contains(outStr, "1.44") {
			t.Errorf("Env override leaked through despite explicit -n flag, got: %q", outStr)
		}
	})

	t.Run("Malformed Env Value Is Rejected", func(t *testing.T) {
		t.Parallel()
		for _, badVal := range []string{"notanumber", "010", "0x10", "+5"} {
			cmd := exec.Command(binPath, "--quiet")
			cmd.Env = append(os.Environ(), "NO_COLOR=1", "FIBCALC_N="+badVal)
			output, err := cmd.CombinedOutput()
			if err == nil {
				t.Errorf("Expected non-zero exit code for malformed FIBCALC_N=%q.\nOutput: %s", badVal, string(output))
			}
		}
	})
}

// TestCLI_CompareMode verifies running specific algorithms with --algo flag.
func TestCLI_CompareMode(t *testing.T) {
	t.Parallel()
	skipShortE2E(t)
	binPath := buildBinary(t)

	tests := []struct {
		name     string
		args     []string
		wantOut  string
		wantCode int
	}{
		{
			name:     "Fast Doubling Only",
			args:     []string{"-n", "50", "--algo", "fast", "-c"},
			wantOut:  "1.258627e+10",
			wantCode: 0,
		},
		{
			name:     "Matrix Only",
			args:     []string{"-n", "50", "--algo", "matrix", "-c"},
			wantOut:  "1.258627e+10",
			wantCode: 0,
		},
		{
			name:     "FFT Only",
			args:     []string{"-n", "50", "--algo", "fft", "-c"},
			wantOut:  "1.258627e+10",
			wantCode: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cmd := exec.Command(binPath, tt.args...)
			cmd.Env = append(os.Environ(), "NO_COLOR=1")
			output, err := cmd.CombinedOutput()
			outStr := string(output)

			if tt.wantCode == 0 {
				if err != nil {
					t.Errorf("Command failed unexpectedly: %v\nOutput: %s", err, outStr)
					return
				}
			}

			if tt.wantOut != "" {
				if !strings.Contains(outStr, tt.wantOut) {
					t.Errorf("Output missing expected string.\nExpected: %q\nGot:\n%s", tt.wantOut, outStr)
				}
			}
		})
	}
}

// TestCLI_VersionDetails verifies the version output contains expected fields.
func TestCLI_VersionDetails(t *testing.T) {
	t.Parallel()
	skipShortE2E(t)
	binPath := buildBinary(t)

	cmd := exec.Command(binPath, "--version")
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	output, err := cmd.CombinedOutput()
	outStr := string(output)

	if err != nil {
		t.Fatalf("Version command failed: %v\nOutput: %s", err, outStr)
	}

	// Version output should contain these fields
	expected := []string{
		"fibcalc",
		"Go version:",
		"OS/Arch:",
	}
	for _, want := range expected {
		if !strings.Contains(outStr, want) {
			t.Errorf("Version output missing %q.\nGot:\n%s", want, outStr)
		}
	}
}

// TestMemoryLimitValidatedOnEveryMode pins audit M-02. --memory-limit used to
// be parsed only by app.validateMemoryBudget, so a malformed limit could be
// silently ignored on modes that bypassed it. Validation now happens at parse
// time across full calculation, list, and format modes, returning a
// configuration error (exit 4) whatever mode it is combined with.
func TestMemoryLimitValidatedOnEveryMode(t *testing.T) {
	skipShortE2E(t)
	binPath := buildBinary(t)

	tests := []struct {
		name string
		args []string
	}{
		{"ListWithBadLimit", []string{"-list", "100", "--memory-limit", "4GB"}},
		{"FullCalculationWithBadLimit", []string{"-n", "100", "--memory-limit", "4GB"}},
		{"InvalidFormat", []string{"-n", "100", "--format", "decimal"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cmd := exec.Command(binPath, tt.args...)
			cmd.Env = append(os.Environ(), "NO_COLOR=1")
			output, err := cmd.CombinedOutput()
			if cmd.ProcessState == nil {
				t.Fatalf("process failed to start: %v\nOutput: %s", err, string(output))
			}

			code := cmd.ProcessState.ExitCode()
			if code != 4 {
				t.Errorf("got exit %d, want 4 (config error)\nOutput: %s", code, string(output))
			}
		})
	}

	t.Run("WellFormedLimitIsAccepted", func(t *testing.T) {
		t.Parallel()
		cmd := exec.Command(binPath, "-n", "100", "--memory-limit", "4G", "-format", "sci", "--quiet")
		cmd.Env = append(os.Environ(), "NO_COLOR=1")
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("a well-formed limit must not fail: %v\nOutput: %s", err, string(output))
		}
		if got := strings.TrimSpace(string(output)); got != "3.542248e+20" {
			t.Errorf("got %q, want 3.542248e+20", got)
		}
	})

	t.Run("HostMemoryGuardRejectsUnboundedN", func(t *testing.T) {
		t.Parallel()
		cmd := exec.Command(binPath, "-n", "1000000000000000", "-algo", "fast", "--quiet")
		cmd.Env = append(os.Environ(), "NO_COLOR=1")
		output, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("expected host RAM guard to reject n=1e15, got exit 0 (out=%q)", string(output))
		}
		if exitErr, ok := err.(*exec.ExitError); !ok || exitErr.ExitCode() != 4 {
			t.Errorf("expected exit 4 (memory/config error), got %v\nOutput: %s", err, string(output))
		}
	})

	t.Run("ForgedCalibrationProfileIgnored", func(t *testing.T) {
		t.Parallel()
		profilePath := filepath.Join(t.TempDir(), "forged-profile.json")
		forged := `{"cpu_model":"test","num_cpu":4,"go_arch":"amd64","go_os":"linux","go_version":"go1.27.5","word_size":64,"parallel_threshold":4096,"fft_threshold":500000,"strassen_threshold":3072,"confidence":-99.5}`
		if err := os.WriteFile(profilePath, []byte(forged), 0o600); err != nil {
			t.Fatalf("write forged profile: %v", err)
		}
		cmd := exec.Command(binPath, "-n", "100", "-algo", "fast", "-format", "sci", "--quiet", "--calibration-profile", profilePath)
		cmd.Env = append(os.Environ(), "NO_COLOR=1")
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("forged calibration profile should be safely ignored, got %v\nOutput: %s", err, string(output))
		}
		if got := strings.TrimSpace(string(output)); got != "3.542248e+20" {
			t.Errorf("got %q, want 3.542248e+20", got)
		}
	})
}
