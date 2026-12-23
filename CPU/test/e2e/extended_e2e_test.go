package e2e

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestCLI_GoldenValues verifies the correctness of results for moderate N.
func TestCLI_GoldenValues(t *testing.T) {
	skipShortE2E(t)
	binPath := buildBinary(t)

	tests := []struct {
		n    string
		want string
	}{
		{
			n:    "1000",
			want: "4.346656e+208",
		},
		{
			n:    "100",
			want: "3.542248e+20",
		},
		{
			n:    "0",
			want: "0",
		},
	}

	for _, tt := range tests {
		t.Run("N="+tt.n, func(t *testing.T) {
			t.Parallel()
			cmd := exec.Command(binPath, "-n", tt.n, "-format", "sci", "--quiet")
			cmd.Env = append(os.Environ(), "NO_COLOR=1")
			output, err := cmd.Output()
			if err != nil {
				t.Fatalf("Command failed: %v", err)
			}

			got := strings.TrimSpace(string(output))
			if got != tt.want {
				t.Errorf("Result mismatch for N=%s.\nWant: %s\nGot:  %s", tt.n, tt.want, got)
			}
		})
	}
}

// TestCLI_ErrorCases verifies that invalid inputs produce appropriate error codes.
func TestCLI_ErrorCases(t *testing.T) {
	skipShortE2E(t)
	binPath := buildBinary(t)

	// Create a regular file whose path is used as a parent directory for --output
	// so os.MkdirAll fails deterministically at runtime on all platforms (an
	// embedded NUL byte in argv fails fork/exec before fibcalc even starts).
	blockerFile := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blockerFile, []byte("x"), 0o600); err != nil {
		t.Fatalf("failed to create blocker file: %v", err)
	}
	invalidOutPath := filepath.Join(blockerFile, "out.txt")

	tests := []struct {
		name     string
		args     []string
		wantCode int
	}{
		{
			name:     "Negative N",
			args:     []string{"-n", "-1"},
			wantCode: 4, // ExitErrorConfig: flag parse / validation error
		},
		{
			name:     "Non-numeric N",
			args:     []string{"-n", "abc"},
			wantCode: 4, // ExitErrorConfig
		},
		{
			name:     "Invalid Output Path",
			args:     []string{"-n", "10", "--output", invalidOutPath},
			wantCode: 1, // ExitErrorGeneric: runtime file write error
		},
		{
			name:     "Extremely Large N",
			args:     []string{"-n", "100000000000000000000", "-c"}, // 1e20 > math.MaxUint64 (~1.84e19)
			wantCode: 4,                                             // ExitErrorConfig
		},
		// Audit 2026-11-07: these four used to exit 2 on a runtime panic
		// ("makeslice: len out of range" in the arena allocation) or to exit 0
		// after computing the default F(100000000) with the flags ignored.
		{
			name:     "Unaddressable N",
			args:     []string{"-n", "18446744073709551615", "-q"},
			wantCode: 4, // ExitErrorConfig: beyond memory.AddressableHeapBytes
		},
		{
			name:     "Unaddressable N under a huge memory limit",
			args:     []string{"-n", "10000000000000000", "-algo", "fast", "-memory-limit", "999999999G", "-q"},
			wantCode: 4,
		},
		{
			name:     "Positional argument",
			args:     []string{"100"},
			wantCode: 4,
		},
		{
			name:     "Double dash before flags",
			args:     []string{"--", "-n", "100", "-algo", "bogus"},
			wantCode: 4,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cmd := exec.Command(binPath, tt.args...)
			cmd.Env = append(os.Environ(), "NO_COLOR=1")
			err := cmd.Run()
			if err == nil {
				t.Fatal("Expected error, but command succeeded")
			}

			if exitErr, ok := err.(*exec.ExitError); ok {
				if exitErr.ExitCode() != tt.wantCode {
					t.Errorf("Expected exit code %d, got %d", tt.wantCode, exitErr.ExitCode())
				}
			} else {
				t.Fatalf("Expected *exec.ExitError, got %T: %v", err, err)
			}
		})
	}
}

// TestCLI_ModesCombination verifies combined use of flags.
func TestCLI_ModesCombination(t *testing.T) {
	skipShortE2E(t)
	binPath := buildBinary(t)
	t.Parallel()

	// Combination of --quiet, --format sci, --precision 17 and --algo
	cmd := exec.Command(binPath, "-n", "1000", "--quiet", "--format", "sci", "--precision", "17", "--algo", "matrix")
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("Command failed: %v", err)
	}

	got := strings.TrimSpace(string(output))
	want := "4.3466557686937456e+208"
	if got != want {
		t.Errorf("Combined mode mismatch.\nWant: %s\nGot:  %s", want, got)
	}
}

// TestCLI_ListOutputFile verifies streaming list export to a file in FIBC v1 format.
func TestCLI_ListOutputFile(t *testing.T) {
	skipShortE2E(t)
	binPath := buildBinary(t)
	t.Parallel()

	outFile := filepath.Join(t.TempDir(), "list.fibc")
	cmd := exec.Command(binPath, "-list", "100", "-format", "bin", "-q", "-o", outFile)
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	if err := cmd.Run(); err != nil {
		t.Fatalf("Command failed: %v", err)
	}
	saved, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("--output not written in list mode: %v", err)
	}
	if len(saved) < 24 || string(saved[:4]) != "FIBC" {
		t.Errorf("expected FIBC v1 binary stream file, got len=%d", len(saved))
	}
}

// TestCLI_Formatting verifies O(1) scientific display and binary bit-size metadata.
func TestCLI_Formatting(t *testing.T) {
	skipShortE2E(t)
	binPath := buildBinary(t)
	t.Parallel()

	cmd := exec.Command(binPath, "-n", "70", "-d", "-c")
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Command failed: %v", err)
	}

	outStr := string(output)
	// F(70) = 190392490709135 -> 1.903925e+14 (48 bits)
	if !strings.Contains(outStr, "1.903925e+14") || !strings.Contains(outStr, "48 bits") {
		t.Errorf("Result missing O(1) scientific or bit-size metadata.\nGot:\n%s", outStr)
	}
}

// TestCLI_CryptoCertVerifyAndCompare exercises the full TitanCert v1.1 CLI
// workflow: -cert-out + -format bin -o, -verify on .fibc and .cert.json,
// -compare-cert match (exit 0), and tampered/mismatched failure (exit 3).
func TestCLI_CryptoCertVerifyAndCompare(t *testing.T) {
	skipShortE2E(t)
	binPath := buildBinary(t)
	t.Parallel()

	dir := t.TempDir()
	fibcPath := filepath.Join(dir, "f500.fibc")
	certPath := filepath.Join(dir, "f500.cert.json")
	otherCert := filepath.Join(dir, "f501.cert.json")

	run := func(args ...string) (string, error) {
		cmd := exec.Command(binPath, args...)
		cmd.Env = append(os.Environ(), "NO_COLOR=1")
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	if out, err := run("-n", "500", "-algo", "fast", "-format", "bin", "-o", fibcPath, "-precision", "34", "-merkle-chunk", "16M", "-cert-out", certPath); err != nil {
		t.Fatalf("cert emit failed: %v\n%s", err, out)
	}
	if out, err := run("-verify", fibcPath, "-merkle-chunk", "16M", "-compare-cert", certPath); err != nil ||
		!strings.Contains(out, "VERIFIED_END_TO_END") || !strings.Contains(out, "CERT_COMPARE: MATCH") {
		t.Fatalf("verify fibc+compare failed: err=%v\n%s", err, out)
	}
	if out, err := run("-verify", certPath); err != nil || !strings.Contains(out, "CERT_CONSISTENT_NOT_E2E_PROOF") {
		t.Fatalf("verify cert failed: err=%v\n%s", err, out)
	}
	if out, err := run("-n", "501", "-algo", "fast", "-precision", "34", "-cert-out", otherCert, "-q"); err != nil {
		t.Fatalf("f501 cert emit failed: %v\n%s", err, out)
	}
	if out, err := run("-verify", certPath, "-compare-cert", otherCert); err == nil {
		t.Fatalf("expected exit 3 mismatch comparing F(500) vs F(501), got exit 0:\n%s", out)
	} else {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 3 {
			t.Errorf("expected exit code 3 on mismatch, got %v", err)
		}
	}
}
