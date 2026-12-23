package fibc_test

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/agbruneau/Fibonacci/FibTitan/internal/fibc"
)

func FuzzValidateFIBCFrame(f *testing.F) {
	for _, gv := range goldenVectors {
		var buf bytes.Buffer
		if _, err := fibc.WriteFrame(&buf, gv.n, gv.bitlen, gv.limbs); err == nil {
			f.Add(buf.Bytes())
		}
	}
	f.Add([]byte{})
	f.Add([]byte("FIBC"))
	f.Add([]byte("FIBC\x01\x00\x00\x00\x01\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x20"))

	primes := []uint64{(1 << 62) + 37, (1 << 63) - 25}

	f.Fuzz(func(t *testing.T, data []byte) {
		summary, err := fibc.InspectSingleFrame(bytes.NewReader(data), primes)
		if err == nil {
			if summary == nil {
				t.Fatalf("InspectSingleFrame returned nil summary without error")
			}
			expectedSize, sizeErr := fibc.FrameByteSize(summary.Bitlen)
			if sizeErr != nil {
				t.Fatalf("FrameByteSize failed for valid summary bitlen %d: %v", summary.Bitlen, sizeErr)
			}
			if uint64(len(data)) != expectedSize {
				t.Fatalf("valid single frame length %d != expected %d", len(data), expectedSize)
			}
			if len(summary.Residues) != len(primes) {
				t.Fatalf("residues len %d != %d", len(summary.Residues), len(primes))
			}
			wantBoundary := fibc.BoundarySHA256(summary.N, summary.Bitlen, summary.Limbs, summary.LowLimbs, summary.TopLimbs)
			if summary.BoundarySHA256 != wantBoundary {
				t.Fatalf("boundary digest mismatch on valid frame")
			}
		}

		count, streamErr := fibc.InspectFrameStream(bytes.NewReader(data), primes, func(s *fibc.FrameSummary) error {
			if s == nil {
				t.Fatalf("InspectFrameStream passed nil summary")
			}
			return nil
		})
		if streamErr == nil && count == 0 {
			t.Fatalf("InspectFrameStream succeeded with 0 frames")
		}
		if err == nil && (streamErr != nil || count != 1) {
			t.Fatalf("single frame valid but stream failed: count=%d err=%v", count, streamErr)
		}
	})
}

func FuzzFormatScientific61(f *testing.F) {
	f.Add(uint64(0), []byte{}, true, 7)
	f.Add(uint64(1), []byte{1, 0, 0, 0, 0, 0, 0, 0}, true, 7)
	f.Add(uint64(6), []byte{55, 0, 0, 0, 0, 0, 0, 0}, true, 1)
	f.Add(uint64(64), []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}, true, 34)
	f.Add(fibc.MaxBitlen, bytes.Repeat([]byte{0xff}, 64), false, 7)

	f.Fuzz(func(t *testing.T, bitlen uint64, rawLimbs []byte, exactIn bool, precision int) {
		nLimbs := len(rawLimbs) / 8
		if nLimbs > 10 {
			nLimbs = 10
		}
		topLimbs := make([]uint64, nLimbs)
		for i := range nLimbs {
			topLimbs[i] = binary.LittleEndian.Uint64(rawLimbs[i*8 : (i+1)*8])
		}

		out, err := fibc.FormatScientific61(bitlen, topLimbs, exactIn, precision)
		if err != nil {
			return
		}
		if bitlen == 0 {
			if out != "0" {
				t.Fatalf("bitlen=0 formatted as %q, want 0", out)
			}
			return
		}
		verifySciGrammar(t, out, precision)
	})
}

func verifySciGrammar(t *testing.T, s string, precision int) {
	t.Helper()
	mant, exp, ok := strings.Cut(s, "e+")
	if !ok {
		t.Fatalf("missing e+ in %q", s)
	}
	if len(exp) < 2 {
		t.Fatalf("exponent shorter than 2 digits in %q", s)
	}
	for i := range len(exp) {
		if exp[i] < '0' || exp[i] > '9' {
			t.Fatalf("non-digit in exponent %q", s)
		}
	}
	if precision == 1 {
		if len(mant) != 1 || mant[0] < '1' || mant[0] > '9' {
			t.Fatalf("invalid P=1 mantissa in %q", s)
		}
		return
	}
	if len(mant) != precision+1 || mant[0] < '1' || mant[0] > '9' || mant[1] != '.' {
		t.Fatalf("invalid P=%d mantissa in %q", precision, s)
	}
	for i := 2; i < len(mant); i++ {
		if mant[i] < '0' || mant[i] > '9' {
			t.Fatalf("non-digit in mantissa fraction %q", s)
		}
	}
}
