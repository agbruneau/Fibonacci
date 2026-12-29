package main

import (
	"bytes"
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

// --- Unit tests calling run() directly (instrumented for coverage) ---

func TestRun_Version(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
	}{
		{"long flag", []string{"fibcalc", "--version"}},
		{"short flag", []string{"fibcalc", "-V"}},
		{"dash flag", []string{"fibcalc", "-version"}},
		{"version with other args", []string{"fibcalc", "-n", "100", "--version"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			if code := run(tt.args, &stdout, &stderr); code != 0 {
				t.Errorf("Expected exit code 0, got %d", code)
			}
			out := stdout.String()
			if !strings.Contains(out, "fibcalc") {
				t.Errorf("Version output should contain 'fibcalc', got:\n%s", out)
			}
			if !strings.Contains(out, "Commit:") {
				t.Errorf("Version output should contain 'Commit:', got:\n%s", out)
			}
			if !strings.Contains(out, "Go version:") {
				t.Errorf("Version output should contain 'Go version:', got:\n%s", out)
			}
			if !strings.Contains(out, "OS/Arch:") {
				t.Errorf("Version output should contain 'OS/Arch:', got:\n%s", out)
			}
		})
	}
}

func TestRun_Help(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
	}{
		{"long flag", []string{"fibcalc", "--help"}},
		{"short flag", []string{"fibcalc", "-h"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			if code := run(tt.args, &stdout, &stderr); code != 0 {
				t.Errorf("Expected exit code 0, got %d", code)
			}
			// Help text goes to stderr via flag package
			combined := stdout.String() + stderr.String()
			lower := strings.ToLower(combined)
			if !strings.Contains(lower, "usage") {
				t.Errorf("Help output should contain 'usage', got:\n%s", combined)
			}
		})
	}
}

func TestRun_InvalidFlag(t *testing.T) {
	t.Parallel()
	var stdout, stderr bytes.Buffer
	if code := run([]string{"fibcalc", "--invalid-flag-xyz"}, &stdout, &stderr); code != 4 {
		t.Errorf("Expected exit code 4 (config), got %d", code)
	}
}

func TestRun_ConfigErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		args       []string
		wantStderr string
	}{
		{"unknown flag", []string{"fibcalc", "--invalid-flag-xyz"}, "flag provided but not defined"},
		{"negative n", []string{"fibcalc", "-n=-5"}, "invalid value"},
		{"n overflows uint64", []string{"fibcalc", "-n", "18446744073709551616"}, "invalid value"},
		{"malformed timeout", []string{"fibcalc", "-timeout", "potato"}, "invalid value"},
		{"zero timeout", []string{"fibcalc", "-timeout", "0s"}, "timeout value must be strictly positive"},
		{"unknown algorithm", []string{"fibcalc", "--algo", "bogus"}, "unrecognized algorithm"},
		{"unknown gc-control mode", []string{"fibcalc", "--gc-control", "bogus"}, "unrecognized gc-control mode"},
		{"invalid format", []string{"fibcalc", "--format", "bogus"}, "unrecognized format"},
		{"invalid precision zero", []string{"fibcalc", "--precision", "0"}, "precision must be between"},
		{"invalid precision too high", []string{"fibcalc", "--precision", "35"}, "precision must be between"},
		{"mutually exclusive list and range", []string{"fibcalc", "--list", "10", "--range", "0..10"}, "mutually exclusive"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			if code := run(tt.args, &stdout, &stderr); code != 4 {
				t.Errorf("Expected exit code 4 (config), got %d", code)
			}
			if !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Errorf("stderr should contain %q, got:\n%s", tt.wantStderr, stderr.String())
			}
		})
	}
}

// TestRun_TimeoutExitCode verifies that a deadline expiring before the
// calculation completes surfaces as POSIX code 2 rather than a generic error.
// Not parallel: run() mutates process-global theme state via ui.InitTheme.
func TestRun_TimeoutExitCode(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"fibcalc", "-n", "10000000", "--algo", "fast", "-timeout", "1ns", "--quiet"}, &stdout, &stderr)

	if code != 2 {
		t.Fatalf("Expected exit code 2, got %d. stdout:\n%s\nstderr:\n%s",
			code, stdout.String(), stderr.String())
	}
}

func TestRun_EmptyArgs(t *testing.T) {
	// Empty args must not panic on args[1:]. Pass --version? No, verify empty
	// args runs cleanly or returns without panicking (use -n via nil slice?
	// Empty slice runs default N=100M which is slow, so assert HasVersionFlag
	// guard via single-element args ["fibcalc", "--help"] and nil check).
	var stdout, stderr bytes.Buffer
	code := run([]string{"fibcalc", "--help"}, &stdout, &stderr)
	if code != 0 {
		t.Errorf("Expected exit code 0 for --help, got %d", code)
	}
	// Verify empty slice with canceled env fails cleanly instead of panicking.
	t.Setenv("FIBCALC_N", "not-a-number")
	code = run(nil, &stdout, &stderr)
	if code != 4 {
		t.Errorf("Expected exit code 4 for empty args with invalid env, got %d", code)
	}
}

func TestRun_Calculation(t *testing.T) {
	// Not parallel: run() calls ui.InitTheme, which mutates global theme state.
	t.Run("small N with show-value", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := run([]string{"fibcalc", "-n", "10", "-c"}, &stdout, &stderr)

		if code != 0 {
			t.Errorf("Expected exit code 0, got %d. Output:\n%s", code, stdout.String())
		}
		if !strings.Contains(stdout.String(), "5.500000e+01") {
			t.Errorf("Output should contain O(1) scientific 5.500000e+01, got:\n%s", stdout.String())
		}
	})

	t.Run("quiet mode", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := run([]string{"fibcalc", "-n", "10", "--quiet"}, &stdout, &stderr)

		if code != 0 {
			t.Errorf("Expected exit code 0, got %d. Output:\n%s", code, stdout.String())
		}
		if strings.TrimSpace(stdout.String()) != "5.500000e+01" {
			t.Errorf("Quiet output should be '5.500000e+01', got:\n%s", stdout.String())
		}
	})

	t.Run("specific algorithms", func(t *testing.T) {
		for _, algo := range []string{"fast", "matrix", "fft"} {
			t.Run(algo, func(t *testing.T) {
				var stdout, stderr bytes.Buffer
				code := run([]string{"fibcalc", "-n", "10", "--algo", algo, "--quiet"}, &stdout, &stderr)

				if code != 0 {
					t.Errorf("Expected exit code 0 for algo %s, got %d", algo, code)
				}
				if strings.TrimSpace(stdout.String()) != "5.500000e+01" {
					t.Errorf("Output for algo %s should be '5.500000e+01', got:\n%s", algo, stdout.String())
				}
			})
		}
	})

	t.Run("all algorithms comparison", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := run([]string{"fibcalc", "-n", "10", "--algo", "all"}, &stdout, &stderr)

		if code != 0 {
			t.Errorf("Expected exit code 0, got %d. Output:\n%s", code, stdout.String())
		}
		lower := strings.ToLower(stdout.String())
		if !strings.Contains(lower, "comparison") || !strings.Contains(lower, "success") {
			t.Errorf("Comparison output should contain 'comparison' and 'success', got:\n%s", stdout.String())
		}
	})
}

func TestRun_Completion(t *testing.T) {
	t.Parallel()

	t.Run("bash completion", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		code := run([]string{"fibcalc", "--completion", "bash"}, &stdout, &stderr)

		if code != 0 {
			t.Errorf("Expected exit code 0, got %d", code)
		}
		lower := strings.ToLower(stdout.String())
		if !strings.Contains(lower, "bash") && !strings.Contains(lower, "complete") && !strings.Contains(lower, "fibcalc") {
			t.Errorf("Bash completion output seems invalid, got:\n%s", stdout.String())
		}
	})

	t.Run("invalid shell", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		code := run([]string{"fibcalc", "--completion", "invalid-shell"}, &stdout, &stderr)

		if code == 0 {
			t.Error("Expected non-zero exit code for invalid shell completion")
		}
	})
}

// --- Subprocess tests for os.Exit behavior in main() ---

// testBinaryPath builds the binary once and returns its path.
func testBinaryPath(t *testing.T) string {
	t.Helper()
	binName := "fibcalc_test_bin"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := t.TempDir() + "/" + binName

	cmd := exec.Command("go", "build", "-o", binPath, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Failed to build test binary: %v\n%s", err, out)
	}
	return binPath
}

// runBinary executes the built binary with the given args and returns
// combined stdout+stderr output and the exit code.
func runBinary(t *testing.T, binPath string, args ...string) (output string, exitCode int) {
	t.Helper()
	cmd := exec.Command(binPath, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			t.Fatalf("Unexpected error running binary: %v", err)
		}
	}
	return string(out), exitCode
}

func TestMain_ExitCodes(t *testing.T) {
	t.Parallel()
	bin := testBinaryPath(t)

	t.Run("version exits 0", func(t *testing.T) {
		t.Parallel()
		_, code := runBinary(t, bin, "--version")
		if code != 0 {
			t.Errorf("Expected exit code 0, got %d", code)
		}
	})

	t.Run("help exits 0", func(t *testing.T) {
		t.Parallel()
		_, code := runBinary(t, bin, "--help")
		if code != 0 {
			t.Errorf("Expected exit code 0, got %d", code)
		}
	})

	t.Run("invalid flag exits 4", func(t *testing.T) {
		t.Parallel()
		_, code := runBinary(t, bin, "--invalid-flag-xyz")
		if code != 4 {
			t.Errorf("Expected exit code 4 (config), got %d", code)
		}
	})

	t.Run("successful calculation exits 0", func(t *testing.T) {
		t.Parallel()
		_, code := runBinary(t, bin, "-n", "10", "--quiet")
		if code != 0 {
			t.Errorf("Expected exit code 0, got %d", code)
		}
	})

	t.Run("negative n exits 4", func(t *testing.T) {
		t.Parallel()
		out, code := runBinary(t, bin, "-n=-5")
		if code != 4 {
			t.Errorf("Expected exit code 4 (config), got %d. Output:\n%s", code, out)
		}
		if !strings.Contains(out, "invalid value") {
			t.Errorf("Output should report the invalid value, got:\n%s", out)
		}
	})

	t.Run("zero timeout exits 4", func(t *testing.T) {
		t.Parallel()
		out, code := runBinary(t, bin, "-timeout", "0s")
		if code != 4 {
			t.Errorf("Expected exit code 4 (config), got %d. Output:\n%s", code, out)
		}
		if !strings.Contains(out, "timeout value must be strictly positive") {
			t.Errorf("Output should report the timeout configuration error, got:\n%s", out)
		}
	})

	t.Run("unknown algorithm exits 4", func(t *testing.T) {
		t.Parallel()
		out, code := runBinary(t, bin, "--algo", "bogus")
		if code != 4 {
			t.Errorf("Expected exit code 4 (config), got %d. Output:\n%s", code, out)
		}
		if !strings.Contains(out, "unrecognized algorithm") {
			t.Errorf("Output should report the unknown algorithm, got:\n%s", out)
		}
	})

	t.Run("runtime timeout exits 2", func(t *testing.T) {
		t.Parallel()
		out, code := runBinary(t, bin, "-n", "10000000", "--algo", "fast", "-timeout", "1ns", "--quiet")
		if code != 2 {
			t.Errorf("Expected exit code 2 (timeout), got %d. Output:\n%s", code, out)
		}
	})
}

func TestFibCalcMachineStderrErrorLine(t *testing.T) {
	t.Run("early failure with -machine flag", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := run([]string{"fibcalc", "-machine", "--algo", "bogus"}, &stdout, &stderr)
		if code != 4 {
			t.Fatalf("exit code = %d, want 4", code)
		}
		if stdout.Len() != 0 {
			t.Errorf("stdout must be untouched on early failure, got %q", stdout.String())
		}
		if !strings.Contains(stderr.String(), "[error] code=ERR_USAGE exit=4 msg=") {
			t.Errorf("stderr missing [error] code=ERR_USAGE exit=4 msg=..., got:\n%s", stderr.String())
		}
	})

	t.Run("early failure with --machine and invalid flag", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := run([]string{"fibcalc", "--machine", "--unknown-flag-xyz"}, &stdout, &stderr)
		if code != 4 {
			t.Fatalf("exit code = %d, want 4", code)
		}
		if stdout.Len() != 0 {
			t.Errorf("stdout must be untouched on early failure, got %q", stdout.String())
		}
		if !strings.Contains(stderr.String(), "[error] code=ERR_USAGE exit=4 msg=") {
			t.Errorf("stderr missing [error] code=ERR_USAGE exit=4 msg=..., got:\n%s", stderr.String())
		}
	})

	t.Run("early failure with FIBCALC_MACHINE_OUTPUT=1", func(t *testing.T) {
		t.Setenv("FIBCALC_MACHINE_OUTPUT", "1")
		var stdout, stderr bytes.Buffer
		code := run([]string{"fibcalc", "--algo", "bogus"}, &stdout, &stderr)
		if code != 4 {
			t.Fatalf("exit code = %d, want 4", code)
		}
		if stdout.Len() != 0 {
			t.Errorf("stdout must be untouched, got %q", stdout.String())
		}
		if !strings.Contains(stderr.String(), "[error] code=ERR_USAGE exit=4 msg=") {
			t.Errorf("stderr missing [error] line from env, got:\n%s", stderr.String())
		}
	})

	t.Run("-machine after -- does not activate machine stderr", func(t *testing.T) {
		t.Setenv("FIBCALC_MACHINE_OUTPUT", "")
		var stdout, stderr bytes.Buffer
		code := run([]string{"fibcalc", "--", "-machine"}, &stdout, &stderr)
		if code != 4 {
			t.Fatalf("exit code = %d, want 4", code)
		}
		if strings.Contains(stderr.String(), "[error] code=") {
			t.Errorf("did not expect [error] line when -machine appears after --, got:\n%s", stderr.String())
		}
	})
}
