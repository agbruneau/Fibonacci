package cli_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/cli"
)

func TestRunDispatchAndExitCodes(t *testing.T) {
	t.Parallel()

	var out, errBuf bytes.Buffer
	code := cli.Run(t.Context(), []string{"--help"}, cli.IO{Out: &out, Err: &errBuf})
	if code != cli.ExitOK || out.String() != cli.RootUsage || errBuf.Len() != 0 {
		t.Fatalf("--help code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	code = cli.Run(t.Context(), []string{"--version"}, cli.IO{Out: &out, Err: &errBuf})
	if code != cli.ExitOK || !strings.HasPrefix(out.String(), "fibgpu ") || errBuf.Len() != 0 {
		t.Fatalf("--version code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	// Closed stderr must not alter stdout or exit code.
	out.Reset()
	code = cli.Run(t.Context(), []string{"--version"}, cli.IO{Out: &out, Err: failingWriter{}})
	if code != cli.ExitOK || !strings.HasPrefix(out.String(), "fibgpu ") {
		t.Fatalf("--version with failing stderr code=%d out=%q", code, out.String())
	}

	// Write failure on stdout maps to ExitInfra.
	errBuf.Reset()
	code = cli.Run(t.Context(), []string{"--help"}, cli.IO{Out: failingWriter{}, Err: &errBuf})
	if code != cli.ExitInfra {
		t.Fatalf("--help failing stdout code=%d, want %d", code, cli.ExitInfra)
	}
	errBuf.Reset()
	code = cli.Run(t.Context(), []string{"--version"}, cli.IO{Out: failingWriter{}, Err: &errBuf})
	if code != cli.ExitInfra {
		t.Fatalf("--version failing stdout code=%d, want %d", code, cli.ExitInfra)
	}

	// Nil Out/Err defaults safely without panicking.
	if c := cli.Run(t.Context(), []string{"run", "-1"}, cli.IO{}); c != cli.ExitUsage {
		t.Fatalf("nil streams invalid run code=%d, want %d", c, cli.ExitUsage)
	}

	// L4 --high-mem warning emits without -q and is suppressed with -q (auto -> cuda-ntt and explicit cuda-cufft).
	out.Reset()
	errBuf.Reset()
	code = cli.Run(t.Context(), []string{"run", "--target", "colab", "--accelerator", "L4", "--high-mem", "10"}, cli.IO{Out: &out, Err: &errBuf})
	if code != cli.ExitInfra || out.Len() != 0 || !strings.Contains(errBuf.String(), "[fibgpu] warning:") {
		t.Fatalf("L4 --high-mem auto code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	code = cli.Run(t.Context(), []string{"run", "--target", "colab", "--accelerator", "L4", "--engine", "cuda-cufft", "--high-mem", "--allow-slow-fp64", "10"}, cli.IO{Out: &out, Err: &errBuf})
	if code != cli.ExitInfra || out.Len() != 0 || !strings.Contains(errBuf.String(), "[fibgpu] warning:") {
		t.Fatalf("L4 --high-mem cuda-cufft --allow-slow-fp64 code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	code = cli.Run(t.Context(), []string{"run", "--target", "colab", "--accelerator", "L4", "--high-mem", "-q", "10"}, cli.IO{Out: &out, Err: &errBuf})
	if code != cli.ExitInfra || out.Len() != 0 || strings.Contains(errBuf.String(), "[fibgpu] warning:") {
		t.Fatalf("L4 --high-mem -q code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
}

func TestRunSubcommandStubsAndPrechecks(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	existingFile := filepath.Join(tmpDir, "sample.fibc")
	if err := os.WriteFile(existingFile, []byte("FIBC"), 0o600); err != nil {
		t.Fatalf("create sample file: %v", err)
	}

	cases := []struct {
		name     string
		args     []string
		isTTY    bool
		wantCode int
	}{
		{"run local stub", []string{"run", "10"}, false, cli.ExitInfra},
		{"run gpu auto J2 preflight", []string{"run", "--target", "colab", "--accelerator", "A100", "10"}, false, cli.ExitInfra},
		{"bench gpu auto J2 preflight", []string{"bench", "--target", "colab", "--accelerator", "H100", "10"}, false, cli.ExitInfra},
		{"verify missing file", []string{"verify", filepath.Join(tmpDir, "missing.fibc")}, false, cli.ExitUsage},
		{"verify directory path", []string{"verify", tmpDir}, false, cli.ExitUsage},
		{"verify truncated existing file", []string{"verify", existingFile}, false, cli.ExitVerifyFailed},
		{"colab stop-all non-TTY without --yes", []string{"colab", "stop-all"}, false, cli.ExitUsage},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var out, errBuf bytes.Buffer
			code := cli.Run(t.Context(), tc.args, cli.IO{Out: &out, Err: &errBuf, IsTTY: tc.isTTY})
			if code != tc.wantCode {
				t.Errorf("Run(%v) = %d, want %d (err=%q)", tc.args, code, tc.wantCode, errBuf.String())
			}
			if out.Len() != 0 {
				t.Errorf("Run(%v) expected empty stdout on non-zero exit, got %q", tc.args, out.String())
			}
			lines := strings.Split(strings.TrimSuffix(errBuf.String(), "\n"), "\n")
			lastLine := lines[len(lines)-1]
			if !strings.HasPrefix(lastLine, "fibgpu: ") {
				t.Errorf("Run(%v) final stderr line = %q, want fibgpu: prefix (full=%q)", tc.args, lastLine, errBuf.String())
			}
		})
	}
}

func TestRunCanceledContextAndTerminalHelper(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{
		{"run", "10"},
		{"list", "10"},
		{"verify", "sample.fibc"},
		{"bench", "10"},
		{"colab", "status"},
	} {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		var out, errBuf bytes.Buffer
		code := cli.Run(ctx, args, cli.IO{Out: &out, Err: &errBuf})
		if code != cli.ExitTimeoutOrCanceled {
			t.Errorf("canceled Run(%v) = %d, want %d", args, code, cli.ExitTimeoutOrCanceled)
		}
		if out.Len() != 0 {
			t.Errorf("canceled Run(%v) emitted stdout %q", args, out.String())
		}
	}

	if cli.IsTerminal(nil) {
		t.Error("IsTerminal(nil) must be false")
	}
	f, err := os.CreateTemp(t.TempDir(), "not-tty")
	if err != nil {
		t.Fatalf("CreateTemp: %v", err)
	}
	if cli.IsTerminal(f) {
		t.Error("IsTerminal(regular file) must be false")
	}
	_ = f.Close()
	if cli.IsTerminal(f) {
		t.Error("IsTerminal(closed file) must be false")
	}
	devNull, dErr := os.Open(os.DevNull)
	if dErr == nil {
		defer func() { _ = devNull.Close() }()
		if cli.IsTerminal(devNull) {
			t.Error("IsTerminal(os.DevNull) must be false")
		}
	}
}
