package fibc_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"math/big"
	"regexp"
	"testing"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/fibc"
)

var canonicalSciRe = regexp.MustCompile(`^(0|[1-9](\.\d+)?e\+\d{2,})$`)

func FuzzValidateFIBCFrame(f *testing.F) {
	for _, n := range []uint64{0, 1, 93, 94, 500} {
		var buf bytes.Buffer
		if err := fibc.WriteFIBCFrame(&buf, n, bigFibValue(int(n))); err == nil {
			f.Add(buf.Bytes())
		}
	}
	f.Add([]byte{})
	f.Add([]byte("FIBC\x01\x00\x00\x00"))
	f.Add(make([]byte, fibc.HeaderSize))
	var overMax [fibc.HeaderSize]byte
	copy(overMax[0:4], fibc.Magic)
	binary.LittleEndian.PutUint32(overMax[4:8], fibc.Version)
	binary.LittleEndian.PutUint64(overMax[8:16], 1)
	binary.LittleEndian.PutUint64(overMax[16:24], fibc.MaxBitlen+1)
	f.Add(overMax[:])

	primes := []uint64{1_000_000_007, 2_305_843_009_213_693_951}
	ctx := context.Background()

	f.Fuzz(func(t *testing.T, data []byte) {
		sum, err := fibc.ValidateFIBCFrame(ctx, bytes.NewReader(data), primes, nil)
		if err != nil {
			return
		}
		if sum.Bitlen > fibc.MaxBitlen {
			t.Fatalf("accepted bitlen=%d > MaxBitlen=%d", sum.Bitlen, fibc.MaxBitlen)
		}
		if sum.NumLimbs != fibc.LimbsCount(sum.Bitlen) {
			t.Fatalf("NumLimbs=%d != LimbsCount(%d)=%d", sum.NumLimbs, sum.Bitlen, fibc.LimbsCount(sum.Bitlen))
		}
		sci, sErr := fibc.FormatScientificFromTopLimbs(sum.Bitlen, sum.TopLimbs, 7)
		if sErr != nil {
			if !errors.Is(sErr, fibc.ErrInvalidFormat) {
				t.Fatalf("unexpected non-ErrInvalidFormat sci error: %v", sErr)
			}
			return
		}
		if !canonicalSciRe.MatchString(sci) {
			t.Fatalf("non-canonical sci output %q for bitlen=%d", sci, sum.Bitlen)
		}
	})
}

func FuzzValidateFIBS(f *testing.F) {
	f.Add(makeTestFIBSSeed(7, 0, 0, []uint64{0x80}, [][2]uint64{
		{0, 0}, {1_000_000, 0}, {1_000_000, 0}, {2_000_000, 0},
		{3_000_000, 0}, {5_000_000, 0}, {8_000_000, 0}, {1_300_000, 0},
	}))
	ten33 := new(big.Int).Exp(big.NewInt(10), big.NewInt(33), nil)
	l33 := bigIntTopLimbs(ten33, 2)
	f.Add(makeTestFIBSSeed(34, 1, 0, []uint64{0}, [][2]uint64{{l33[0], l33[1]}}))
	f.Add(makeTestFIBSSeed(7, 86_974_243_383, 18176541886, []uint64{0x2}, [][2]uint64{
		{6_180_340, 0}, {1_000_000, 0}, {1_618_034, 0},
	}))
	f.Add([]byte{})
	f.Add([]byte("FIBS\x01\x00"))

	ctx := context.Background()
	f.Fuzz(func(t *testing.T, data []byte) {
		sum, err := fibc.ValidateFIBS(ctx, bytes.NewReader(data))
		if err != nil {
			return
		}
		if !sum.SHA256FooterOK || sum.Count != sum.Header.End-sum.Header.Start+1 {
			t.Fatalf("invalid accepted FIBS summary: %+v", sum)
		}
		// Any 1-bit flip must be rejected (SHA-256 footer / header / canonical bounds).
		for _, pos := range []int{0, len(data) / 2, len(data) - 1} {
			flipped := append([]byte(nil), data...)
			flipped[pos] ^= 0x01
			if _, fErr := fibc.ValidateFIBS(ctx, bytes.NewReader(flipped)); !errors.Is(fErr, fibc.ErrInvalidFormat) {
				t.Fatalf("1-bit flip at %d/%d accepted or wrong error: %v", pos, len(data), fErr)
			}
		}
	})
}

func FuzzValidateFIBM(f *testing.F) {
	f.Add(makeTestFIBMSeed(fibc.ModIDCustom, 4, 0, 1, 97, []uint64{0, 1}))
	f.Add(makeTestFIBMSeed(fibc.ModIDPow2_64, 8, 0, 1, 0, []uint64{0, math.MaxUint64}))
	f.Add(makeTestFIBMSeed(fibc.ModID1e9p7, 4, 0, 2, fibc.ModVal1e9p7, []uint64{0, 1, 1}))
	f.Add(makeTestFIBMSeed(fibc.ModIDMers61, 8, 0, 1, fibc.ModValMers61, []uint64{0, 1}))
	f.Add(makeTestFIBMSeed(fibc.ModIDCRT2x32, 8, 0, 1, fibc.ModValCRT2x32, []uint64{0, (1 << 32) | 1}))
	f.Add([]byte{})
	f.Add([]byte("FIBM\x01\x00"))

	ctx := context.Background()
	f.Fuzz(func(t *testing.T, data []byte) {
		sum, err := fibc.ValidateFIBM(ctx, bytes.NewReader(data))
		if err != nil {
			return
		}
		if !sum.SHA256FooterOK || sum.Count != sum.Header.End-sum.Header.Start+1 {
			t.Fatalf("invalid accepted FIBM summary: %+v", sum)
		}
		for _, pos := range []int{0, len(data) / 2, len(data) - 1} {
			flipped := append([]byte(nil), data...)
			flipped[pos] ^= 0x01
			if _, fErr := fibc.ValidateFIBM(ctx, bytes.NewReader(flipped)); !errors.Is(fErr, fibc.ErrInvalidFormat) {
				t.Fatalf("1-bit flip at %d/%d accepted or wrong error: %v", pos, len(data), fErr)
			}
		}
	})
}

func limbsToRawLE(limbs []uint64) []byte {
	out := make([]byte, len(limbs)*8)
	for i, v := range limbs {
		binary.LittleEndian.PutUint64(out[i*8:], v)
	}
	return out
}

func bigIntFromTopLimbsLE(limbs []uint64) *big.Int {
	if len(limbs) == 0 {
		return new(big.Int)
	}
	be := make([]byte, len(limbs)*8)
	for i := range limbs {
		binary.BigEndian.PutUint64(be[i*8:], limbs[len(limbs)-1-i])
	}
	return new(big.Int).SetBytes(be)
}

func FuzzFormatScientificFromTopLimbs(f *testing.F) {
	f.Add(uint64(0), 7, []byte{})
	f.Add(uint64(0), 7, limbsToRawLE([]uint64{1}))
	f.Add(uint64(1), 1, limbsToRawLE([]uint64{1}))
	f94 := bigFibValue(94)
	f.Add(uint64(f94.BitLen()), 7, limbsToRawLE(bigIntTopLimbs(f94, 8)))
	f200 := bigFibValue(200)
	f.Add(uint64(f200.BitLen()), 34, limbsToRawLE(bigIntTopLimbs(f200, 8)))
	ten40 := new(big.Int).Exp(big.NewInt(10), big.NewInt(40), nil)
	f.Add(uint64(ten40.BitLen()), 7, limbsToRawLE(bigIntTopLimbs(ten40, 8)))
	roll180 := new(big.Int).Sub(new(big.Int).Exp(big.NewInt(10), big.NewInt(180), nil), big.NewInt(1))
	f.Add(uint64(roll180.BitLen()), 7, limbsToRawLE(bigIntTopLimbs(roll180, 8)))
	f.Add(uint64(math.MaxUint64), 7, limbsToRawLE([]uint64{math.MaxUint64}))

	f.Fuzz(func(t *testing.T, bitlen uint64, precision int, rawLimbs []byte) {
		nLimbs := min(len(rawLimbs)/8, 8)
		var topLimbs []uint64
		if nLimbs > 0 {
			topLimbs = make([]uint64, nLimbs)
			for i := range nLimbs {
				topLimbs[i] = binary.LittleEndian.Uint64(rawLimbs[i*8 : (i+1)*8])
			}
		}

		sci, err := fibc.FormatScientificFromTopLimbs(bitlen, topLimbs, precision)
		if err != nil {
			return
		}
		if !canonicalSciRe.MatchString(sci) {
			t.Fatalf("sci=%q does not match canonical regex (bitlen=%d P=%d)", sci, bitlen, precision)
		}
		if bitlen == 0 {
			if sci != "0" || len(topLimbs) != 0 {
				t.Fatalf("bitlen=0 got sci=%q len=%d", sci, len(topLimbs))
			}
			return
		}
		totalLimbs := fibc.LimbsCount(bitlen)
		if totalLimbs == uint64(len(topLimbs)) && bitlen <= 512 {
			exact := bigIntFromTopLimbsLE(topLimbs)
			want := oracleSciFromBigInt(exact, precision)
			if sci != want {
				t.Fatalf("exact oracle mismatch for bitlen=%d P=%d: got %q, want %q", bitlen, precision, sci, want)
			}
		}
	})
}

func makeTestFIBSSeed(precision uint8, start, startExp10 uint64, deltaMasks []uint64, mantissas [][2]uint64) []byte {
	var t testing.T
	return makeTestFIBS(&t, precision, start, startExp10, deltaMasks, mantissas)
}

func makeTestFIBMSeed(id, wordBytes uint8, start, end, modVal uint64, residues []uint64) []byte {
	var t testing.T
	return makeTestFIBM(&t, id, wordBytes, start, end, modVal, residues)
}
