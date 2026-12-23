// Package fibc implements the canonical "FIBC" v1 binary framing format for
// Fibonacci numbers and streaming Fibonacci lists.
//
// Wire layout (all integers little-endian):
//
//	[0:4]   Magic   "FIBC" (4 ASCII bytes)
//	[4:8]   Version uint32 = 1
//	[8:16]  N       uint64 (Fibonacci index)
//	[16:24] Bitlen  uint64 (0 if and only if N == 0)
//	[24:..] Limbs   L uint64 words, L = 0 if Bitlen == 0 else (Bitlen-1)/64 + 1
//
// A binary list stream is the direct concatenation of self-framed FIBC v1
// records without delimiters.
package fibc
