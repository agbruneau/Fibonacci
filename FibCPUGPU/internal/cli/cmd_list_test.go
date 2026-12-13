package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/cli"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/fibc"
)

func TestListEdgeCasesAndStaticGuards(t *testing.T) {
	tmpDir := t.TempDir()

	// 1. FM-21 static guard: non-monotonic stdout --format bin with reorder > 256 MiB MUST return ExitUsage (2)
	// before creating any temporary files or launching a worker.
	var out, errBuf bytes.Buffer
	code := cli.Run(context.Background(), []string{"list", "10B,5B", "--format", "bin"}, strings.NewReader(""), &out, &errBuf)
	if code != cli.ExitUsage || !strings.Contains(errBuf.String(), "reorder buffer") {
		t.Fatalf("list 10B,5B --format bin got code=%d err=%q, want ExitUsage(2)", code, errBuf.String())
	}

	// 2. Empty stdin must fail cleanly with ExitUsage (2).
	out.Reset()
	errBuf.Reset()
	code = cli.Run(context.Background(), []string{"list", "--stdin"}, strings.NewReader("   \n\n"), &out, &errBuf)
	if code != cli.ExitUsage {
		t.Fatalf("list --stdin empty got code=%d, want 2", code)
	}

	// 3. Invalid stdin content -> ExitUsage (2).
	out.Reset()
	errBuf.Reset()
	code = cli.Run(context.Background(), []string{"list", "--stdin"}, strings.NewReader("not-an-int\n"), &out, &errBuf)
	if code != cli.ExitUsage {
		t.Fatalf("list --stdin invalid got code=%d, want 2", code)
	}

	// 4. Unwired list RAM/disk errors -> ExitInfra (4).
	t.Setenv("FIBCPUGPU_MAX_VRAM_MIB", "1024")
	out.Reset()
	errBuf.Reset()
	code = cli.Run(context.Background(), []string{"list", "--engine", "cuda", "100B"}, strings.NewReader(""), &out, &errBuf)
	if code != cli.ExitInfra {
		t.Fatalf("list 100B cuda under 1024 MiB got code=%d, want 4", code)
	}

	// 5. EPIPE check on list --format sci when worker available (if worker missing, skip execution assertions cleanly).
	sciErr := cli.Run(context.Background(), []string{"list", "10,20", "--format", "sci", "-o", tmpDir}, strings.NewReader(""), &out, &errBuf)
	if sciErr != cli.ExitInfra {
		t.Fatalf("list sci -o directory got code=%d, want ExitInfra(4)", sciErr)
	}
	epipeCode := cli.Run(context.Background(), []string{"list", "10,20", "--json"}, strings.NewReader(""), errWriter{err: syscall.EPIPE}, &errBuf)
	if epipeCode != cli.ExitInfra {
		t.Fatalf("list EPIPE got code=%d, want ExitInfra(4)", epipeCode)
	}
}

func TestListExecutionIfWorkerPresent(t *testing.T) {
	// Skip gracefully if local CPU worker binary isn't built yet during unit test phases.
	if os.Getenv("FIBCPUGPU_CPU_BIN") == "" {
		wd, _ := os.Getwd()
		cand := filepath.Join(wd, "..", "..", "build", "fibcpugpu-cpu.exe")
		if _, err := os.Stat(cand); err != nil {
			candWSL := filepath.Join(wd, "..", "..", "build", "fibcpugpu-cpu")
			if _, wErr := os.Stat(candWSL); wErr != nil {
				t.Skip("fibcpugpu-cpu worker binary not built yet")
			}
		}
	}

	tmpDir := t.TempDir()

	// Unordered list + duplicates via --format bin -o + --json
	outPath := filepath.Join(tmpDir, "unordered_dup.fibc")
	var out, errBuf bytes.Buffer
	code := cli.Run(context.Background(), []string{
		"list", "1000,100,1000", "--engine", "cpu", "--format", "bin", "-o", outPath, "--json",
	}, strings.NewReader(""), &out, &errBuf)
	if code != cli.ExitOK {
		t.Fatalf("list 1000,100,1000 failed: code=%d err=%q", code, errBuf.String())
	}

	var parsed cli.ListJSON
	if jErr := json.Unmarshal(out.Bytes(), &parsed); jErr != nil {
		t.Fatalf("unmarshal ListJSON: %v out=%q", jErr, out.String())
	}
	if parsed.Command != "list" || parsed.Count != 3 || len(parsed.Items) != 3 {
		t.Fatalf("unexpected ListJSON: %+v", parsed)
	}
	if parsed.Items[0].N != 1000 || parsed.Items[1].N != 100 || parsed.Items[2].N != 1000 {
		t.Fatalf("order not preserved: %+v", parsed.Items)
	}
	if parsed.Items[0].SHA256 != parsed.Items[2].SHA256 {
		t.Fatalf("duplicate SHA256 mismatch")
	}

	// Verify serialized FIBC frames via fibc validator directly.
	f, oErr := os.Open(outPath)
	if oErr != nil {
		t.Fatalf("open outPath: %v", oErr)
	}
	defer func() { _ = f.Close() }()
	frames, vErr := fibc.ValidateFIBCStream(context.Background(), f, []uint64{1000000007, 2305843009213693951})
	if vErr != nil || len(frames) != 3 || frames[0].N != 1000 || frames[1].N != 100 || frames[2].N != 1000 {
		t.Fatalf("ValidateFIBCStream mismatch: frames=%+v err=%v", frames, vErr)
	}

	// --stdin + --preserve-order=false + --format sci -o + --json
	sciPath := filepath.Join(tmpDir, "stdin.sci")
	out.Reset()
	errBuf.Reset()
	code = cli.Run(context.Background(), []string{
		"list", "--stdin", "--preserve-order=false", "--engine", "cpu", "--format", "sci", "-o", sciPath, "--json",
	}, strings.NewReader("500\n93\n500\n"), &out, &errBuf)
	if code != cli.ExitOK {
		t.Fatalf("list --stdin --preserve-order=false failed: code=%d err=%q", code, errBuf.String())
	}
	var parsed2 cli.ListJSON
	if err := json.Unmarshal(out.Bytes(), &parsed2); err != nil {
		t.Fatalf("unmarshal ListJSON #2: %v", err)
	}
	if parsed2.Count != 3 || parsed2.Items[0].N != 93 || parsed2.Items[1].N != 500 || parsed2.Items[2].N != 500 {
		t.Fatalf("unexpected non-preserved order: %+v", parsed2.Items)
	}
	sciRaw, _ := os.ReadFile(sciPath)
	if len(strings.Split(strings.TrimSpace(string(sciRaw)), "\n")) != 3 {
		t.Fatalf("unexpected sci file content: %q", string(sciRaw))
	}

	// Text stdout mode (--format none without --json) & --zstd binary mode.
	out.Reset()
	errBuf.Reset()
	code = cli.Run(context.Background(), []string{"list", "10,93", "--engine", "cpu"}, strings.NewReader(""), &out, &errBuf)
	if code != cli.ExitOK || !strings.Contains(out.String(), "F(93):") {
		t.Fatalf("list text mode got code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	zstPath := filepath.Join(tmpDir, "list.fibc.zst")
	out.Reset()
	errBuf.Reset()
	code = cli.Run(context.Background(), []string{"list", "100,200", "--engine", "cpu", "--format", "bin", "--zstd", "-o", zstPath, "-q"}, strings.NewReader(""), &out, &errBuf)
	if code != cli.ExitOK {
		t.Fatalf("list --zstd failed: code=%d err=%q", code, errBuf.String())
	}
	if st, sErr := os.Stat(zstPath); sErr != nil || st.Size() == 0 {
		t.Fatalf("expected non-empty zst file: err=%v", sErr)
	}

	// Small non-monotonic --format bin pipe (<= 256 MiB) must succeed on stdout and validate.
	out.Reset()
	errBuf.Reset()
	code = cli.Run(context.Background(), []string{"list", "100,10,93", "--engine", "cpu", "--format", "bin"}, strings.NewReader(""), &out, &errBuf)
	if code != cli.ExitOK {
		t.Fatalf("small non-monotonic bin pipe failed: code=%d err=%q", code, errBuf.String())
	}
	pipeFrames, pErr := fibc.ValidateFIBCStream(context.Background(), bytes.NewReader(out.Bytes()), []uint64{1000000007})
	if pErr != nil || len(pipeFrames) != 3 || pipeFrames[0].N != 100 || pipeFrames[1].N != 10 || pipeFrames[2].N != 93 {
		t.Fatalf("pipe bin frames mismatch: frames=%+v err=%v", pipeFrames, pErr)
	}

	// Format sci to file + JSON, sci to stdout, and format none.
	sciOut := filepath.Join(tmpDir, "list.sci")
	out.Reset()
	errBuf.Reset()
	code = cli.Run(context.Background(), []string{"list", "10,20,10", "--engine", "cpu", "--format", "sci", "--preserve-order=false", "-o", sciOut, "--json", "-q"}, strings.NewReader(""), &out, &errBuf)
	if code != cli.ExitOK {
		t.Fatalf("list --format sci -o failed: code=%d err=%q", code, errBuf.String())
	}
	sciRaw, sReadErr := os.ReadFile(sciOut)
	if sReadErr != nil || !strings.Contains(string(sciRaw), "5.500000e+01") || !strings.Contains(string(sciRaw), "6.765000e+03") {
		t.Fatalf("unexpected sci file content=%q err=%v", string(sciRaw), sReadErr)
	}

	out.Reset()
	errBuf.Reset()
	code = cli.Run(context.Background(), []string{"list", "5,8", "--engine", "cpu", "--format", "sci"}, strings.NewReader(""), &out, &errBuf)
	if code != cli.ExitOK || !strings.Contains(out.String(), "5.000000e+00") || !strings.Contains(out.String(), "2.100000e+01") {
		t.Fatalf("list --format sci stdout failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	code = cli.Run(context.Background(), []string{"list", "12,15", "--engine", "cpu", "--format", "none", "--json"}, strings.NewReader(""), &out, &errBuf)
	if code != cli.ExitOK || !strings.Contains(out.String(), `"format":"none"`) {
		t.Fatalf("list --format none failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	// Empty stdin and missing output directory error branches.
	out.Reset()
	errBuf.Reset()
	code = cli.Run(context.Background(), []string{"list", "--stdin"}, strings.NewReader("  \n"), &out, &errBuf)
	if code != cli.ExitUsage {
		t.Fatalf("empty stdin expected ExitUsage(2), got %d", code)
	}

	out.Reset()
	errBuf.Reset()
	code = cli.Run(context.Background(), []string{"list", "10,20", "--engine", "cpu", "--format", "bin", "-o", filepath.Join(tmpDir, "missing-dir", "out.fibc")}, strings.NewReader(""), &out, &errBuf)
	if code != cli.ExitInfra {
		t.Fatalf("nonexistent output dir expected ExitInfra(4), got %d err=%q", code, errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	code = cli.Run(context.Background(), []string{"list", "10,20", "--engine", "cpu", "--format", "sci", "-o", filepath.Join(tmpDir, "missing-dir", "out.sci")}, strings.NewReader(""), &out, &errBuf)
	if code != cli.ExitInfra {
		t.Fatalf("nonexistent sci output dir expected ExitInfra(4), got %d err=%q", code, errBuf.String())
	}

	// Insufficient CUDA VRAM guard for list maxN=100B returns ExitInfra(4).
	t.Setenv("FIBCPUGPU_MAX_VRAM_MIB", "128")
	out.Reset()
	errBuf.Reset()
	code = cli.Run(context.Background(), []string{"list", "10,100B", "--engine", "cuda", "--format", "none"}, strings.NewReader(""), &out, &errBuf)
	if code != cli.ExitInfra {
		t.Fatalf("low-VRAM list 100B expected ExitInfra(4), got %d err=%q", code, errBuf.String())
	}

	// Monotone --format bin pipe to stdout, invalid --stdin token, and --zstd without .zst suffix.
	out.Reset()
	errBuf.Reset()
	code = cli.Run(context.Background(), []string{"list", "10,20", "--engine", "cpu", "--format", "bin"}, strings.NewReader(""), &out, &errBuf)
	if code != cli.ExitOK || out.Len() == 0 {
		t.Fatalf("monotone bin pipe failed: code=%d err=%q", code, errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	code = cli.Run(context.Background(), []string{"list", "--stdin"}, strings.NewReader("not-a-number\n"), &out, &errBuf)
	if code != cli.ExitUsage {
		t.Fatalf("invalid --stdin token expected ExitUsage(2), got %d", code)
	}

	rawZstOut := filepath.Join(tmpDir, "list_plain.bin")
	out.Reset()
	errBuf.Reset()
	code = cli.Run(context.Background(), []string{"list", "15,30", "--engine", "cpu", "--format", "bin", "--zstd", "-o", rawZstOut, "-q"}, strings.NewReader(""), &out, &errBuf)
	if code != cli.ExitOK {
		t.Fatalf("list --zstd non-.zst path failed: code=%d err=%q", code, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	code = cli.Run(context.Background(), []string{"list", "15,30", "--engine", "cpu", "--format", "bin", "--zstd", "-o", filepath.Join(tmpDir, "missing-dir", "too_big.fibc.zst")}, strings.NewReader(""), &out, &errBuf)
	if code != cli.ExitInfra {
		t.Fatalf("missing dir --zstd expected ExitInfra(4), got %d", code)
	}

	// Non-JSON text output for --format none and failing stdout writer branches.
	out.Reset()
	errBuf.Reset()
	code = cli.Run(context.Background(), []string{"list", "5,8", "--engine", "cpu", "--format", "none"}, strings.NewReader(""), &out, &errBuf)
	if code != cli.ExitOK || !strings.Contains(out.String(), "F(5):") || !strings.Contains(out.String(), "F(8):") {
		t.Fatalf("list --format none text failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	errBuf.Reset()
	if c := cli.Run(context.Background(), []string{"list", "5,8", "--engine", "cpu", "--format", "sci"}, strings.NewReader(""), failingListWriter{}, &errBuf); c != cli.ExitInfra {
		t.Fatalf("failing sci stdout expected ExitInfra(4), got %d", c)
	}
	errBuf.Reset()
	if c := cli.Run(context.Background(), []string{"list", "5,8", "--engine", "cpu", "--format", "none", "--json"}, strings.NewReader(""), failingListWriter{}, &errBuf); c != cli.ExitInfra {
		t.Fatalf("failing json stdout expected ExitInfra(4), got %d", c)
	}
	errBuf.Reset()
	if c := cli.Run(context.Background(), []string{"list", "5,8", "--engine", "cpu", "--format", "none"}, strings.NewReader(""), failingListWriter{}, &errBuf); c != cli.ExitInfra {
		t.Fatalf("failing text stdout expected ExitInfra(4), got %d", c)
	}
}

type failingListWriter struct{}

func (failingListWriter) Write([]byte) (int, error) { return 0, os.ErrClosed }
