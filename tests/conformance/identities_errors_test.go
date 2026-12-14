package conformance_test

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/tests/fibc"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

func pickApproachRepresentatives(env *runner.Environment) []runner.TargetID {
	candidates := [][]runner.TargetID{
		{runner.FibCPUFast, runner.FibCPUFFT, runner.FibCPUMatrix},
		{runner.PolyRust, runner.PolyGo, runner.PolyTS, runner.PolyPy},
		{runner.FibGPUFlint, runner.FibGPUCudaNTT, runner.FibGPUCudaCuFFT},
		{runner.FibCPUGPUCPU, runner.FibCPUGPUCUDA},
	}
	var reps []runner.TargetID
	for _, group := range candidates {
		for _, id := range group {
			if info, ok := env.Target(id); ok && info.Available {
				reps = append(reps, id)
				break
			}
		}
	}
	return reps
}

func fetchBigIntFromTarget(t *testing.T, ctx context.Context, env *runner.Environment, id runner.TargetID, n uint64) *big.Int {
	t.Helper()
	if isCUDATarget(id) {
		cudaMu.Lock()
		defer cudaMu.Unlock()
	}
	path := filepath.Join(t.TempDir(), fmt.Sprintf("%s_fib_%d.fibc", strings.ReplaceAll(string(id), ":", "_"), n))
	sum, _, err := env.ComputeFIBCFile(ctx, id, n, path)
	if err != nil {
		t.Fatalf("ComputeFIBCFile(%s, %d): %v", id, n, err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	gotN, val, decSum, err := fibc.ReadBigInt(f)
	if err != nil {
		t.Fatalf("ReadBigInt(%s, N=%d): %v", id, n, err)
	}
	if gotN != n || decSum.SHA256 != sum.SHA256 {
		t.Fatalf("ReadBigInt(%s, N=%d) summary mismatch", id, n)
	}
	return val
}

func TestCrossApproachAlgebraicIdentities(t *testing.T) {
	env := sharedEnv(t)
	reps := pickApproachRepresentatives(env)
	if len(reps) == 0 {
		t.Fatal("no representative targets available")
	}
	t.Logf("Cross-approach representatives: %v", reps)

	// pick(i) cycles across distinct approaches so terms in each identity
	// come from different implementations whenever multiple approaches are present.
	pick := func(i int) runner.TargetID {
		return reps[i%len(reps)]
	}

	ctx := testContext(t, 2*time.Minute)

	// Cache (target, n) -> *big.Int to avoid redundant subprocesses while keeping
	// genuine cross-approach provenance per slot.
	type key struct {
		id runner.TargetID
		n  uint64
	}
	cache := make(map[key]*big.Int)
	get := func(id runner.TargetID, n uint64) *big.Int {
		k := key{id: id, n: n}
		if v, ok := cache[k]; ok {
			return new(big.Int).Set(v)
		}
		v := fetchBigIntFromTarget(t, ctx, env, id, n)
		cache[k] = v
		return new(big.Int).Set(v)
	}

	t.Run("Recurrence", func(t *testing.T) {
		for idx, n := range []uint64{94, 1000, 10000} {
			tA, tB, tC := pick(idx), pick(idx+1), pick(idx+2)
			fn := get(tA, n)
			fn1 := get(tB, n-1)
			fn2 := get(tC, n-2)
			sum := new(big.Int).Add(fn1, fn2)
			if fn.Cmp(sum) != 0 {
				t.Errorf("Recurrence failed at n=%d: F(n)[%s] != F(n-1)[%s] + F(n-2)[%s]", n, tA, tB, tC)
			}
		}
	})

	t.Run("Cassini", func(t *testing.T) {
		for idx, n := range []uint64{93, 94, 1000} {
			tA, tB, tC := pick(idx), pick(idx+1), pick(idx+2)
			fnPlus1 := get(tA, n+1)
			fnMinus1 := get(tB, n-1)
			fn := get(tC, n)

			lhs := new(big.Int).Mul(fnPlus1, fnMinus1)
			fnSq := new(big.Int).Mul(fn, fn)
			lhs.Sub(lhs, fnSq)

			want := big.NewInt(1)
			if n%2 == 1 {
				want.SetInt64(-1)
			}
			if lhs.Cmp(want) != 0 {
				t.Errorf("Cassini failed at n=%d: F(n+1)[%s]*F(n-1)[%s] - F(n)[%s]^2 = %s, want %s",
					n, tA, tB, tC, lhs.String(), want.String())
			}
		}
	})

	t.Run("Doubling", func(t *testing.T) {
		for idx, k := range []uint64{500, 5000} {
			tA, tB, tC := pick(idx), pick(idx+1), pick(idx+2)
			fk := get(tA, k)
			fk1 := get(tB, k+1)
			f2k := get(tC, 2*k)
			f2k1 := get(tA, 2*k+1)

			// F(2k) = F(k) * (2*F(k+1) - F(k))
			twoFk1 := new(big.Int).Lsh(fk1, 1)
			diff := new(big.Int).Sub(twoFk1, fk)
			want2k := new(big.Int).Mul(fk, diff)
			if f2k.Cmp(want2k) != 0 {
				t.Errorf("Doubling F(2k) failed at k=%d: F(2k)[%s] != F(k)[%s]*(2*F(k+1)[%s]-F(k))", k, tC, tA, tB)
			}

			// F(2k+1) = F(k+1)^2 + F(k)^2
			want2k1 := new(big.Int).Add(new(big.Int).Mul(fk1, fk1), new(big.Int).Mul(fk, fk))
			if f2k1.Cmp(want2k1) != 0 {
				t.Errorf("Doubling F(2k+1) failed at k=%d: F(2k+1)[%s] != F(k+1)[%s]^2 + F(k)[%s]^2", k, tA, tB, tA)
			}
		}
	})

	t.Run("Divisibility", func(t *testing.T) {
		// F(100) | F(1000) and F(50) | F(1000)
		tDiv1 := pick(0)
		tDiv2 := pick(1)
		tDividend := pick(2)

		f100 := get(tDiv1, 100)
		f50 := get(tDiv2, 50)
		f1000 := get(tDividend, 1000)

		rem100 := new(big.Int).Mod(f1000, f100)
		if rem100.Sign() != 0 {
			t.Errorf("Divisibility failed: F(100)[%s] does not divide F(1000)[%s]", tDiv1, tDividend)
		}
		rem50 := new(big.Int).Mod(f1000, f50)
		if rem50.Sign() != 0 {
			t.Errorf("Divisibility failed: F(50)[%s] does not divide F(1000)[%s]", tDiv2, tDividend)
		}
	})
}

func TestCrossModuleVerifyWithFibGPU(t *testing.T) {
	env := sharedEnv(t)
	if !env.CanVerifyWithFibGPU() {
		t.Skip("native fibgpu binary unavailable for offline verify")
	}

	generators := []runner.TargetID{
		runner.FibCPUFast,
		runner.PolyGo,
		runner.PolyRust,
		runner.PolyTS,
		runner.PolyPy,
	}
	values := []uint64{0, 94, 1000, 100000}

	ctx := testContext(t, 2*time.Minute)
	tmpDir := t.TempDir()

	for _, n := range values {
		t.Run(fmt.Sprintf("N=%d", n), func(t *testing.T) {
			var refSHA string
			var refTarget runner.TargetID

			for _, id := range generators {
				t.Run(string(id), func(t *testing.T) {
					requireTarget(t, env, id)
					fileName := fmt.Sprintf("%s_n%d.fibc", strings.ReplaceAll(string(id), ":", "_"), n)
					outPath := filepath.Join(tmpDir, fileName)

					sum, _, err := env.ComputeFIBCFile(ctx, id, n, outPath)
					if err != nil {
						t.Fatalf("ComputeFIBCFile(%s, %d): %v", id, n, err)
					}
					vres, err := env.VerifyWithFibGPU(ctx, outPath, 7)
					if err != nil {
						t.Fatalf("VerifyWithFibGPU(%s, %d): %v", id, n, err)
					}
					if !vres.Verified {
						t.Fatalf("VerifyWithFibGPU(%s, %d) returned verified=false", id, n)
					}
					if vres.N != n {
						t.Errorf("VerifyWithFibGPU(%s, %d): N=%d, want %d", id, n, vres.N, n)
					}
					if vres.Bitlen != sum.Bitlen || vres.NumLimbs != sum.NumLimbs {
						t.Errorf("VerifyWithFibGPU(%s, %d): (bitlen=%d limbs=%d) != file (bitlen=%d limbs=%d)",
							id, n, vres.Bitlen, vres.NumLimbs, sum.Bitlen, sum.NumLimbs)
					}
					fileSHA := hex.EncodeToString(sum.SHA256[:])
					if strings.ToLower(vres.SHA256) != fileSHA {
						t.Errorf("VerifyWithFibGPU(%s, %d): SHA256=%s != file %s", id, n, vres.SHA256, fileSHA)
					}
					if refSHA == "" {
						refSHA = fileSHA
						refTarget = id
					} else if fileSHA != refSHA {
						t.Errorf("cross-generator SHA256 mismatch at N=%d: %s (%s) != %s (%s)", n, id, fileSHA, refTarget, refSHA)
					}
				})
			}
		})
	}
}

func runNativeFibGPUVerifyRaw(ctx context.Context, env *runner.Environment, path string) (stdout, stderr []byte, exitCode int, err error) {
	cmd := exec.CommandContext(ctx, env.FibGPUNativeBin, "verify", "--no-fibcpu", "--json", "-q", path)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	runErr := cmd.Run()
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			return outBuf.Bytes(), errBuf.Bytes(), exitErr.ExitCode(), nil
		}
		return outBuf.Bytes(), errBuf.Bytes(), -1, runErr
	}
	return outBuf.Bytes(), errBuf.Bytes(), 0, nil
}

func TestCrossModuleVerifyWithFibCPUGPU(t *testing.T) {
	env := sharedEnv(t)
	if !env.CanVerifyWithFibCPUGPU() {
		t.Skip("native fibcpugpu binary unavailable for offline verify")
	}

	generators := []runner.TargetID{
		runner.FibCPUFast,
		runner.PolyGo,
		runner.PolyRust,
		runner.PolyTS,
		runner.PolyPy,
		runner.FibCPUGPUCPU,
	}
	values := []uint64{0, 94, 1000, 100000}

	ctx := testContext(t, 2*time.Minute)
	tmpDir := t.TempDir()

	for _, n := range values {
		t.Run(fmt.Sprintf("N=%d", n), func(t *testing.T) {
			var refSHA string
			var refTarget runner.TargetID

			for _, id := range generators {
				t.Run(string(id), func(t *testing.T) {
					requireTarget(t, env, id)
					fileName := fmt.Sprintf("fibcpugpu_%s_n%d.fibc", strings.ReplaceAll(string(id), ":", "_"), n)
					outPath := filepath.Join(tmpDir, fileName)

					sum, _, err := env.ComputeFIBCFile(ctx, id, n, outPath)
					if err != nil {
						t.Fatalf("ComputeFIBCFile(%s, %d): %v", id, n, err)
					}
					vres, err := env.VerifyWithFibCPUGPU(ctx, outPath, 7)
					if err != nil {
						t.Fatalf("VerifyWithFibCPUGPU(%s, %d): %v", id, n, err)
					}
					if !vres.Verified {
						t.Fatalf("VerifyWithFibCPUGPU(%s, %d) returned verified=false", id, n)
					}
					if vres.N != n {
						t.Errorf("VerifyWithFibCPUGPU(%s, %d): N=%d, want %d", id, n, vres.N, n)
					}
					if vres.Bitlen != sum.Bitlen || vres.NumLimbs != sum.NumLimbs {
						t.Errorf("VerifyWithFibCPUGPU(%s, %d): (bitlen=%d limbs=%d) != file (bitlen=%d limbs=%d)",
							id, n, vres.Bitlen, vres.NumLimbs, sum.Bitlen, sum.NumLimbs)
					}
					fileSHA := hex.EncodeToString(sum.SHA256[:])
					if strings.ToLower(vres.SHA256) != fileSHA {
						t.Errorf("VerifyWithFibCPUGPU(%s, %d): SHA256=%s != file %s", id, n, vres.SHA256, fileSHA)
					}
					if refSHA == "" {
						refSHA = fileSHA
						refTarget = id
					} else if fileSHA != refSHA {
						t.Errorf("cross-generator SHA256 mismatch at N=%d: %s (%s) != %s (%s)", n, id, fileSHA, refTarget, refSHA)
					}
				})
			}
		})
	}
}

func TestNegativeErrorContracts(t *testing.T) {
	env := sharedEnv(t)
	ctx := testContext(t, 2*time.Minute)

	t.Run("InvalidN", func(t *testing.T) {
		t.Run("FibCPU", func(t *testing.T) {
			requireTarget(t, env, runner.FibCPUFast)
			for _, bad := range []string{"-1", "abc"} {
				res, err := env.RunRaw(ctx, runner.FibCPUFast, "-n", bad, "-format", "bin", "-q")
				if err != nil {
					t.Fatalf("RunRaw FibCPU -n %q: %v", bad, err)
				}
				if res.ExitCode != 4 {
					t.Errorf("FibCPU -n %q exit=%d, want 4 (stderr=%q)", bad, res.ExitCode, strings.TrimSpace(string(res.Stderr)))
				}
				if len(res.Stdout) != 0 {
					t.Errorf("FibCPU -n %q expected empty stdout, got %d bytes", bad, len(res.Stdout))
				}
			}
		})

		for _, id := range []runner.TargetID{runner.PolyGo, runner.PolyRust, runner.PolyTS, runner.PolyPy} {
			t.Run(string(id), func(t *testing.T) {
				requireTarget(t, env, id)
				for _, bad := range []string{"-1", "abc"} {
					res, err := env.RunRaw(ctx, id, bad)
					if err != nil {
						t.Fatalf("RunRaw %s %q: %v", id, bad, err)
					}
					if res.ExitCode != 2 {
						t.Errorf("%s %q exit=%d, want 2 (stderr=%q)", id, bad, res.ExitCode, strings.TrimSpace(string(res.Stderr)))
					}
					if len(res.Stdout) != 0 {
						t.Errorf("%s %q expected empty stdout, got %d bytes", id, bad, len(res.Stdout))
					}
				}
			})
		}

		t.Run("FibGPU", func(t *testing.T) {
			requireTarget(t, env, runner.FibGPUFlint)
			for _, bad := range []string{"-1", "abc"} {
				res, err := env.RunRaw(ctx, runner.FibGPUFlint, "run", "--target", "local", "--engine", "cpu-flint", "--no-fibcpu", bad)
				if err != nil {
					t.Fatalf("RunRaw FibGPU %q: %v", bad, err)
				}
				if res.ExitCode != 2 {
					t.Errorf("FibGPU %q exit=%d, want 2 (stderr=%q)", bad, res.ExitCode, strings.TrimSpace(string(res.Stderr)))
				}
				if len(res.Stdout) != 0 {
					t.Errorf("FibGPU %q expected empty stdout, got %d bytes", bad, len(res.Stdout))
				}
			}
		})

		t.Run("FibCPUGPU", func(t *testing.T) {
			requireTarget(t, env, runner.FibCPUGPUCPU)
			for _, bad := range []string{"-1", "abc", "1b", "+5"} {
				res, err := env.RunRaw(ctx, runner.FibCPUGPUCPU, "calc", "--target", "local", "--engine", "cpu", bad)
				if err != nil {
					t.Fatalf("RunRaw FibCPUGPU %q: %v", bad, err)
				}
				if res.ExitCode != 2 {
					t.Errorf("FibCPUGPU %q exit=%d, want 2 (stderr=%q)", bad, res.ExitCode, strings.TrimSpace(string(res.Stderr)))
				}
				if len(res.Stdout) != 0 {
					t.Errorf("FibCPUGPU %q expected empty stdout, got %d bytes", bad, len(res.Stdout))
				}
			}
		})
	})

	t.Run("InvalidPrecision", func(t *testing.T) {
		t.Run("FibCPU", func(t *testing.T) {
			requireTarget(t, env, runner.FibCPUFast)
			for _, badP := range []string{"0", "35"} {
				res, err := env.RunRaw(ctx, runner.FibCPUFast, "-n", "10", "-format", "sci", "-precision", badP, "-q")
				if err != nil {
					t.Fatalf("RunRaw FibCPU -precision %s: %v", badP, err)
				}
				if res.ExitCode != 4 {
					t.Errorf("FibCPU -precision %s exit=%d, want 4 (stderr=%q)", badP, res.ExitCode, strings.TrimSpace(string(res.Stderr)))
				}
				if len(res.Stdout) != 0 {
					t.Errorf("FibCPU -precision %s expected empty stdout, got %d bytes", badP, len(res.Stdout))
				}
			}
		})

		for _, id := range []runner.TargetID{runner.PolyGo, runner.PolyRust, runner.PolyTS, runner.PolyPy} {
			t.Run(string(id), func(t *testing.T) {
				requireTarget(t, env, id)
				for _, badP := range []string{"0", "35"} {
					res, err := env.RunRaw(ctx, id, "--exp", "--precision", badP, "10")
					if err != nil {
						t.Fatalf("RunRaw %s --precision %s: %v", id, badP, err)
					}
					if res.ExitCode != 2 {
						t.Errorf("%s --precision %s exit=%d, want 2 (stderr=%q)", id, badP, res.ExitCode, strings.TrimSpace(string(res.Stderr)))
					}
					if len(res.Stdout) != 0 {
						t.Errorf("%s --precision %s expected empty stdout, got %d bytes", id, badP, len(res.Stdout))
					}
				}
			})
		}

		t.Run("FibGPU", func(t *testing.T) {
			requireTarget(t, env, runner.FibGPUFlint)
			for _, badP := range []string{"0", "35"} {
				res, err := env.RunRaw(ctx, runner.FibGPUFlint, "run", "--target", "local", "--engine", "cpu-flint", "--no-fibcpu", "--precision", badP, "10")
				if err != nil {
					t.Fatalf("RunRaw FibGPU --precision %s: %v", badP, err)
				}
				if res.ExitCode != 2 {
					t.Errorf("FibGPU --precision %s exit=%d, want 2 (stderr=%q)", badP, res.ExitCode, strings.TrimSpace(string(res.Stderr)))
				}
				if len(res.Stdout) != 0 {
					t.Errorf("FibGPU --precision %s expected empty stdout, got %d bytes", badP, len(res.Stdout))
				}
			}
		})

		t.Run("FibCPUGPU", func(t *testing.T) {
			requireTarget(t, env, runner.FibCPUGPUCPU)
			for _, badP := range []string{"0", "35"} {
				res, err := env.RunRaw(ctx, runner.FibCPUGPUCPU, "calc", "--target", "local", "--engine", "cpu", "--format", "sci", "--precision", badP, "10")
				if err != nil {
					t.Fatalf("RunRaw FibCPUGPU --precision %s: %v", badP, err)
				}
				if res.ExitCode != 2 {
					t.Errorf("FibCPUGPU --precision %s exit=%d, want 2 (stderr=%q)", badP, res.ExitCode, strings.TrimSpace(string(res.Stderr)))
				}
				if len(res.Stdout) != 0 {
					t.Errorf("FibCPUGPU --precision %s expected empty stdout, got %d bytes", badP, len(res.Stdout))
				}
			}
		})
	})

	t.Run("CorruptedFIBCFiles", func(t *testing.T) {
		validPath := filepath.Join(env.FibGPUDir, "contracts", "fib_94.fibc")
		validBytes, err := os.ReadFile(validPath)
		if err != nil {
			t.Fatalf("read reference frame %s: %v", validPath, err)
		}
		if len(validBytes) != 40 {
			t.Fatalf("expected fib_94.fibc to be 40 bytes, got %d", len(validBytes))
		}

		clone := func() []byte {
			b := make([]byte, len(validBytes))
			copy(b, validBytes)
			return b
		}

		badMagic := clone()
		copy(badMagic[0:4], "NOPE")

		// Flip bit in top limb (limb 1 at byte 32: 0x01 -> 0x03) -> violates header bitlen=65,
		// rejected directly by fibc.ValidateFrame AND by fibgpu verify (exit 3).
		bitFlipTopLimb := clone()
		bitFlipTopLimb[32] ^= 0x02

		// Flip bit in low limb (limb 0 at byte 24) -> preserves header/bitlen structure,
		// caught by fibc.VerifyResidues (modular proof) AND by fibgpu verify (exit 3).
		bitFlipLowLimb := clone()
		bitFlipLowLimb[24] ^= 0x01

		truncatedPayload := clone()[:len(validBytes)-3]

		trailingByte := append(clone(), 0x00)

		cases := []struct {
			name            string
			data            []byte
			structuralError bool // true => ValidateFrame errors directly; false => VerifyResidues errors
		}{
			{name: "bad_magic", data: badMagic, structuralError: true},
			{name: "bit_flip_top_limb", data: bitFlipTopLimb, structuralError: true},
			{name: "bit_flip_low_limb", data: bitFlipLowLimb, structuralError: false},
			{name: "truncated_payload", data: truncatedPayload, structuralError: true},
			{name: "trailing_byte", data: trailingByte, structuralError: true},
		}

		tmpDir := t.TempDir()
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				sum, valErr := fibc.ValidateFrame(bytes.NewReader(tc.data), fibc.DefaultPrimes[:])
				if tc.structuralError {
					if valErr == nil {
						t.Errorf("fibc.ValidateFrame(%s) succeeded, want error", tc.name)
					}
				} else {
					if valErr != nil {
						t.Errorf("fibc.ValidateFrame(%s) unexpected structural error: %v", tc.name, valErr)
					} else if resErr := fibc.VerifyResidues(sum.N, fibc.DefaultPrimes[:], sum.Residues); resErr == nil {
						t.Errorf("fibc.VerifyResidues(%s) succeeded on flipped low limb, want error", tc.name)
					}
				}

				if !env.CanVerifyWithFibGPU() {
					t.Log("skipping native fibgpu verify check (binary unavailable)")
				} else {
					corruptPath := filepath.Join(tmpDir, tc.name+".fibc")
					if err := os.WriteFile(corruptPath, tc.data, 0o644); err != nil {
						t.Fatalf("write %s: %v", corruptPath, err)
					}
					stdout, stderr, exitCode, runErr := runNativeFibGPUVerifyRaw(ctx, env, corruptPath)
					if runErr != nil {
						t.Fatalf("run native fibgpu verify (%s): %v", tc.name, runErr)
					}
					if exitCode != 3 {
						t.Errorf("fibgpu verify (%s) exit=%d, want 3 (stdout=%q stderr=%q)",
							tc.name, exitCode, strings.TrimSpace(string(stdout)), strings.TrimSpace(string(stderr)))
					}
					if len(stdout) != 0 {
						t.Errorf("fibgpu verify (%s) expected empty stdout on exit 3, got %q", tc.name, string(stdout))
					}
				}

				if env.CanVerifyWithFibCPUGPU() {
					corruptPath := filepath.Join(tmpDir, "cpugpu_"+tc.name+".fibc")
					if err := os.WriteFile(corruptPath, tc.data, 0o644); err != nil {
						t.Fatalf("write %s: %v", corruptPath, err)
					}
					cmd := exec.CommandContext(ctx, env.FibCPUGPUBin, "verify", "--no-fibcpu", "--json", "-q", corruptPath)
					var outBuf, errBuf bytes.Buffer
					cmd.Stdout = &outBuf
					cmd.Stderr = &errBuf
					runErr := cmd.Run()
					exitCode := 0
					if runErr != nil {
						var exitErr *exec.ExitError
						if errors.As(runErr, &exitErr) {
							exitCode = exitErr.ExitCode()
						} else {
							t.Fatalf("run native fibcpugpu verify (%s): %v", tc.name, runErr)
						}
					}
					if exitCode != 3 {
						t.Errorf("fibcpugpu verify (%s) exit=%d, want 3 (stdout=%q stderr=%q)",
							tc.name, exitCode, strings.TrimSpace(outBuf.String()), strings.TrimSpace(errBuf.String()))
					}
					if len(outBuf.Bytes()) != 0 {
						t.Errorf("fibcpugpu verify (%s) expected empty stdout on exit 3, got %q", tc.name, outBuf.String())
					}
				}
			})
		}
	})

	t.Run("ZeroCUGuardRefusesColab", func(t *testing.T) {
		forbiddenCalls := [][]string{
			{"colab", "status"},
			{"colab", "usage"},
			{"run", "--target", "colab", "10"},
			{"run", "--target=colab", "10"},
			{"calc", "--target", "hybrid", "10"},
			{"calc", "--target=hybrid", "10"},
			{"run", "--colab-config=/tmp/colab.json", "10"},
		}
		if info, ok := env.Target(runner.FibGPUFlint); ok && info.Available {
			for _, args := range forbiddenCalls {
				_, err := env.RunRaw(ctx, runner.FibGPUFlint, args...)
				if !errors.Is(err, runner.ErrColabForbidden) {
					t.Errorf("RunRaw(FibGPUFlint, %v) err=%v, want runner.ErrColabForbidden", args, err)
				}
			}
		}
		for _, id := range []runner.TargetID{runner.FibCPUGPUCPU, runner.FibCPUGPUCUDA} {
			if info, ok := env.Target(id); ok && info.Available {
				for _, args := range forbiddenCalls {
					_, err := env.RunRaw(ctx, id, args...)
					if !errors.Is(err, runner.ErrColabForbidden) {
						t.Errorf("RunRaw(%s, %v) err=%v, want runner.ErrColabForbidden", id, args, err)
					}
				}
			}
		}
	})
}
