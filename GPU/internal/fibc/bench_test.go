package fibc

import (
	"bytes"
	"io"
	"testing"
)

func benchmarkLimbs(n int) (limbs []uint64, bitlen uint64) {
	limbs = make([]uint64, n)
	state := uint64(0x9e3779b97f4a7c15)
	for i := range limbs {
		state ^= state << 13
		state ^= state >> 7
		state ^= state << 17
		limbs[i] = state
	}
	limbs[n-1] |= 1 << 63
	return limbs, uint64(n) * 64
}

func benchmark16Primes() []uint64 {
	return []uint64{
		(1 << 63) - 25,
		(1 << 63) - 165,
		(1 << 63) - 259,
		(1 << 63) - 301,
		(1 << 63) - 315,
		(1 << 63) - 387,
		(1 << 63) - 471,
		(1 << 63) - 477,
		(1 << 63) - 525,
		(1 << 63) - 639,
		(1 << 63) - 657,
		(1 << 63) - 709,
		(1 << 63) - 735,
		(1 << 63) - 745,
		(1 << 63) - 789,
		(1 << 63) - 825,
	}
}

func BenchmarkInspectSingleFrame_10KLimbs_16Primes(b *testing.B) {
	limbs, bitlen := benchmarkLimbs(10848)
	var frame bytes.Buffer
	if _, err := WriteFrame(&frame, 1_000_000, bitlen, limbs); err != nil {
		b.Fatalf("WriteFrame: %v", err)
	}
	raw := frame.Bytes()
	primes := benchmark16Primes()
	b.SetBytes(int64(len(raw)))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := InspectSingleFrame(bytes.NewReader(raw), primes); err != nil {
			b.Fatalf("InspectSingleFrame: %v", err)
		}
	}
}

func BenchmarkWriteFrame_Small_64Limbs(b *testing.B) {
	limbs, bitlen := benchmarkLimbs(64)
	b.SetBytes(int64(HeaderSize + len(limbs)*8))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := WriteFrame(io.Discard, 5000, bitlen, limbs); err != nil {
			b.Fatalf("WriteFrame: %v", err)
		}
	}
}

func BenchmarkWriteFrame_10KLimbs(b *testing.B) {
	limbs, bitlen := benchmarkLimbs(10848)
	b.SetBytes(int64(HeaderSize + len(limbs)*8))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := WriteFrame(io.Discard, 1_000_000, bitlen, limbs); err != nil {
			b.Fatalf("WriteFrame: %v", err)
		}
	}
}

func BenchmarkFormatScientific61_Large(b *testing.B) {
	top := []uint64{
		0x123456789abcdef0, 0xfedcba9876543210,
		0x1122334455667788, 0x8877665544332211,
		0xdeadbeefcafebabe, 0x0123456789abcdef,
		0xa5a5a5a55a5a5a5a, 0xc0ffee1234567890,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := FormatScientific61(1<<40, top, false, 7); err != nil {
			b.Fatalf("FormatScientific61: %v", err)
		}
	}
}

func BenchmarkMerkleBuilder_1MiB(b *testing.B) {
	data := make([]byte, 4<<20)
	for i := range data {
		data[i] = byte(i * 31)
	}
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		mb, err := NewMerkleBuilder(MinMerkleChunkBytes)
		if err != nil {
			b.Fatalf("NewMerkleBuilder: %v", err)
		}
		if _, err := mb.Write(data); err != nil {
			b.Fatalf("Write: %v", err)
		}
		if _, _, err := mb.Sum(); err != nil {
			b.Fatalf("Sum: %v", err)
		}
	}
}
