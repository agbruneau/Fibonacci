package orchestrator

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fib/Colab/internal/bundle"
	"github.com/agbruneau/Fib/Colab/internal/colabcli"
	"github.com/agbruneau/Fib/Colab/internal/report"
)

// TestLocalRealBinariesE2E executes the REAL compiled host fibcalc (CPU/) and
// fibtitan (GPU/) binaries through Orchestrator + FakeClient in t.TempDir() at
// strictly 0 CU on F(0), F(93), F(94), and F(100_000).
func TestLocalRealBinariesE2E(t *testing.T) {
	t.Parallel()

	paths, err := bundle.ResolveRepoPaths(".")
	if err != nil {
		t.Fatalf("ResolveRepoPaths: %v", err)
	}
	hostStage := t.TempDir()
	hostArts, err := bundle.BuildLocalHostArtifacts(t.Context(), paths, bundle.BuildHostOptions{
		StagingDir:    hostStage,
		BuildCPU:      true,
		BuildGPU:      true,
		ReusePrebuilt: true,
	})
	if err != nil {
		t.Fatalf("BuildLocalHostArtifacts: %v", err)
	}

	makeOrch := func(t *testing.T) (*Orchestrator, *colabcli.FakeClient, string) {
		t.Helper()
		vmRoot := t.TempDir()
		fc := colabcli.NewFakeClient()
		fc.LocalRootDir = vmRoot
		fc.SSHHandler = func(ctx context.Context, _ string, argv []string) (*colabcli.ExecResult, error) {
			return runEmulatedVMCommand(ctx, fc, hostArts, argv)
		}
		leaseStore, lErr := colabcli.NewLeaseStore(filepath.Join(t.TempDir(), "leases.json"))
		if lErr != nil {
			t.Fatal(lErr)
		}
		orch := New(Config{
			Client:     fc,
			LeaseStore: leaseStore,
			RepoPaths:  paths,
			AuthMode:   "adc",
			BuildLinuxFn: func(_ context.Context, _ bundle.RepoPaths, opts bundle.BuildLinuxOptions) (*bundle.LinuxArtifacts, error) {
				// Return real host binaries so the local VM emulator executes them natively on Windows & Linux.
				arts := &bundle.LinuxArtifacts{BundleSHA256: "e2e1234567890abcdef"}
				if opts.BuildCPU {
					arts.FibcalcPath = hostArts.FibcalcPath
					arts.FibcalcSHA256 = "cpu"
				}
				if opts.BuildGPU {
					arts.FibtitanPath = hostArts.FibtitanPath
					arts.FibtitanSHA256 = "gpu"
				}
				return arts, nil
			},
			BuildHostFn: func(_ context.Context, _ bundle.RepoPaths, _ bundle.BuildHostOptions) (*bundle.HostArtifacts, error) {
				return hostArts, nil
			},
		})
		return orch, fc, vmRoot
	}

	// 1. CrossVerify (zero .fibc disk default, TitanCert v1.1 + Ed25519 + Merkle 16M + CompareCerts).
	for _, n := range []uint64{0, 93, 94, 100_000} {
		t.Run("CrossVerifyCertOnly", func(t *testing.T) {
			t.Parallel()
			orch, _, vmRoot := makeOrch(t)
			outDir := t.TempDir()
			certOut := filepath.Join(outDir, "xver.cert.json")
			repOut := filepath.Join(outDir, "xver.report.json")

			rep, err := orch.CrossVerify(t.Context(), CrossVerifyRequest{
				N:               n,
				GPUTier:         "L4",
				YesSpendCU:      true,
				MaxCU:           0.5,
				Timeout:         3 * time.Minute,
				Precision:       34,
				ChallengePrimes: 16,
				MerkleChunk:     "16M",
				CPUAlgo:         "fast",
				CertOutPath:     certOut,
				ReportOutPath:   repOut,
			})
			if err != nil {
				t.Fatalf("CrossVerify(%d) failed: %v", n, err)
			}
			if !rep.OK || rep.ProofStatus != report.ProofRemoteDualEngine || !rep.Ed25519Verified || !rep.SessionStopped || !rep.RemotePurged {
				t.Fatalf("CrossVerify(%d) unexpected report: %+v", n, rep)
			}
			if rep.Comparison == nil || !rep.Comparison.Match || !rep.Comparison.FIBCSHA256Match || !rep.Comparison.MerkleRootMatch {
				t.Fatalf("CrossVerify(%d) comparison failed: %+v", n, rep.Comparison)
			}
			assertZeroResidualDir(t, filepath.Join(vmRoot, "tmp"))
			assertZeroResidualDir(t, filepath.Join(vmRoot, "dev", "shm"))
		})
	}

	// 2. CrossVerify with --remote-fibc-verify + --pull-fibc -> LOCAL_FIBC_VERIFIED_END_TO_END.
	t.Run("CrossVerifyRemoteFIBCAndPull", func(t *testing.T) {
		t.Parallel()
		orch, _, vmRoot := makeOrch(t)
		outDir := t.TempDir()
		pullPath := filepath.Join(outDir, "fib_100k.fibc")
		nbPath := filepath.Join(outDir, "session.ipynb")

		rep, err := orch.CrossVerify(t.Context(), CrossVerifyRequest{
			N:                  100_000,
			GPUTier:            "L4",
			YesSpendCU:         true,
			MaxCU:              0.5,
			Timeout:            3 * time.Minute,
			Precision:          34,
			ChallengePrimes:    16,
			MerkleChunk:        "16M",
			RemoteFIBCVerify:   true,
			PullFIBCPath:       pullPath,
			ExportNotebookPath: nbPath,
		})
		if err != nil {
			t.Fatalf("CrossVerify(--remote-fibc-verify --pull-fibc) failed: %v", err)
		}
		if !rep.OK || rep.ProofStatus != report.ProofLocalFIBCVerified || !rep.Comparison.RemoteFIBCVerified || !rep.SessionStopped || !rep.RemotePurged {
			t.Fatalf("unexpected report: %+v", rep)
		}
		fibcBytes, rErr := os.ReadFile(pullPath)
		if rErr != nil {
			t.Fatalf("read pulled .fibc: %v", rErr)
		}
		sum := sha256.Sum256(fibcBytes)
		if hex.EncodeToString(sum[:]) != rep.FIBCSHA256 {
			t.Errorf("pulled .fibc sha256 mismatch: got %x want %s", sum, rep.FIBCSHA256)
		}
		if _, statErr := os.Stat(nbPath); statErr != nil {
			t.Errorf("exported notebook missing: %v", statErr)
		}
		assertZeroResidualDir(t, filepath.Join(vmRoot, "tmp"))
		assertZeroResidualDir(t, filepath.Join(vmRoot, "dev", "shm"))
	})

	// 3. Single-engine Run (--mode gpu cert-only, --mode gpu pull-fibc, --mode cpu cert-only & pull-fibc).
	for _, tc := range []struct {
		name     string
		mode     string
		pullFIBC bool
	}{
		{"Run_gpu_cert", "gpu", false},
		{"Run_gpu_pull", "gpu", true},
		{"Run_cpu_cert", "cpu", false},
		{"Run_cpu_pull", "cpu", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			orch, _, vmRoot := makeOrch(t)
			outDir := t.TempDir()
			certOut := filepath.Join(outDir, tc.name+".cert.json")
			repOut := filepath.Join(outDir, tc.name+".report.json")
			pullPath := ""
			wantProof := report.ProofRemoteCertConsistent
			if tc.pullFIBC {
				pullPath = filepath.Join(outDir, tc.name+".fibc")
				wantProof = report.ProofLocalFIBCVerified
			}

			rep, err := orch.Run(t.Context(), RunRequest{
				N:               100_000,
				Mode:            tc.mode,
				GPUTier:         "L4",
				YesSpendCU:      true,
				MaxCU:           0.5,
				Timeout:         3 * time.Minute,
				Precision:       15,
				ChallengePrimes: 16,
				MerkleChunk:     "16M",
				Checkpoint:      tc.mode == "gpu" && tc.pullFIBC,
				PullFIBCPath:    pullPath,
				CertOutPath:     certOut,
				ReportOutPath:   repOut,
			})
			if err != nil {
				t.Fatalf("%s failed: %v", tc.name, err)
			}
			if !rep.OK || rep.ProofStatus != wantProof || !rep.Ed25519Verified || !rep.SessionStopped || !rep.RemotePurged {
				t.Fatalf("%s unexpected report: %+v", tc.name, rep)
			}
			assertZeroResidualDir(t, filepath.Join(vmRoot, "tmp"))
			assertZeroResidualDir(t, filepath.Join(vmRoot, "dev", "shm"))
		})
	}
	// 4. Generic SSH provider real-binary E2E (Run, CrossVerify, Campaign) at strictly 0 USD.
	makeSSHOrch := func(t *testing.T) (*Orchestrator, *colabcli.FakeClient, string) {
		t.Helper()
		orch, fc, vmRoot := makeOrch(t)
		fc.Provider = ProviderSSH
		fc.RemoteArch = "x86_64"
		fc.WorkFSType = "ext4"
		fc.WorkFreeBytes = 200 << 30
		orch.Provider = ProviderSSH
		orch.RemoteWorkDir = "/var/tmp/fibcolab"
		orch.SSHHost = "10.0.0.99"
		return orch, fc, vmRoot
	}

	t.Run("SSH_Run_GPU_CertOnly", func(t *testing.T) {
		t.Parallel()
		orch, _, vmRoot := makeSSHOrch(t)
		outDir := t.TempDir()
		rep, err := orch.Run(t.Context(), RunRequest{
			N:                100_000,
			Mode:             "gpu",
			Provider:         ProviderSSH,
			YesSpendUSD:      true,
			HourlyRateUSD:    1.25,
			MaxUSD:           10.0,
			Timeout:          2 * time.Hour,
			Precision:        15,
			ChallengePrimes:  16,
			MerkleChunk:      "16M",
			CheckpointPolicy: "auto",
			CertOutPath:      filepath.Join(outDir, "ssh_run.cert.json"),
			ReportOutPath:    filepath.Join(outDir, "ssh_run.report.json"),
		})
		if err != nil {
			t.Fatalf("SSH Run failed: %v", err)
		}
		if !rep.OK || rep.Provider != ProviderSSH || !rep.Ed25519Verified || !rep.RemotePurged || rep.TeardownNotice == "" {
			t.Fatalf("SSH Run unexpected report: %+v", rep)
		}
		assertZeroRunDirs(t, filepath.Join(vmRoot, "var", "tmp", "fibcolab"))
		assertZeroResidualDir(t, filepath.Join(vmRoot, "dev", "shm"))
	})

	t.Run("SSH_CrossVerify_DualEngine", func(t *testing.T) {
		t.Parallel()
		orch, _, vmRoot := makeSSHOrch(t)
		rep, err := orch.CrossVerify(t.Context(), CrossVerifyRequest{
			N:               100_000,
			Provider:        ProviderSSH,
			YesSpendUSD:     true,
			HourlyRateUSD:   1.25,
			MaxUSD:          10.0,
			Timeout:         2 * time.Hour,
			Precision:       34,
			ChallengePrimes: 16,
			MerkleChunk:     "16M",
		})
		if err != nil {
			t.Fatalf("SSH CrossVerify failed: %v", err)
		}
		if !rep.OK || rep.Provider != ProviderSSH || rep.ProofStatus != report.ProofRemoteDualEngine || !rep.Ed25519Verified || !rep.RemotePurged || rep.TeardownNotice == "" {
			t.Fatalf("SSH CrossVerify unexpected report: %+v", rep)
		}
		if rep.Comparison == nil || !rep.Comparison.Match {
			t.Fatalf("SSH CrossVerify mismatch: %+v", rep.Comparison)
		}
		assertZeroRunDirs(t, filepath.Join(vmRoot, "var", "tmp", "fibcolab"))
		assertZeroResidualDir(t, filepath.Join(vmRoot, "dev", "shm"))
	})

	t.Run("SSH_Campaign_RealFibtitan", func(t *testing.T) {
		t.Parallel()
		orch, _, vmRoot := makeSSHOrch(t)
		outDir := t.TempDir()
		rep, err := orch.Campaign(t.Context(), CampaignRequest{
			Provider:        ProviderSSH,
			Profile:         "A",
			Steps:           "100000",
			OutDir:          outDir,
			YesSpendUSD:     true,
			HourlyRateUSD:   1.50,
			MaxUSD:          10.0,
			StepTimeout:     1 * time.Hour,
			CampaignTimeout: 2 * time.Hour,
		})
		if err != nil {
			t.Fatalf("SSH Campaign real fibtitan failed: %v", err)
		}
		if !rep.OK || rep.Provider != ProviderSSH || rep.OverallStatus != "PASS" || !rep.RemotePurged || rep.TeardownNotice == "" {
			t.Fatalf("SSH Campaign unexpected report: %+v", rep)
		}
		if len(rep.CertPaths) != 1 || !rep.Steps[0].Ed25519Verified {
			t.Fatalf("SSH Campaign expected 1 Ed25519-verified step cert, got %+v", rep.Steps)
		}
		assertZeroRunDirs(t, filepath.Join(vmRoot, "var", "tmp", "fibcolab"))
		assertZeroResidualDir(t, filepath.Join(vmRoot, "dev", "shm"))
	})

	// 5. Real-binary J6 Lucas & Pair E2E (TitanCert v1.2, LUCC v1, Pell identity, D-08) at 0 CU / 0 USD.
	for _, n := range []uint64{0, 92, 93, 100_000} {
		t.Run("CrossVerify_Lucas_CertOnly", func(t *testing.T) {
			t.Parallel()
			orch, _, vmRoot := makeOrch(t)
			outDir := t.TempDir()
			rep, err := orch.CrossVerify(t.Context(), CrossVerifyRequest{
				N:               n,
				Sequence:        "lucas",
				GPUTier:         "L4",
				YesSpendCU:      true,
				MaxCU:           0.5,
				Timeout:         3 * time.Minute,
				Precision:       34,
				ChallengePrimes: 16,
				MerkleChunk:     "16M",
				CPUAlgo:         "fast",
				CertOutPath:     filepath.Join(outDir, "lucas.cert.json"),
				ReportOutPath:   filepath.Join(outDir, "lucas.report.json"),
			})
			if err != nil {
				t.Fatalf("CrossVerify(lucas, %d) failed: %v", n, err)
			}
			if !rep.OK || rep.Sequence != "lucas" || rep.ProofStatus != report.ProofRemoteDualEngine || !rep.Ed25519Verified || !rep.SessionStopped || !rep.RemotePurged {
				t.Fatalf("CrossVerify(lucas, %d) unexpected report: %+v", n, rep)
			}
			if rep.Comparison == nil || !rep.Comparison.Match || !rep.Comparison.LUCCSHA256Match || !rep.Comparison.LucasIdentityMatch || rep.LUCCSHA256 == "" {
				t.Fatalf("CrossVerify(lucas, %d) comparison failed: %+v", n, rep.Comparison)
			}
			assertZeroResidualDir(t, filepath.Join(vmRoot, "tmp"))
			assertZeroResidualDir(t, filepath.Join(vmRoot, "dev", "shm"))
		})
	}

	t.Run("CrossVerify_Pair_RemoteVerifyAndPull", func(t *testing.T) {
		t.Parallel()
		orch, _, vmRoot := makeOrch(t)
		outDir := t.TempDir()
		pullPath := filepath.Join(outDir, "pair_100k.fibc")
		rep, err := orch.CrossVerify(t.Context(), CrossVerifyRequest{
			N:                100_000,
			Sequence:         "pair",
			GPUTier:          "L4",
			YesSpendCU:       true,
			MaxCU:            0.5,
			Timeout:          3 * time.Minute,
			Precision:        34,
			ChallengePrimes:  16,
			MerkleChunk:      "16M",
			RemoteFIBCVerify: true,
			PullFIBCPath:     pullPath,
		})
		if err != nil {
			t.Fatalf("CrossVerify(pair, remote+pull) failed: %v", err)
		}
		if !rep.OK || rep.Sequence != "pair" || rep.ProofStatus != report.ProofLocalFIBCVerified || !rep.Comparison.Match || !rep.Comparison.FIBCSHA256Match || !rep.Comparison.LUCCSHA256Match || !rep.Comparison.LucasIdentityMatch {
			t.Fatalf("CrossVerify(pair) unexpected report: %+v cmp=%+v", rep, rep.Comparison)
		}
		assertZeroResidualDir(t, filepath.Join(vmRoot, "tmp"))
		assertZeroResidualDir(t, filepath.Join(vmRoot, "dev", "shm"))
	})

	for _, mode := range []string{"gpu", "cpu"} {
		t.Run("Run_Lucas_PullLUCC_"+mode, func(t *testing.T) {
			t.Parallel()
			orch, _, vmRoot := makeOrch(t)
			outDir := t.TempDir()
			pullPath := filepath.Join(outDir, "lucas_100k.lucc")
			rep, err := orch.Run(t.Context(), RunRequest{
				N:               100_000,
				Sequence:        "lucas",
				Mode:            mode,
				GPUTier:         "L4",
				YesSpendCU:      true,
				MaxCU:           0.5,
				Timeout:         3 * time.Minute,
				Precision:       15,
				ChallengePrimes: 16,
				MerkleChunk:     "16M",
				PullFIBCPath:    pullPath,
				CertOutPath:     filepath.Join(outDir, "lucas.cert.json"),
			})
			if err != nil {
				t.Fatalf("Run(lucas, %s) failed: %v", mode, err)
			}
			if !rep.OK || rep.Sequence != "lucas" || rep.ProofStatus != report.ProofLocalFIBCVerified || !rep.Ed25519Verified || !rep.RemotePurged {
				t.Fatalf("Run(lucas, %s) unexpected report: %+v", mode, rep)
			}
			luccBytes, rErr := os.ReadFile(pullPath)
			if rErr != nil {
				t.Fatalf("read pulled .lucc: %v", rErr)
			}
			sum := sha256.Sum256(luccBytes)
			if hex.EncodeToString(sum[:]) != rep.LUCCSHA256 {
				t.Errorf("pulled .lucc sha256 mismatch: got %x want %s", sum, rep.LUCCSHA256)
			}
			assertZeroResidualDir(t, filepath.Join(vmRoot, "tmp"))
			assertZeroResidualDir(t, filepath.Join(vmRoot, "dev", "shm"))
		})
	}

	t.Run("SSH_Campaign_Lucas_RealFibtitan", func(t *testing.T) {
		t.Parallel()
		orch, _, vmRoot := makeSSHOrch(t)
		outDir := t.TempDir()
		rep, err := orch.Campaign(t.Context(), CampaignRequest{
			Provider:        ProviderSSH,
			Sequence:        "lucas",
			Profile:         "A",
			Steps:           "100000",
			OutDir:          outDir,
			YesSpendUSD:     true,
			HourlyRateUSD:   1.50,
			MaxUSD:          10.0,
			StepTimeout:     1 * time.Hour,
			CampaignTimeout: 2 * time.Hour,
		})
		if err != nil {
			t.Fatalf("SSH Campaign(lucas) real fibtitan failed: %v", err)
		}
		if !rep.OK || rep.Sequence != "lucas" || rep.OverallStatus != "PASS" || !rep.RemotePurged || len(rep.CertPaths) != 1 || !rep.Steps[0].Ed25519Verified {
			t.Fatalf("SSH Campaign(lucas) unexpected report: %+v", rep)
		}
		assertZeroRunDirs(t, filepath.Join(vmRoot, "var", "tmp", "fibcolab"))
		assertZeroResidualDir(t, filepath.Join(vmRoot, "dev", "shm"))
	})
}

func runEmulatedVMCommand(ctx context.Context, fc *colabcli.FakeClient, hostArts *bundle.HostArtifacts, argv []string) (*colabcli.ExecResult, error) {
	if len(argv) == 0 {
		return &colabcli.ExecResult{ExitCode: 2, Stderr: "empty argv"}, nil
	}
	switch argv[0] {
	case "uname":
		return &colabcli.ExecResult{ExitCode: 0, Stdout: "x86_64\n"}, nil
	case "mkdir":
		for _, a := range argv[1:] {
			if strings.HasPrefix(a, "-") {
				continue
			}
			if err := os.MkdirAll(fc.MapRemotePath(a), 0o700); err != nil {
				return &colabcli.ExecResult{ExitCode: 1, Stderr: err.Error()}, nil
			}
		}
		return &colabcli.ExecResult{ExitCode: 0}, nil
	case "chmod":
		return &colabcli.ExecResult{ExitCode: 0}, nil
	case "test":
		if len(argv) >= 3 && (argv[1] == "-f" || argv[1] == "-x") {
			if _, err := os.Stat(fc.MapRemotePath(argv[2])); err == nil {
				return &colabcli.ExecResult{ExitCode: 0}, nil
			}
			return &colabcli.ExecResult{ExitCode: 1}, nil
		}
		return &colabcli.ExecResult{ExitCode: 1}, nil
	case "rm":
		for _, a := range argv[1:] {
			if strings.HasPrefix(a, "-") {
				continue
			}
			_ = os.RemoveAll(fc.MapRemotePath(a))
		}
		return &colabcli.ExecResult{ExitCode: 0}, nil
	}

	// Verify the remote binary was staged, then invoke the host-native executable (.exe on Windows).
	mappedBin := fc.MapRemotePath(argv[0])
	if _, err := os.Stat(mappedBin); err != nil {
		return &colabcli.ExecResult{ExitCode: 127, Stderr: err.Error()}, nil
	}
	bin := mappedBin
	switch filepath.Base(argv[0]) {
	case "fibcalc":
		bin = hostArts.FibcalcPath
	case "fibtitan":
		bin = hostArts.FibtitanPath
	}
	translated := make([]string, 0, len(argv)-1)
	for _, a := range argv[1:] {
		if strings.HasPrefix(a, "/content/") || strings.HasPrefix(a, "/tmp/") || strings.HasPrefix(a, "/var/tmp/") || strings.HasPrefix(a, "/dev/shm/") {
			translated = append(translated, fc.MapRemotePath(a))
		} else {
			translated = append(translated, a)
		}
	}
	cmd := exec.CommandContext(ctx, bin, translated...)
	cmd.Stdin = bytes.NewReader(nil)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err == nil {
		return &colabcli.ExecResult{ExitCode: 0, Stdout: outBuf.String(), Stderr: errBuf.String()}, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return &colabcli.ExecResult{ExitCode: exitErr.ExitCode(), Stdout: outBuf.String(), Stderr: errBuf.String()}, nil
	}
	return &colabcli.ExecResult{ExitCode: 1, Stdout: outBuf.String(), Stderr: err.Error()}, nil
}

func assertZeroResidualDir(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return
		}
		t.Fatalf("ReadDir(%s): %v", dir, err)
	}
	if len(entries) != 0 {
		t.Errorf("expected 0 residual entries in %s, found %d", dir, len(entries))
	}
}

func assertZeroRunDirs(t *testing.T, workRoot string) {
	t.Helper()
	entries, err := os.ReadDir(workRoot)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return
		}
		t.Fatalf("ReadDir(%s): %v", workRoot, err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "fibcolab-") {
			t.Errorf("expected 0 residual run dir under %s, found %s", workRoot, e.Name())
		}
	}
}
