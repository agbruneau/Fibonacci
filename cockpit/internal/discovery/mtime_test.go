package discovery

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMtimeStaleDetectionGoRustTSAndFibGPUELF(t *testing.T) {
	baseTime := time.Now().Add(-2 * time.Minute).Truncate(time.Second)
	newerTime := baseTime.Add(1 * time.Minute)
	newestTime := baseTime.Add(2 * time.Minute)

	cases := []struct {
		name      string
		srcRel    string
		ignored   string
		matchFunc func(string) bool
	}{
		{
			name:      "go_source",
			srcRel:    filepath.Join("pkg", "calc.go"),
			ignored:   filepath.Join("pkg", "calc_test.go"),
			matchFunc: IsGoSourceFile,
		},
		{
			name:      "rust_source",
			srcRel:    filepath.Join("src", "main.rs"),
			ignored:   filepath.Join("target", "release", "generated.rs"),
			matchFunc: IsRustSourceFile,
		},
		{
			name:      "ts_source",
			srcRel:    filepath.Join("src", "cli.ts"),
			ignored:   filepath.Join("src", "cli.test.ts"),
			matchFunc: IsTSSourceFile,
		},
		{
			name:      "fibgpu_c_source",
			srcRel:    filepath.Join("native", "flint", "fib_flint.c"),
			ignored:   filepath.Join("build", "tmp.c"),
			matchFunc: IsFibGPUNativeSourceFile,
		},
		{
			name:      "fibgpu_cuda_source",
			srcRel:    filepath.Join("native", "cuda", "crt_carry.cu"),
			ignored:   filepath.Join(".git", "hooks.cu"),
			matchFunc: IsFibGPUNativeSourceFile,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			srcPath := filepath.Join(root, tc.srcRel)
			if err := os.MkdirAll(filepath.Dir(srcPath), 0o755); err != nil {
				t.Fatalf("mkdir src: %v", err)
			}
			if err := os.WriteFile(srcPath, []byte("// source\n"), 0o600); err != nil {
				t.Fatalf("write src: %v", err)
			}
			if err := os.Chtimes(srcPath, newerTime, newerTime); err != nil {
				t.Fatalf("chtimes src: %v", err)
			}

			// Binary older than source -> stale.
			stale, err := IsStaleAgainstSources(baseTime, []string{root}, tc.matchFunc)
			if err != nil {
				t.Fatalf("IsStaleAgainstSources failed: %v", err)
			}
			if !stale {
				t.Fatalf("expected stale=true when %s is newer than binary", tc.srcRel)
			}

			// Add an even newer ignored file (test file or skipped dir) -> must NOT trigger staleness.
			ignPath := filepath.Join(root, tc.ignored)
			if err := os.MkdirAll(filepath.Dir(ignPath), 0o755); err != nil {
				t.Fatalf("mkdir ignored: %v", err)
			}
			if err := os.WriteFile(ignPath, []byte("// ignored\n"), 0o600); err != nil {
				t.Fatalf("write ignored: %v", err)
			}
			futureTime := newestTime.Add(1 * time.Minute)
			if err := os.Chtimes(ignPath, futureTime, futureTime); err != nil {
				t.Fatalf("chtimes ignored: %v", err)
			}

			// Binary newer than real source -> not stale.
			stale, err = IsStaleAgainstSources(newestTime, []string{root}, tc.matchFunc)
			if err != nil {
				t.Fatalf("IsStaleAgainstSources failed: %v", err)
			}
			if stale {
				t.Fatalf("expected stale=false when binary is newer than %s (ignoring %s)", tc.srcRel, tc.ignored)
			}
		})
	}
}
