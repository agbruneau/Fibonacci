package artifacts_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fib/Cockpit/internal/artifacts"
	"github.com/agbruneau/Fib/Cockpit/internal/domain"
)

func openTestManager(t *testing.T, withContracts bool) (mgr *artifacts.Manager, dataDir string) {
	t.Helper()
	tmp := t.TempDir()
	dataDir = filepath.Join(tmp, "data")
	repoRoot := ""
	if withContracts {
		repoRoot = filepath.Join(tmp, "repo")
		contractsDir := filepath.Join(repoRoot, "GPU", "contracts")
		if err := os.MkdirAll(contractsDir, 0o700); err != nil {
			t.Fatalf("mkdir contracts: %v", err)
		}
		if err := os.WriteFile(filepath.Join(contractsDir, "fib_0.fibc"), []byte("FIBC0000"), 0o600); err != nil {
			t.Fatalf("write contract fibc: %v", err)
		}
		if err := os.WriteFile(filepath.Join(contractsDir, "ignore_test.go"), []byte("package x\n"), 0o600); err != nil {
			t.Fatalf("write contract go: %v", err)
		}
	}
	var err error
	mgr, err = artifacts.Open(dataDir, repoRoot)
	if err != nil {
		t.Fatalf("artifacts.Open: %v", err)
	}
	t.Cleanup(func() {
		if cErr := mgr.Close(); cErr != nil {
			t.Errorf("mgr.Close(): %v", cErr)
		}
	})
	return mgr, dataDir
}

func TestOpenWriteListReadAndPurge(t *testing.T) {
	t.Parallel()

	if _, openErr := artifacts.Open("", ""); openErr == nil {
		t.Fatal("expected error for empty dataDir")
	}
	// File blocking dataDir triggers Open error cleanly.
	blockingFile := filepath.Join(t.TempDir(), "not-a-dir")
	if wErr := os.WriteFile(blockingFile, []byte("x"), 0o600); wErr != nil {
		t.Fatal(wErr)
	}
	if _, openErr := artifacts.Open(blockingFile, ""); openErr == nil {
		t.Fatal("expected error when dataDir is a regular file")
	}

	mgr, dataDir := openTestManager(t, true)
	if mgr.DataDir() != dataDir {
		t.Errorf("DataDir = %q, want %q", mgr.DataDir(), dataDir)
	}

	certJSON := `{"cert_version":"1.1","protocol_version":4,"engine":"inproc","regime":"R0","n":10,"bitlen":6,"limbs":1,"fibc_sha256":"a","boundary_sha256":"b","low_limbs":[55],"top_limbs":[55],"sci":"5.5e+1","sci_precision":7,"parent_cassini_ok":true,"step_mod_ok":true,"challenge_primes":[7],"residues":[6],"cert_sha256":"c"}`
	if wErr := mgr.WriteCert("job1_gpu.cert.json", []byte(certJSON)); wErr != nil {
		t.Fatalf("WriteCert: %v", wErr)
	}
	if wErr := mgr.WriteCert("job2_gpu.cert.json", []byte("{malformed")); wErr != nil {
		t.Fatalf("WriteCert malformed: %v", wErr)
	}
	older := time.Now().Add(-2 * time.Minute)
	if chErr := os.Chtimes(filepath.Join(dataDir, "certs", "job2_gpu.cert.json"), older, older); chErr != nil {
		t.Fatal(chErr)
	}
	if wErr := mgr.WriteCert("../escape", []byte("{}")); !errors.Is(wErr, artifacts.ErrInvalidID) {
		t.Errorf("WriteCert traversal expected ErrInvalidID, got %v", wErr)
	}
	if wErr := mgr.WriteExport("job1.fibc", []byte("FIBCpayload")); wErr != nil {
		t.Fatalf("WriteExport: %v", wErr)
	}
	if wErr := mgr.WriteExport("notes.txt", []byte("other")); wErr != nil {
		t.Fatalf("WriteExport other: %v", wErr)
	}

	// Subdirectory and dotfile inside certs are skipped by List and rejected by Resolve/Open/WriteCert collision.
	if mkErr := os.MkdirAll(filepath.Join(dataDir, "certs", "subdir"), 0o700); mkErr != nil {
		t.Fatal(mkErr)
	}
	if wErr := os.WriteFile(filepath.Join(dataDir, "certs", ".hidden"), []byte("x"), 0o600); wErr != nil {
		t.Fatal(wErr)
	}
	if wErr := mgr.WriteCert("subdir", []byte("{}")); wErr == nil {
		t.Error("expected WriteCert rename error over existing directory")
	}

	// File blocking spill/checkpoint job directory triggers Create error branches.
	if wErr := os.WriteFile(filepath.Join(dataDir, "spill", "blocked_job"), []byte("f"), 0o600); wErr != nil {
		t.Fatal(wErr)
	}
	if _, e := mgr.CreateSpillDir("blocked_job"); e == nil {
		t.Error("expected CreateSpillDir error when file blocks job dir")
	}
	if wErr := os.WriteFile(filepath.Join(dataDir, "checkpoints", "blocked_cp"), []byte("f"), 0o600); wErr != nil {
		t.Fatal(wErr)
	}
	if _, e := mgr.CreateCheckpointDir("blocked_cp"); e == nil {
		t.Error("expected CreateCheckpointDir error when file blocks job dir")
	}

	// Regular file blocking certs subdir inside a new dataDir triggers openWritableRoots error.
	badData := t.TempDir()
	if wErr := os.WriteFile(filepath.Join(badData, "certs"), []byte("x"), 0o600); wErr != nil {
		t.Fatal(wErr)
	}
	if _, oErr := artifacts.Open(badData, ""); oErr == nil {
		t.Error("expected Open error when certs path is a regular file")
	}

	// Path helpers.
	cp, pErr := mgr.CertPath("job1_gpu.cert.json")
	if pErr != nil || !strings.HasSuffix(cp, "job1_gpu.cert.json") {
		t.Errorf("CertPath = (%q, %v)", cp, pErr)
	}
	ep, pErr := mgr.ExportPath("job1.fibc")
	if pErr != nil || !strings.HasSuffix(ep, "job1.fibc") {
		t.Errorf("ExportPath = (%q, %v)", ep, pErr)
	}
	if _, e := mgr.CertPath("../escape"); !errors.Is(e, artifacts.ErrInvalidID) {
		t.Errorf("CertPath traversal expected ErrInvalidID, got %v", e)
	}
	if _, e := mgr.ExportPath("bad/id"); !errors.Is(e, artifacts.ErrInvalidID) {
		t.Errorf("ExportPath traversal expected ErrInvalidID, got %v", e)
	}

	splitID, sErr := artifacts.SplitCertFilename("job_abc", 94)
	if sErr != nil || splitID != "job_abc_n94.cert.json" {
		t.Errorf("SplitCertFilename = (%q, %v)", splitID, sErr)
	}
	if _, e := artifacts.SplitCertFilename("../bad", 1); !errors.Is(e, artifacts.ErrInvalidID) {
		t.Errorf("SplitCertFilename bad id expected ErrInvalidID, got %v", e)
	}

	// List verifies certs preview, exports, and contracts (.go excluded).
	listed, lErr := mgr.List()
	if lErr != nil {
		t.Fatalf("List: %v", lErr)
	}
	if len(listed.Certs) != 2 {
		t.Fatalf("expected 2 certs, got %+v", listed.Certs)
	}
	if len(listed.Exports) != 2 {
		t.Fatalf("expected 2 exports, got %d", len(listed.Exports))
	}
	if len(listed.Contracts) != 1 || listed.Contracts[0].ID != "fib_0.fibc" {
		t.Fatalf("expected 1 contract fib_0.fibc, got %+v", listed.Contracts)
	}

	// ResolvePath, OpenArtifact, ReadArtifact.
	absCert, rErr := mgr.ResolvePath(domain.ScopeCerts, "job1_gpu.cert.json")
	if rErr != nil || !strings.HasSuffix(absCert, "job1_gpu.cert.json") {
		t.Fatalf("ResolvePath cert: (%q, %v)", absCert, rErr)
	}
	absContract, rErr := mgr.ResolvePath(domain.ScopeContracts, "fib_0.fibc")
	if rErr != nil || !strings.HasSuffix(absContract, "fib_0.fibc") {
		t.Fatalf("ResolvePath contract: (%q, %v)", absContract, rErr)
	}
	if _, e := mgr.ResolvePath(domain.ScopeCerts, "subdir"); !errors.Is(e, artifacts.ErrNotFound) {
		t.Errorf("ResolvePath directory expected ErrNotFound, got %v", e)
	}
	if _, _, e := mgr.OpenArtifact(domain.ScopeCerts, "subdir"); !errors.Is(e, artifacts.ErrNotFound) {
		t.Errorf("OpenArtifact directory expected ErrNotFound, got %v", e)
	}
	raw, readErr := mgr.ReadArtifact(domain.ScopeExports, "job1.fibc", 1024)
	if readErr != nil || string(raw) != "FIBCpayload" {
		t.Fatalf("ReadArtifact: (%q, %v)", raw, readErr)
	}
	if _, e := mgr.ReadArtifact(domain.ScopeExports, "job1.fibc", 4); e == nil {
		t.Error("expected maxBytes overflow error")
	}
	if _, e := mgr.ReadArtifact(domain.ScopeExports, "missing.fibc", 1024); !errors.Is(e, artifacts.ErrNotFound) {
		t.Errorf("ReadArtifact missing expected ErrNotFound, got %v", e)
	}

	// Traversal & missing errors.
	if _, e := mgr.ResolvePath("badscope", "job1.fibc"); !errors.Is(e, artifacts.ErrInvalidScope) {
		t.Errorf("expected ErrInvalidScope, got %v", e)
	}
	if _, e := mgr.ResolvePath(domain.ScopeCerts, "../x"); !errors.Is(e, artifacts.ErrInvalidID) {
		t.Errorf("expected ErrInvalidID, got %v", e)
	}
	if _, e := mgr.ResolvePath(domain.ScopeCerts, "missing.cert.json"); !errors.Is(e, artifacts.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", e)
	}
	if _, _, e := mgr.OpenArtifact("bad", "x"); !errors.Is(e, artifacts.ErrInvalidScope) {
		t.Errorf("OpenArtifact bad scope: %v", e)
	}
	if _, _, e := mgr.OpenArtifact(domain.ScopeCerts, "../x"); !errors.Is(e, artifacts.ErrInvalidID) {
		t.Errorf("OpenArtifact bad id: %v", e)
	}
	if _, _, e := mgr.OpenArtifact(domain.ScopeCerts, "missing.cert.json"); !errors.Is(e, artifacts.ErrNotFound) {
		t.Errorf("OpenArtifact missing: %v", e)
	}

	// Spill & checkpoints create/purge via os.Root.RemoveAll (D-08).
	spillDir, spErr := mgr.CreateSpillDir("job_01")
	if spErr != nil {
		t.Fatalf("CreateSpillDir: %v", spErr)
	}
	if wErr := os.WriteFile(filepath.Join(spillDir, "chunk.bin"), []byte("tmp"), 0o600); wErr != nil {
		t.Fatalf("write spill file: %v", wErr)
	}
	if pErr2 := mgr.PurgeSpillDir("job_01"); pErr2 != nil {
		t.Fatalf("PurgeSpillDir: %v", pErr2)
	}
	if _, statErr := os.Stat(spillDir); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("spillDir still exists after PurgeSpillDir: %v", statErr)
	}

	cpDir, cpErr := mgr.CreateCheckpointDir("job_01")
	if cpErr != nil {
		t.Fatalf("CreateCheckpointDir: %v", cpErr)
	}
	if wErr := os.WriteFile(filepath.Join(cpDir, "step.bin"), []byte("cp"), 0o600); wErr != nil {
		t.Fatalf("write checkpoint: %v", wErr)
	}
	if pErr2 := mgr.PurgeCheckpointDir("job_01"); pErr2 != nil {
		t.Fatalf("PurgeCheckpointDir: %v", pErr2)
	}
	if _, statErr := os.Stat(cpDir); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("checkpointDir still exists after PurgeCheckpointDir: %v", statErr)
	}

	// Invalid job IDs rejected for spill/checkpoint/WSL paths.
	if _, e := mgr.CreateSpillDir("../bad"); !errors.Is(e, artifacts.ErrInvalidID) {
		t.Errorf("CreateSpillDir bad id: %v", e)
	}
	if e := mgr.PurgeSpillDir("../bad"); !errors.Is(e, artifacts.ErrInvalidID) {
		t.Errorf("PurgeSpillDir bad id: %v", e)
	}
	if _, e := mgr.CreateCheckpointDir("../bad"); !errors.Is(e, artifacts.ErrInvalidID) {
		t.Errorf("CreateCheckpointDir bad id: %v", e)
	}
	if e := mgr.PurgeCheckpointDir("../bad"); !errors.Is(e, artifacts.ErrInvalidID) {
		t.Errorf("PurgeCheckpointDir bad id: %v", e)
	}

	// WSL native ext4 spill/checkpoint paths (never /mnt/c).
	wslSpill, wslErr := artifacts.WSLSpillDir("job_99")
	if wslErr != nil || wslSpill != "/var/tmp/fibcockpit/spill/job_99" || strings.HasPrefix(wslSpill, "/mnt/") {
		t.Errorf("WSLSpillDir = (%q, %v)", wslSpill, wslErr)
	}
	wslCP, wslErr := artifacts.WSLCheckpointDir("job_99")
	if wslErr != nil || wslCP != "/var/tmp/fibcockpit/checkpoints/job_99" || strings.HasPrefix(wslCP, "/mnt/") {
		t.Errorf("WSLCheckpointDir = (%q, %v)", wslCP, wslErr)
	}
	if _, e := artifacts.WSLSpillDir("../bad"); !errors.Is(e, artifacts.ErrInvalidID) {
		t.Errorf("WSLSpillDir bad id: %v", e)
	}
	if _, e := artifacts.WSLCheckpointDir("../bad"); !errors.Is(e, artifacts.ErrInvalidID) {
		t.Errorf("WSLCheckpointDir bad id: %v", e)
	}
}

func TestDownloadTicketsSingleUseAndExpiry(t *testing.T) {
	t.Parallel()

	mgr, _ := openTestManager(t, false)
	if wErr := mgr.WriteCert("c1.cert.json", []byte(`{"n":1}`)); wErr != nil {
		t.Fatalf("WriteCert: %v", wErr)
	}

	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	mgr.SetClock(func() time.Time { return now }, 30*time.Second)

	// Missing artifact cannot issue ticket.
	if _, e := mgr.IssueTicket(domain.ScopeCerts, "missing.cert.json"); !errors.Is(e, artifacts.ErrNotFound) {
		t.Errorf("expected ErrNotFound for missing artifact, got %v", e)
	}
	// Missing contracts root returns ErrNotFound.
	if _, e := mgr.ResolvePath(domain.ScopeContracts, "fib_0.fibc"); !errors.Is(e, artifacts.ErrNotFound) {
		t.Errorf("expected ErrNotFound when contracts absent, got %v", e)
	}
	// List works cleanly with absent contracts root.
	if listed, lErr := mgr.List(); lErr != nil || len(listed.Contracts) != 0 {
		t.Errorf("List without contracts: %+v err=%v", listed, lErr)
	}

	// Single-use success, second use fails.
	tk, iErr := mgr.IssueTicket(domain.ScopeCerts, "c1.cert.json")
	if iErr != nil {
		t.Fatalf("IssueTicket: %v", iErr)
	}
	if !strings.Contains(tk.DownloadURL, "/api/v1/artifacts/certs/c1.cert.json?ticket="+tk.Ticket) {
		t.Errorf("unexpected download_url: %q", tk.DownloadURL)
	}
	if cErr := mgr.ConsumeTicket(domain.ScopeCerts, "c1.cert.json", tk.Ticket); cErr != nil {
		t.Fatalf("first ConsumeTicket failed: %v", cErr)
	}
	if cErr := mgr.ConsumeTicket(domain.ScopeCerts, "c1.cert.json", tk.Ticket); !errors.Is(cErr, artifacts.ErrInvalidTicket) {
		t.Errorf("second ConsumeTicket expected ErrInvalidTicket, got %v", cErr)
	}

	// Wrong scope/id rejected and consumes ticket.
	tk2, iErr2 := mgr.IssueTicket(domain.ScopeCerts, "c1.cert.json")
	if iErr2 != nil {
		t.Fatalf("IssueTicket 2: %v", iErr2)
	}
	if cErr := mgr.ConsumeTicket(domain.ScopeExports, "c1.cert.json", tk2.Ticket); !errors.Is(cErr, artifacts.ErrInvalidTicket) {
		t.Errorf("wrong scope expected ErrInvalidTicket, got %v", cErr)
	}

	// Expired ticket rejected.
	tk3, iErr3 := mgr.IssueTicket(domain.ScopeCerts, "c1.cert.json")
	if iErr3 != nil {
		t.Fatalf("IssueTicket 3: %v", iErr3)
	}
	now = now.Add(31 * time.Second)
	if cErr := mgr.ConsumeTicket(domain.ScopeCerts, "c1.cert.json", tk3.Ticket); !errors.Is(cErr, artifacts.ErrInvalidTicket) {
		t.Errorf("expired ticket expected ErrInvalidTicket, got %v", cErr)
	}
	if cErr := mgr.ConsumeTicket(domain.ScopeCerts, "c1.cert.json", ""); !errors.Is(cErr, artifacts.ErrInvalidTicket) {
		t.Errorf("empty ticket expected ErrInvalidTicket, got %v", cErr)
	}

	// Closed manager error branches.
	if clErr := mgr.Close(); clErr != nil {
		t.Fatalf("Close: %v", clErr)
	}
	if e := mgr.WriteCert("x.cert.json", []byte("{}")); e == nil {
		t.Error("expected WriteCert error after Close")
	}
	if _, e := mgr.CreateSpillDir("j1"); e == nil {
		t.Error("expected CreateSpillDir error after Close")
	}
	if e := mgr.PurgeSpillDir("j1"); e == nil {
		t.Error("expected PurgeSpillDir error after Close")
	}
	if _, e := mgr.CreateCheckpointDir("j1"); e == nil {
		t.Error("expected CreateCheckpointDir error after Close")
	}
	if e := mgr.PurgeCheckpointDir("j1"); e == nil {
		t.Error("expected PurgeCheckpointDir error after Close")
	}
	if _, e := mgr.ResolvePath(domain.ScopeCerts, "c1.cert.json"); !errors.Is(e, artifacts.ErrNotFound) {
		t.Errorf("expected ErrNotFound on closed certs root, got %v", e)
	}
	if _, e := mgr.ResolvePath(domain.ScopeExports, "x.fibc"); !errors.Is(e, artifacts.ErrNotFound) {
		t.Errorf("expected ErrNotFound on closed exports root, got %v", e)
	}
	if listed, lErr := mgr.List(); lErr != nil || len(listed.Certs) != 0 {
		t.Errorf("List on closed manager: %+v err=%v", listed, lErr)
	}
	var nilMgr *artifacts.Manager
	if clErr := nilMgr.Close(); clErr != nil {
		t.Errorf("nil Manager.Close() returned %v", clErr)
	}
}
