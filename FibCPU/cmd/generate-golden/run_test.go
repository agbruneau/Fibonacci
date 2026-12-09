package main

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var goldenTargets = []uint64{
	0, 1, 2, 3, 4, 5, 10, 20, 50, 92, 93, 94, 100,
	128, 256, 512, 1000, 1024,
	2000, 2048, 5000, 8192, 10000,
	50_000, 100_000, 200_000,
}

func runWithArgs(t *testing.T, args ...string) error {
	t.Helper()

	prevArgs := os.Args
	prevCommandLine := flag.CommandLine
	prevStdout := os.Stdout

	devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatalf("opening %s: %v", os.DevNull, err)
	}

	flag.CommandLine = flag.NewFlagSet("generate-golden", flag.ContinueOnError)
	os.Args = append([]string{"generate-golden"}, args...)
	os.Stdout = devNull

	t.Cleanup(func() {
		os.Args = prevArgs
		flag.CommandLine = prevCommandLine
		os.Stdout = prevStdout
		_ = devNull.Close()
	})

	return run()
}

func TestRun_WritesGoldenFile(t *testing.T) {
	outDir := t.TempDir()
	filename := filepath.Join(outDir, "fibonacci_golden.json")

	if err := os.WriteFile(filename, []byte(strings.Repeat("x", 1<<20)), 0o600); err != nil {
		t.Fatalf("seeding stale golden file: %v", err)
	}

	if err := runWithArgs(t, "-out="+outDir); err != nil {
		t.Fatalf("run() = %v, want nil", err)
	}

	raw, err := os.ReadFile(filename) // #nosec G304 -- path rooted in t.TempDir
	if err != nil {
		t.Fatalf("reading generated file: %v", err)
	}

	// Pin the binary JSON wire format: n, bitlen, fibc_sha256, hex_le (zero base 10).
	wantPrefix := "[\n  {\n    \"n\": 0,\n    \"bitlen\": 0,\n    \"fibc_sha256\":"
	if !strings.HasPrefix(string(raw), wantPrefix) {
		t.Errorf("output prefix = %q, want %q", truncateForLog(string(raw), len(wantPrefix)), wantPrefix)
	}

	var got []GoldenData
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("generated file is not a single valid JSON document: %v", err)
	}

	if len(got) != len(goldenTargets) {
		t.Fatalf("got %d entries, want %d", len(got), len(goldenTargets))
	}
	for i, entry := range got {
		if entry.N != goldenTargets[i] {
			t.Errorf("entry %d: N = %d, want %d", i, entry.N, goldenTargets[i])
			continue
		}
		want := encodeGoldenEntry(entry.N, fibBig(entry.N))
		if entry != want {
			t.Errorf("entry %d (F(%d)) mismatch: got %+v, want %+v", i, entry.N, entry, want)
		}
	}
}

func TestRun_ErrorWhenOutDirIsFile(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("creating blocker file: %v", err)
	}

	err := runWithArgs(t, "-out="+blocker)
	if err == nil {
		t.Fatal("run() = nil, want directory creation error")
	}
	if !strings.Contains(err.Error(), "creating output directory") {
		t.Errorf("error %q does not wrap the mkdir failure context", err)
	}
}

func TestRun_ErrorWhenGoldenPathIsDirectory(t *testing.T) {
	outDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(outDir, "fibonacci_golden.json"), 0o700); err != nil {
		t.Fatalf("creating blocking directory: %v", err)
	}

	err := runWithArgs(t, "-out="+outDir)
	if err == nil {
		t.Fatal("run() = nil, want file creation error")
	}
	if !strings.Contains(err.Error(), "creating output file") {
		t.Errorf("error %q does not wrap the open failure context", err)
	}
}

func truncateForLog(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
