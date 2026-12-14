package highvalue_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/tests/fibc"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

func TestMain(m *testing.M) {
	code := m.Run()
	if err := reportRec.Flush(); err != nil {
		fmt.Fprintf(os.Stderr, "highvalue_test: failed to flush report: %v\n", err)
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}

// TestHighValueParity validates exact byte-for-byte FIBC v1 SHA-256 parity,
// bitlen bounds, Low64 consistency, 8-prime modular residues, O(1) scientific
// notation parity, and cross-module FibCPU->FibGPU/FibCPUGPU verification across the
// 1M, 10M, 100M, 1B, 10B, 50B, and 100B tiers strictly in O(1) RAM and 0 CU.
func TestHighValueParity(t *testing.T) {
	env := getEnv(t)
	curTier := runner.CurrentTier()
	t.Logf("High-value parity matrix: tier=%s short=%v monorepo=%s", curTier, testing.Short(), env.Root)

	for _, spec := range highValueSpecs {
		spec := spec
		t.Run(spec.Name, func(t *testing.T) {
			if spec.SkipInShort && testing.Short() {
				t.Skipf("skipping %s (N=%d) in -short mode", spec.Name, spec.N)
			}
			if !runner.TierAtLeast(spec.MinTier) {
				t.Skipf("skipping %s (N=%d): requires FIB_TEST_TIER=%s (current=%s)", spec.Name, spec.N, spec.MinTier, curTier)
			}

			for _, note := range spec.ExpectedSkips {
				t.Logf("INFO: skipping %s at %s — %s", note.Target, spec.Name, note.Reason)
			}

			candidates := spec.Targets
			if testing.Short() && len(spec.ShortTargets) > 0 {
				candidates = spec.ShortTargets
			}

			var participating []runner.TargetInfo
			for _, id := range candidates {
				info, ok := env.Target(id)
				if !ok {
					t.Errorf("unknown target %q in spec %s", id, spec.Name)
					continue
				}
				if !info.Available {
					t.Logf("SKIP %s at %s: unavailable (%s)", id, spec.Name, info.SkipReason)
					continue
				}
				if info.MaxSingleN < spec.N {
					t.Logf("SKIP %s at %s: MaxSingleN=%d < %d", id, spec.Name, info.MaxSingleN, spec.N)
					continue
				}
				participating = append(participating, info)
			}

			if len(participating) == 0 {
				t.Fatalf("no available targets capable of N=%d (%s)", spec.N, spec.Name)
			}

			minBits, maxBits := fibc.ExpectedBitlenBounds(spec.N)
			if spec.ExactBitlen < minBits || spec.ExactBitlen > maxBits {
				t.Fatalf("internal spec error for N=%d: ExactBitlen=%d outside ExpectedBitlenBounds [%d, %d]",
					spec.N, spec.ExactBitlen, minBits, maxBits)
			}

			var (
				refSHA    [32]byte
				refSHAHex string
				refTarget runner.TargetID
				hasRef    bool
				rows      []runner.ReportRow
				sciChecks []runner.TargetID
			)

			// Build list of targets requiring explicit ComputeSci(P=7).
			// FibGPU and fibcpugpu:cuda already return Sci in ComputeFIBC.
			if len(spec.SciTargets) > 0 {
				for _, info := range participating {
					if info.Approach != runner.ApproachFibGPU && info.ID != runner.FibCPUGPUCUDA && containsTarget(spec.SciTargets, info.ID) {
						sciChecks = append(sciChecks, info.ID)
					}
				}
				// Ensure at least one representative from FibPolyglotte if PolyRust wasn't available.
				hasPolySci := false
				for _, id := range sciChecks {
					if info, ok := env.Target(id); ok && info.Approach == runner.ApproachFibPolyglotte {
						hasPolySci = true
						break
					}
				}
				if !hasPolySci {
					for _, info := range participating {
						if info.Approach == runner.ApproachFibPolyglotte {
							sciChecks = append(sciChecks, info.ID)
							break
						}
					}
				}
			}

			for _, info := range participating {
				info := info
				t.Run(string(info.ID), func(t *testing.T) {
					ctx, cancel := context.WithTimeout(context.Background(), spec.TargetTimeout)
					defer cancel()

					res, err := env.ComputeFIBC(ctx, info.ID, spec.N, fibc.DefaultPrimes[:])
					if err != nil {
						row := runner.ReportRow{
							Test:   fmt.Sprintf("TestHighValueParity/%s", spec.Name),
							Target: string(info.ID),
							N:      spec.N,
							Status: "FAIL",
						}
						reportRec.Record(row)
						rows = append(rows, row)
						t.Fatalf("ComputeFIBC(%s, %d): %v", info.ID, spec.N, err)
					}

					if !res.Verified {
						t.Fatalf("%s returned Verified=false for N=%d", info.ID, spec.N)
					}
					if res.N != spec.N {
						t.Fatalf("%s N = %d, want %d", info.ID, res.N, spec.N)
					}
					if res.Bitlen < minBits || res.Bitlen > maxBits {
						t.Fatalf("%s bitlen = %d outside ExpectedBitlenBounds [%d, %d]", info.ID, res.Bitlen, minBits, maxBits)
					}
					if res.Bitlen != spec.ExactBitlen {
						t.Fatalf("%s bitlen = %d, want exact %d", info.ID, res.Bitlen, spec.ExactBitlen)
					}
					wantLimbs := (spec.ExactBitlen-1)/64 + 1
					if res.NumLimbs != wantLimbs {
						t.Fatalf("%s num_limbs = %d, want %d", info.ID, res.NumLimbs, wantLimbs)
					}

					// Streamed FIBC targets (all FibCPU & FibPolyglotte at every N, plus FibGPU when N <= 10M)
					// must expose exact Low64 and all 8 prime residues.
					expectStreamed := info.SupportsRawFIBCStdout || spec.N <= fibgpuExportThresholdN
					if expectStreamed {
						if !res.HasLow64 {
							t.Fatalf("%s missing Low64 on streamed/exported FIBC frame for N=%d", info.ID, spec.N)
						}
						if res.Low64 != spec.ExactLow64 {
							t.Fatalf("%s Low64 = 0x%016x, want 0x%016x", info.ID, res.Low64, spec.ExactLow64)
						}
						if len(res.Residues) != len(fibc.DefaultPrimes) {
							t.Fatalf("%s returned %d residues, want %d", info.ID, len(res.Residues), len(fibc.DefaultPrimes))
						}
						if err := fibc.VerifyResidues(spec.N, fibc.DefaultPrimes[:], res.Residues); err != nil {
							t.Fatalf("%s 8-prime residue check failed: %v", info.ID, err)
						}
					}

					// Validate FibGPU engine-specific invariants (ROE and P=7 sci).
					statusNote := "PASS"
					switch info.ID {
					case runner.FibGPUCudaCuFFT:
						if res.MaxROE == nil {
							t.Fatalf("%s missing max_roe for N=%d", info.ID, spec.N)
						}
						if *res.MaxROE < 0 || *res.MaxROE >= maxCuFFTRoe {
							t.Fatalf("%s max_roe = %.6f out of safe bounds [0, %.2f)", info.ID, *res.MaxROE, maxCuFFTRoe)
						}
						statusNote = fmt.Sprintf("PASS (roe=%.4f)", *res.MaxROE)
					case runner.FibGPUFlint, runner.FibGPUCudaNTT, runner.FibCPUGPUCPU, runner.FibCPUGPUCUDA:
						if res.MaxROE != nil {
							t.Fatalf("%s expected max_roe=nil for exact integer engine, got %v", info.ID, *res.MaxROE)
						}
					}

					sciVal := res.Sci
					if info.Approach == runner.ApproachFibGPU || info.ID == runner.FibCPUGPUCUDA {
						if sciVal != spec.Sci7 {
							t.Fatalf("%s sci(P=7) = %q, want %q", info.ID, sciVal, spec.Sci7)
						}
					} else if containsTarget(sciChecks, info.ID) {
						gotSci, _, sciErr := env.ComputeSci(ctx, info.ID, spec.N, 7)
						if sciErr != nil {
							t.Fatalf("ComputeSci(%s, %d, 7): %v", info.ID, spec.N, sciErr)
						}
						if gotSci != spec.Sci7 {
							t.Fatalf("%s sci(P=7) = %q, want %q", info.ID, gotSci, spec.Sci7)
						}
						sciVal = gotSci
					}

					if !hasRef {
						refSHA = res.SHA256
						refSHAHex = res.SHA256Hex
						refTarget = info.ID
						hasRef = true
					} else if res.SHA256 != refSHA {
						t.Fatalf("FIBC v1 SHA-256 mismatch at N=%d: %s=%s != %s=%s",
							spec.N, info.ID, res.SHA256Hex, refTarget, refSHAHex)
					}

					row := runner.ReportRow{
						Test:         fmt.Sprintf("TestHighValueParity/%s", spec.Name),
						Target:       string(info.ID),
						N:            spec.N,
						Bitlen:       res.Bitlen,
						SHA256Prefix: shaPrefix12(res.SHA256Hex),
						Sci:          sciVal,
						DurationMS:   float64(res.Duration.Microseconds()) / 1000.0,
						Status:       statusNote,
					}
					reportRec.Record(row)
					rows = append(rows, row)
				})
			}

			// Explicit O(1) sci P=15 cross-approach parity check (configured for 1M).
			if spec.Sci15 != "" && len(spec.SciP15Targets) > 0 {
				t.Run("SciP15", func(t *testing.T) {
					checkedApproaches := make(map[string]bool)
					for _, id := range spec.SciP15Targets {
						if testing.Short() && !containsTarget(spec.ShortTargets, id) {
							continue
						}
						info, ok := env.Target(id)
						if !ok || !info.Available {
							continue
						}
						ctx, cancel := context.WithTimeout(context.Background(), spec.TargetTimeout)
						got, dur, err := env.ComputeSci(ctx, id, spec.N, 15)
						cancel()
						if err != nil {
							t.Fatalf("ComputeSci(%s, %d, 15): %v", id, spec.N, err)
						}
						if got != spec.Sci15 {
							t.Fatalf("%s sci(P=15) = %q, want %q", id, got, spec.Sci15)
						}
						checkedApproaches[info.Approach] = true
						row := runner.ReportRow{
							Test:       fmt.Sprintf("TestHighValueParity/%s/SciP15", spec.Name),
							Target:     string(id) + " (P=15)",
							N:          spec.N,
							Bitlen:     spec.ExactBitlen,
							Sci:        got,
							DurationMS: float64(dur.Microseconds()) / 1000.0,
							Status:     "PASS",
						}
						reportRec.Record(row)
						rows = append(rows, row)
					}
					if len(checkedApproaches) == 0 {
						t.Fatalf("no targets available for P=15 sci check at %s", spec.Name)
					}
				})
			}

			// Cross-module FibCPU export -> offline FibGPU verify (1M and 100M).
			if spec.CrossVerifyFibGPU && hasRef {
				t.Run("VerifyWithFibGPU", func(t *testing.T) {
					verifyFibCPUExportWithFibGPU(t, env, spec, refSHA, refSHAHex, &rows)
				})
			}

			logSummaryTable(t, fmt.Sprintf("High-Value Parity Summary: %s (N=%d)", spec.Name, spec.N), rows)
		})
	}
}

// TestHighValueModularIdentities verifies Recurrence, Cassini's identity, and
// Doubling identities at N = 1,000,000 using streamed 8-prime FIBC v1 residues
// (and Low64 mod 2^64) computed across distinct monorepo approaches.
func TestHighValueModularIdentities(t *testing.T) {
	env := getEnv(t)

	type termReq struct {
		label     string
		n         uint64
		preferred []runner.TargetID
	}
	reqs := []termReq{
		{
			label:     "F(999_999)",
			n:         999_999,
			preferred: []runner.TargetID{runner.FibCPUFast, runner.FibCPUFFT, runner.PolyGo, runner.PolyRust, runner.FibGPUFlint},
		},
		{
			label:     "F(1_000_000)",
			n:         1_000_000,
			preferred: []runner.TargetID{runner.PolyRust, runner.PolyGo, runner.FibCPUFast, runner.FibGPUFlint},
		},
		{
			label:     "F(1_000_001)",
			n:         1_000_001,
			preferred: []runner.TargetID{runner.FibGPUFlint, runner.FibCPUFFT, runner.FibCPUFast, runner.PolyGo},
		},
		{
			label:     "F(500_000)",
			n:         500_000,
			preferred: []runner.TargetID{runner.FibCPUFast, runner.PolyGo, runner.PolyRust, runner.FibGPUFlint},
		},
		{
			label:     "F(500_001)",
			n:         500_001,
			preferred: []runner.TargetID{runner.PolyGo, runner.PolyRust, runner.FibCPUFast, runner.FibGPUFlint},
		},
	}

	results := make(map[uint64]runner.ComputeResult, len(reqs))
	var rows []runner.ReportRow

	for _, req := range reqs {
		target, ok := pickAvailableTarget(env, req.preferred...)
		if !ok {
			t.Fatalf("no available target to compute %s", req.label)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		res, err := env.ComputeFIBC(ctx, target, req.n, fibc.DefaultPrimes[:])
		cancel()
		if err != nil {
			t.Fatalf("ComputeFIBC(%s, %d): %v", target, req.n, err)
		}
		minBits, maxBits := fibc.ExpectedBitlenBounds(req.n)
		if res.Bitlen < minBits || res.Bitlen > maxBits {
			t.Fatalf("%s (%s) bitlen=%d outside [%d, %d]", req.label, target, res.Bitlen, minBits, maxBits)
		}
		if !res.HasLow64 || len(res.Residues) != len(fibc.DefaultPrimes) {
			t.Fatalf("%s (%s) missing streamed Low64/8-prime residues (hasLow64=%v len=%d)",
				req.label, target, res.HasLow64, len(res.Residues))
		}
		if err := fibc.VerifyResidues(req.n, fibc.DefaultPrimes[:], res.Residues); err != nil {
			t.Fatalf("%s (%s) oracle residue verification failed: %v", req.label, target, err)
		}
		results[req.n] = res
		row := runner.ReportRow{
			Test:         "TestHighValueModularIdentities",
			Target:       string(target),
			N:            req.n,
			Bitlen:       res.Bitlen,
			SHA256Prefix: shaPrefix12(res.SHA256Hex),
			Sci:          res.Sci,
			DurationMS:   float64(res.Duration.Microseconds()) / 1000.0,
			Status:       "PASS",
		}
		reportRec.Record(row)
		rows = append(rows, row)
	}

	rNm1 := results[999_999]
	rN := results[1_000_000]
	rNp1 := results[1_000_001]
	rHalf := results[500_000]
	rHalfP1 := results[500_001]

	t.Logf("Cross-approach modular identities: F(999_999)=%s, F(1_000_000)=%s, F(1_000_001)=%s, F(500_000)=%s, F(500_001)=%s",
		rNm1.Target, rN.Target, rNp1.Target, rHalf.Target, rHalfP1.Target)

	for i, p := range fibc.DefaultPrimes {
		fm1 := rNm1.Residues[i]
		fn := rN.Residues[i]
		fp1 := rNp1.Residues[i]
		fk := rHalf.Residues[i]
		fk1 := rHalfP1.Residues[i]

		// 1. Recurrence: F(999_999) + F(1_000_000) == F(1_000_001) (mod p)
		if got := addMod64(fm1, fn, p); got != fp1 {
			t.Errorf("prime[%d]=%d recurrence failed: (F(999_999)+F(1_000_000)) mod p = %d, want F(1_000_001) mod p = %d",
				i, p, got, fp1)
		}

		// 2. Cassini at even N=1_000_000: F(n+1)*F(n-1) - F(n)^2 == (+1) (mod p)
		lhs := mulMod64(fp1, fm1, p)
		rhs := mulMod64(fn, fn, p)
		if got := subMod64(lhs, rhs, p); got != 1 {
			t.Errorf("prime[%d]=%d Cassini failed at N=1_000_000: (F(n+1)*F(n-1) - F(n)^2) mod p = %d, want 1",
				i, p, got)
		}

		// 3a. Doubling even: F(2k) = F(k) * (2*F(k+1) - F(k)) (mod p) for k=500_000
		twoFk1 := addMod64(fk1, fk1, p)
		doubledEven := mulMod64(fk, subMod64(twoFk1, fk, p), p)
		if doubledEven != fn {
			t.Errorf("prime[%d]=%d doubling F(2k) failed: got %d, want F(1_000_000) mod p = %d",
				i, p, doubledEven, fn)
		}

		// 3b. Doubling odd: F(2k+1) = F(k)^2 + F(k+1)^2 (mod p) for k=500_000
		doubledOdd := addMod64(mulMod64(fk, fk, p), mulMod64(fk1, fk1, p), p)
		if doubledOdd != fp1 {
			t.Errorf("prime[%d]=%d doubling F(2k+1) failed: got %d, want F(1_000_001) mod p = %d",
				i, p, doubledOdd, fp1)
		}
	}

	// Independent ring check mod 2^64 via Low64 limbs.
	if got := rNm1.Low64 + rN.Low64; got != rNp1.Low64 {
		t.Errorf("mod 2^64 recurrence failed: 0x%016x + 0x%016x = 0x%016x, want 0x%016x",
			rNm1.Low64, rN.Low64, got, rNp1.Low64)
	}
	if got := rNp1.Low64*rNm1.Low64 - rN.Low64*rN.Low64; got != 1 {
		t.Errorf("mod 2^64 Cassini failed at N=1_000_000: got 0x%016x, want 1", got)
	}
	if got := rHalf.Low64 * (2*rHalfP1.Low64 - rHalf.Low64); got != rN.Low64 {
		t.Errorf("mod 2^64 doubling F(2k) failed: got 0x%016x, want 0x%016x", got, rN.Low64)
	}
	if got := rHalf.Low64*rHalf.Low64 + rHalfP1.Low64*rHalfP1.Low64; got != rNp1.Low64 {
		t.Errorf("mod 2^64 doubling F(2k+1) failed: got 0x%016x, want 0x%016x", got, rNp1.Low64)
	}

	logSummaryTable(t, "Cross-Approach Modular Identities (N=1,000,000)", rows)
}

// TestHighValueVRAMGuard10B verifies that fibgpu:cuda-cufft cleanly rejects
// N = 10,000,000,000 on the 16 GiB local GPU with exit code 4 (VRAM pre-allocation
// guard) rather than crashing, hanging, or leaking partial stdout.
func TestHighValueVRAMGuard10B(t *testing.T) {
	env := getEnv(t)
	info, ok := env.Target(runner.FibGPUCudaCuFFT)
	if !ok || !info.Available {
		reason := "unknown target"
		if ok {
			reason = info.SkipReason
		}
		t.Skipf("skipping VRAM guard test: fibgpu:cuda-cufft unavailable (%s)", reason)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	const targetN uint64 = 10_000_000_000
	res, err := env.RunRaw(
		ctx,
		runner.FibGPUCudaCuFFT,
		"run",
		"--target", "local",
		"--engine", "cuda-cufft",
		"--allow-slow-fp64",
		"--no-fibcpu",
		"--json",
		"-q",
		"10000000000",
	)
	if err != nil {
		t.Fatalf("RunRaw(fibgpu:cuda-cufft, 10B) failed to execute: %v", err)
	}
	if res.ExitCode != 4 {
		t.Fatalf("fibgpu:cuda-cufft at N=10B exit code = %d, want 4 (VRAM guard)\nstdout=%q\nstderr=%q",
			res.ExitCode, string(res.Stdout), string(res.Stderr))
	}
	if len(bytes.TrimSpace(res.Stdout)) != 0 {
		t.Errorf("expected empty stdout on exit 4 VRAM guard, got %q", string(res.Stdout))
	}
	stderrStr := strings.TrimSpace(string(res.Stderr))
	if !strings.Contains(strings.ToLower(stderrStr), "vram") {
		t.Errorf("expected stderr to mention VRAM guard, got %q", stderrStr)
	}

	row := runner.ReportRow{
		Test:       "TestHighValueVRAMGuard10B",
		Target:     string(runner.FibGPUCudaCuFFT),
		N:          targetN,
		DurationMS: float64(res.Duration.Microseconds()) / 1000.0,
		Status:     "PASS (exit=4 VRAM guard)",
	}
	reportRec.Record(row)
	t.Logf("VRAM guard verified in %.2f ms (exit=%d): %s", row.DurationMS, res.ExitCode, stderrStr)
}

// TestHighValueUltraStreamParity1B validates bit-exact 3-hash digest parity
// between fibcpugpu:cpu and fibcpugpu:cuda over stream 0..1B (1,000,000,001 terms)
// in O(1) memory and 0 CU under FIB_TEST_TIER=ultra.
func TestHighValueUltraStreamParity1B(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping 0..1B stream parity in -short mode")
	}
	if !runner.TierAtLeast(runner.TierUltra) {
		t.Skipf("skipping 0..1B stream parity: requires FIB_TEST_TIER=ultra (current=%s)", runner.CurrentTier())
	}

	env := getEnv(t)
	for _, id := range []runner.TargetID{runner.FibCPUGPUCPU, runner.FibCPUGPUCUDA} {
		info, ok := env.Target(id)
		if !ok || !info.Available {
			reason := "unknown target"
			if ok {
				reason = info.SkipReason
			}
			t.Skipf("skipping 0..1B stream parity: %s unavailable (%s)", id, reason)
		}
	}

	const startN uint64 = 0
	const endN uint64 = 1_000_000_000

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	cpuRes, err := env.ComputeStreamDigest(ctx, runner.FibCPUGPUCPU, startN, endN, 0)
	if err != nil {
		t.Fatalf("ComputeStreamDigest(fibcpugpu:cpu, 0..1B): %v", err)
	}
	cudaRes, err := env.ComputeStreamDigest(ctx, runner.FibCPUGPUCUDA, startN, endN, 0)
	if err != nil {
		t.Fatalf("ComputeStreamDigest(fibcpugpu:cuda, 0..1B): %v", err)
	}

	if cpuRes.Xor64 != cudaRes.Xor64 || cpuRes.Sum64 != cudaRes.Sum64 || cpuRes.IndexedMixXor64 != cudaRes.IndexedMixXor64 {
		t.Fatalf("stream 0..1B 3-hash parity mismatch: cpu=(%s/%s/%s) != cuda=(%s/%s/%s)",
			cpuRes.Xor64, cpuRes.Sum64, cpuRes.IndexedMixXor64,
			cudaRes.Xor64, cudaRes.Sum64, cudaRes.IndexedMixXor64)
	}

	var rows []runner.ReportRow
	for _, res := range []runner.StreamDigestResult{cpuRes, cudaRes} {
		row := runner.ReportRow{
			Test:         "TestHighValueUltraStreamParity1B",
			Target:       string(res.Target),
			N:            endN,
			SHA256Prefix: shaPrefix12(res.IndexedMixXor64),
			DurationMS:   float64(res.Duration.Microseconds()) / 1000.0,
			Status:       fmt.Sprintf("PASS (xor=%s sum=%s mix=%s)", res.Xor64, res.Sum64, res.IndexedMixXor64),
		}
		reportRec.Record(row)
		rows = append(rows, row)
	}
	logSummaryTable(t, "Ultra Stream 0..1B 3-Hash Parity (CPU == CUDA)", rows)
}
