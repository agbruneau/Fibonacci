package main

import (
	"errors"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestBuildMetadataDefaults(t *testing.T) {
	if Version == "" || Commit == "" || BuildDate == "" {
		t.Fatalf("expected non-empty build metadata defaults, got %q %q %q", Version, Commit, BuildDate)
	}
}

func TestMainVersionHelpAndRejectedFlagsSubprocess(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping subprocess build in short mode")
	}
	binPath := filepath.Join(t.TempDir(), "fibcalc")
	if runtime.GOOS == "windows" {
		binPath += ".exe"
	}
	buildCmd := exec.CommandContext(t.Context(), "go", "build", "-o", binPath, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("go build . failed: %v\n%s", err, out)
	}

	verOut, err := exec.CommandContext(t.Context(), binPath, "--version").CombinedOutput()
	if err != nil {
		t.Fatalf("--version failed: %v\n%s", err, verOut)
	}
	if text := string(verOut); !strings.Contains(text, "fibcalc ") || !strings.Contains(text, "Go version: ") {
		t.Fatalf("unexpected --version output:\n%s", text)
	}

	helpOut, err := exec.CommandContext(t.Context(), binPath, "--help").CombinedOutput()
	if err != nil {
		t.Fatalf("--help failed: %v\n%s", err, helpOut)
	}
	if !strings.Contains(string(helpOut), "Usage:") {
		t.Fatalf("unexpected --help output:\n%s", helpOut)
	}

	tuiOut, err := exec.CommandContext(t.Context(), binPath, "--tui").CombinedOutput()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 4 {
		t.Fatalf("expected exit code 4 on --tui, got err=%v out=%s", err, tuiOut)
	}
	if !strings.Contains(string(tuiOut), "flag provided but not defined") {
		t.Fatalf("expected flag error on --tui, got out=%s", tuiOut)
	}
}
