//go:build !386 && !arm && !mips && !mipsle

// Package bigfft: 64-bit big.Word <-> uint64 zero-unsafe adapters for the
// 3-prime 64-bit NTT engine. On 64-bit targets one big.Word equals one uint64,
// so the prime-1 residue and final Garner output live directly in the output
// []big.Word buffer without duplicating multi-GiB slices or using unsafe.

package bigfft

import (
	"math/big"
	"math/bits"
)

const nttGarnerTileWords = 512

// nttU64Len returns the number of 64-bit limbs represented by w.
func nttU64Len(w []big.Word) int {
	return len(w)
}

// nttReadU64 reads the i-th 64-bit limb from w (caller ensures 0 <= i < nttU64Len(w)).
func nttReadU64(w []big.Word, i int) uint64 {
	return uint64(w[i])
}

// nttWordSplit splits w at half64 64-bit limbs into low (trimmed) and high views.
func nttWordSplit(w []big.Word, half64 int) (lo, hi []big.Word) {
	if half64 >= len(w) {
		return trim(w), nil
	}
	return trim(w[:half64]), w[half64:]
}

// nttWordOffsetForU64 converts a 64-bit limb offset to a big.Word slice offset.
func nttWordOffsetForU64(off64 int) int {
	return off64
}

// nttResidueBuf stores prime-1 residues in-place inside the final []big.Word
// buffer on 64-bit targets, avoiding an extra 8 GiB copy at F(100B).
type nttResidueBuf struct {
	words []big.Word
}

func allocNTTResidueBuf(dst []big.Word, outLen64 int) nttResidueBuf {
	if cap(dst) >= outLen64 {
		return nttResidueBuf{words: dst[:outLen64]}
	}
	return nttResidueBuf{words: make([]big.Word, outLen64)}
}

func (b *nttResidueBuf) storeU64Range(lo, hi int, src []uint64) {
	dst := b.words[lo:hi]
	s := src[lo:hi]
	if len(dst) == 0 {
		return
	}
	_ = s[len(dst)-1]
	for i, v := range s {
		dst[i] = big.Word(v)
	}
}

func (b *nttResidueBuf) garnerStage1Range(lo, hi int, x2Out, r2 []uint64) {
	var tile [nttGarnerTileWords]uint64
	for pos := lo; pos < hi; pos += nttGarnerTileWords {
		end := min(pos+nttGarnerTileWords, hi)
		cnt := end - pos
		w := b.words[pos:end]
		t := tile[:cnt]
		for i, wd := range w {
			t[i] = uint64(wd)
		}
		garnerStage1X2(x2Out[pos:end], t, r2[pos:end])
	}
}

func (b *nttResidueBuf) garnerCarryPass1Range(lo, hi int, x2, r3 []uint64) (cLo, cHi uint64) {
	var tile [nttGarnerTileWords]uint64
	for pos := lo; pos < hi; pos += nttGarnerTileWords {
		end := min(pos+nttGarnerTileWords, hi)
		cnt := end - pos
		w := b.words[pos:end]
		t := tile[:cnt]
		for i, wd := range w {
			t[i] = uint64(wd)
		}
		cLo, cHi = garnerCarryPass1ChunkWithCarry(t, x2[pos:end], r3[pos:end], cLo, cHi)
		for i, v := range t {
			w[i] = big.Word(v)
		}
	}
	return cLo, cHi
}

func (b *nttResidueBuf) propagateCarryRange(lo, hi int, carryLo, carryHi uint64) (outLo, outHi uint64) {
	for idx := lo; idx < hi && (carryLo != 0 || carryHi != 0); idx++ {
		sum, c := bits.Add64(uint64(b.words[idx]), carryLo, 0)
		b.words[idx] = big.Word(sum)
		carryLo, carryHi = bits.Add64(carryHi, c, 0)
	}
	return carryLo, carryHi
}

func (b *nttResidueBuf) finalizeWords() []big.Word {
	return trim(b.words)
}
