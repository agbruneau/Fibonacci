package fib

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/agbruneau/Fib/CPU/internal/arith"
)

type goldenEntry struct {
	N          uint64 `json:"n"`
	Bitlen     uint64 `json:"bitlen"`
	FIBCSHA256 string `json:"fibc_sha256"`
	HexLE      string `json:"hex_le"`
}

func decodeGoldenNat(t *testing.T, tc goldenEntry) arith.Nat {
	t.Helper()
	raw, err := hex.DecodeString(tc.HexLE)
	if err != nil {
		t.Fatalf("golden N=%d invalid hex_le: %v", tc.N, err)
	}
	if len(raw)%8 != 0 {
		t.Fatalf("golden N=%d non-8-byte-aligned hex_le len %d", tc.N, len(raw))
	}
	limbs := len(raw) / 8
	if limbs == 0 {
		if tc.Bitlen != 0 {
			t.Fatalf("golden N=%d empty hex_le with bitlen=%d", tc.N, tc.Bitlen)
		}
		return nil
	}
	out := make(arith.Nat, limbs)
	for i := range limbs {
		out[i] = binary.LittleEndian.Uint64(raw[i*8 : (i+1)*8])
	}
	out = arith.Trim(out)
	if uint64(out.BitLen()) != tc.Bitlen {
		t.Fatalf("golden N=%d bitlen=%d != metadata %d", tc.N, out.BitLen(), tc.Bitlen)
	}
	return out
}

func fibcFrameSHA256(n uint64, val arith.Nat) string {
	val = arith.Trim(val)
	bitlen := uint64(val.BitLen())
	var hdr [24]byte
	copy(hdr[0:4], "FIBC")
	binary.LittleEndian.PutUint32(hdr[4:8], 1)
	binary.LittleEndian.PutUint64(hdr[8:16], n)
	binary.LittleEndian.PutUint64(hdr[16:24], bitlen)

	sum := sha256.New()
	_, _ = sum.Write(hdr[:])
	var limbBuf [8]byte
	for _, w := range val {
		binary.LittleEndian.PutUint64(limbBuf[:], w)
		_, _ = sum.Write(limbBuf[:])
	}
	return hex.EncodeToString(sum.Sum(nil))
}

func assertPellExactNat(t *testing.T, eng *arith.Engine, n uint64, fn, ln arith.Nat) {
	t.Helper()
	l2, err := eng.Sqr(context.Background(), nil, ln, arith.MulOpts{})
	if err != nil {
		t.Fatalf("Sqr(L(%d)): %v", n, err)
	}
	f2, err := eng.Sqr(context.Background(), nil, fn, arith.MulOpts{})
	if err != nil {
		t.Fatalf("Sqr(F(%d)): %v", n, err)
	}
	fiveF2, err := eng.Mul(context.Background(), nil, f2, arith.Nat{5}, arith.MulOpts{})
	if err != nil {
		t.Fatalf("5*F(%d)^2: %v", n, err)
	}
	if n&1 == 0 {
		// L^2 == 5*F^2 + 4
		want := arith.AddUint64(nil, fiveF2, 4)
		if l2.Cmp(want) != 0 {
			t.Fatalf("Pell identity failed at even N=%d", n)
		}
		return
	}
	// L^2 + 4 == 5*F^2
	lhs := arith.AddUint64(nil, l2, 4)
	if lhs.Cmp(fiveF2) != 0 {
		t.Fatalf("Pell identity failed at odd N=%d", n)
	}
}

func TestGoldenCorpusAndCrossAlgoParity(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile(filepath.Join("testdata", "fibonacci_golden.json"))
	if err != nil {
		t.Fatalf("open golden file: %v", err)
	}
	var entries []goldenEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		t.Fatalf("decode golden JSON: %v", err)
	}
	if len(entries) < 26 {
		t.Fatalf("golden corpus truncated: %d < 26", len(entries))
	}
	for _, req := range []uint64{50_000, 100_000, 200_000} {
		found := false
		for _, tc := range entries {
			if tc.N == req {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("golden corpus missing N=%d", req)
		}
	}

	eng := arith.NewEngine(arith.EngineConfig{Workers: 4})
	t.Cleanup(func() { _ = eng.Close() })
	runner := NewRunner(eng)
	ctx := context.Background()

	for _, tc := range entries {
		t.Run(fmt.Sprintf("N=%d", tc.N), func(t *testing.T) {
			t.Parallel()
			expected := decodeGoldenNat(t, tc)

			for _, algo := range []Algorithm{AlgorithmFast, AlgorithmMatrix} {
				resFib, err := runner.Calculate(ctx, tc.N, Options{Algo: algo, Sequence: SequenceFib}, nil)
				if err != nil {
					t.Fatalf("%s fib(%d): %v", algo, tc.N, err)
				}
				if resFib.Fib.Cmp(expected) != 0 {
					t.Fatalf("%s fib(%d) mismatch vs golden", algo, tc.N)
				}
				if gotHash := fibcFrameSHA256(tc.N, resFib.Fib); gotHash != tc.FIBCSHA256 {
					t.Fatalf("%s fib(%d) FIBC SHA-256 = %s, want %s", algo, tc.N, gotHash, tc.FIBCSHA256)
				}
			}

			resPairFast, err := runner.Calculate(ctx, tc.N, Options{Algo: AlgorithmFast, Sequence: SequencePair}, nil)
			if err != nil {
				t.Fatalf("fast pair(%d): %v", tc.N, err)
			}
			resPairMat, err := runner.Calculate(ctx, tc.N, Options{Algo: AlgorithmMatrix, Sequence: SequencePair}, nil)
			if err != nil {
				t.Fatalf("matrix pair(%d): %v", tc.N, err)
			}
			if resPairFast.Fib.Cmp(expected) != 0 || resPairMat.Fib.Cmp(expected) != 0 {
				t.Fatalf("pair F(%d) mismatch vs golden", tc.N)
			}
			if resPairFast.Lucas.Cmp(resPairMat.Lucas) != 0 {
				t.Fatalf("fast vs matrix L(%d) mismatch", tc.N)
			}
			assertPellExactNat(t, eng, tc.N, resPairFast.Fib, resPairFast.Lucas)

			resLucas, err := runner.Calculate(ctx, tc.N, Options{Algo: AlgorithmFast, Sequence: SequenceLucas}, nil)
			if err != nil {
				t.Fatalf("fast lucas(%d): %v", tc.N, err)
			}
			if resLucas.Lucas.Cmp(resPairFast.Lucas) != 0 {
				t.Fatalf("lucas(%d) mismatch vs pair", tc.N)
			}
		})
	}
}
