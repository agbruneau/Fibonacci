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
		OS:        "linux",
		Arch:      "amd64",
		CPUModel:  "AMD Ryzen 9 9950X 16-Core Processor",
		CPUCores:  24,
		GPUName:   "NVIDIA GeForce RTX 5080 Laptop GPU",
		VRAMBytes: 17094934528,
	}
}

func TestStatsABBAComparisonAndLinearDriftRejection(t *testing.T) {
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
	ms := s.ToMetricStats()
	if ms.Min != 10 || ms.Median != 30 || ms.P95 != 48 || ms.Max != 50 {
		t.Fatalf("unexpected MetricStats: %+v", ms)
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
	if cmp.Winner != "dag_list" || math.Abs(cmp.GainPct-40.0) > 1e-9 || cmp.Rounds != 3 || cmp.Stability != 1.0 || cmp.Decisiveness != 1.0 || cmp.ConfidenceScore != 1.0 {
		t.Fatalf("CompareABBA unexpected: %+v", cmp)
	}

	// Symmetric [A,B,B,A] schedule MUST cancel linear drift t_i = 100 + 10*i (zero confidence, keep baseline A).
	tick := 0
	linearClock := func(context.Context) (float64, error) {
		val := float64(100 + tick*10)
		tick++
		return val, nil
	}
	dSeq, dA, dB, dErr := bench.RunABBA(context.Background(), bench.ABBARounds, linearClock, linearClock)
	if dErr != nil {
		t.Fatalf("linear drift RunABBA failed: %v", dErr)
	}
	dCmp := bench.CompareABBA("baseline", "candidate", dSeq, dA, dB)
	if dCmp.Winner != "baseline" || math.Abs(dCmp.GainPct) > 1e-9 || dCmp.Decisiveness != 0 || dCmp.ConfidenceScore != 0 {
		t.Fatalf("linear drift was not neutralized by ABBA: %+v", dCmp)
	}

	// Higher variance degrades stability and confidence_score.
	noisyCmp := bench.CompareABBA("a", "b", seq, []float64{50, 150, 50, 150, 50, 150}, []float64{30, 90, 30, 90, 30, 90})
	if noisyCmp.Stability >= cmp.Stability || noisyCmp.ConfidenceScore >= cmp.ConfidenceScore {
		t.Fatalf("noisy samples should lower stability/confidence: noisy=%+v clean=%+v", noisyCmp, cmp)
	}
	if st, dec, conf := bench.ScoreABBA(bench.SampleStats{}, bench.SampleStats{}); st != 0 || dec != 0 || conf != 0 {
		t.Fatalf("empty ScoreABBA = (%v, %v, %v)", st, dec, conf)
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
	tmpDir := t.TempDir()
	t.Setenv("HOME", tmpDir)
	t.Setenv("USERPROFILE", tmpDir)

	defPath, err := bench.DefaultProfilePath()
	if err != nil || !strings.HasSuffix(defPath, string(filepath.Separator)+".fibcpugpu_calibration.json") {
		t.Fatalf("DefaultProfilePath = (%q, %v), want ~/.fibcpugpu_calibration.json", defPath, err)
	}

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
	if bench.DefaultNTTLimbs24T != 8192 {
		t.Fatalf("DefaultNTTLimbs24T = %d, want 8192 (ADR-0001 calibration profile)", bench.DefaultNTTLimbs24T)
	}

	prof := bench.DefaultProfile(host, now)
	prof.Thresholds = bench.Thresholds{
		AutoCUDAMinN: 50_000_000,
		Toom3Limbs:   512,
		NTTLimbs24T:  8192,
	}
	prof.ConfidenceScore = 0.94

	profPath := filepath.Join(tmpDir, ".fibcpugpu_calibration.json")
	if err := bench.SaveProfileAtomic(profPath, prof); err != nil {
		t.Fatalf("SaveProfileAtomic failed: %v", err)
	}

	rawBytes, rErr := os.ReadFile(profPath)
	if rErr != nil {
		t.Fatalf("read saved profile failed: %v", rErr)
	}
	var rawMap map[string]any
	if uErr := json.Unmarshal(rawBytes, &rawMap); uErr != nil {
		t.Fatalf("saved profile invalid JSON: %v", uErr)
	}
	for _, forbidden := range []string{"command", "profile_path", "calibrate"} {
		if _, exists := rawMap[forbidden]; exists {
			t.Fatalf("saved profile must omit %q (schema_version=1): %s", forbidden, string(rawBytes))
		}
	}
	for _, required := range []string{"schema_version", "calibrated_at", "ttl_days", "host_signature", "thresholds", "abba_tours", "confidence_score"} {
		if _, exists := rawMap[required]; !exists {
			t.Fatalf("saved profile missing %q (schema_version=1): %s", required, string(rawBytes))
		}
	}

	entries, _ := os.ReadDir(filepath.Dir(profPath))
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp") {
			t.Fatalf("leftover temp file after atomic rename: %s", e.Name())
		}
	}

	loaded, ok, lErr := bench.LoadProfile(profPath, host, now.Add(6*24*time.Hour))
	if lErr != nil || !ok || loaded.Thresholds.AutoCUDAMinN != 50_000_000 || loaded.ConfidenceScore != 0.94 {
		t.Fatalf("LoadProfile within TTL failed: loaded=%+v ok=%v err=%v", loaded, ok, lErr)
	}

	if _, expiredOK, eErr := bench.LoadProfile(profPath, host, now.Add(7*24*time.Hour+time.Second)); eErr != nil || expiredOK {
		t.Fatalf("expired profile (>7d) should return active=false, got (%v, %v)", expiredOK, eErr)
	}

	otherHost := host
	otherHost.GPUName = "NVIDIA L4"
	if _, hostOK, hErr := bench.LoadProfile(profPath, otherHost, now); hErr != nil || hostOK {
		t.Fatalf("mismatched HostSignature should return active=false, got (%v, %v)", hostOK, hErr)
	}

	if _, missOK, mErr := bench.LoadProfile(filepath.Join(tmpDir, "missing.json"), host, now); mErr != nil || missOK {
		t.Fatalf("missing profile should return active=false, nil; got (%v, %v)", missOK, mErr)
	}
	if _, emptyOK, empErr := bench.LoadProfile("", host, now); empErr != nil || emptyOK {
		t.Fatalf("empty profile path should return active=false, nil; got (%v, %v)", emptyOK, empErr)
	}
	badJSONPath := filepath.Join(tmpDir, "corrupt.json")
	_ = os.WriteFile(badJSONPath, []byte("{bad"), 0o600)
	if _, _, bErr := bench.LoadProfile(badJSONPath, host, now); bErr == nil {
		t.Fatal("expected error decoding corrupt profile JSON")
	}

	for _, badMutate := range []func(*bench.Profile){
		func(p *bench.Profile) { p.SchemaVersion = 99 },
		func(p *bench.Profile) { p.Thresholds.AutoCUDAMinN = 1 },
		func(p *bench.Profile) { p.Thresholds.Toom3Limbs = 99999 },
		func(p *bench.Profile) { p.Thresholds.NTTLimbs24T = 128 },
		func(p *bench.Profile) { p.TTLDays = 0 },
		func(p *bench.Profile) { p.ABBATours = 0 },
		func(p *bench.Profile) { p.ConfidenceScore = 1.5 },
	} {
		bad := prof
		badMutate(&bad)
		if vErr := bench.ValidateProfile(bad, host, now); vErr == nil {
			t.Errorf("expected ValidateProfile failure for mutated profile: %+v", bad)
		}
		if sErr := bench.SaveProfileAtomic(profPath, bad); sErr == nil {
			t.Errorf("expected SaveProfileAtomic failure for invalid profile: %+v", bad)
		}
	}
}

func TestRunnerCalibrateAndErrorPaths(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("HOME", tmpDir)
	t.Setenv("USERPROFILE", tmpDir)

	host := testHost()
	fixedNow := time.Date(2026, 12, 13, 18, 0, 0, 0, time.UTC)

	profPath := filepath.Join(tmpDir, "calibrated.json")
	deps := bench.RunnerDeps{
		Now: func() time.Time { return fixedNow },
		RunCalc: func(_ context.Context, n uint64) (bench.CalcSample, error) {
			switch n {
			case 1_000_000_000:
				return bench.CalcSample{Engine: "cuda-3p64", MemoryMode: "ram", ComputeMS: 45, WallMS: 120, Bitlen: 10, NumLimbs: 1, SHA256: strings.Repeat("1", 64)}, nil
			case 10_000_000_000:
				return bench.CalcSample{Engine: "cuda-3p64", MemoryMode: "ram", ComputeMS: 180, WallMS: 420, Bitlen: 20, NumLimbs: 2, SHA256: strings.Repeat("2", 64)}, nil
			default:
				return bench.CalcSample{Engine: "cuda-3p64", MemoryMode: "ram", ComputeMS: 15, WallMS: 30, Bitlen: 5, NumLimbs: 1, SHA256: strings.Repeat("3", 64)}, nil
			}
		},
		RunDAGList: func(_ context.Context, targets []uint64) (bench.DAGSample, error) {
			return bench.DAGSample{Engine: "cuda-3p64", WallMS: 310, Verified: len(targets)}, nil
		},
		Probes: bench.CalibrateProbes{
			MeasureCPU: func(_ context.Context, n uint64, toom3, ntt int) (float64, error) {
				if n == 200_000 {
					if toom3 == 512 {
						return 4.0, nil
					}
					return 9.0, nil
				}
				if n == 2_000_000 {
					if ntt == 8192 {
						return 10.0, nil
					}
					return 19.0, nil
				}
				return float64(n) / 100_000.0, nil
			},
			MeasureCUDA: func(_ context.Context, n uint64) (float64, error) {
				if n >= 50_000_000 {
					return 15.0, nil
				}
				return 180.0, nil
			},
		},
	}

	rep, err := bench.Run(context.Background(), bench.RunConfig{
		Ns:          []uint64{1_000_000_000, 10_000_000_000},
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
	if rep.SchemaVersion != 1 || rep.Command != "bench" || rep.MemoryMode != "ram" || len(rep.Results) != 2 {
		t.Fatalf("unexpected report: %+v", rep)
	}
	if !rep.Results[0].Verified || rep.Results[0].ComputeMS.Median != 45 || rep.Results[0].WallMS.Median != 120 {
		t.Fatalf("unexpected compute/wall MetricStats: %+v", rep.Results[0])
	}
	if rep.DAGComparison == nil || rep.DAGComparison.ABBA == nil || rep.DAGComparison.ABBA.Winner != "dag-list" {
		t.Fatalf("expected dag-list ABBA win, got %+v", rep.DAGComparison)
	}
	if !rep.Calibrate || rep.Thresholds == nil || rep.Thresholds.Toom3Limbs != 512 || rep.Thresholds.NTTLimbs24T != 8192 || rep.Thresholds.AutoCUDAMinN != 50_000_000 {
		t.Fatalf("unexpected calibrated thresholds: %+v", rep.Thresholds)
	}
	if rep.ConfidenceScore == nil || *rep.ConfidenceScore <= 0 || *rep.ConfidenceScore > 1 || rep.ABBATours == nil || *rep.ABBATours != 3 {
		t.Fatalf("unexpected calibration confidence/tours: score=%v tours=%v", rep.ConfidenceScore, rep.ABBATours)
	}

	raw, err := json.Marshal(rep)
	if err != nil {
		t.Fatalf("marshal report failed: %v", err)
	}
	if !strings.Contains(string(raw), `"schema_version":1`) || !strings.Contains(string(raw), `"results":`) || !strings.Contains(string(raw), `"confidence_score":`) {
		t.Fatalf("report JSON missing snake_case keys: %s", string(raw))
	}

	// CalibrateABBA direct helper with empty path writes ~/.fibcpugpu_calibration.json.
	profDirect, cErr := bench.CalibrateABBA(context.Background(), host, "", true, deps.Probes)
	if cErr != nil || profDirect.Thresholds.AutoCUDAMinN != 50_000_000 {
		t.Fatalf("CalibrateABBA failed: prof=%+v err=%v", profDirect, cErr)
	}
	if _, statErr := os.Stat(filepath.Join(tmpDir, ".fibcpugpu_calibration.json")); statErr != nil {
		t.Fatalf("CalibrateABBA did not create default ~/.fibcpugpu_calibration.json: %v", statErr)
	}

	// Pure bench without --calibrate omits calibration fields cleanly (schema_version=1).
	pureRep, pErr := bench.Run(context.Background(), bench.RunConfig{
		Ns: []uint64{10}, Warmup: 0, Runs: 1, Engine: "auto", HasCUDA: false, Host: host,
	}, deps)
	if pErr != nil {
		t.Fatalf("pure bench failed: %v", pErr)
	}
	pureRaw, _ := json.Marshal(pureRep)
	if strings.Contains(string(pureRaw), `"calibrate"`) || strings.Contains(string(pureRaw), `"confidence_score"`) || !strings.Contains(string(pureRaw), `"warmup":0`) {
		t.Fatalf("pure bench JSON diverged from schema_version=1: %s", string(pureRaw))
	}

	// Validation error branches on RunConfig.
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

	if _, err := bench.Run(context.Background(), bench.RunConfig{
		Ns: []uint64{10}, Warmup: 0, Runs: 1, Host: host,
	}, bench.RunnerDeps{
		RunCalc: func(context.Context, uint64) (bench.CalcSample, error) {
			return bench.CalcSample{}, errors.New("measure failed")
		},
	}); err == nil {
		t.Fatal("expected run RunCalc error")
	}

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
	if fbErr != nil || len(repFallback.Results) != 1 || repFallback.Results[0].WallMS.Median != 4.0 || repFallback.Thresholds == nil || repFallback.Thresholds.AutoCUDAMinN != bench.DefaultAutoCUDAMinN {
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
	cpuFasterProf, cfErr := bench.Calibrate(context.Background(), host, true, bench.CalibrateProbes{
		MeasureCPU:  func(context.Context, uint64, int, int) (float64, error) { return 1.0, nil },
		MeasureCUDA: func(context.Context, uint64) (float64, error) { return 50.0, nil },
	})
	if cfErr != nil || cpuFasterProf.Thresholds.AutoCUDAMinN != bench.MaxAutoCUDAMinN {
		t.Fatalf("CPU-always-faster got (%+v, %v), want MaxAutoCUDAMinN", cpuFasterProf, cfErr)
	}

	pBadTS := bench.DefaultProfile(host, fixedNow)
	pBadTS.CalibratedAt = "not-rfc3339"
	if err := bench.ValidateProfile(pBadTS, host, fixedNow); err == nil {
		t.Fatal("expected bad calibrated_at error")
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

	if _, err := bench.Calibrate(context.Background(), host, false, bench.CalibrateProbes{
		Warmup: 1,
		MeasureCPU: func(_ context.Context, n uint64, _ int, _ int) (float64, error) {
			if n == 2_000_000 {
				return 0, errors.New("ntt warmup fail")
			}
			return 2.0, nil
		},
	}); err == nil {
		t.Fatal("expected calibrateNTT warmup error")
	}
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
