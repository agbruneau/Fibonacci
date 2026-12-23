//go:build 386 || arm || mips || mipsle

// Package bigfft: 32-bit big.Word <-> uint64 adapters for the 3-prime 64-bit
// NTT engine. Pairs two 32-bit big.Word limbs into each 64-bit NTT limb.

package bigfft

import (
	"math/big"
	"math/bits"
)

// nttU64Len returns the number of 64-bit limbs required to represent w.
func nttU64Len(w []big.Word) int {
	return (len(w) + 1) / 2
}

// nttReadU64 reads the i-th 64-bit limb formed from w[2*i] and w[2*i+1].
func nttReadU64(w []big.Word, i int) uint64 {
	idx := 2 * i
	v := uint64(w[idx])
	if idx+1 < len(w) {
		v |= uint64(w[idx+1]) << 32
	}
	return v
}

// nttWordSplit splits w at half64 64-bit limbs (2*half64 32-bit words).
func nttWordSplit(w []big.Word, half64 int) (lo, hi []big.Word) {
	split := 2 * half64
	if split >= len(w) {
		return trim(w), nil
	}
	return trim(w[:split]), w[split:]
}

// nttWordOffsetForU64 converts a 64-bit limb offset to a 32-bit big.Word offset.
func nttWordOffsetForU64(off64 int) int {
	return 2 * off64
}

// nttResidueBuf stores prime-1 residues as []uint64 on 32-bit targets and
// unpacks into []big.Word during finalization.
type nttResidueBuf struct {
	dst []big.Word
	u64 []uint64
}

func allocNTTResidueBuf(dst []big.Word, outLen64 int) nttResidueBuf {
	return nttResidueBuf{
		dst: dst,
		u64: make([]uint64, outLen64),
	}
}

func (b *nttResidueBuf) storeU64Range(lo, hi int, src []uint64) {
	copy(b.u64[lo:hi], src[lo:hi])
}

func (b *nttResidueBuf) garnerStage1Range(lo, hi int, x2Out, r2 []uint64) {
	garnerStage1X2(x2Out[lo:hi], b.u64[lo:hi], r2[lo:hi])
}

func (b *nttResidueBuf) garnerCarryPass1Range(lo, hi int, x2, r3 []uint64) (cLo, cHi uint64) {
	return garnerCarryPass1Chunk(b.u64[lo:hi], x2[lo:hi], r3[lo:hi])
}

func (b *nttResidueBuf) propagateCarryRange(lo, hi int, carryLo, carryHi uint64) (outLo, outHi uint64) {
	for idx := lo; idx < hi && (carryLo != 0 || carryHi != 0); idx++ {
		sum, c := bits.Add64(b.u64[idx], carryLo, 0)
		b.u64[idx] = sum
		carryLo, carryHi = bits.Add64(carryHi, c, 0)
	}
	return carryLo, carryHi
}

func (b *nttResidueBuf) finalizeWords() []big.Word {
	wordLen := 2 * len(b.u64)
	var out []big.Word
	if cap(b.dst) >= wordLen {
		out = b.dst[:wordLen]
	} else {
		out = make([]big.Word, wordLen)
	}
	for i, v := range b.u64 {
		out[2*i] = big.Word(v)
		out[2*i+1] = big.Word(v >> 32)
	}
	return trim(out)
}
