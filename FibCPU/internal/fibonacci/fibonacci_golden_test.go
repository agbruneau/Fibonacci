package fibonacci

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"math/bits"
	"os"
	"path/filepath"
	"testing"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/fibc"
)

// GoldenData represents a canonical binary golden file entry (zero base 10).
type GoldenData struct {
	N          uint64 `json:"n"`
	Bitlen     uint64 `json:"bitlen"`
	FIBCSHA256 string `json:"fibc_sha256"`
	HexLE      string `json:"hex_le"`
}

func decodeGoldenBigInt(t *testing.T, tc GoldenData) *big.Int {
	t.Helper()
	raw, err := hex.DecodeString(tc.HexLE)
	if err != nil {
		t.Fatalf("golden entry N=%d has invalid hex_le: %v", tc.N, err)
	}
	if len(raw)%8 != 0 {
		t.Fatalf("golden entry N=%d has non-8-byte-aligned hex_le len %d", tc.N, len(raw))
	}
	limbs := len(raw) / 8
	if limbs == 0 {
		if tc.Bitlen != 0 {
			t.Fatalf("golden entry N=%d has empty hex_le with bitlen=%d", tc.N, tc.Bitlen)
		}
		return new(big.Int)
	}
	var words []big.Word
	if bits.UintSize == 64 {
		words = make([]big.Word, limbs)
		for i := range limbs {
			words[i] = big.Word(binary.LittleEndian.Uint64(raw[i*8 : (i+1)*8]))
		}
	} else {
		words = make([]big.Word, 0, limbs*2)
		for i := range limbs {
			v := binary.LittleEndian.Uint64(raw[i*8 : (i+1)*8])
			words = append(words, big.Word(v), big.Word(v>>32))
		}
		for len(words) > 0 && words[len(words)-1] == 0 {
			words = words[:len(words)-1]
		}
	}
	val := new(big.Int).SetBits(words)
	if uint64(val.BitLen()) != tc.Bitlen {
		t.Fatalf("golden entry N=%d bitlen mismatch: decoded=%d, metadata=%d", tc.N, val.BitLen(), tc.Bitlen)
	}
	return val
}

func TestCalculatorsAgainstGoldenFile(t *testing.T) {
	goldenPath := filepath.Join("testdata", "fibonacci_golden.json")
	file, err := os.Open(goldenPath)
	if err != nil {
		t.Fatalf("Failed to open golden file: %v. Did you run 'go run ./cmd/generate-golden'?", err)
	}
	defer file.Close()

	var cases []GoldenData
	if err := json.NewDecoder(file).Decode(&cases); err != nil {
		t.Fatalf("Failed to decode golden file: %v", err)
	}

	// TEST-04: pin the corpus itself (ADR-0004 §B5 baseline: 26 entries incl. 50k/100k/200k).
	if len(cases) < 26 {
		t.Fatalf("golden corpus truncated: %d entries, want >= 26 (ADR-0004 §B5)", len(cases))
	}
	for _, requiredN := range []uint64{50_000, 100_000, 200_000} {
		found := false
		for _, tc := range cases {
			if tc.N == requiredN {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("golden corpus missing the ADR-0004 §B5 entry N=%d", requiredN)
		}
	}

	calculators := map[string]Calculator{
		"FastDoubling": MustNewCalculator(&FastDoublingCalculator{}),
		"MatrixExp":    MustNewCalculator(&MatrixExponentiationCalculator{}),
		"FFTBased":     MustNewCalculator(&FFTBasedCalculator{}),
	}

	ctx := context.Background()

	for name, calc := range calculators {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, tc := range cases {
				t.Run(fmt.Sprintf("N=%d", tc.N), func(t *testing.T) {
					t.Parallel()

					expected := decodeGoldenBigInt(t, tc)

					got, err := calc.Calculate(ctx, nil, 0, tc.N, Options{ParallelThreshold: DefaultParallelThreshold})
					if err != nil {
						t.Fatalf("Calculation failed for N=%d: %v", tc.N, err)
					}

					if got.Cmp(expected) != 0 {
						t.Errorf("Mismatch for N=%d (got %d bits, expected %d bits)", tc.N, got.BitLen(), expected.BitLen())
					}

					// Cross-verify canonical FIBC v1 frame SHA-256 against the independent oracle.
					var frame bytes.Buffer
					if err := fibc.WriteBigInt(&frame, tc.N, got); err != nil {
						t.Fatalf("fibc.WriteBigInt(N=%d): %v", tc.N, err)
					}
					sum := sha256.Sum256(frame.Bytes())
					if gotHash := hex.EncodeToString(sum[:]); gotHash != tc.FIBCSHA256 {
						t.Errorf("FIBC v1 SHA-256 mismatch for N=%d: got %s, want %s", tc.N, gotHash, tc.FIBCSHA256)
					}
				})
			}
		})
	}
}
