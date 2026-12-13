package oracle

import "fmt"

// SplitMix64 computes the canonical Steele-Lea-Flood 64-bit mixer.
func SplitMix64(x uint64) uint64 {
	z := x + 0x9e3779b97f4a7c15
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

// DigestValueFromLimbs projects canonical little-endian F(k) limbs into a 64-bit
// digest term value (0 for bitlen == 0 / F(0)).
func DigestValueFromLimbs(bitlen uint64, limbs []uint64) uint64 {
	if bitlen == 0 {
		return 0
	}
	acc := SplitMix64(bitlen)
	for i, limb := range limbs {
		acc ^= SplitMix64(uint64(i) ^ SplitMix64(limb))
	}
	return acc
}

// StreamDigest captures the topological 3-hash accumulator {xor64, sum64, indexed_mix_xor64}.
type StreamDigest struct {
	Xor64           uint64
	Sum64           uint64
	IndexedMixXor64 uint64
}

// AddTerm folds (k, val) into the 3-hash accumulator.
func (d *StreamDigest) AddTerm(k, val uint64) {
	d.Xor64 ^= val
	d.Sum64 += val
	d.IndexedMixXor64 ^= SplitMix64(k ^ SplitMix64(val))
}

// Hex returns the lowercase 16-char hexadecimal strings for each digest lane.
func (d StreamDigest) Hex() (xorHex, sumHex, idxHex string) {
	return fmt.Sprintf("%016x", d.Xor64), fmt.Sprintf("%016x", d.Sum64), fmt.Sprintf("%016x", d.IndexedMixXor64)
}

// MergeDigest3Hash commutes and associates N shard accumulators into one digest.
func MergeDigest3Hash(shards []StreamDigest) StreamDigest {
	var out StreamDigest
	for _, s := range shards {
		out.Xor64 ^= s.Xor64
		out.Sum64 += s.Sum64
		out.IndexedMixXor64 ^= s.IndexedMixXor64
	}
	return out
}
