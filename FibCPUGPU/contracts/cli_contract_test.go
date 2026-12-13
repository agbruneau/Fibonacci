// Package contracts_test runs black-box CLI contract tests against the compiled fibcpugpu binary.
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
	if envBin := os.Getenv("FIBCPUGPU_BIN"); envBin != "" {
		if info, err := os.Stat(envBin); err == nil && !info.IsDir() {
			compiledBinary = envBin
		}
	}
	if compiledBinary == "" {
		var err error
		tempDir, err = os.MkdirTemp("", "fibcpugpu-contracts-*")
		if err != nil {
			fmt.Fprintf(os.Stderr, "contracts setup: %v\n", err)
			os.Exit(1)
		}
		binName := "fibcpugpu"
		if runtime.GOOS == "windows" {
			binName += ".exe"
		}
		target := filepath.Join(tempDir, binName)
		buildCmd := exec.CommandContext(context.Background(), "go", "build", "-trimpath", "-o", target, "../cmd/fibcpugpu")
		if out, bErr := buildCmd.CombinedOutput(); bErr != nil {
			fmt.Fprintf(os.Stderr, "build fibcpugpu for contracts: %v\n%s\n", bErr, string(out))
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

func TestRootHelpVersionAndRejectionsContract(t *testing.T) {
	t.Parallel()

	// FM-01: --help, -h, calc --help, --version, -V
	for _, args := range [][]string{{"--help"}, {"-h"}, {"calc", "--help"}} {
		code, stdout, stderr := runBinary(t, args...)
		if code != 0 || stderr != "" || !strings.Contains(stdout, "usage: fibcpugpu calc") || strings.Contains(stdout, "\r") {
			t.Errorf("%v got code=%d stdout=%q stderr=%q, want code=0 LF-only usage", args, code, stdout, stderr)
		}
	}

	versionRe := regexp.MustCompile(`^fibcpugpu \S+ \(\S+\)\n$`)
	for _, flag := range []string{"--version", "-V"} {
		code, stdout, stderr := runBinary(t, flag)
		if code != 0 || stderr != "" || !versionRe.MatchString(stdout) || strings.Contains(stdout, "\r") {
			t.Errorf("%s got code=%d stdout=%q stderr=%q", flag, code, stdout, stderr)
		}
	}

	// FM-02: syntax rejections & grammar exclusions -> exit 2, empty stdout, fibcpugpu: invalid
	badCases := [][]string{
		{"calc", "1b"},
		{"calc", "+5"},
		{"calc", "--", "-1"},
		{"calc", "1_000"},
		{"calc", "1e9"},
		{"calc", ""},
		{"calc", "18446744073709551616"},
		{"calc", "20000000000B"},
		{"unknown", "--help"},
		{"--version", "extra"},
		{"calc", "--target", "colab", "10"},
		{"calc", "--target", "hybrid", "10"},
		{"calc", "--no-fibcpu", "10"},
		{"range", "--engine", "cuda", "0..100"},
	}
	for _, args := range badCases {
		code, stdout, stderr := runBinary(t, args...)
		if code != 2 || stdout != "" || !strings.HasPrefix(stderr, "fibcpugpu: invalid") {
			t.Errorf("%v got code=%d stdout=%q stderr=%q, want code=2 empty stdout prefix 'fibcpugpu: invalid'", args, code, stdout, stderr)
		}
	}
}

func TestClosedStderrAndEPIPE(t *testing.T) {
	t.Parallel()

	// FM-03a: closed stderr on --version -> exit 0, stdout unchanged.
	if runtime.GOOS == "windows" {
		cmd := exec.CommandContext(t.Context(), compiledBinary, "--version")
		cmd.Stderr = nil
		out, err := cmd.Output()
		if err != nil || !strings.HasPrefix(string(out), "fibcpugpu ") || strings.Contains(string(out), "\r") {
			t.Fatalf("closed stderr --version failed on windows: %v out=%q", err, string(out))
		}
	} else {
		cmd := exec.CommandContext(t.Context(), "sh", "-c", `"$1" --version 2>&-`, "sh", compiledBinary)
		out, err := cmd.Output()
		if err != nil || !strings.HasPrefix(string(out), "fibcpugpu ") || strings.Contains(string(out), "\r") {
			t.Fatalf("2>&- --version failed: %v out=%q", err, string(out))
		}
	}

	// FM-03b: closed stdout pipe -> EPIPE -> exit 4, zero leftover .tmp files.
	tmpDir := t.TempDir()
	pr, pw, pErr := os.Pipe()
	if pErr != nil {
		t.Fatalf("os.Pipe: %v", pErr)
	}
	if cErr := pr.Close(); cErr != nil {
		_ = pw.Close()
		t.Fatalf("close read pipe: %v", cErr)
	}
	cmd := exec.CommandContext(t.Context(), compiledBinary, "calc", "--help")
	cmd.Dir = tmpDir
	cmd.Stdout = pw
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf
	if sErr := cmd.Start(); sErr != nil {
		_ = pw.Close()
		t.Fatalf("start calc --help with closed stdout pipe: %v", sErr)
	}
	_ = pw.Close()
	wErr := cmd.Wait()
	var exitErr *exec.ExitError
	if !errors.As(wErr, &exitErr) || exitErr.ExitCode() != 4 {
		t.Errorf("EPIPE on closed stdout pipe got err=%v stderr=%q, want exit 4", wErr, stderrBuf.String())
	}
	entries, rErr := os.ReadDir(tmpDir)
	if rErr != nil {
		t.Fatalf("read tmpDir: %v", rErr)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("leftover .tmp file after EPIPE: %s", e.Name())
		}
	}
}
