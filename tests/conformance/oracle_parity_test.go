package conformance_test

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/tests/fibc"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

type goldenEntry struct {
	N          uint64 `json:"n"`
	Bitlen     uint64 `json:"bitlen"`
	FIBCSHA256 string `json:"fibc_sha256"`
	HexLE      string `json:"hex_le"`
}

func loadGoldenEntries(t *testing.T, env *runner.Environment) []goldenEntry {
	t.Helper()
	goldenPath := filepath.Join(env.FibCPUDir, "internal", "fibonacci", "testdata", "fibonacci_golden.json")
	raw, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read golden json %s: %v", goldenPath, err)
	}
	var entries []goldenEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		t.Fatalf("unmarshal golden json %s: %v", goldenPath, err)
	}
	if len(entries) != 26 {
		t.Fatalf("expected 26 golden entries, got %d", len(entries))
	}
	return entries
}

func assertBitlenBounds(t *testing.T, n, bitlen uint64, label string) {
	t.Helper()
	minB, maxB := fibc.ExpectedBitlenBounds(n)
	if bitlen < minB || bitlen > maxB {
		t.Errorf("%s: bitlen=%d out of expected bounds [%d, %d] for N=%d", label, bitlen, minB, maxB, n)
	}
}

func TestGoldenJSONParity(t *testing.T) {
	env := sharedEnv(t)
	entries := loadGoldenEntries(t, env)

	// Validate the golden JSON self-consistency against fibc.ValidateFrame and modular oracle.
	t.Run("SelfConsistency", func(t *testing.T) {
		for _, e := range entries {
			payload, err := hex.DecodeString(e.HexLE)
			if err != nil {
				t.Fatalf("N=%d invalid hex_le: %v", e.N, err)
			}
			var buf bytes.Buffer
			buf.Grow(fibc.HeaderSize + len(payload))
			var hdr [fibc.HeaderSize]byte
			copy(hdr[0:4], fibc.Magic)
			binary.LittleEndian.PutUint32(hdr[4:8], fibc.Version)
			binary.LittleEndian.PutUint64(hdr[8:16], e.N)
			binary.LittleEndian.PutUint64(hdr[16:24], e.Bitlen)
			buf.Write(hdr[:])
			buf.Write(payload)

			sum, err := fibc.ValidateFrame(&buf, fibc.DefaultPrimes[:])
			if err != nil {
				t.Fatalf("N=%d golden frame invalid: %v", e.N, err)
			}
			gotSHA := hex.EncodeToString(sum.SHA256[:])
			wantSHA := strings.ToLower(e.FIBCSHA256)
			if gotSHA != wantSHA {
				t.Errorf("N=%d golden SHA-256 mismatch: built=%s json=%s", e.N, gotSHA, wantSHA)
			}
			if err := fibc.VerifyResidues(e.N, fibc.DefaultPrimes[:], sum.Residues); err != nil {
				t.Errorf("N=%d golden residue check failed: %v", e.N, err)
			}
			assertBitlenBounds(t, e.N, sum.Bitlen, "golden")
		}
	})

	// Representative targets across all 4 approaches.
	representatives := []runner.TargetID{
		runner.FibCPUFast,
		runner.PolyGo,
		runner.PolyRust,
		runner.FibGPUFlint,
		runner.FibCPUGPUCPU,
		runner.FibCPUGPUCUDA,
	}

	selected := entries
	if testing.Short() {
		shortSet := map[uint64]bool{
			0: true, 1: true, 2: true, 10: true,
			92: true, 93: true, 94: true,
			1000: true, 2000: true, 10000: true, 200000: true,
		}
		var filtered []goldenEntry
		for _, e := range entries {
			if shortSet[e.N] {
				filtered = append(filtered, e)
			}
		}
		selected = filtered
	}

	for _, id := range representatives {
		t.Run(string(id), func(t *testing.T) {
			requireTarget(t, env, id)
			ctx := testContext(t, 2*time.Minute)

			errs := make([]string, len(selected))
			workers := 6
			if id == runner.FibGPUFlint {
				workers = 4
			}
			runBounded(workers, len(selected), func(i int) {
				e := selected[i]
				res, err := computeFIBCSafe(ctx, env, id, e.N, fibc.DefaultPrimes[:])
				if err != nil {
					errs[i] = fmt.Sprintf("N=%d: ComputeFIBC failed: %v", e.N, err)
					return
				}
				if !res.Verified {
					errs[i] = fmt.Sprintf("N=%d: Verified=false", e.N)
					return
				}
				if res.N != e.N {
					errs[i] = fmt.Sprintf("N=%d: got N=%d", e.N, res.N)
					return
				}
				if res.Bitlen != e.Bitlen {
					errs[i] = fmt.Sprintf("N=%d: bitlen=%d, want %d", e.N, res.Bitlen, e.Bitlen)
					return
				}
				wantSHA := strings.ToLower(e.FIBCSHA256)
				if res.SHA256Hex != wantSHA {
					errs[i] = fmt.Sprintf("N=%d: SHA256=%s, want %s", e.N, res.SHA256Hex, wantSHA)
					return
				}
				if err := fibc.VerifyResidues(e.N, fibc.DefaultPrimes[:], res.Residues); err != nil {
					errs[i] = fmt.Sprintf("N=%d: VerifyResidues failed: %v", e.N, err)
					return
				}
				minB, maxB := fibc.ExpectedBitlenBounds(e.N)
				if res.Bitlen < minB || res.Bitlen > maxB {
					errs[i] = fmt.Sprintf("N=%d: bitlen=%d out of [%d, %d]", e.N, res.Bitlen, minB, maxB)
					return
				}
			})

			for _, msg := range errs {
				if msg != "" {
					t.Error(msg)
				}
			}
		})
	}
}

func TestFIBCByteParityAllTargets(t *testing.T) {
	env := sharedEnv(t)
	avail := env.AvailableTargets()
	if len(avail) == 0 {
		t.Fatal("no available targets discovered")
	}

	oracle := loadPolyOracle(t, env)
	if len(oracle) != 2001 {
		t.Fatalf("expected 2001 frames in FibPolyglotte/contracts/oracle.fibc, got %d", len(oracle))
	}

	vecs := loadFibGPUVectors(t, env)
	vecByN := make(map[uint64]fibGPUVector, len(vecs))
	// Validate FibGPU/contracts/fib_*.fibc files against vectors.json and fibc oracle.
	t.Run("FibGPUGoldenFiles", func(t *testing.T) {
		for _, v := range vecs {
			vecByN[v.N] = v
			fibcPath := filepath.Join(env.FibGPUDir, "contracts", v.File)
			f, err := os.Open(fibcPath)
			if err != nil {
				t.Fatalf("open %s: %v", fibcPath, err)
			}
			sum, parseErr := fibc.ValidateFrame(f, fibc.DefaultPrimes[:])
			_ = f.Close()
			if parseErr != nil {
				t.Fatalf("validate %s: %v", fibcPath, parseErr)
			}
			gotSHA := hex.EncodeToString(sum.SHA256[:])
			if sum.N != v.N || sum.Bitlen != v.Bitlen || sum.NumLimbs != v.NumLimbs || sum.ByteCount != v.ByteLen || gotSHA != strings.ToLower(v.SHA256) {
				t.Errorf("%s mismatch vs vectors.json: got (N=%d bitlen=%d limbs=%d bytes=%d sha=%s), want (N=%d bitlen=%d limbs=%d bytes=%d sha=%s)",
					v.File, sum.N, sum.Bitlen, sum.NumLimbs, sum.ByteCount, gotSHA,
					v.N, v.Bitlen, v.NumLimbs, v.ByteLen, v.SHA256)
			}
			if err := fibc.VerifyResidues(v.N, fibc.DefaultPrimes[:], sum.Residues); err != nil {
				t.Errorf("%s residue check failed: %v", v.File, err)
			}
			assertBitlenBounds(t, v.N, sum.Bitlen, v.File)

			if oraFrame, ok := oracle[v.N]; !ok {
				t.Errorf("oracle.fibc missing N=%d", v.N)
			} else if oraFrame.SHA256 != sum.SHA256 {
				t.Errorf("N=%d FibGPU %s SHA256 (%x) != oracle.fibc (%x)", v.N, v.File, sum.SHA256, oraFrame.SHA256)
			}
		}
	})

	t.Run("FibCPUGPUGoldenFiles", func(t *testing.T) {
		contractsDir := filepath.Join(env.FibCPUGPUDir, "contracts")
		if _, err := os.Stat(contractsDir); err != nil {
			t.Skipf("FibCPUGPU/contracts unavailable: %v", err)
		}
		goldenNames := []string{"fib_0.fibc", "fib_1.fibc", "fib_2.fibc", "fib_10.fibc", "fib_93.fibc", "fib_94.fibc"}
		for _, name := range goldenNames {
			fibcPath := filepath.Join(contractsDir, name)
			raw, err := os.ReadFile(fibcPath)
			if err != nil {
				t.Fatalf("read %s: %v", fibcPath, err)
			}
			sum, parseErr := fibc.ValidateFrame(bytes.NewReader(raw), fibc.DefaultPrimes[:])
			if parseErr != nil {
				t.Fatalf("validate %s: %v", fibcPath, parseErr)
			}
			if err := fibc.VerifyResidues(sum.N, fibc.DefaultPrimes[:], sum.Residues); err != nil {
				t.Errorf("%s residue check failed: %v", name, err)
			}
			assertBitlenBounds(t, sum.N, sum.Bitlen, "fibcpugpu/"+name)
			if oraFrame, ok := oracle[sum.N]; !ok {
				t.Errorf("oracle.fibc missing N=%d", sum.N)
			} else if oraFrame.SHA256 != sum.SHA256 {
				t.Errorf("N=%d FibCPUGPU %s SHA256 (%x) != oracle.fibc (%x)", sum.N, name, sum.SHA256, oraFrame.SHA256)
			}
			if refRaw, rErr := os.ReadFile(filepath.Join(env.FibGPUDir, "contracts", name)); rErr == nil {
				if !bytes.Equal(raw, refRaw) {
					t.Errorf("FibCPUGPU/%s diverges byte-for-byte from FibGPU/%s", name, name)
				}
			}
		}
	})

	values := []uint64{0, 1, 2, 10, 92, 93, 94, 1000, 2000, 10000, 100000}
	if testing.Short() {
		values = []uint64{0, 1, 2, 10, 93, 94, 1000}
	}

	ctx := testContext(t, 3*time.Minute)

	for _, n := range values {
		t.Run(fmt.Sprintf("N=%d", n), func(t *testing.T) {
			type targetOut struct {
				info runner.TargetInfo
				res  runner.ComputeResult
				err  error
			}
			results := make([]targetOut, len(avail))

			// Execute across all available targets with bounded concurrency;
			// CUDA targets serialize internally via cudaMu.
			runBounded(6, len(avail), func(i int) {
				info := avail[i]
				res, err := computeFIBCSafe(ctx, env, info.ID, n, fibc.DefaultPrimes[:])
				results[i] = targetOut{info: info, res: res, err: err}
			})

			var refSHA [32]byte
			var refBitlen uint64
			var refTarget runner.TargetID
			hasRef := false

			oraFrame, inOracle := oracle[n]
			vec, inGPUVec := vecByN[n]

			for _, out := range results {
				id := out.info.ID
				if out.err != nil {
					t.Errorf("target %s N=%d failed: %v", id, n, out.err)
					continue
				}
				res := out.res
				if !res.Verified {
					t.Errorf("target %s N=%d: Verified=false", id, n)
				}
				if res.N != n {
					t.Errorf("target %s N=%d: got frame N=%d", id, n, res.N)
				}
				if len(res.Residues) != len(fibc.DefaultPrimes) {
					t.Errorf("target %s N=%d: residues len=%d, want %d", id, n, len(res.Residues), len(fibc.DefaultPrimes))
				} else if err := fibc.VerifyResidues(n, fibc.DefaultPrimes[:], res.Residues); err != nil {
					t.Errorf("target %s N=%d: VerifyResidues failed: %v", id, n, err)
				}
				assertBitlenBounds(t, n, res.Bitlen, string(id))

				if inOracle {
					if res.SHA256 != oraFrame.SHA256 {
						t.Errorf("target %s N=%d SHA256=%x != oracle.fibc %x", id, n, res.SHA256, oraFrame.SHA256)
					}
					if res.Bitlen != oraFrame.Bitlen || res.NumLimbs != oraFrame.NumLimbs {
						t.Errorf("target %s N=%d metadata (bitlen=%d limbs=%d) != oracle.fibc (bitlen=%d limbs=%d)",
							id, n, res.Bitlen, res.NumLimbs, oraFrame.Bitlen, oraFrame.NumLimbs)
					}
				}
				if inGPUVec {
					if res.SHA256Hex != strings.ToLower(vec.SHA256) {
						t.Errorf("target %s N=%d SHA256=%s != vectors.json %s", id, n, res.SHA256Hex, vec.SHA256)
					}
					if res.Bitlen != vec.Bitlen || res.NumLimbs != vec.NumLimbs {
						t.Errorf("target %s N=%d metadata (bitlen=%d limbs=%d) != vectors.json (bitlen=%d limbs=%d)",
							id, n, res.Bitlen, res.NumLimbs, vec.Bitlen, vec.NumLimbs)
					}
				}

				if !hasRef {
					refSHA = res.SHA256
					refBitlen = res.Bitlen
					refTarget = id
					hasRef = true
				} else {
					if res.SHA256 != refSHA {
						t.Errorf("N=%d SHA256 parity mismatch: %s (%x) != %s (%x)", n, id, res.SHA256, refTarget, refSHA)
					}
					if res.Bitlen != refBitlen {
						t.Errorf("N=%d bitlen parity mismatch: %s (%d) != %s (%d)", n, id, res.Bitlen, refTarget, refBitlen)
					}
				}
			}
		})
	}
}
