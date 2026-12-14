package fibc_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"math/big"
	"testing"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/fibc"
)

var benchSinkStr string

func BenchmarkFormatScientificFromTopLimbs(b *testing.B) {
	f94 := bigFibValue(94)
	f94BL := uint64(f94.BitLen())
	f94Top := bigIntTopLimbs(f94, 8)

	f1BBL, f1BTop := binetTopWindow(1_000_000_000)
	f100BBL, f100BTop := binetTopWindow(100_000_000_000)

	ten40 := new(big.Int).Exp(big.NewInt(10), big.NewInt(40), nil)
	ten40BL := uint64(ten40.BitLen())
	ten40Top := bigIntTopLimbs(ten40, 8)

	roll180 := new(big.Int).Sub(new(big.Int).Exp(big.NewInt(10), big.NewInt(180), nil), big.NewInt(1))
	roll180BL := uint64(roll180.BitLen())
	roll180Top := bigIntTopLimbs(roll180, 8)

	cases := []struct {
		name   string
		bitlen uint64
		top    []uint64
		prec   int
	}{
		{"F94_P7", f94BL, f94Top, 7},
		{"F1B_P7", f1BBL, f1BTop, 7},
		{"F1B_P34", f1BBL, f1BTop, 34},
		{"F100B_P7", f100BBL, f100BTop, 7},
		{"F100B_P34", f100BBL, f100BTop, 34},
		{"Exact10Pow40", ten40BL, ten40Top, 7},
		{"Rollover10Pow180", roll180BL, roll180Top, 7},
	}

	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				s, err := fibc.FormatScientificFromTopLimbs(tc.bitlen, tc.top, tc.prec)
				if err != nil {
					b.Fatalf("FormatScientificFromTopLimbs err=%v", err)
				}
				benchSinkStr = s
			}
		})
	}
}

func BenchmarkAnalyzeAutoUncompressedSmall(b *testing.B) {
	var buf bytes.Buffer
	if err := fibc.WriteFIBCFrame(&buf, 94, bigFibValue(94)); err != nil {
		b.Fatalf("WriteFIBCFrame err=%v", err)
	}
	raw := buf.Bytes()
	ctx := context.Background()
	var r bytes.Reader

	b.ReportAllocs()
	b.SetBytes(int64(len(raw)))
	b.ResetTimer()
	for b.Loop() {
		r.Reset(raw)
		if _, _, err := fibc.AnalyzeAutoWithHeaderCheck(ctx, &r, nil, nil); err != nil {
			b.Fatalf("AnalyzeAutoWithHeaderCheck err=%v", err)
		}
	}
}

func buildBenchFIBCFrame(b *testing.B, n uint64, numLimbs int) []byte {
	b.Helper()
	bitlen := uint64(numLimbs) * 64
	hdr, err := fibc.EncodeHeader(n, bitlen)
	if err != nil {
		b.Fatalf("EncodeHeader err=%v", err)
	}
	out := make([]byte, fibc.HeaderSize+numLimbs*8)
	copy(out[:fibc.HeaderSize], hdr[:])
	state := uint64(0x243f6a8885a308d3)
	for i := range numLimbs {
		state = state*6364136223846793005 + 1
		v := state
		if i == numLimbs-1 {
			v |= 1 << 63
		}
		binary.LittleEndian.PutUint64(out[fibc.HeaderSize+i*8:], v)
	}
	return out
}

func BenchmarkValidateFIBCFrameLarge(b *testing.B) {
	// 1 MiB payload = 131072 uint64 limbs.
	raw := buildBenchFIBCFrame(b, 12_000_000, 131_072)
	primes8 := []uint64{
		1_000_000_007,
		998_244_353,
		2_305_843_009_213_693_951,
		18_446_744_069_414_584_321,
		18_446_744_073_709_551_557,
		4_294_967_291,
		1_000_000_009,
		2_147_483_647,
	}
	ctx := context.Background()

	for _, tc := range []struct {
		name   string
		primes []uint64
	}{
		{"With8Primes", primes8},
		{"NilPrimes", nil},
	} {
		b.Run(tc.name, func(b *testing.B) {
			var r bytes.Reader
			b.ReportAllocs()
			b.SetBytes(int64(len(raw)))
			b.ResetTimer()
			for b.Loop() {
				r.Reset(raw)
				if _, err := fibc.ValidateFIBCFrame(ctx, &r, tc.primes, nil); err != nil {
					b.Fatalf("ValidateFIBCFrame err=%v", err)
				}
			}
		})
	}
}

func BenchmarkValidateFIBCStream1000(b *testing.B) {
	var stream bytes.Buffer
	a, c := big.NewInt(0), big.NewInt(1)
	for i := range 1000 {
		if err := fibc.WriteFIBCFrame(&stream, uint64(i), a); err != nil {
			b.Fatalf("WriteFIBCFrame(%d) err=%v", i, err)
		}
		a.Add(a, c)
		a, c = c, a
	}
	raw := stream.Bytes()
	primes8 := []uint64{
		1_000_000_007,
		998_244_353,
		2_305_843_009_213_693_951,
		18_446_744_069_414_584_321,
		18_446_744_073_709_551_557,
		4_294_967_291,
		1_000_000_009,
		2_147_483_647,
	}
	ctx := context.Background()
	var r bytes.Reader

	b.ReportAllocs()
	b.SetBytes(int64(len(raw)))
	b.ResetTimer()
	for b.Loop() {
		r.Reset(raw)
		if _, err := fibc.ValidateFIBCStream(ctx, &r, primes8); err != nil {
			b.Fatalf("ValidateFIBCStream err=%v", err)
		}
	}
}

func buildBenchFIBS(b *testing.B, precision uint8, count int) []byte {
	b.Helper()
	var mantBytes uint8 = 8
	var flags uint8 = 0x06
	var qLo, qHi uint64 = 1_000_000, 0
	if precision >= 19 {
		mantBytes = 16
		flags |= 0x01
		ten33 := new(big.Int).Exp(big.NewInt(10), big.NewInt(33), nil)
		limbs := bigIntTopLimbs(ten33, 2)
		qLo, qHi = limbs[0], limbs[1]
	}
	numBlocks := (count + 63) / 64
	out := make([]byte, 0, fibc.FIBSHeaderSize+numBlocks*8+count*int(mantBytes)+sha256.Size)
	var hdr [fibc.FIBSHeaderSize]byte
	copy(hdr[0:4], fibc.FIBSMagic)
	binary.LittleEndian.PutUint16(hdr[4:6], fibc.FIBSVersion)
	hdr[6] = precision
	hdr[7] = flags
	binary.LittleEndian.PutUint64(hdr[8:16], 1)
	binary.LittleEndian.PutUint64(hdr[16:24], uint64(count))
	hdr[24] = mantBytes
	hdr[25] = fibc.FIBSBlockTerms
	out = append(out, hdr[:]...)

	var maskBuf [8]byte
	var qBuf [16]byte
	binary.LittleEndian.PutUint64(qBuf[0:8], qLo)
	binary.LittleEndian.PutUint64(qBuf[8:16], qHi)
	for blk := range numBlocks {
		out = append(out, maskBuf[:]...)
		terms := min(64, count-blk*64)
		for range terms {
			out = append(out, qBuf[:mantBytes]...)
		}
	}
	sum := sha256.Sum256(out)
	out = append(out, sum[:]...)
	return out
}

func BenchmarkValidateFIBS(b *testing.B) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		prec uint8
	}{
		{"P7_65536", 7},
		{"P34_65536", 34},
	} {
		raw := buildBenchFIBS(b, tc.prec, 65536)
		b.Run(tc.name, func(b *testing.B) {
			var r bytes.Reader
			b.ReportAllocs()
			b.SetBytes(int64(len(raw)))
			b.ResetTimer()
			for b.Loop() {
				r.Reset(raw)
				if _, err := fibc.ValidateFIBS(ctx, &r); err != nil {
					b.Fatalf("ValidateFIBS err=%v", err)
				}
			}
		})
	}
}

func buildBenchFIBM(b *testing.B, modID, wordBytes uint8, modVal uint64, count int) []byte {
	b.Helper()
	out := make([]byte, 0, fibc.FIBMHeaderSize+count*int(wordBytes)+sha256.Size)
	var hdr [fibc.FIBMHeaderSize]byte
	copy(hdr[0:4], fibc.FIBMMagic)
	binary.LittleEndian.PutUint16(hdr[4:6], fibc.FIBMVersion)
	hdr[6] = wordBytes
	hdr[7] = modID
	binary.LittleEndian.PutUint64(hdr[8:16], 0)
	binary.LittleEndian.PutUint64(hdr[16:24], uint64(count-1))
	binary.LittleEndian.PutUint64(hdr[24:32], modVal)
	out = append(out, hdr[:]...)

	var w4 [4]byte
	var w8 [8]byte
	for i := range count {
		if wordBytes == 4 {
			binary.LittleEndian.PutUint32(w4[:], uint32(i%1000))
			out = append(out, w4[:]...)
		} else {
			binary.LittleEndian.PutUint64(w8[:], (uint64(i%1000)<<32)|uint64(i%997))
			out = append(out, w8[:]...)
		}
	}
	sum := sha256.Sum256(out)
	out = append(out, sum[:]...)
	return out
}

func BenchmarkValidateFIBM(b *testing.B) {
	ctx := context.Background()
	cases := []struct {
		name      string
		modID     uint8
		wordBytes uint8
		modVal    uint64
	}{
		{"ModIDPow2_64_65536", fibc.ModIDPow2_64, 8, 0},
		{"ModID1e9p7_65536", fibc.ModID1e9p7, 4, fibc.ModVal1e9p7},
		{"ModIDCRT2x32_65536", fibc.ModIDCRT2x32, 8, fibc.ModValCRT2x32},
	}
	for _, tc := range cases {
		raw := buildBenchFIBM(b, tc.modID, tc.wordBytes, tc.modVal, 65536)
		b.Run(tc.name, func(b *testing.B) {
			var r bytes.Reader
			b.ReportAllocs()
			b.SetBytes(int64(len(raw)))
			b.ResetTimer()
			for b.Loop() {
				r.Reset(raw)
				if _, err := fibc.ValidateFIBM(ctx, &r); err != nil {
					b.Fatalf("ValidateFIBM err=%v", err)
				}
			}
		})
	}
}

func BenchmarkReadTopWindow(b *testing.B) {
	raw := buildBenchFIBCFrame(b, 12_000_000, 131_072) // 1 MiB frame
	var r bytes.Reader
	b.ReportAllocs()
	b.SetBytes(int64(len(raw)))
	b.ResetTimer()
	for b.Loop() {
		r.Reset(raw)
		if _, _, err := fibc.ReadTopWindow(&r); err != nil {
			b.Fatalf("ReadTopWindow err=%v", err)
		}
	}
}
