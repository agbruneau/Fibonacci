package bench_test

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/bench"
)

func testHost() bench.HostSignature {
	return bench.HostSignature{
		OS:             "linux",
		Arch:           "amd64",
		CPUModel:       "Ryzen 9 9950X",
		CPUCores:       24,
		GPUName:        "NVIDIA GeForce RTX 5080",
		VRAMTotalBytes: 16 << 30,
	}
}

func TestStatsAndABBAComparison(t *testing.T) {
	t.Parallel()

	if empty := bench.ComputeStats(nil); empty.Count != 0 || empty.MedianMS != 0 {
		t.Fatalf("empty ComputeStats = %+v", empty)
	}
	if single := bench.ComputeStats([]float64{42.5}); single.Count != 1 || single.MedianMS != 42.5 || single.P95MS != 42.5 {
		t.Fatalf("single ComputeStats = %+v", single)
	}

	s := bench.ComputeStats([]float64{10, 30, 20, 40, 50})
	if s.Count != 5 || s.MinMS != 10 || s.MedianMS != 30 || s.MeanMS != 30 || s.MaxMS != 50 {
		t.Fatalf("unexpected ComputeStats: %+v", s)
	}
	if math.Abs(s.StddevMS-math.Sqrt(200)) > 1e-9 {
		t.Fatalf("unexpected stddev=%v, want %v", s.StddevMS, math.Sqrt(200))
	}

	seq, a, b, err := bench.RunABBA(context.Background(), bench.ABBARounds,
		func(context.Context) (float64, error) { return 100.0, nil },
		func(context.Context) (float64, error) { return 60.0, nil },
	)
	if err != nil || len(seq) != 12 || len(a) != 6 || len(b) != 6 {
		t.Fatalf("RunABBA failed: seq=%v err=%v", seq, err)
	}
	if strings.Join(seq, "") != "ABBAABBAABBA" {
		t.Fatalf("unexpected ABBA sequence %v", seq)
	}
	cmp := bench.CompareABBA("4_calc", "dag_list", seq, a, b)
	if cmp.Winner != "dag_list" || math.Abs(cmp.GainPct-40.0) > 1e-9 || cmp.Rounds != 3 {
		t.Fatalf("CompareABBA unexpected: %+v", cmp)
	}

	if _, _, _, rErr := bench.RunABBA(context.Background(), 0, func(context.Context) (float64, error) { return 1, nil }, func(context.Context) (float64, error) { return 1, nil }); rErr == nil {
		t.Fatal("expected error for 0 ABBA rounds")
	}
	if _, _, _, rErr := bench.RunABBA(context.Background(), 1, nil, func(context.Context) (float64, error) { return 1, nil }); rErr == nil {
		t.Fatal("expected error for nil RunABBA callback")
	}
	ctxCanceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, _, cErr := bench.RunABBA(ctxCanceled, 1, func(context.Context) (float64, error) { return 1, nil }, func(context.Context) (float64, error) { return 1, nil }); !errors.Is(cErr, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", cErr)
	}
}

func TestProfileBoundsAtomicSaveAndTTL(t *testing.T) {
	t.Parallel()

	host := testHost()
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	cCUDA, cToom3, cNTT := bench.ClampThresholds(1_000, 16, 100)
	if cCUDA != bench.MinAutoCUDAMinN || cToom3 != bench.MinToom3Limbs || cNTT != bench.MinNTTLimbs24T {
		t.Fatalf("ClampThresholds lower clamp failed: %d %d %d", cCUDA, cToom3, cNTT)
	}
	cCUDA, cToom3, cNTT = bench.ClampThresholds(9_000_000_000, 99999, 99999)
	if cCUDA != bench.MaxAutoCUDAMinN || cToom3 != bench.MaxToom3Limbs || cNTT != bench.MaxNTTLimbs24T {
		t.Fatalf("ClampThresholds upper clamp failed: %d %d %d", cCUDA, cToom3, cNTT)
	}

	prof := bench.DefaultProfile(host, now)
	prof.Calibrated = true
	prof.AutoCUDAMinN = 50_000_000
	prof.Toom3Limbs = 512
	prof.NTTLimbs24T = 8192

	tmpDir := t.TempDir()
	profPath := filepath.Join(tmpDir, "nested", "profile.json")
	if err := bench.SaveProfileAtomic(profPath, prof); err != nil {
		t.Fatalf("SaveProfileAtomic failed: %v", err)
	}

	entries, rErr := os.ReadDir(filepath.Dir(profPath))
	if rErr != nil || len(entries) != 1 || entries[0].Name() != "profile.json" {
		t.Fatalf("expected atomic rename leaving only profile.json, got %v err=%v", entries, rErr)
	}

	loaded, ok, err := bench.LoadProfile(profPath, host, now.Add(24*time.Hour))
	if err != nil || !ok || loaded.AutoCUDAMinN != 50_000_000 || loaded.Toom3Limbs != 512 || loaded.NTTLimbs24T != 8192 {
		t.Fatalf("LoadProfile within TTL failed: loaded=%+v ok=%v err=%v", loaded, ok, err)
	}

	// Expired (> 7 days) must reject cleanly without failing caller.
	_, okExpired, errExp := bench.LoadProfile(profPath, host, now.Add(bench.ProfileTTL+time.Second))
	if errExp != nil || okExpired {
		t.Fatalf("expected expired profile inactive, got ok=%v err=%v", okExpired, errExp)
	}

	// Host signature mismatch must reject cleanly.
	otherHost := host
	otherHost.CPUCores = 8
	_, okHost, errHost := bench.LoadProfile(profPath, otherHost, now)
	if errHost != nil || okHost {
		t.Fatalf("expected mismatched host inactive, got ok=%v err=%v", okHost, errHost)
	}

	// Missing profile returns inactive with nil error; corrupt JSON returns error.
	_, okMiss, errMiss := bench.LoadProfile(filepath.Join(tmpDir, "missing.json"), host, now)
	if errMiss != nil || okMiss {
		t.Fatalf("missing profile unexpected: ok=%v err=%v", okMiss, errMiss)
	}
	corruptPath := filepath.Join(tmpDir, "corrupt.json")
	_ = os.WriteFile(corruptPath, []byte("{bad"), 0o600)
	if _, _, cErr := bench.LoadProfile(corruptPath, host, now); cErr == nil {
		t.Fatal("expected corrupt JSON decode error")
	}

	// ValidateProfile boundary errors.
	bad := prof
	bad.SchemaVersion = 9
	if err := bench.SaveProfileAtomic(profPath, bad); err == nil {
		t.Fatal("expected SaveProfileAtomic schema rejection")
	}
	bad = prof
	bad.AutoCUDAMinN = 1
	if err := bench.ValidateProfile(bad, host, now); err == nil {
		t.Fatal("expected ValidateProfile cuda bound error")
	}
	bad = prof
	bad.Toom3Limbs = 10
	if err := bench.ValidateProfile(bad, host, now); err == nil {
		t.Fatal("expected ValidateProfile toom3 bound error")
	}
	bad = prof
	bad.NTTLimbs24T = 10
	if err := bench.ValidateProfile(bad, host, now); err == nil {
		t.Fatal("expected ValidateProfile ntt bound error")
	}
	if _, dErr := bench.DefaultProfilePath(); dErr != nil {
		t.Fatalf("DefaultProfilePath unexpected error: %v", dErr)
	}
}

func TestCalibrateAndRunnerEndToEnd(t *testing.T) {
	t.Parallel()

	host := testHost()
	tmpDir := t.TempDir()
	profPath := filepath.Join(tmpDir, "cal_profile.json")
	fixedNow := time.Date(2026, 12, 13, 14, 0, 0, 0, time.UTC)

	deps := bench.RunnerDeps{
		Now: func() time.Time { return fixedNow },
		RunCalc: func(_ context.Context, n uint64) (bench.CalcSample, error) {
			return bench.CalcSample{
				Engine:    "cuda-3p64",
				ComputeMS: float64(n) * 0.001,
				WallMS:    12.0 + float64(n%7),
				Bitlen:    64,
				NumLimbs:  1,
				SHA256:    strings.Repeat("a", 64),
			}, nil
		},
		RunDAGList: func(_ context.Context, targets []uint64) (bench.DAGSample, error) {
			return bench.DAGSample{
				Engine:   "cuda-3p64",
				WallMS:   8.0,
				Verified: len(targets),
			}, nil
		},
		Probes: bench.CalibrateProbes{
			Now: func() time.Time { return fixedNow },
			MeasureCPU: func(_ context.Context, n uint64, toom3, ntt int) (float64, error) {
				if n == 200_000 && toom3 == 512 {
					return 5.0, nil
				}
				if n == 2_000_000 && ntt == 8192 {
					return 10.0, nil
				}
				if n >= 50_000_000 {
					return 80.0, nil
				}
				return 18.0, nil
			},
			MeasureCUDA: func(_ context.Context, n uint64) (float64, error) {
				if n >= 50_000_000 {
					return 20.0, nil
				}
				return 35.0, nil
			},
		},
	}

	report, err := bench.Run(context.Background(), bench.RunConfig{
		Ns:          []uint64{1_000_000_000, 10_000_000_000, 50_000_000_000, 100_000_000_000},
		Warmup:      1,
		Runs:        3,
		Engine:      "auto",
		Calibrate:   true,
		ProfilePath: profPath,
		HasCUDA:     true,
		Host:        host,
	}, deps)
	if err != nil {
		t.Fatalf("bench.Run failed: %v", err)
	}
	if report.SchemaVersion != 1 || len(report.Targets) != 4 || report.DAGComparison == nil {
		t.Fatalf("unexpected report summary: %+v", report)
	}
	if report.DAGComparison.DAGNodes != 29 || report.DAGComparison.ABBA == nil || report.DAGComparison.ABBA.Winner != "dag-list" {
		t.Fatalf("unexpected DAGComparison: %+v", report.DAGComparison)
	}
	if report.Profile == nil || report.Profile.Toom3Limbs != 512 || report.Profile.NTTLimbs24T != 8192 || report.Profile.AutoCUDAMinN != 50_000_000 {
		t.Fatalf("unexpected calibrated profile: %+v", report.Profile)
	}

	raw, rErr := os.ReadFile(profPath)
	if rErr != nil {
		t.Fatalf("missing saved profile: %v", rErr)
	}
	var rawMap map[string]any
	if uErr := json.Unmarshal(raw, &rawMap); uErr != nil {
		t.Fatalf("invalid saved profile JSON: %v", uErr)
	}
	for _, key := range []string{"schema_version", "host", "created_at_utc", "expires_at_utc", "auto_cuda_min_n", "toom3_limbs", "ntt_limbs_24t"} {
		if _, ok := rawMap[key]; !ok {
			t.Errorf("missing snake_case key %q in saved profile", key)
		}
	}

	// Runner validation and execution error branches.
	for _, badCfg := range []bench.RunConfig{
		{Runs: 0, Ns: []uint64{10}},
		{Runs: 1, Warmup: -1, Ns: []uint64{10}},
		{Runs: 1},
		{Runs: 1, Ns: []uint64{10}},
	} {
		if _, bErr := bench.Run(context.Background(), badCfg, bench.RunnerDeps{}); bErr == nil {
			t.Errorf("expected bench.Run error for %+v", badCfg)
		}
	}

	// Non-deterministic SHA256, RunCalc failure, ComputeMS fallback, and DAG count mismatch.
	callCount := 0
	if _, err := bench.Run(context.Background(), bench.RunConfig{
		Ns: []uint64{10}, Warmup: 0, Runs: 2, Host: host,
	}, bench.RunnerDeps{
		RunCalc: func(context.Context, uint64) (bench.CalcSample, error) {
			callCount++
			if callCount == 1 {
				return bench.CalcSample{SHA256: strings.Repeat("a", 64), ComputeMS: 5.0}, nil
			}
			return bench.CalcSample{SHA256: strings.Repeat("b", 64), ComputeMS: 5.0}, nil
		},
	}); err == nil {
		t.Fatal("expected SHA256 mismatch error")
	}

	if _, err := bench.Run(context.Background(), bench.RunConfig{
		Ns: []uint64{10}, Warmup: 1, Runs: 1, Host: host,
	}, bench.RunnerDeps{
		RunCalc: func(context.Context, uint64) (bench.CalcSample, error) {
			return bench.CalcSample{}, errors.New("worker failed")
		},
	}); err == nil {
		t.Fatal("expected warmup RunCalc error")
	}

	runErrCnt := 0
	if _, err := bench.Run(context.Background(), bench.RunConfig{
		Ns: []uint64{10}, Warmup: 0, Runs: 1, Host: host,
	}, bench.RunnerDeps{
		RunCalc: func(context.Context, uint64) (bench.CalcSample, error) {
			runErrCnt++
			return bench.CalcSample{}, errors.New("measure failed")
		},
	}); err == nil {
		t.Fatal("expected run RunCalc error")
	}

	// CompareDAG with ComputeMS fallback & bad Verified count + CPU-only calibration.
	repFallback, fbErr := bench.Run(context.Background(), bench.RunConfig{
		Ns: []uint64{10}, Warmup: 0, Runs: 1, Calibrate: true, HasCUDA: false, Host: host,
	}, bench.RunnerDeps{
		RunCalc: func(context.Context, uint64) (bench.CalcSample, error) {
			return bench.CalcSample{Engine: "cpu-c2", ComputeMS: 4.0, SHA256: strings.Repeat("c", 64)}, nil
		},
		Probes: bench.CalibrateProbes{
			MeasureCPU: func(context.Context, uint64, int, int) (float64, error) { return 3.0, nil },
		},
	})
	if fbErr != nil || len(repFallback.Targets) != 1 || repFallback.Targets[0].Stats.MedianMS != 4.0 || repFallback.Profile == nil || repFallback.Profile.AutoCUDAMinN != bench.DefaultAutoCUDAMinN {
		t.Fatalf("CPU-only calibrate/ComputeMS fallback failed: %+v err=%v", repFallback, fbErr)
	}

	if _, err := bench.Run(context.Background(), bench.RunConfig{
		Ns: []uint64{10, 20}, Warmup: 0, Runs: 1, Host: host,
	}, bench.RunnerDeps{
		RunCalc: func(context.Context, uint64) (bench.CalcSample, error) {
			return bench.CalcSample{WallMS: 2.0, SHA256: strings.Repeat("d", 64)}, nil
		},
		RunDAGList: func(context.Context, []uint64) (bench.DAGSample, error) {
			return bench.DAGSample{WallMS: 1.0, Verified: 1}, nil
		},
	}); err == nil {
		t.Fatal("expected dag-list verified count mismatch error")
	}

	// Calibrate error branches + ValidateProfile timestamp & SaveJSONAtomic error branches.
	if _, cErr := bench.Calibrate(context.Background(), host, false, bench.CalibrateProbes{}); cErr == nil {
		t.Fatal("expected Calibrate nil MeasureCPU error")
	}
	if _, cErr := bench.Calibrate(context.Background(), host, false, bench.CalibrateProbes{
		Warmup:     1,
		MeasureCPU: func(context.Context, uint64, int, int) (float64, error) { return 0, errors.New("cpu fail") },
	}); cErr == nil {
		t.Fatal("expected Calibrate MeasureCPU failure")
	}
	if _, cErr := bench.Calibrate(context.Background(), host, true, bench.CalibrateProbes{
		MeasureCPU:  func(context.Context, uint64, int, int) (float64, error) { return 1.0, nil },
		MeasureCUDA: func(context.Context, uint64) (float64, error) { return 0, errors.New("cuda fail") },
	}); cErr == nil {
		t.Fatal("expected Calibrate MeasureCUDA failure")
	}
	// When CPU always beats CUDA, auto_cuda_min_n clamps to MaxAutoCUDAMinN.
	cpuFasterProf, cfErr := bench.Calibrate(context.Background(), host, true, bench.CalibrateProbes{
		MeasureCPU:  func(context.Context, uint64, int, int) (float64, error) { return 1.0, nil },
		MeasureCUDA: func(context.Context, uint64) (float64, error) { return 50.0, nil },
	})
	if cfErr != nil || cpuFasterProf.AutoCUDAMinN != bench.MaxAutoCUDAMinN {
		t.Fatalf("CPU-always-faster got (%+v, %v), want MaxAutoCUDAMinN", cpuFasterProf, cfErr)
	}

	pBadTS := bench.DefaultProfile(host, fixedNow)
	pBadTS.CreatedAtUTC = "not-rfc3339"
	if err := bench.ValidateProfile(pBadTS, host, fixedNow); err == nil {
		t.Fatal("expected bad created_at_utc error")
	}
	pBadTS = bench.DefaultProfile(host, fixedNow)
	pBadTS.ExpiresAtUTC = "not-rfc3339"
	if err := bench.ValidateProfile(pBadTS, host, fixedNow); err == nil {
		t.Fatal("expected bad expires_at_utc error")
	}
	pWideExp := bench.DefaultProfile(host, fixedNow)
	pWideExp.ExpiresAtUTC = fixedNow.Add(30 * 24 * time.Hour).Format(time.RFC3339)
	if err := bench.ValidateProfile(pWideExp, host, fixedNow.Add(8*24*time.Hour)); err == nil {
		t.Fatal("expected 7d hard TTL cap enforcement even with longer expires_at_utc")
	}
	fileAsDir := filepath.Join(tmpDir, "occupied")
	_ = os.WriteFile(fileAsDir, []byte("x"), 0o600)
	if err := bench.SaveJSONAtomic(filepath.Join(fileAsDir, "out.json"), map[string]int{"a": 1}); err == nil {
		t.Fatal("expected SaveJSONAtomic error when parent is a file")
	}
	if err := bench.SaveProfileAtomic(profPath, pBadTS); err == nil {
		t.Fatal("expected SaveProfileAtomic invalid timestamp error")
	}

	if _, _, _, err := bench.RunABBA(context.Background(), 1,
		func(context.Context) (float64, error) { return 0, errors.New("a fail") },
		func(context.Context) (float64, error) { return 1, nil },
	); err == nil {
		t.Fatal("expected RunABBA runA error")
	}
	if _, _, _, err := bench.RunABBA(context.Background(), 1,
		func(context.Context) (float64, error) { return 1, nil },
		func(context.Context) (float64, error) { return 0, errors.New("b fail") },
	); err == nil {
		t.Fatal("expected RunABBA runB error")
	}

	cmpZero := bench.CompareABBA("4_calc", "dag_list", []string{"A", "B", "B", "A"}, []float64{0}, []float64{10})
	if cmpZero.GainPct != 0 || cmpZero.Winner != "4_calc" {
		t.Fatalf("expected zero-median CompareABBA winner=4_calc, got %+v", cmpZero)
	}
	cmpAFaster := bench.CompareABBA("4_calc", "dag_list", []string{"A", "B", "B", "A"}, []float64{50}, []float64{75})
	if cmpAFaster.Winner != "4_calc" || cmpAFaster.GainPct >= 0 {
		t.Fatalf("expected A-faster CompareABBA winner=4_calc negative gain, got %+v", cmpAFaster)
	}

	if defPath, err := bench.DefaultProfilePath(); err != nil || defPath == "" {
		t.Fatalf("DefaultProfilePath failed: path=%q err=%v", defPath, err)
	}
	unknownFieldPath := filepath.Join(tmpDir, "unknown.json")
	_ = os.WriteFile(unknownFieldPath, []byte(`{"schema_version":1,"unknown_field":true}`), 0o600)
	if _, _, err := bench.LoadProfile(unknownFieldPath, host, fixedNow); err == nil {
		t.Fatal("expected LoadProfile unknown field error")
	}

	if _, err := bench.Run(context.Background(), bench.RunConfig{
		Ns: []uint64{10, 20}, Warmup: 0, Runs: 1, Host: host,
	}, bench.RunnerDeps{
		RunCalc: func(context.Context, uint64) (bench.CalcSample, error) {
			return bench.CalcSample{WallMS: 2.0, SHA256: strings.Repeat("e", 64)}, nil
		},
		RunDAGList: func(context.Context, []uint64) (bench.DAGSample, error) {
			return bench.DAGSample{}, errors.New("dag-list failed")
		},
	}); err == nil {
		t.Fatal("expected RunDAGList error propagation")
	}

	if _, err := bench.Run(context.Background(), bench.RunConfig{
		Calibrate: true, HasCUDA: false, ProfilePath: filepath.Join(fileAsDir, "profile.json"), Host: host,
	}, bench.RunnerDeps{
		Probes: bench.CalibrateProbes{
			MeasureCPU: func(context.Context, uint64, int, int) (float64, error) { return 3.0, nil },
		},
	}); err == nil {
		t.Fatal("expected SaveProfileAtomic failure during Run calibrate")
	}

	// Cover calibrateNTT and calibrateAutoCUDA warmup failure branches.
	nttCalls := 0
	if _, err := bench.Calibrate(context.Background(), host, false, bench.CalibrateProbes{
		Warmup: 1,
		MeasureCPU: func(_ context.Context, n uint64, _ int, _ int) (float64, error) {
			nttCalls++
			if n == 2_000_000 {
				return 0, errors.New("ntt warmup fail")
			}
			return 2.0, nil
		},
	}); err == nil {
		t.Fatal("expected calibrateNTT warmup error")
	}
	_ = nttCalls

	if _, err := bench.Calibrate(context.Background(), host, true, bench.CalibrateProbes{
		Warmup: 1,
		MeasureCPU: func(_ context.Context, n uint64, _ int, _ int) (float64, error) {
			if n >= 10_000_000 {
				return 0, errors.New("cuda sweep cpu warmup fail")
			}
			return 2.0, nil
		},
		MeasureCUDA: func(context.Context, uint64) (float64, error) { return 1.0, nil },
	}); err == nil {
		t.Fatal("expected calibrateAutoCUDA CPU warmup error")
	}

	if _, err := bench.Calibrate(context.Background(), host, true, bench.CalibrateProbes{
		Warmup:     1,
		MeasureCPU: func(context.Context, uint64, int, int) (float64, error) { return 2.0, nil },
		MeasureCUDA: func(context.Context, uint64) (float64, error) {
			return 0, errors.New("cuda warmup fail")
		},
	}); err == nil {
		t.Fatal("expected calibrateAutoCUDA CUDA warmup error")
	}
}
