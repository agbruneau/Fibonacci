// Package contracts_test runs black-box CLI contract tests against the compiled fibaccel binary.
package contracts_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

var compiledBinary string

func TestMain(m *testing.M) {
	var tempDir string
	if envBin := os.Getenv("FIBACCEL_BIN"); envBin != "" {
		if info, err := os.Stat(envBin); err == nil && !info.IsDir() {
			compiledBinary = envBin
		}
	}
	if compiledBinary == "" {
		var err error
		tempDir, err = os.MkdirTemp("", "fibaccel-contracts-*")
		if err != nil {
			fmt.Fprintf(os.Stderr, "contracts setup: %v\n", err)
			os.Exit(1)
		}
		binName := "fibaccel"
		if runtime.GOOS == "windows" {
			binName += ".exe"
		}
		target := filepath.Join(tempDir, binName)
		buildCmd := exec.CommandContext(context.Background(), "go", "build", "-trimpath", "-o", target, "../cmd/fibaccel")
		if out, bErr := buildCmd.CombinedOutput(); bErr != nil {
			fmt.Fprintf(os.Stderr, "build fibaccel for contracts: %v\n%s\n", bErr, string(out))
			_ = os.RemoveAll(tempDir)
			os.Exit(1)
		}
		compiledBinary = target
	}

	code := m.Run()
	if tempDir != "" {
		_ = os.RemoveAll(tempDir)
	}
	os.Exit(code)
}

func runBinary(t *testing.T, args ...string) (exitCode int, stdout, stderr string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), compiledBinary, args...)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			t.Fatalf("exec %v failed unexpectedly: %v", args, err)
		}
	}
	return exitCode, outBuf.String(), errBuf.String()
}

func TestRootHelpAndVersionContract(t *testing.T) {
	t.Parallel()

	const expectedRootUsage = "" +
		"usage: fibaccel run [OPTIONS] N\n" +
		"       fibaccel verify [OPTIONS] <file.fibc>\n" +
		"       fibaccel bench [OPTIONS] N [N...]\n" +
		"       fibaccel colab <status|usage|stop-all|doctor> [OPTIONS]\n" +
		"       fibaccel --help | -h\n" +
		"       fibaccel --version | -V\n"

	for _, flag := range []string{"--help", "-h"} {
		code, stdout, stderr := runBinary(t, flag)
		if code != 0 {
			t.Errorf("%s exit = %d, want 0 (stderr=%q)", flag, code, stderr)
		}
		if stdout != expectedRootUsage {
			t.Errorf("%s stdout mismatch:\ngot:  %q\nwant: %q", flag, stdout, expectedRootUsage)
		}
		if stderr != "" {
			t.Errorf("%s stderr = %q, want empty", flag, stderr)
		}
	}

	versionRe := regexp.MustCompile(`^fibaccel \S+ \(\S+\)\n$`)
	for _, flag := range []string{"--version", "-V"} {
		code, stdout, stderr := runBinary(t, flag)
		if code != 0 {
			t.Errorf("%s exit = %d, want 0", flag, code)
		}
		if !versionRe.MatchString(stdout) {
			t.Errorf("%s stdout = %q, want match %s", flag, stdout, versionRe.String())
		}
		if stderr != "" {
			t.Errorf("%s stderr = %q, want empty", flag, stderr)
		}
	}

	code, stdout, stderr := runBinary(t, "--version", "extra")
	if code != 2 || stdout != "" || !strings.HasPrefix(stderr, "fibaccel: ") {
		t.Errorf("--version extra got code=%d stdout=%q stderr=%q, want code=2 empty stdout", code, stdout, stderr)
	}
}

func TestHelpPriorityContract(t *testing.T) {
	t.Parallel()

	code, stdout, stderr := runBinary(t, "colab", "badaction", "--help")
	if code != 0 || !strings.Contains(stdout, "usage: fibaccel colab") || stderr != "" {
		t.Errorf("colab badaction --help got code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	for _, args := range [][]string{
		{"--bogus", "--help"},
		{"bad", "--help"},
		{"run", "--", "-h"},
	} {
		c, out, errStr := runBinary(t, args...)
		if c != 2 || out != "" || !strings.HasPrefix(errStr, "fibaccel: ") {
			t.Errorf("args %v got code=%d stdout=%q stderr=%q, want code=2 empty stdout", args, c, out, errStr)
		}
	}
}

func TestStrictNAndD2ConstraintsContract(t *testing.T) {
	t.Parallel()

	invalidN := []string{"", "+5", "-1", "1_000", "1,000", "0x10", "1e8", " 5 ", "\u0663", "18446744073709551616"}
	for _, nArg := range invalidN {
		code, stdout, stderr := runBinary(t, "run", "--", nArg)
		if code != 2 || stdout != "" || !strings.HasPrefix(stderr, "fibaccel: ") {
			t.Errorf("invalid N %q got code=%d stdout=%q stderr=%q, want code=2 empty stdout", nArg, code, stdout, stderr)
		}
	}

	code2Cases := [][]string{
		{"run", "--target", "local", "--colab-config", "/tmp/c", "10"},
		{"run", "--target", "colab", "--accelerator", "t4", "10"},
		{"run", "--target", "colab", "--accelerator", "T4", "--engine", "cuda-cufft", "10"},
		{"run", "--target", "colab", "--accelerator", "cpu", "--engine", "auto", "--remote-build", "10"},
		{"run", "--fibgo-bin", "/tmp/fibcalc", "--no-fibgo", "10"},
		{"bench", "--export-bin", "x.fibc", "10"},
		{"verify", "/path/that/does/not/exist.fibc"},
		{"verify", t.TempDir()},
		{"colab", "stop-all"},
	}
	for _, args := range code2Cases {
		c, out, errStr := runBinary(t, args...)
		if c != 2 || out != "" || !strings.HasPrefix(errStr, "fibaccel: ") {
			t.Errorf("args %v got code=%d stdout=%q stderr=%q, want code=2 empty stdout", args, c, out, errStr)
		}
	}

	// Verify --parity --no-fibgo on an existing regular file must exit 2.
	existing := filepath.Join(t.TempDir(), "sample.fibc")
	if err := os.WriteFile(existing, []byte("FIBC"), 0o600); err != nil {
		t.Fatalf("create sample file: %v", err)
	}
	c, out, errStr := runBinary(t, "verify", "--parity", "--no-fibgo", existing)
	if c != 2 || out != "" || !strings.HasPrefix(errStr, "fibaccel: ") {
		t.Errorf("verify --parity --no-fibgo got code=%d stdout=%q stderr=%q", c, out, errStr)
	}

	// J0 GPU auto preflight exits 4 (0 CU).
	c, out, errStr = runBinary(t, "run", "--target", "colab", "--accelerator", "A100", "10")
	if c != 4 || out != "" || !strings.HasPrefix(errStr, "fibaccel: ") {
		t.Errorf("GPU auto J0 got code=%d stdout=%q stderr=%q, want code=4", c, out, errStr)
	}

	// L4 --high-mem warning behavior with and without -q.
	c, out, errStr = runBinary(t, "run", "--target", "colab", "--accelerator", "L4", "--high-mem", "10")
	if c != 4 || out != "" || !strings.Contains(errStr, "[fibaccel] warning:") {
		t.Errorf("L4 --high-mem got code=%d stdout=%q stderr=%q, want code=4 with warning", c, out, errStr)
	}
	c, out, errStr = runBinary(t, "run", "--target", "colab", "--accelerator", "L4", "--high-mem", "-q", "10")
	if c != 4 || out != "" || strings.Contains(errStr, "[fibaccel] warning:") {
		t.Errorf("L4 --high-mem -q got code=%d stdout=%q stderr=%q, want code=4 without warning", c, out, errStr)
	}
}

func TestClosedStderrBehaviorContract(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		cmd := exec.CommandContext(t.Context(), compiledBinary, "--version")
		cmd.Stderr = nil
		out, err := cmd.Output()
		if err != nil || !strings.HasPrefix(string(out), "fibaccel ") {
			t.Fatalf("closed stderr --version failed on windows: %v out=%q", err, string(out))
		}
		return
	}

	cmd := exec.CommandContext(t.Context(), "sh", "-c", `"$1" --version 2>&-`, "sh", compiledBinary)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("2>&- --version failed: %v", err)
	}
	if !strings.HasPrefix(string(out), "fibaccel ") || strings.Contains(string(out), "\r") {
		t.Errorf("unexpected 2>&- --version stdout: %q", string(out))
	}

	cmdErr := exec.CommandContext(t.Context(), "sh", "-c", `"$1" run -1 2>&-`, "sh", compiledBinary)
	outErr, runErr := cmdErr.Output()
	var exitErr *exec.ExitError
	if !errors.As(runErr, &exitErr) || exitErr.ExitCode() != 2 || len(outErr) != 0 {
		t.Errorf("2>&- run -1 got err=%v out=%q, want exit=2 empty stdout", runErr, string(outErr))
	}
}
