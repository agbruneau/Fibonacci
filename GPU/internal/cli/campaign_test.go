package cli

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fib/GPU/internal/fibc"
	"github.com/agbruneau/Fib/GPU/internal/oracle"
	"github.com/agbruneau/Fib/GPU/internal/protocol"
	"github.com/agbruneau/Fib/GPU/internal/sysinfo"
)

func makeCampaignHostA(diskProfile string, freeGiB uint64) *sysinfo.HostInfo {
	freeBytes := freeGiB << 30
	usable := uint64(0)
	if freeBytes > sysinfo.DiskSafetyMarginBytes {
		usable = freeBytes - sysinfo.DiskSafetyMarginBytes
	}
	return &sysinfo.HostInfo{
		OS:                "linux",
		Arch:              "amd64",
		CPUCores:          24,
		RAMTotalBytes:     64 << 30,
		RAMAvailBytes:     51 << 30,
		SpillDir:          "/var/tmp/fibtitan_spill",
		SpillFS:           "ext4",
		SpillFSSafe:       true,
		DiskFreeBytes:     freeBytes,
		DiskUsableBytes:   usable,
		WSL2:              true,
		WSLMntCFreeBytes:  freeBytes,
		DiskProfile:       diskProfile,
		IOBackendMode:     sysinfo.IOBackendIoUringDirect,
		HasGPU:            true,
		GPUVRAMTotalBytes: 16 << 30,
		GPUVRAMFreeBytes:  14 << 30,
		CPUWorkerPath:     "/fake/fibtitan-cpu",
		CUDAWorkerPath:    "/fake/fibtitan-cuda",
	}
}

func binetTopLimbsForTest(n, totalLimbs uint64) []uint64 {
	window := min(totalLimbs, fibc.BoundaryLimbWindow)
	if window == 0 {
		return nil
	}
	if n <= 93 {
		return oracle.FastDoublingMod2Pow64W(n, 1)
	}
	const prec = 832
	five := new(big.Float).SetPrec(prec).SetUint64(5)
	sqrt5 := new(big.Float).SetPrec(prec).Sqrt(five)
	phi := new(big.Float).SetPrec(prec).Add(new(big.Float).SetPrec(prec).SetUint64(1), sqrt5)
	phi.Quo(phi, new(big.Float).SetPrec(prec).SetUint64(2))

	resMant := new(big.Float).SetPrec(prec).SetUint64(1)
	resExp := int64(resMant.MantExp(resMant))
	baseMant := new(big.Float).SetPrec(prec).Set(phi)
	baseExp := int64(baseMant.MantExp(baseMant))
	for k := n; k > 0; k >>= 1 {
		if k&1 != 0 {
			resMant.Mul(resMant, baseMant)
			resExp += baseExp + int64(resMant.MantExp(resMant))
		}
		baseMant.Mul(baseMant, baseMant)
		baseExp = baseExp*2 + int64(baseMant.MantExp(baseMant))
	}
	resMant.Quo(resMant, sqrt5)
	resExp += int64(resMant.MantExp(resMant))

	skipped := totalLimbs - window
	shiftExp := int(resExp - int64(64*skipped))
	resMant.SetMantExp(resMant, shiftExp)
	intVal, _ := resMant.Int(nil)
	be := make([]byte, int(window)*8)
	intVal.FillBytes(be)
	out := make([]uint64, window)
	for i := range out {
		off := (len(out) - 1 - i) * 8
		out[i] = binary.BigEndian.Uint64(be[off : off+8])
	}
	return out
}

func makeSyntheticSessionResult(n, peakDisk, totalRead, totalWrite, elapsedMS uint64, ioMode string) *protocol.SessionResult {
	bitlen := oracle.ExactBitlen(n)
	limbs := fibc.LimbsCount(bitlen)
	window := int(min(limbs, fibc.BoundaryLimbWindow))
	low := oracle.FastDoublingMod2Pow64W(n, window)
	top := binetTopLimbsForTest(n, limbs)
	boundary := fibc.BoundarySHA256(n, bitlen, limbs, low, top)
	sci, _ := fibc.FormatScientific61(bitlen, top, limbs <= fibc.BoundaryLimbWindow, 7)
	primes, _ := oracle.DrawChallengePrimes(oracle.MinChallengePrimes)
	residues := make([]uint64, len(primes))
	for i, p := range primes {
		fn, _ := oracle.FastDoublingModUint64(n, p)
		residues[i] = fn
	}
	ramPeak := uint64(4 << 30)
	localCU := uint64(0)
	cert := oracle.TitanCertificate{
		CertVersion:     oracle.CertVersionV11,
		ProtocolVersion: oracle.ProtocolVersion,
		N:               n,
		Bitlen:          bitlen,
		Limbs:           limbs,
		Engine:          "cuda",
		Regime:          "R3",
		FIBCSHA256:      strings.Repeat("a", 64),
		BoundarySHA256:  boundary,
		LowLimbs:        low,
		TopLimbs:        top,
		Sci:             sci,
		SciPrecision:    7,
		ChallengePrimes: primes,
		Residues:        residues,
		ParentCassiniOK: true,
		StepModOK:       true,
		PeakDiskBytes:   &peakDisk,
		RAMPeakBytes:    &ramPeak,
		ElapsedMS:       &elapsedMS,
		LocalCUCost:     &localCU,
	}
	_ = oracle.SealCert(&cert)
	return &protocol.SessionResult{
		Items: []protocol.CommittedResult{{
			ItemIndex:      0,
			N:              n,
			Engine:         "cuda",
			Regime:         "R3",
			Bitlen:         bitlen,
			Limbs:          limbs,
			FIBCSHA256:     cert.FIBCSHA256,
			BoundarySHA256: boundary,
			LowLimbs:       low,
			TopLimbs:       top,
			Sci:            cert.Sci,
			Certificate:    cert,
		}},
		PeakDiskBytes:   peakDisk,
		RAMPeakBytes:    4 << 30,
		IOBackendMode:   ioMode,
		TotalReadBytes:  totalRead,
		TotalWriteBytes: totalWrite,
		ElapsedMS:       elapsedMS,
	}
}

func TestCampaignParseAndHelpers(t *testing.T) {
	t.Parallel()

	cmd, err := ParseArgs([]string{
		"campaign", "--profile", "b", "--steps", "250B,500B,2420B",
		"--dry-run", "--max-tbw-gib", "4500", "--min-nvme-gbs", "3.5",
		"--out-dir", "out", "--include-1t-bin-e2e", "--leaf-limbs", "64", "--json",
	})
	if err != nil {
		t.Fatalf("ParseArgs campaign failed: %v", err)
	}
	if cmd.Profile != "B" || !cmd.DryRun || cmd.MaxTBWGiB != 4500 || cmd.MinNVMeGBs != 3.5 ||
		cmd.OutDir != "out" || !cmd.Include1TBinE2E || len(cmd.CampaignSteps) != 3 || cmd.Timeout != 0 {
		t.Fatalf("unexpected parsed campaign command: %+v", cmd)
	}

	// Invalid campaign flags and positionals.
	for _, bad := range [][]string{
		{"campaign", "extra"},
		{"campaign", "--profile", "C"},
		{"campaign", "--steps", "bad"},
		{"campaign", "--max-tbw-gib", "0"},
		{"campaign", "--min-nvme-gbs", "-1"},
	} {
		if _, pErr := ParseArgs(bad); !errors.Is(pErr, ErrUsage) {
			t.Errorf("ParseArgs(%v) err = %v, want ErrUsage", bad, pErr)
		}
	}

	// DeriveCampaignStepTimeout floor 120m and scaling 2x.
	if d := DeriveCampaignStepTimeout(100); d != DefaultCalcTimeout {
		t.Errorf("DeriveCampaignStepTimeout(100) = %v, want %v", d, DefaultCalcTimeout)
	}
	if d := DeriveCampaignStepTimeout(0); d != DefaultCalcTimeout {
		t.Errorf("DeriveCampaignStepTimeout(0) = %v, want %v", d, DefaultCalcTimeout)
	}
	if d := DeriveCampaignStepTimeout(5000); d != 10000*time.Second {
		t.Errorf("DeriveCampaignStepTimeout(5000) = %v, want 10000s", d)
	}

	// PROTO-04 negative witness: reclaim_ratio = 0.89 < 0.90 rejected; 0.90 accepted.
	if err := ValidateReclaimRatio(0.89, MinReclaimRatio); err == nil || classifyError(err) != ExitRuntimeIO {
		t.Errorf("ValidateReclaimRatio(0.89) = %v (code=%d), want ExitRuntimeIO", err, classifyError(err))
	}
	if err := ValidateReclaimRatio(math.NaN(), MinReclaimRatio); err == nil {
		t.Error("ValidateReclaimRatio(NaN) expected error")
	}
	if err := ValidateReclaimRatio(0.90, MinReclaimRatio); err != nil {
		t.Errorf("ValidateReclaimRatio(0.90) unexpected error: %v", err)
	}

	// Sustained I/O calculation edge cases (elapsed_ms == 0 -> 0.0).
	if got := computeSustainedIOGBs(1_000_000_000, 1_000_000_000, 0); got != 0.0 {
		t.Errorf("computeSustainedIOGBs(elapsed=0) = %v, want 0.0", got)
	}
	if got := computeSustainedIOGBs(2_000_000_000, 1_000_000_000, 1000); math.Abs(got-3.0) > 1e-9 {
		t.Errorf("computeSustainedIOGBs = %v, want 3.0", got)
	}
}

func TestCampaignDryRunProfileAAndUnidirectionalB(t *testing.T) {
	t.Parallel()

	// 1. --profile A --dry-run on disk_profile B succeeds and writes 0 files to --out-dir.
	outDir := filepath.Join(t.TempDir(), "should_not_exist")
	r := &runner{
		probeFn: func(context.Context, string, string) (*sysinfo.HostInfo, error) {
			return makeCampaignHostA(sysinfo.DiskProfileB, 600), nil
		},
		runWorkerFn: func(context.Context, protocol.SessionConfig) (*protocol.SessionResult, error) {
			t.Fatal("worker must not be invoked during --dry-run")
			return nil, nil
		},
	}
	var out bytes.Buffer
	code := r.run(context.Background(), []string{"campaign", "--profile", "A", "--dry-run", "--out-dir", outDir, "--json"}, &out, &bytes.Buffer{})
	if code != ExitOK {
		t.Fatalf("dry-run A on B failed: code=%d out=%s", code, out.String())
	}
	if _, err := os.Stat(outDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dry-run must write 0 files (stat err=%v)", err)
	}
	var rep CampaignReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal dry-run report: %v", err)
	}
	if rep.SchemaVersion != CampaignSchemaVersion || !rep.DryRun || rep.OverallStatus != "PASS" || len(rep.Steps) != 6 || rep.LocalCUCost != 0 {
		t.Fatalf("unexpected dry-run report: %+v", rep)
	}

	// Text output dry-run also passes.
	var textOut bytes.Buffer
	if c := r.run(context.Background(), []string{"campaign", "--profile", "A", "--dry-run"}, &textOut, &bytes.Buffer{}); c != ExitOK || !strings.Contains(textOut.String(), "status=PASS") {
		t.Errorf("text dry-run = (%d, %q)", c, textOut.String())
	}

	// 2. PROTO-04: --profile B on disk_profile A -> ExitRuntimeIO (4).
	rProfA := &runner{
		probeFn: func(context.Context, string, string) (*sysinfo.HostInfo, error) {
			return makeCampaignHostA(sysinfo.DiskProfileA, 447), nil
		},
	}
	if c := rProfA.run(context.Background(), []string{"campaign", "--profile", "B", "--dry-run", "--json"}, &bytes.Buffer{}, &bytes.Buffer{}); c != ExitRuntimeIO {
		t.Errorf("--profile B on disk A exit = %d, want %d", c, ExitRuntimeIO)
	}

	// 3. PROTO-04: ProjectedTBWGiB > MaxTBWGiB -> ExitRuntimeIO (4) before first run.
	if c := r.run(context.Background(), []string{"campaign", "--profile", "A", "--max-tbw-gib", "100", "--json"}, &bytes.Buffer{}, &bytes.Buffer{}); c != ExitRuntimeIO {
		t.Errorf("projected TBW > max exit = %d, want %d", c, ExitRuntimeIO)
	}

	// 4. PROTO-04: Unsafe spill path FAT32 / /mnt/g -> ExitRuntimeIO (4).
	rUnsafe := &runner{
		probeFn: func(context.Context, string, string) (*sysinfo.HostInfo, error) {
			h := makeCampaignHostA(sysinfo.DiskProfileA, 447)
			h.SpillFS = "vfat"
			return h, nil
		},
	}
	if c := rUnsafe.run(context.Background(), []string{"campaign", "--profile", "A", "--dry-run", "--spill-dir", "/mnt/g/spill"}, &bytes.Buffer{}, &bytes.Buffer{}); c != ExitRuntimeIO {
		t.Errorf("unsafe spill path exit = %d, want %d", c, ExitRuntimeIO)
	}
}

func TestCampaignCircuitBreakersPROTO04(t *testing.T) {
	t.Parallel()

	// 1. Cumulative measured total_write_bytes > MaxTBWGiB stops before step k+1.
	t.Run("MeasuredTBWStopsNextStep", func(t *testing.T) {
		t.Parallel()
		var launched []uint64
		r := &runner{
			probeFn: func(context.Context, string, string) (*sysinfo.HostInfo, error) {
				return makeCampaignHostA(sysinfo.DiskProfileA, 447), nil
			},
			runWorkerFn: func(_ context.Context, cfg protocol.SessionConfig) (*protocol.SessionResult, error) {
				n := cfg.Init.Targets[0]
				launched = append(launched, n)
				return makeSyntheticSessionResult(n, 40<<30, 100<<30, 600<<30, 10_000, sysinfo.IOBackendIoUringDirect), nil
			},
		}
		spill := t.TempDir()
		code := r.run(context.Background(), []string{
			"campaign", "--profile", "A", "--steps", "250B,500B",
			"--max-tbw-gib", "500", "--spill-dir", spill, "--json",
		}, &bytes.Buffer{}, &bytes.Buffer{})
		if code != ExitRuntimeIO {
			t.Errorf("measured TBW overflow exit = %d, want %d", code, ExitRuntimeIO)
		}
		if len(launched) != 1 || launched[0] != 250_000_000_000 {
			t.Errorf("expected stop after first step, launched=%v", launched)
		}
	})

	// 2. sustained_io_gbs = 2.9 < 3.0 on F(500B) stops before F(1T).
	t.Run("LowThroughputOn500BStopsBefore1T", func(t *testing.T) {
		t.Parallel()
		var launched []uint64
		r := &runner{
			probeFn: func(context.Context, string, string) (*sysinfo.HostInfo, error) {
				return makeCampaignHostA(sysinfo.DiskProfileA, 447), nil
			},
			runWorkerFn: func(_ context.Context, cfg protocol.SessionConfig) (*protocol.SessionResult, error) {
				n := cfg.Init.Targets[0]
				launched = append(launched, n)
				// (1.9e9 + 1.0e9) / (1000 * 1e6) = 2.9 GB/s < 3.0 GB/s
				return makeSyntheticSessionResult(n, 80<<30, 1_900_000_000, 1_000_000_000, 1000, sysinfo.IOBackendPreadPoolDirect), nil
			},
		}
		spill := t.TempDir()
		code := r.run(context.Background(), []string{
			"campaign", "--profile", "A", "--steps", "500B,1T",
			"--min-nvme-gbs", "3.0", "--spill-dir", spill, "--json",
		}, &bytes.Buffer{}, &bytes.Buffer{})
		if code != ExitRuntimeIO {
			t.Errorf("low 500B throughput exit = %d, want %d", code, ExitRuntimeIO)
		}
		if len(launched) != 1 || launched[0] != campaignMilestone500B {
			t.Errorf("expected stop before 1T, launched=%v", launched)
		}
	})

	// 3. D-08 residual > 0 bytes in spillDir after step stops campaign with ExitRuntimeIO (4).
	t.Run("ResidualInSpillDirStopsCampaign", func(t *testing.T) {
		t.Parallel()
		var launched []uint64
		r := &runner{
			probeFn: func(context.Context, string, string) (*sysinfo.HostInfo, error) {
				return makeCampaignHostA(sysinfo.DiskProfileA, 447), nil
			},
			runWorkerFn: func(_ context.Context, cfg protocol.SessionConfig) (*protocol.SessionResult, error) {
				n := cfg.Init.Targets[0]
				launched = append(launched, n)
				return makeSyntheticSessionResult(n, 40<<30, 2_000_000_000, 2_000_000_000, 1000, sysinfo.IOBackendIoUringDirect), nil
			},
			afterStepHookFn: func(_ uint64, spillDir, _ string) {
				_ = os.WriteFile(filepath.Join(spillDir, "stray_residual.dat"), []byte("leak"), 0o600)
			},
		}
		spill := t.TempDir()
		code := r.run(context.Background(), []string{
			"campaign", "--profile", "A", "--steps", "250B,500B",
			"--spill-dir", spill, "--json",
		}, &bytes.Buffer{}, &bytes.Buffer{})
		if code != ExitRuntimeIO {
			t.Errorf("residual D-08 exit = %d, want %d", code, ExitRuntimeIO)
		}
		if len(launched) != 1 {
			t.Errorf("expected stop after residual step, launched=%v", launched)
		}
	})

	// 4. Divergence at step k (ExitVerifyFail = 3) prevents step k+1 from starting.
	t.Run("StepDivergenceExit3StopsEscalation", func(t *testing.T) {
		t.Parallel()
		var launched []uint64
		r := &runner{
			probeFn: func(context.Context, string, string) (*sysinfo.HostInfo, error) {
				return makeCampaignHostA(sysinfo.DiskProfileA, 447), nil
			},
			runWorkerFn: func(_ context.Context, cfg protocol.SessionConfig) (*protocol.SessionResult, error) {
				n := cfg.Init.Targets[0]
				launched = append(launched, n)
				return nil, protocol.ErrChallengeMismatch
			},
		}
		code := r.run(context.Background(), []string{
			"campaign", "--profile", "A", "--steps", "250B,500B",
			"--spill-dir", t.TempDir(), "--json",
		}, &bytes.Buffer{}, &bytes.Buffer{})
		if code != ExitVerifyFail {
			t.Errorf("divergence exit = %d, want %d", code, ExitVerifyFail)
		}
		if len(launched) != 1 {
			t.Errorf("expected step 2 not launched on divergence, launched=%v", launched)
		}
	})
}

func TestCampaignNominalSignEd25519AndBinE2EZeroResidual(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	spillDir := filepath.Join(tmpDir, "spill")
	outDir := filepath.Join(tmpDir, "out")

	// Generate Ed25519 signing key file (0600).
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ed25519 key: %v", err)
	}
	keyPath := filepath.Join(tmpDir, "sign.key")
	if wErr := os.WriteFile(keyPath, []byte(hex.EncodeToString(priv.Seed())+"\n"), 0o600); wErr != nil {
		t.Fatalf("write sign.key: %v", wErr)
	}

	// Use inproc engine on F(10), F(94) with binE2ETargetN=94 to exercise real Ed25519 signing,
	// real .fibc + Merkle 16M end-to-end verification, immediate .fibc deletion (D-08),
	// and atomic campaign_report.{json,md} generation.
	r := &runner{
		probeFn: func(context.Context, string, string) (*sysinfo.HostInfo, error) {
			return makeCampaignHostA(sysinfo.DiskProfileA, 447), nil
		},
		probeRAMFn: func() (uint64, uint64, error) {
			return 64 << 30, 51 << 30, nil
		},
		binE2ETargetN: 94,
	}

	var out bytes.Buffer
	code := r.run(context.Background(), []string{
		"campaign", "--profile", "A", "--engine", "inproc", "--steps", "10,94",
		"--spill-dir", spillDir, "--out-dir", outDir,
		"--sign-key", keyPath, "--include-1t-bin-e2e", "--json",
	}, &out, &bytes.Buffer{})
	if code != ExitOK {
		t.Fatalf("nominal campaign failed: code=%d out=%s", code, out.String())
	}

	var rep CampaignReport
	if uErr := json.Unmarshal(out.Bytes(), &rep); uErr != nil {
		t.Fatalf("unmarshal campaign report: %v", uErr)
	}
	if rep.OverallStatus != "PASS" || len(rep.Steps) != 2 || !rep.Steps[1].BinE2EVerified || !rep.Steps[1].Verified {
		t.Fatalf("unexpected nominal campaign report: %+v", rep)
	}
	if rep.Steps[0].ResidualBytes != 0 || rep.Steps[1].ResidualBytes != 0 {
		t.Errorf("expected 0 residual bytes: %+v", rep.Steps)
	}

	// Verify spillDir is strictly empty (opt-in .fibc deleted immediately, D-08).
	entries, rdErr := os.ReadDir(spillDir)
	if rdErr != nil || len(entries) != 0 {
		t.Errorf("expected empty spillDir after bin E2E (entries=%d err=%v)", len(entries), rdErr)
	}

	// Verify signed cert archived in outDir validates with public key, and reports exist.
	certBytes, rcErr := os.ReadFile(filepath.Join(outDir, "fib_94.cert.json"))
	if rcErr != nil {
		t.Fatalf("read archived cert: %v", rcErr)
	}
	var cert oracle.TitanCertificate
	if cuErr := json.Unmarshal(certBytes, &cert); cuErr != nil {
		t.Fatalf("unmarshal archived cert: %v", cuErr)
	}
	if vErr := oracle.VerifyCertificateEd25519(&cert, pub); vErr != nil {
		t.Errorf("archived cert Ed25519 signature invalid: %v", vErr)
	}
	if _, stErr := os.Stat(filepath.Join(outDir, "campaign_report.json")); stErr != nil {
		t.Errorf("campaign_report.json missing: %v", stErr)
	}
	mdBytes, mdErr := os.ReadFile(filepath.Join(outDir, "campaign_report.md"))
	if mdErr != nil || !strings.Contains(string(mdBytes), "[MESURÉ]") {
		t.Errorf("campaign_report.md missing or lacking [MESURÉ] marker: err=%v", mdErr)
	}
}
