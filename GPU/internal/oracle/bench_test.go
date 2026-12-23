package oracle

import (
	"encoding/binary"
	"testing"
)

type benchXORShiftReader struct {
	state uint64
}

func (r *benchXORShiftReader) Read(p []byte) (int, error) {
	i := 0
	for i+8 <= len(p) {
		r.state ^= r.state << 13
		r.state ^= r.state >> 7
		r.state ^= r.state << 17
		binary.LittleEndian.PutUint64(p[i:i+8], r.state)
		i += 8
	}
	for ; i < len(p); i++ {
		r.state ^= r.state << 13
		r.state ^= r.state >> 7
		r.state ^= r.state << 17
		p[i] = byte(r.state)
	}
	return len(p), nil
}

func BenchmarkIsPrime64_63Bit(b *testing.B) {
	const p = StepWitnessPrimeM1
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if !IsPrime64(p) {
			b.Fatal("expected prime")
		}
	}
}

func BenchmarkDrawChallengePrimes_16(b *testing.B) {
	rng := &benchXORShiftReader{state: 0x243f6a8885a308d3}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		primes, err := DrawChallengePrimesFrom(rng, 16)
		if err != nil || len(primes) != 16 {
			b.Fatalf("DrawChallengePrimesFrom: len=%d err=%v", len(primes), err)
		}
	}
}

func BenchmarkFastDoublingModUint64_1T(b *testing.B) {
	const n = 1_000_000_000_000
	const mod = StepWitnessPrimeM1
	b.ReportAllocs()
	b.ResetTimer()
	var sink uint64
	for range b.N {
		fn, _ := FastDoublingModUint64(n, mod)
		sink ^= fn
	}
	if sink == ^uint64(0) {
		b.Log(sink)
	}
}

func BenchmarkFastDoublingMod2Pow64W_8Words(b *testing.B) {
	const n = 1_000_000_000_000
	b.ReportAllocs()
	b.ResetTimer()
	var sink uint64
	for range b.N {
		res := FastDoublingMod2Pow64W(n, 8)
		sink ^= res[0]
	}
	if sink == ^uint64(0) {
		b.Log(sink)
	}
}

func BenchmarkExactBitlen(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	var sink uint64
	for i := range b.N {
		sink ^= ExactBitlen(1_000_000_000_000 + uint64(i))
	}
	if sink == ^uint64(0) {
		b.Log(sink)
	}
}
