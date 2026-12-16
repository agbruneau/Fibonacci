package fibcapi

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
)

func TestFileStoreRejectsSymlinkAndTraversal(t *testing.T) {
	t.Parallel()

	tmpBase := t.TempDir()
	dataDir := filepath.Join(tmpBase, ".cockpit-data")
	outsideFile := filepath.Join(tmpBase, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("top-secret"), 0o600); err != nil {
		t.Fatalf("write outside file: %v", err)
	}

	repoRoot := filepath.Join("..", "..", "..")
	fs, err := NewFileStore(dataDir, repoRoot)
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	t.Cleanup(func() { _ = fs.Close() })

	// 1. Traversal, separators, special dot names, empty, and > 128-char fileId rejections.
	badIDs := []string{
		"",
		".",
		"..",
		"../FibCPU/go.mod",
		`..\FibCPU\go.mod`,
		"a/b.fibc",
		`a\b.fibc`,
		"foo bar.fibc",
		"foo$bar.fibc",
		strings.Repeat("a", 129),
	}
	for _, id := range badIDs {
		if _, err := fs.OpenExport(id); !errors.Is(err, ErrInvalidFileID) || ErrorCodeOf(err) != config.ErrUsage {
			t.Errorf("OpenExport(%q) got (%v, code=%s), want ErrInvalidFileID", id, err, ErrorCodeOf(err))
		}
		if _, err := fs.OpenProfile(id); !errors.Is(err, ErrInvalidFileID) {
			t.Errorf("OpenProfile(%q) got %v, want ErrInvalidFileID", id, err)
		}
		if _, err := fs.OpenReport(id); !errors.Is(err, ErrInvalidFileID) {
			t.Errorf("OpenReport(%q) got %v, want ErrInvalidFileID", id, err)
		}
		if err := fs.WriteReport(id, []byte("x")); !errors.Is(err, ErrInvalidFileID) {
			t.Errorf("WriteReport(%q) got %v, want ErrInvalidFileID", id, err)
		}
		if _, err := fs.OpenInspectable(ScopeExports, id); !errors.Is(err, ErrInvalidFileID) {
			t.Errorf("OpenInspectable(%q) got %v, want ErrInvalidFileID", id, err)
		}
		if _, err := fs.ResolveInspectablePath(ScopeExports, id); !errors.Is(err, ErrInvalidFileID) {
			t.Errorf("ResolveInspectablePath(%q) got %v, want ErrInvalidFileID", id, err)
		}
	}

	// 2. Reject invalid scopes and non-FIBC files in read-only contract scopes.
	if _, err := fs.OpenInspectable("unknown", "fib_94.fibc"); !errors.Is(err, ErrInvalidScope) {
		t.Errorf("unknown scope got %v, want ErrInvalidScope", err)
	}
	if _, err := fs.OpenInspectable(ScopeFibGPUContracts, "vectors.json"); !errors.Is(err, ErrInvalidFileID) {
		t.Errorf("non-fibc contract file got %v, want ErrInvalidFileID", err)
	}
	if _, err := fs.OpenInspectable(ScopeFibPolyContracts, "bench.ts"); !errors.Is(err, ErrInvalidFileID) {
		t.Errorf("non-fibc poly contract file got %v, want ErrInvalidFileID", err)
	}
	if _, err := fs.OpenInspectable(ScopeFibCPUGPUContracts, "feature_map.md"); !errors.Is(err, ErrInvalidFileID) {
		t.Errorf("non-fibc fibcpugpu contract file got %v, want ErrInvalidFileID", err)
	}

	// 3. Valid regular file in exports, profiles, reports, and read-only contracts.
	exportContent := []byte("export-payload")
	if err := os.WriteFile(filepath.Join(fs.ExportsDir(), "sample.fibc"), exportContent, 0o600); err != nil {
		t.Fatalf("write sample export: %v", err)
	}
	ef, err := fs.OpenExport("sample.fibc")
	if err != nil {
		t.Fatalf("OpenExport(sample.fibc): %v", err)
	}
	gotExport, _ := io.ReadAll(ef)
	_ = ef.Close()
	if !bytes.Equal(gotExport, exportContent) {
		t.Errorf("OpenExport content=%q, want %q", gotExport, exportContent)
	}

	profileContent := []byte("pprof-bytes")
	if err := os.WriteFile(filepath.Join(fs.ProfilesDir(), "cpu_1.pprof"), profileContent, 0o600); err != nil {
		t.Fatalf("write sample profile: %v", err)
	}
	pf, err := fs.OpenProfile("cpu_1.pprof")
	if err != nil {
		t.Fatalf("OpenProfile: %v", err)
	}
	gotProfile, _ := io.ReadAll(pf)
	_ = pf.Close()
	if !bytes.Equal(gotProfile, profileContent) {
		t.Errorf("OpenProfile content=%q, want %q", gotProfile, profileContent)
	}

	// WriteReport + OpenReport roundtrip and atomic overwrite.
	if err := fs.WriteReport("job-1.json", []byte(`{"ok":true}`)); err != nil {
		t.Fatalf("WriteReport: %v", err)
	}
	if err := fs.WriteReport("job-1.json", []byte(`{"ok":true,"v":2}`)); err != nil {
		t.Fatalf("WriteReport overwrite: %v", err)
	}
	rf, err := fs.OpenReport("job-1.json")
	if err != nil {
		t.Fatalf("OpenReport: %v", err)
	}
	gotReport, _ := io.ReadAll(rf)
	_ = rf.Close()
	if string(gotReport) != `{"ok":true,"v":2}` {
		t.Errorf("OpenReport content=%q, want v2 JSON", gotReport)
	}

	// 4. Read-only contract inspection and ListInspectable whitelist.
	list, err := fs.ListInspectable()
	if err != nil {
		t.Fatalf("ListInspectable: %v", err)
	}
	foundExport := false
	foundFib94 := false
	foundOracle := false
	foundFibCPUGPU94 := false
	for _, item := range list {
		if item.Scope == ScopeExports && item.FileID == "sample.fibc" && !item.ReadOnly {
			foundExport = true
		}
		if item.Scope == ScopeFibGPUContracts && item.FileID == "fib_94.fibc" && item.ReadOnly {
			foundFib94 = true
		}
		if item.Scope == ScopeFibPolyContracts && item.FileID == "oracle.fibc" && item.ReadOnly {
			foundOracle = true
		}
		if item.Scope == ScopeFibCPUGPUContracts && item.FileID == "fib_94.fibc" && item.ReadOnly {
			foundFibCPUGPU94 = true
		}
		if !strings.HasSuffix(item.FileID, ".fibc") && !strings.HasSuffix(item.FileID, ".fibc.zst") {
			t.Errorf("ListInspectable returned non-FIBC file: %+v", item)
		}
	}
	if !foundExport || !foundFib94 || !foundOracle || !foundFibCPUGPU94 {
		t.Errorf("ListInspectable missing expected files: export=%v fib94=%v oracle=%v fibcpugpu94=%v (list=%+v)", foundExport, foundFib94, foundOracle, foundFibCPUGPU94, list)
	}

	cf, err := fs.OpenInspectable(ScopeFibGPUContracts, "fib_94.fibc")
	if err != nil {
		t.Fatalf("OpenInspectable(fibgpu-contracts, fib_94.fibc): %v", err)
	}
	_ = cf.Close()
	cf4, err := fs.OpenInspectable(ScopeFibCPUGPUContracts, "fib_94.fibc")
	if err != nil {
		t.Fatalf("OpenInspectable(fibcpugpu-contracts, fib_94.fibc): %v", err)
	}
	_ = cf4.Close()
	resolvedPath, err := fs.ResolveInspectablePath(ScopeFibPolyContracts, "oracle.fibc")
	if err != nil || !strings.HasSuffix(resolvedPath, "oracle.fibc") {
		t.Fatalf("ResolveInspectablePath(oracle.fibc) = (%q, %v)", resolvedPath, err)
	}
	resolvedFibCPUGPU, err := fs.ResolveInspectablePath(ScopeFibCPUGPUContracts, "fib_94.fibc")
	if err != nil || !strings.HasSuffix(resolvedFibCPUGPU, "fib_94.fibc") {
		t.Fatalf("ResolveInspectablePath(fibcpugpu-contracts, fib_94.fibc) = (%q, %v)", resolvedFibCPUGPU, err)
	}

	// 5. Symlink pointing outside exports/ and inside reports/ must be rejected by Lstat + os.Root.
	exportLink := filepath.Join(fs.ExportsDir(), "escape.fibc")
	if err := os.Symlink(outsideFile, exportLink); err != nil {
		t.Skipf("os.Symlink unavailable in this environment: %v", err)
	}
	if _, err := fs.OpenExport("escape.fibc"); !errors.Is(err, ErrSymlinkRejected) || ErrorCodeOf(err) != config.ErrForbidden {
		t.Errorf("OpenExport(symlink) got (%v, code=%s), want ErrSymlinkRejected / ERR_FORBIDDEN", err, ErrorCodeOf(err))
	}
	if _, err := fs.OpenInspectable(ScopeExports, "escape.fibc"); !errors.Is(err, ErrSymlinkRejected) {
		t.Errorf("OpenInspectable(symlink) got %v, want ErrSymlinkRejected", err)
	}
	if _, err := fs.ResolveInspectablePath(ScopeExports, "escape.fibc"); !errors.Is(err, ErrSymlinkRejected) {
		t.Errorf("ResolveInspectablePath(symlink) got %v, want ErrSymlinkRejected", err)
	}

	// ListInspectable must hide symlinks.
	listAfterLink, err := fs.ListInspectable()
	if err != nil {
		t.Fatalf("ListInspectable after symlink: %v", err)
	}
	for _, item := range listAfterLink {
		if item.FileID == "escape.fibc" {
			t.Errorf("ListInspectable exposed symlink: %+v", item)
		}
	}

	// WriteReport must refuse to overwrite an existing symlink target.
	reportLink := filepath.Join(fs.ReportsDir(), "escape.json")
	if err := os.Symlink(outsideFile, reportLink); err == nil {
		if err := fs.WriteReport("escape.json", []byte("overwrite")); !errors.Is(err, ErrSymlinkRejected) {
			t.Errorf("WriteReport(symlink) got %v, want ErrSymlinkRejected", err)
		}
	}
}

func TestFileStoreCreateTempAndPurgeTmp(t *testing.T) {
	t.Parallel()

	fs, err := NewFileStore(filepath.Join(t.TempDir(), ".cockpit-data"), "")
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	t.Cleanup(func() { _ = fs.Close() })

	// Invalid temp extensions rejected.
	for _, badExt := range []string{"../x", "/x", "fibc", ".a/b", ".a..b"} {
		if _, _, err := fs.CreateTemp(badExt); !errors.Is(err, ErrInvalidFileID) {
			t.Errorf("CreateTemp(%q) got %v, want ErrInvalidFileID", badExt, err)
		}
	}

	f, p, err := fs.CreateTemp(".fibc")
	if err != nil {
		t.Fatalf("CreateTemp(.fibc): %v", err)
	}
	if _, err := f.Write([]byte("staged")); err != nil {
		_ = f.Close()
		t.Fatalf("write temp: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close temp: %v", err)
	}
	if !strings.HasPrefix(p, fs.TmpDir()) || !strings.HasSuffix(p, ".fibc") {
		t.Errorf("unexpected temp path %q (tmpDir=%q)", p, fs.TmpDir())
	}

	if err := fs.PurgeTmp(); err != nil {
		t.Fatalf("PurgeTmp: %v", err)
	}
	if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected temp file %q to be purged, stat err=%v", p, err)
	}

	// Tmp directory remains usable after purge.
	f2, p2, err := fs.CreateTemp(".fibc.zst")
	if err != nil {
		t.Fatalf("CreateTemp after PurgeTmp: %v", err)
	}
	_ = f2.Close()
	if _, err := os.Stat(p2); err != nil {
		t.Errorf("expected new temp file %q to exist: %v", p2, err)
	}
}
