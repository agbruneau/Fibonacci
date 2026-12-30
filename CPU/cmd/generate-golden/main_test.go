package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

var knownFibHex = map[uint64]string{
	0:   "0",
	1:   "1",
	2:   "1",
	3:   "2",
	4:   "3",
	5:   "5",
	10:  "37",
	20:  "1a6d",
	50:  "2ee333961",
	92:  "68a3dd8e61eccfbd",
	93:  "a94fad42221f2702",
	94:  "111f38ad0840bf6bf",
	100: "1333db76a7c594bfc3",
}

var goldenTargets = []uint64{
	0, 1, 2, 3, 4, 5, 10, 20, 50, 92, 93, 94, 100,
	128, 256, 512, 1000, 1024,
	2000, 2048, 5000, 8192, 10000,
	50_000, 100_000, 200_000,
}

func TestFibBig(t *testing.T) {
	t.Parallel()
	ns := make([]uint64, 0, len(knownFibHex))
	for n := range knownFibHex {
		ns = append(ns, n)
	}
	for i := 1; i < len(ns); i++ {
		for j := i; j > 0 && ns[j-1] > ns[j]; j-- {
			ns[j-1], ns[j] = ns[j], ns[j-1]
		}
	}

	for _, n := range ns {
		expectedHex := knownFibHex[n]
		t.Run(expectedHex, func(t *testing.T) {
			result := fibBig(n)
			if got := result.Text(16); got != expectedHex {
				t.Errorf("fibBig(%d) = 0x%s, want 0x%s", n, got, expectedHex)
			}
		})
	}
}

func TestFibBig_PropertiesAndLarge(t *testing.T) {
	t.Parallel()

	for n := uint64(0); n < 50; n++ {
		fn := fibBig(n)
		fn1 := fibBig(n + 1)
		fn2 := fibBig(n + 2)
		if new(big.Int).Add(fn, fn1).Cmp(fn2) != 0 {
			t.Fatalf("F(%d) + F(%d) != F(%d)", n, n+1, n+2)
		}
	}

	prev := fibBig(1)
	for n := uint64(2); n <= 100; n++ {
		curr := fibBig(n)
		if curr.Cmp(prev) < 0 {
			t.Fatalf("F(%d) < F(%d)", n, n-1)
		}
		prev = curr
	}

	if testing.Short() {
		return
	}

	f998 := fibBig(998)
	f999 := fibBig(999)
	f1000 := fibBig(1000)
	if f1000.BitLen() != 694 {
		t.Fatalf("F(1000) BitLen = %d, want 694", f1000.BitLen())
	}
	if new(big.Int).Add(f998, f999).Cmp(f1000) != 0 {
		t.Fatalf("F(998) + F(999) != F(1000)")
	}

	const n uint64 = 200_000
	var fn, fn1, fn2 *big.Int
	var wg sync.WaitGroup
	wg.Add(3)
	go func() { defer wg.Done(); fn = fibBig(n) }()
	go func() { defer wg.Done(); fn1 = fibBig(n - 1) }()
	go func() { defer wg.Done(); fn2 = fibBig(n - 2) }()
	wg.Wait()
	if new(big.Int).Add(fn1, fn2).Cmp(fn) != 0 {
		t.Fatalf("F(%d-1) + F(%d-2) != F(%d)", n, n, n)
	}
}

func TestRun_WritesGoldenFile(t *testing.T) {
	t.Parallel()
	outDir := t.TempDir()
	root, err := os.OpenRoot(outDir)
	if err != nil {
		t.Fatalf("os.OpenRoot(%s): %v", outDir, err)
	}
	defer func() { _ = root.Close() }()

	if writeErr := root.WriteFile("fibonacci_golden.json", []byte(strings.Repeat("x", 1<<20)), 0o600); writeErr != nil {
		t.Fatalf("seeding stale golden file: %v", writeErr)
	}

	var outBuf bytes.Buffer
	if runErr := run([]string{"-out=" + outDir}, &outBuf); runErr != nil {
		t.Fatalf("run() = %v, want nil", runErr)
	}

	raw, err := root.ReadFile("fibonacci_golden.json")
	if err != nil {
		t.Fatalf("reading generated file: %v", err)
	}

	if bytes.IndexByte(raw, '\r') >= 0 {
		t.Fatalf("generated golden file contains CR byte")
	}
	const wantSize = 70_092
	if len(raw) != wantSize {
		t.Fatalf("generated golden file size = %d, want %d", len(raw), wantSize)
	}
	const wantSHA256 = "bee18603850052592ca36842ed75c60dd6651023335f1833ec26a395de616d5c"
	sum := sha256.Sum256(raw)
	if got := hex.EncodeToString(sum[:]); got != wantSHA256 {
		t.Fatalf("generated golden SHA-256 = %s, want %s", got, wantSHA256)
	}

	wantPrefix := "[\n  {\n    \"n\": 0,\n    \"bitlen\": 0,\n    \"fibc_sha256\":"
	if !strings.HasPrefix(string(raw), wantPrefix) {
		t.Fatalf("output prefix mismatch")
	}

	var got []GoldenData
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("generated file is not valid JSON: %v", err)
	}
	if len(got) != len(goldenTargets) {
		t.Fatalf("got %d entries, want %d", len(got), len(goldenTargets))
	}
	for i, entry := range got {
		if entry.N != goldenTargets[i] {
			t.Fatalf("entry %d: N = %d, want %d", i, entry.N, goldenTargets[i])
		}
		want := encodeGoldenEntry(entry.N, fibBig(entry.N))
		if entry != want {
			t.Fatalf("entry %d (F(%d)) mismatch: got %+v, want %+v", i, entry.N, entry, want)
		}
	}
}

func TestRun_Errors(t *testing.T) {
	t.Run("invalid_flag", func(t *testing.T) {
		if err := run([]string{"-nonexistent-flag"}, io.Discard); err == nil {
			t.Fatal("expected error for unknown flag")
		}
	})

	t.Run("out_dir_is_file", func(t *testing.T) {
		blocker := filepath.Join(t.TempDir(), "blocker")
		if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
			t.Fatalf("creating blocker file: %v", err)
		}
		err := run([]string{"-out=" + blocker}, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "creating output directory") {
			t.Fatalf("got %v, want directory creation error", err)
		}
	})

	t.Run("golden_path_is_directory", func(t *testing.T) {
		outDir := t.TempDir()
		if err := os.Mkdir(filepath.Join(outDir, "fibonacci_golden.json"), 0o700); err != nil {
			t.Fatalf("creating blocking directory: %v", err)
		}
		err := run([]string{"-out=" + outDir}, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "creating output file") {
			t.Fatalf("got %v, want file creation error", err)
		}
	})

	t.Run("default_out_missing_go_mod", func(t *testing.T) {
		tmp := t.TempDir()
		t.Chdir(tmp)
		err := run(nil, nil)
		if err == nil || !strings.Contains(err.Error(), "go.mod") {
			t.Fatalf("got %v, want go.mod check error", err)
		}
	})
}

func TestGeneratedGoldenByteParityWithLegacyCPU(t *testing.T) {
	t.Parallel()

	legacyPath := filepath.FromSlash("../../../CPU/internal/fibonacci/testdata/fibonacci_golden.json")
	legacyRaw, err := os.ReadFile(legacyPath)
	if err != nil {
		if os.IsNotExist(err) {
			t.Skipf("legacy golden file %s not present (post-switchover): %v", legacyPath, err)
		}
		t.Fatalf("reading legacy golden file: %v", err)
	}

	outDir := t.TempDir()
	if runErr := run([]string{"-out=" + outDir}, io.Discard); runErr != nil {
		t.Fatalf("run() = %v", runErr)
	}
	root, err := os.OpenRoot(outDir)
	if err != nil {
		t.Fatalf("os.OpenRoot(%s): %v", outDir, err)
	}
	defer func() { _ = root.Close() }()
	newRaw, err := root.ReadFile("fibonacci_golden.json")
	if err != nil {
		t.Fatalf("reading generated golden: %v", err)
	}

	if !bytes.Equal(newRaw, legacyRaw) {
		t.Fatalf("generated golden (%d bytes) differs from legacy CPU golden (%d bytes)", len(newRaw), len(legacyRaw))
	}
}

func TestRun_DefaultOutWithGoMod(t *testing.T) {
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "go.mod"), []byte("module example.com/test\n"), 0o600); err != nil {
		t.Fatalf("writing go.mod: %v", err)
	}
	t.Chdir(tmp)
	if err := run(nil, io.Discard); err != nil {
		t.Fatalf("run(nil) with go.mod failed: %v", err)
	}
	wantPath := filepath.Join(tmp, defaultOutDir, "fibonacci_golden.json")
	if _, err := os.Stat(wantPath); err != nil {
		t.Fatalf("expected golden file at %s: %v", wantPath, err)
	}
}
