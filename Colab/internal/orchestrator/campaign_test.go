package orchestrator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fib/Colab/internal/bundle"
	"github.com/agbruneau/Fib/Colab/internal/colabcli"
	"github.com/agbruneau/Fib/Colab/internal/remoteprobe"
	"github.com/agbruneau/Fib/Colab/internal/report"
)

func TestCampaignPreFlightAndDryRun(t *testing.T) {
	t.Parallel()

	fc := colabcli.NewFakeClient()
	orch := New(Config{Client: fc, Provider: ProviderColab})

	// Campaign is strictly forbidden on --provider colab (ExitUsage = 2).
	if _, err := orch.Campaign(t.Context(), CampaignRequest{Profile: "B", DryRun: true}); ExitCodeOf(err) != ExitUsage {
		t.Fatalf("Campaign(colab) exit = %d, want 2", ExitCodeOf(err))
	}

	// Invalid profile, steps, step timeout (>12h), campaign timeout (>24h).
	badReqs := []CampaignRequest{
		{Provider: ProviderSSH, Profile: "C", DryRun: true},
		{Provider: ProviderSSH, Profile: "B", Steps: "bad_idx", DryRun: true},
		{Provider: ProviderSSH, Profile: "B", StepTimeout: 12*time.Hour + time.Second, DryRun: true},
		{Provider: ProviderSSH, Profile: "B", CampaignTimeout: 24*time.Hour + time.Second, DryRun: true},
		{Provider: ProviderSSH, Profile: "B", Steps: ",,,"},
	}
	for _, req := range badReqs {
		if _, err := orch.Campaign(t.Context(), req); ExitCodeOf(err) != ExitUsage {
			t.Errorf("Campaign(%+v) exit = %d, want 2", req, ExitCodeOf(err))
		}
	}
	if _, err := orch.Campaign(t.Context(), CampaignRequest{Provider: ProviderSSH, Sequence: "bogus", Profile: "B", DryRun: true}); ExitCodeOf(err) != ExitUsage {
		t.Errorf("Campaign invalid sequence exit = %d, want 2", ExitCodeOf(err))
	}
	dryLucas, err := orch.Campaign(t.Context(), CampaignRequest{Provider: ProviderSSH, Sequence: "lucas", Profile: "B", DryRun: true})
	if err != nil || !dryLucas.OK || dryLucas.Sequence != "lucas" {
		t.Fatalf("Campaign(dry-run lucas) = (%+v, %v)", dryLucas, err)
	}

	// Offline --dry-run Profile B & Profile A run at strictly 0 USD and 0 SSH calls.
	outDir := t.TempDir()
	dryB, err := orch.Campaign(t.Context(), CampaignRequest{
		Provider:      ProviderSSH,
		Profile:       "B",
		DryRun:        true,
		HourlyRateUSD: 2.0,
		StepTimeout:   4 * time.Hour,
		OutDir:        outDir,
	})
	if err != nil || !dryB.OK || !dryB.DryRun || dryB.OverallStatus != "PASS" || len(dryB.Steps) != 3 || dryB.EstimatedMaxUSD <= 0 || dryB.TeardownNotice == "" {
		t.Fatalf("Campaign(dry-run B) = (%+v, %v)", dryB, err)
	}
	if len(fc.Calls) != 0 {
		t.Fatalf("expected 0 SSH calls on dry-run, got %v", fc.Calls)
	}
	if _, statErr := os.Stat(filepath.Join(outDir, "campaign_report.json")); statErr != nil {
		t.Errorf("expected persisted dry-run campaign_report.json: %v", statErr)
	}

	dryA, err := orch.Campaign(t.Context(), CampaignRequest{
		Provider: ProviderSSH,
		Profile:  "A",
		DryRun:   true,
	})
	if err != nil || !dryA.OK || len(dryA.Steps) != 6 {
		t.Fatalf("Campaign(dry-run A) = (%+v, %v)", dryA, err)
	}

	// Live campaign guardrails: missing consent, missing hourly rate, budget exceeded -> ExitUsage at 0 calls.
	for _, req := range []CampaignRequest{
		{Provider: ProviderSSH, Profile: "B", HourlyRateUSD: 2.0, MaxUSD: 50.0},
		{Provider: ProviderSSH, Profile: "B", YesSpendUSD: true, MaxUSD: 50.0},
		{Provider: ProviderSSH, Profile: "B", YesSpendUSD: true, HourlyRateUSD: 20.0, MaxUSD: 10.0, StepTimeout: 2 * time.Hour},
	} {
		if _, cErr := orch.Campaign(t.Context(), req); ExitCodeOf(cErr) != ExitUsage {
			t.Errorf("Campaign live guardrail %+v exit = %d, want 2", req, ExitCodeOf(cErr))
		}
	}
	if len(fc.Calls) != 0 {
		t.Fatalf("expected 0 SSH calls after pre-flight rejections, got %v", fc.Calls)
	}
}

func TestCampaignSSHNominalPartialFailureAndOversizedCert(t *testing.T) {
	t.Parallel()

	makeCampaignFixture := func(t *testing.T, mode string) (*Orchestrator, *colabcli.FakeClient, string, *string) {
		t.Helper()
		vmRoot := t.TempDir()
		fc := colabcli.NewFakeClient()
		fc.Provider = ProviderSSH
		fc.RemoteArch = "aarch64"
		fc.WorkFSType = "ext4"
		fc.WorkFreeBytes = 500 << 30
		fc.LocalRootDir = vmRoot
		var capturedRunDir string

		fc.SSHHandler = func(_ context.Context, _ string, argv []string) (*colabcli.ExecResult, error) {
			if len(argv) == 0 {
				return &colabcli.ExecResult{ExitCode: 2}, nil
			}
			switch argv[0] {
			case "mkdir":
				for _, a := range argv[1:] {
					if !strings.HasPrefix(a, "-") {
						_ = os.MkdirAll(fc.MapRemotePath(a), 0o700)
						if strings.HasSuffix(a, "/ckpt") {
							capturedRunDir = strings.TrimSuffix(a, "/ckpt")
							_ = os.WriteFile(filepath.Join(fc.MapRemotePath(a), "checkpoint.json"), []byte(`{"n":"3210000000000"}`), 0o600)
						}
						if strings.HasSuffix(a, "/spill") {
							_ = os.WriteFile(filepath.Join(fc.MapRemotePath(a), "slab.bin"), []byte("scratch"), 0o600)
						}
					}
				}
				return &colabcli.ExecResult{ExitCode: 0}, nil
			case "chmod", "test":
				return &colabcli.ExecResult{ExitCode: 0}, nil
			}

			joined := strings.Join(argv, " ")
			if strings.Contains(joined, "doctor") {
				return &colabcli.ExecResult{
					ExitCode: 0,
					Stdout:   `{"ram_total_bytes":68719476736,"ram_avail_bytes":64000000000,"io_backend_mode":"io_uring_direct","io_uring_ok":true,"punch_hole_ok":true}`,
				}, nil
			}
			if strings.Contains(joined, " calc ") {
				return &colabcli.ExecResult{
					ExitCode: 0,
					Stdout:   `{"sci":"1.953282128707757731632014947596256e+208987"}`,
				}, nil
			}
			if strings.Contains(joined, " campaign ") {
				if mode == "remote-fail" {
					return &colabcli.ExecResult{ExitCode: 5, Stderr: "step timeout"}, nil
				}
				outRemote := findArgVal(argv, "--out-dir")
				outLocal := fc.MapRemotePath(outRemote)
				_ = os.MkdirAll(outLocal, 0o700)
				certRemote := outRemote + "/step_100000.cert.json"
				certPayload := []byte(`{"cert_version":"1.1","n":100000}`)
				if mode == "oversized-cert" {
					certPayload = bytes.Repeat([]byte("A"), maxCampaignCertPullBytes+128)
				}
				_ = os.WriteFile(fc.MapRemotePath(certRemote), certPayload, 0o600)
				overall := "PASS"
				stopReason := ""
				if mode == "abort-tbw" {
					overall = "ABORT_TBW"
					stopReason = "max TBW exceeded"
				}
				rawRep, _ := json.Marshal(map[string]any{
					"schema_version":    "fibtitan-campaign-v1",
					"profile":           "B",
					"dry_run":           false,
					"projected_tbw_gib": 120.5,
					"measured_tbw_gib":  110.2,
					"overall_status":    overall,
					"stop_reason":       stopReason,
					"steps": []map[string]any{
						{
							"n":                 "100000",
							"regime":            "R1",
							"toom_chain":        []int{3, 2},
							"status":            "PASS",
							"elapsed_ms":        "42",
							"peak_ram_bytes":    "1048576",
							"peak_disk_bytes":   "0",
							"total_write_bytes": "0",
							"sustained_io_gbs":  4.2,
							"residual_bytes":    "0",
							"cert_path":         certRemote,
							"verified":          true,
							"bin_e2e_verified":  true,
							"feasible":          true,
						},
					},
				})
				_ = os.WriteFile(filepath.Join(outLocal, "campaign_report.json"), rawRep, 0o600)
				if mode == "abort-tbw" {
					return &colabcli.ExecResult{ExitCode: 4, Stdout: string(rawRep), Stderr: "max TBW exceeded"}, nil
				}
				return &colabcli.ExecResult{ExitCode: 0, Stdout: string(rawRep)}, nil
			}
			return &colabcli.ExecResult{ExitCode: 0}, nil
		}

		orch := New(Config{
			Client:        fc,
			Provider:      ProviderSSH,
			RemoteWorkDir: "/var/tmp/fibcolab",
			SSHHost:       "10.0.0.50",
			LocalRunner: func(_ context.Context, _ string, _ []string) (string, string, int, error) {
				return `{"verified":true,"status":"VERIFIED_CERT_ONLY","ed25519_verified":true}`, "", 0, nil
			},
			BuildLinuxFn: func(_ context.Context, _ bundle.RepoPaths, opts bundle.BuildLinuxOptions) (*bundle.LinuxArtifacts, error) {
				dir := opts.StagingDir
				_ = os.MkdirAll(dir, 0o700)
				stub := filepath.Join(dir, "fibtitan")
				_ = os.WriteFile(stub, []byte("bin"), 0o600)
				tar := filepath.Join(dir, "engines.tar.gz")
				_ = os.WriteFile(tar, []byte("tar"), 0o600)
				return &bundle.LinuxArtifacts{
					FibtitanPath:     stub,
					EnginesTarGzPath: tar,
					TargetArch:       opts.TargetArch,
					BundleSHA256:     "camp1234567890abcdef",
				}, nil
			},
			BuildHostFn: func(_ context.Context, _ bundle.RepoPaths, _ bundle.BuildHostOptions) (*bundle.HostArtifacts, error) {
				return &bundle.HostArtifacts{FibtitanPath: "fibtitan"}, nil
			},
		})
		return orch, fc, vmRoot, &capturedRunDir
	}

	// 1. Nominal SSH campaign: pulls campaign_report.json + TitanCert <= 4 KiB, verifies Ed25519, D-08 purge.
	t.Run("Nominal", func(t *testing.T) {
		t.Parallel()
		orch, _, vmRoot, _ := makeCampaignFixture(t, "nominal")
		outDir := t.TempDir()
		rep, err := orch.Campaign(t.Context(), CampaignRequest{
			Provider:         ProviderSSH,
			Profile:          "B",
			Steps:            "100k",
			MaxTBWGiB:        2500,
			MinNVMeGBs:       3.0,
			CheckpointPolicy: "auto",
			OutDir:           outDir,
			YesSpendUSD:      true,
			HourlyRateUSD:    1.20,
			MaxUSD:           10.0,
			StepTimeout:      2 * time.Hour,
			CampaignTimeout:  6 * time.Hour,
		})
		if err != nil {
			t.Fatalf("Campaign nominal failed: %v", err)
		}
		if !rep.OK || rep.OverallStatus != "PASS" || !rep.RemotePurged || rep.RemoteArch != "aarch64" || rep.IOBackendMode != "io_uring_direct" || rep.TeardownNotice == "" {
			t.Fatalf("unexpected nominal CampaignReport: %+v", rep)
		}
		if len(rep.CertPaths) != 1 || !rep.Steps[0].Ed25519Verified || len(rep.Steps[0].ToomChain) != 2 || !rep.Steps[0].BinE2EVerified {
			t.Fatalf("expected 1 Ed25519-verified step cert with ToomChain & BinE2EVerified, got %+v", rep.Steps)
		}
		if _, statErr := os.Stat(rep.CertPaths[0]); statErr != nil {
			t.Errorf("local pulled cert missing: %v", statErr)
		}
		if _, statErr := os.Stat(filepath.Join(outDir, "campaign_report.json")); statErr != nil {
			t.Errorf("local campaign_report.json missing: %v", statErr)
		}
		assertZeroResidualDir(t, filepath.Join(vmRoot, "dev", "shm"))
	})

	// 2. Partial remote failure: shred /dev/shm, purge spill, preserve ckpt, emit TeardownNotice.
	t.Run("PartialFailurePreservesCheckpoints", func(t *testing.T) {
		t.Parallel()
		orch, fc, vmRoot, runDirPtr := makeCampaignFixture(t, "remote-fail")
		rep, err := orch.Campaign(t.Context(), CampaignRequest{
			Provider:      ProviderSSH,
			Profile:       "B",
			Steps:         "100k",
			YesSpendUSD:   true,
			HourlyRateUSD: 1.0,
			MaxUSD:        5.0,
			StepTimeout:   1 * time.Hour,
		})
		if ExitCodeOf(err) != ExitTimeout || rep == nil || rep.OK || rep.TeardownNotice == "" {
			t.Fatalf("Campaign remote-fail = (%+v, %v), want ExitTimeout + TeardownNotice", rep, err)
		}
		if *runDirPtr == "" {
			t.Fatal("expected remote run dir created")
		}
		if _, statErr := os.Stat(filepath.Join(fc.MapRemotePath(*runDirPtr), "ckpt", "checkpoint.json")); statErr != nil {
			t.Errorf("expected ckpt preserved after partial campaign failure: %v", statErr)
		}
		if _, statErr := os.Stat(filepath.Join(fc.MapRemotePath(*runDirPtr), "spill")); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("expected spill purged after partial campaign failure, statErr=%v", statErr)
		}
		assertZeroResidualDir(t, filepath.Join(vmRoot, "dev", "shm"))
	})

	// 3. Oversized TitanCert (> 4 KiB) rejected fail-closed (EF-P5-04).
	t.Run("OversizedCertRejected", func(t *testing.T) {
		t.Parallel()
		orch, _, vmRoot, _ := makeCampaignFixture(t, "oversized-cert")
		if _, err := orch.Campaign(t.Context(), CampaignRequest{
			Provider:      ProviderSSH,
			Profile:       "B",
			Steps:         "100k",
			YesSpendUSD:   true,
			HourlyRateUSD: 1.0,
			MaxUSD:        5.0,
			StepTimeout:   1 * time.Hour,
		}); ExitCodeOf(err) != ExitRuntimeIO {
			t.Fatalf("oversized cert exit = %d, want 4", ExitCodeOf(err))
		}
		assertZeroResidualDir(t, filepath.Join(vmRoot, "dev", "shm"))
	})

	// 4. Remote ABORT_TBW exits 4 while still collecting partial campaign_report.json + step certs.
	t.Run("AbortTBWStatus", func(t *testing.T) {
		t.Parallel()
		orch, _, vmRoot, _ := makeCampaignFixture(t, "abort-tbw")
		outDir := t.TempDir()
		rep, err := orch.Campaign(t.Context(), CampaignRequest{
			Provider:      ProviderSSH,
			Profile:       "B",
			Steps:         "100k",
			OutDir:        outDir,
			YesSpendUSD:   true,
			HourlyRateUSD: 1.0,
			MaxUSD:        5.0,
			StepTimeout:   1 * time.Hour,
		})
		if ExitCodeOf(err) != ExitRuntimeIO || rep == nil || rep.OverallStatus != "ABORT_TBW" || len(rep.Steps) != 1 || !rep.Steps[0].Ed25519Verified || len(rep.CertPaths) != 1 {
			t.Fatalf("abort-tbw = (%+v, %v), want ExitRuntimeIO + collected partial report/cert", rep, err)
		}
		assertZeroResidualDir(t, filepath.Join(vmRoot, "dev", "shm"))
	})

	// 5. Native worker build triggered by --leaf-limbs + unsafe FS rejection + stdout fallback + invalid cert guards.
	t.Run("NativeBuildAndErrorGuards", func(t *testing.T) {
		t.Parallel()
		orch, fc, _, _ := makeCampaignFixture(t, "nominal")
		// aarch64 + CUDA without --fallback-cpu fails closed with ErrCUDAAarch64Unsupported.
		if _, armErr := orch.Campaign(t.Context(), CampaignRequest{
			Provider:      ProviderSSH,
			Profile:       "B",
			Steps:         "100k",
			LeafLimbs:     64,
			YesSpendUSD:   true,
			HourlyRateUSD: 1.0,
			MaxUSD:        5.0,
			StepTimeout:   1 * time.Hour,
		}); ExitCodeOf(armErr) != ExitRuntimeIO || !errors.Is(armErr, remoteprobe.ErrCUDAAarch64Unsupported) {
			t.Fatalf("Campaign aarch64 without --fallback-cpu err = %v, want ErrCUDAAarch64Unsupported", armErr)
		}
		rep, err := orch.Campaign(t.Context(), CampaignRequest{
			Provider:      ProviderSSH,
			Profile:       "B",
			Steps:         "100k",
			LeafLimbs:     64,
			FallbackCPU:   true,
			YesSpendUSD:   true,
			HourlyRateUSD: 1.0,
			MaxUSD:        5.0,
			StepTimeout:   1 * time.Hour,
		})
		if err != nil || !rep.OK {
			t.Fatalf("Campaign with LeafLimbs=64 + FallbackCPU failed: (%+v, %v)", rep, err)
		}

		// Unsafe work FS rejected fail-closed.
		fc.WorkFSType = "vfat"
		if _, fErr := orch.Campaign(t.Context(), CampaignRequest{
			Provider:      ProviderSSH,
			Profile:       "B",
			Steps:         "100k",
			YesSpendUSD:   true,
			HourlyRateUSD: 1.0,
			MaxUSD:        5.0,
			StepTimeout:   1 * time.Hour,
		}); ExitCodeOf(fErr) != ExitRuntimeIO {
			t.Errorf("Campaign vfat exit = %d, want 4", ExitCodeOf(fErr))
		}
		fc.WorkFSType = "ext4"

		// Helper unit checks: parseCampaignIndex, campaignNeedsNative, fetchCampaignReportPayload, pullAndVerifyStepCert.
		for raw, want := range map[string]uint64{"0": 0, "10k": 10_000, "2M": 2_000_000, "3B": 3_000_000_000, "4T": 4_000_000_000_000} {
			if got, pErr := parseCampaignIndex(raw); pErr != nil || got != want {
				t.Errorf("parseCampaignIndex(%q) = (%d, %v), want %d", raw, got, pErr, want)
			}
		}
		if _, pErr := parseCampaignIndex("9999999999999T"); pErr == nil {
			t.Error("expected overflow error on parseCampaignIndex")
		}
		if !campaignNeedsNative([]uint64{100_000_000}, 0) || !campaignNeedsNative([]uint64{100}, 64) || campaignNeedsNative([]uint64{100}, 0) {
			t.Error("unexpected campaignNeedsNative result")
		}
		raw, fErr := orch.fetchCampaignReportPayload(t.Context(), "fc-1", "/var/tmp/missing", `{"overall_status":"PASS"}`, t.TempDir())
		if fErr != nil || !strings.Contains(string(raw), "PASS") {
			t.Errorf("fetchCampaignReportPayload stdout fallback = (%q, %v)", string(raw), fErr)
		}
		if _, fErr := orch.fetchCampaignReportPayload(t.Context(), "fc-1", "/var/tmp/missing", "   ", t.TempDir()); ExitCodeOf(fErr) != ExitVerifyFail {
			t.Errorf("fetchCampaignReportPayload empty exit = %d, want 3", ExitCodeOf(fErr))
		}
		if pErr := orch.pullAndVerifyStepCert(t.Context(), "fc-1", "/var/tmp/out", &report.CampaignStepSummary{N: 10, CertPath: "../escape.json"}, t.TempDir(), t.TempDir(), "fibtitan", "pub", &report.CampaignReport{}); ExitCodeOf(pErr) != ExitVerifyFail {
			t.Errorf("pullAndVerifyStepCert traversal exit = %d, want 3", ExitCodeOf(pErr))
		}
		if pErr := orch.pullAndVerifyStepCert(t.Context(), "fc-1", "/var/tmp/out", &report.CampaignStepSummary{N: 10, CertPath: ""}, t.TempDir(), t.TempDir(), "fibtitan", "pub", &report.CampaignReport{}); pErr != nil {
			t.Errorf("pullAndVerifyStepCert empty path err = %v", pErr)
		}
		noSigOrch := New(Config{
			Client: fc,
			LocalRunner: func(_ context.Context, _ string, _ []string) (string, string, int, error) {
				return `{"verified":true,"status":"VERIFIED_CERT_ONLY","ed25519_verified":false}`, "", 0, nil
			},
		})
		outRemote := "/var/tmp/fibcolab/out"
		_ = os.MkdirAll(fc.MapRemotePath(outRemote), 0o700)
		_ = os.WriteFile(fc.MapRemotePath(outRemote+"/ok.cert.json"), []byte(`{"cert_version":"1.1","n":10}`), 0o600)
		if pErr := noSigOrch.pullAndVerifyStepCert(t.Context(), "fc-1", outRemote, &report.CampaignStepSummary{N: 10, CertPath: "ok.cert.json"}, t.TempDir(), t.TempDir(), "fibtitan", "pub", &report.CampaignReport{}); ExitCodeOf(pErr) != ExitVerifyFail {
			t.Errorf("pullAndVerifyStepCert unsigned exit = %d, want 3", ExitCodeOf(pErr))
		}
		// Pair TitanCert v1.2 allows up to 6144 bytes (4 KiB < 5 KiB <= 6 KiB), rejecting > 6144 bytes.
		pairCertPath := outRemote + "/pair_5k.cert.json"
		pairJSON := append([]byte(`{"cert_version":"1.2","sequence":"pair","n":10}`), bytes.Repeat([]byte(" "), 5000-47)...)
		_ = os.WriteFile(fc.MapRemotePath(pairCertPath), pairJSON, 0o600)
		if pErr := orch.pullAndVerifyStepCert(t.Context(), "fc-1", outRemote, &report.CampaignStepSummary{N: 10, CertPath: "pair_5k.cert.json"}, t.TempDir(), "", "fibtitan", "pub", &report.CampaignReport{Sequence: "pair"}); pErr != nil {
			t.Errorf("pullAndVerifyStepCert(pair 5KB) failed: %v", pErr)
		}
		overPairCertPath := outRemote + "/pair_7k.cert.json"
		_ = os.WriteFile(fc.MapRemotePath(overPairCertPath), bytes.Repeat([]byte(" "), maxCampaignPairCertPullBytes+64), 0o600)
		if pErr := orch.pullAndVerifyStepCert(t.Context(), "fc-1", outRemote, &report.CampaignStepSummary{N: 10, CertPath: "pair_7k.cert.json"}, t.TempDir(), t.TempDir(), "fibtitan", "pub", &report.CampaignReport{Sequence: "pair"}); ExitCodeOf(pErr) != ExitRuntimeIO {
			t.Errorf("pullAndVerifyStepCert(pair >6KB) exit = %d, want 4", ExitCodeOf(pErr))
		}
	})
}

func findArgVal(argv []string, flag string) string {
	for i := 0; i < len(argv)-1; i++ {
		if argv[i] == flag {
			return argv[i+1]
		}
	}
	return ""
}
