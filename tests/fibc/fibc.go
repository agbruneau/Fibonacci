// Package fibc implements a zero-dependency streaming parser, validator,
// encoder, and modular Fibonacci oracle for the FIBC v1 binary frame format.
package fibc

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"io"
	"math"
	"math/big"
	"math/bits"
)

const (
	// Magic is the 4-byte ASCII magic header of a FIBC v1 frame.
	Magic = "FIBC"
	// Version is the supported FIBC binary format version.
	Version = uint32(1)
	// HeaderSize is the fixed FIBC v1 frame header length in bytes.
	HeaderSize = 24

	// streamBufSize is the fixed 64 KiB streaming I/O buffer size (8192 limbs).
	streamBufSize   = 64 * 1024
	streamBufLimbs  = streamBufSize / 8
	maxTopLimbsKeep = 8
)

// FrameSummary summarizes a validated FIBC v1 frame.
type FrameSummary struct {
	N         uint64
	Bitlen    uint64
	NumLimbs  uint64
	Low64     uint64
	TopLimb   uint64
	TopLimbs  []uint64 // up to last 8 limbs, LSW-to-MSW
	SHA256    [32]byte
	ByteCount uint64
	Residues  []uint64 // F(N) mod p for each p in primes
}

// StreamListSummary summarizes a validated stream of 1+ concatenated FIBC v1 frames.
type StreamListSummary struct {
	Frames     []FrameSummary
	TotalBytes uint64
	SHA256     [32]byte
}

type primeTables struct {
	primes    []uint64
	base      []uint64 // 2^64 mod p
	chunkBase []uint64 // (2^64)^streamBufLimbs mod p
}

func newPrimeTables(primes []uint64) (primeTables, error) {
	if len(primes) == 0 {
		return primeTables{}, nil
	}
	base := make([]uint64, len(primes))
	chunkBase := make([]uint64, len(primes))
	for i, p := range primes {
		if p < 2 {
			return primeTables{}, fmt.Errorf("fibc: invalid prime[%d]=%d (must be >= 2)", i, p)
		}
		_, b := bits.Div64(1, 0, p)
		base[i] = b
		chunkBase[i] = powMod64(b, streamBufLimbs, p)
	}
	return primeTables{
		primes:    primes,
		base:      base,
		chunkBase: chunkBase,
	}, nil
}

func parseHeader(hdr *[HeaderSize]byte) (n, bitlen, numLimbs, byteCount uint64, err error) {
	if string(hdr[0:4]) != Magic {
		return 0, 0, 0, 0, fmt.Errorf("fibc: invalid magic %q (want %q)", string(hdr[0:4]), Magic)
	}
	ver := binary.LittleEndian.Uint32(hdr[4:8])
	if ver != Version {
		return 0, 0, 0, 0, fmt.Errorf("fibc: unsupported version %d (want %d)", ver, Version)
	}
	n = binary.LittleEndian.Uint64(hdr[8:16])
	bitlen = binary.LittleEndian.Uint64(hdr[16:24])
	if (bitlen == 0) != (n == 0) {
		return 0, 0, 0, 0, fmt.Errorf("fibc: invalid header invariant n=%d bitlen=%d (bitlen==0 iff n==0)", n, bitlen)
	}
	if bitlen > 0 {
		numLimbs = (bitlen-1)/64 + 1
	}
	hi, payloadBytes := bits.Mul64(numLimbs, 8)
	totalBytes, carry := bits.Add64(HeaderSize, payloadBytes, 0)
	if hi != 0 || carry != 0 {
		return 0, 0, 0, 0, fmt.Errorf("fibc: frame size overflow for bitlen=%d (numLimbs=%d)", bitlen, numLimbs)
	}
	return n, bitlen, numLimbs, totalBytes, nil
}

// updateTopLimbs appends the limbs encoded in chunk (length k*8 bytes, LSW-to-MSW)
// into the sliding window topBuf[0:topLen], keeping up to the last 8 limbs.
func updateTopLimbs(topBuf *[maxTopLimbsKeep]uint64, topLen int, chunk []byte, k int) int {
	if k >= maxTopLimbsKeep {
		start := k - maxTopLimbsKeep
		for i := range maxTopLimbsKeep {
			off := (start + i) * 8
			topBuf[i] = binary.LittleEndian.Uint64(chunk[off : off+8])
		}
		return maxTopLimbsKeep
	}
	if topLen+k > maxTopLimbsKeep {
		drop := topLen + k - maxTopLimbsKeep
		copy(topBuf[0:], topBuf[drop:topLen])
		topLen -= drop
	}
	for i := range k {
		off := i * 8
		topBuf[topLen+i] = binary.LittleEndian.Uint64(chunk[off : off+8])
	}
	return topLen + k
}

// validateSingleFrame reads and validates one FIBC v1 frame from r using the
// caller-supplied 64 KiB buffer and precomputed prime tables. If clean io.EOF
// occurs before any byte of the header is read, eof is true and err is nil.
func validateSingleFrame(
	r io.Reader,
	pt *primeTables,
	buf []byte,
	powScratch []uint64,
	frameHash hash.Hash,
	streamHash hash.Hash,
) (summary FrameSummary, eof bool, err error) {
	var hdr [HeaderSize]byte
	nh, err := io.ReadFull(r, hdr[:])
	if err != nil {
		if errors.Is(err, io.EOF) && nh == 0 {
			return FrameSummary{}, true, nil
		}
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return FrameSummary{}, false, fmt.Errorf("fibc: truncated header (%d/%d bytes)", nh, HeaderSize)
		}
		return FrameSummary{}, false, fmt.Errorf("fibc: reading header: %w", err)
	}

	n, bitlen, numLimbs, byteCount, err := parseHeader(&hdr)
	if err != nil {
		return FrameSummary{}, false, err
	}

	frameHash.Reset()
	_, _ = frameHash.Write(hdr[:])
	if streamHash != nil {
		_, _ = streamHash.Write(hdr[:])
	}

	var residues []uint64
	if len(pt.primes) > 0 {
		residues = make([]uint64, len(pt.primes))
		for i := range powScratch {
			powScratch[i] = 1
		}
	}

	var (
		low64   uint64
		topLimb uint64
		topBuf  [maxTopLimbsKeep]uint64
		topLen  int
		remL    = numLimbs
		first   = true
	)

	for remL > 0 {
		chunkL := min(remL, uint64(streamBufLimbs))
		k := int(chunkL)
		chunk := buf[:k*8]
		nr, rerr := io.ReadFull(r, chunk)
		if rerr != nil {
			if errors.Is(rerr, io.EOF) || errors.Is(rerr, io.ErrUnexpectedEOF) {
				readBytes := uint64(HeaderSize) + (numLimbs-remL)*8 + uint64(nr)
				return FrameSummary{}, false, fmt.Errorf("fibc: truncated frame for n=%d (%d/%d bytes)", n, readBytes, byteCount)
			}
			return FrameSummary{}, false, fmt.Errorf("fibc: reading payload for n=%d: %w", n, rerr)
		}

		_, _ = frameHash.Write(chunk)
		if streamHash != nil {
			_, _ = streamHash.Write(chunk)
		}

		if first {
			low64 = binary.LittleEndian.Uint64(chunk[0:8])
			first = false
		}
		topLimb = binary.LittleEndian.Uint64(chunk[(k-1)*8 : k*8])
		topLen = updateTopLimbs(&topBuf, topLen, chunk, k)

		// Stream modular residues using Horner's method inside the 64 KiB chunk:
		// chunkVal mod p = sum_{m=0}^{k-1} w_m * (2^64)^m mod p requires only
		// one bits.Div64 per limb per prime, then one multiply-accumulate per chunk.
		for j, p := range pt.primes {
			var rem uint64
			for m := k - 1; m >= 0; m-- {
				w := binary.LittleEndian.Uint64(chunk[m*8 : m*8+8])
				_, rem = bits.Div64(rem, w, p)
			}
			term := mulMod64(rem, powScratch[j], p)
			residues[j] = addMod64(residues[j], term, p)
			if remL > chunkL {
				if k == streamBufLimbs {
					powScratch[j] = mulMod64(powScratch[j], pt.chunkBase[j], p)
				} else {
					powScratch[j] = mulMod64(powScratch[j], powMod64(pt.base[j], chunkL, p), p)
				}
			}
		}

		remL -= chunkL
	}

	if numLimbs > 0 {
		if topLimb == 0 {
			return FrameSummary{}, false, fmt.Errorf("fibc: leading zero top limb for n=%d (numLimbs=%d)", n, numLimbs)
		}
		actualBitlen := 64*(numLimbs-1) + uint64(bits.Len64(topLimb))
		if actualBitlen != bitlen {
			return FrameSummary{}, false, fmt.Errorf("fibc: bitlen mismatch for n=%d: header=%d, actual=%d (topLimb=0x%x)",
				n, bitlen, actualBitlen, topLimb)
		}
	}

	var topLimbs []uint64
	if topLen > 0 {
		topLimbs = make([]uint64, topLen)
		copy(topLimbs, topBuf[:topLen])
	}

	summary = FrameSummary{
		N:         n,
		Bitlen:    bitlen,
		NumLimbs:  numLimbs,
		Low64:     low64,
		TopLimb:   topLimb,
		TopLimbs:  topLimbs,
		ByteCount: byteCount,
		Residues:  residues,
	}
	frameHash.Sum(summary.SHA256[:0])
	return summary, false, nil
}

// ValidateFrame streams and strictly validates a single FIBC v1 frame from r in
// O(1) RAM using a fixed 64 KiB buffer. It verifies all header/limb invariants,
// ensures clean EOF immediately after the frame (no trailing bytes), computes
// SHA-256 over the exact frame bytes, and computes exact modular residues
// F(N) mod p for each p in primes.
func ValidateFrame(r io.Reader, primes []uint64) (FrameSummary, error) {
	pt, err := newPrimeTables(primes)
	if err != nil {
		return FrameSummary{}, err
	}
	buf := make([]byte, streamBufSize)
	var powScratch []uint64
	if len(primes) > 0 {
		powScratch = make([]uint64, len(primes))
	}
	frameHash := sha256.New()

	summary, eof, err := validateSingleFrame(r, &pt, buf, powScratch, frameHash, nil)
	if err != nil {
		return FrameSummary{}, err
	}
	if eof {
		return FrameSummary{}, errors.New("fibc: empty input (expected 1 frame)")
	}

	var trailing [1]byte
	nt, err := io.ReadFull(r, trailing[:])
	if nt > 0 || err == nil {
		return FrameSummary{}, fmt.Errorf("fibc: unexpected trailing bytes after frame (n=%d)", summary.N)
	}
	if !errors.Is(err, io.EOF) {
		return FrameSummary{}, fmt.Errorf("fibc: checking EOF after frame (n=%d): %w", summary.N, err)
	}
	return summary, nil
}

// ValidateStreamList streams and validates 1 or more concatenated self-framed
// FIBC v1 frames until clean EOF, computing per-frame summaries as well as the
// overall stream SHA-256 and TotalBytes. It rejects an empty stream (0 frames)
// and any truncated or malformed frame.
func ValidateStreamList(r io.Reader, primes []uint64) (StreamListSummary, error) {
	pt, err := newPrimeTables(primes)
	if err != nil {
		return StreamListSummary{}, err
	}
	buf := make([]byte, streamBufSize)
	var powScratch []uint64
	if len(primes) > 0 {
		powScratch = make([]uint64, len(primes))
	}
	frameHash := sha256.New()
	streamHash := sha256.New()

	var (
		frames     []FrameSummary
		totalBytes uint64
	)

	for {
		summary, eof, err := validateSingleFrame(r, &pt, buf, powScratch, frameHash, streamHash)
		if err != nil {
			return StreamListSummary{}, fmt.Errorf("fibc: stream frame %d: %w", len(frames), err)
		}
		if eof {
			break
		}
		nextTotal, carry := bits.Add64(totalBytes, summary.ByteCount, 0)
		if carry != 0 {
			return StreamListSummary{}, errors.New("fibc: stream total byte count overflow")
		}
		totalBytes = nextTotal
		frames = append(frames, summary)
	}

	if len(frames) == 0 {
		return StreamListSummary{}, errors.New("fibc: empty stream (0 frames)")
	}

	out := StreamListSummary{
		Frames:     frames,
		TotalBytes: totalBytes,
	}
	streamHash.Sum(out.SHA256[:0])
	return out, nil
}

// ReadBigInt validates and decodes a single FIBC v1 frame into a *big.Int.
// Intended for smaller N in identity and golden tests; use ValidateFrame for
// multi-hundred-megabyte frames.
func ReadBigInt(r io.Reader) (uint64, *big.Int, FrameSummary, error) {
	var hdr [HeaderSize]byte
	nh, err := io.ReadFull(r, hdr[:])
	if err != nil {
		if errors.Is(err, io.EOF) && nh == 0 {
			return 0, nil, FrameSummary{}, errors.New("fibc: empty input (expected 1 frame)")
		}
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return 0, nil, FrameSummary{}, fmt.Errorf("fibc: truncated header (%d/%d bytes)", nh, HeaderSize)
		}
		return 0, nil, FrameSummary{}, fmt.Errorf("fibc: reading header: %w", err)
	}

	n, bitlen, numLimbs, byteCount, err := parseHeader(&hdr)
	if err != nil {
		return 0, nil, FrameSummary{}, err
	}

	frameHash := sha256.New()
	_, _ = frameHash.Write(hdr[:])

	var (
		words   []big.Word
		low64   uint64
		topLimb uint64
		topBuf  [maxTopLimbsKeep]uint64
		topLen  int
	)

	if numLimbs > 0 {
		wordsPerLimb := uint64(64 / bits.UintSize)
		if numLimbs > uint64(math.MaxInt)/wordsPerLimb {
			return 0, nil, FrameSummary{}, fmt.Errorf("fibc: frame too large to decode into big.Int (numLimbs=%d)", numLimbs)
		}
		// Cap initial preallocation so a truncated header claiming an enormous
		// bitlen fails cleanly with truncated-frame error instead of OOM.
		const maxInitLimbs = 1 << 16 // 512 KiB
		initLimbs := min(numLimbs, uint64(maxInitLimbs))
		words = make([]big.Word, 0, int(initLimbs*wordsPerLimb))
		buf := make([]byte, streamBufSize)

		var (
			limbIdx uint64
			remL    = numLimbs
			first   = true
		)
		for remL > 0 {
			chunkL := min(remL, uint64(streamBufLimbs))
			k := int(chunkL)
			chunk := buf[:k*8]
			nr, rerr := io.ReadFull(r, chunk)
			if rerr != nil {
				if errors.Is(rerr, io.EOF) || errors.Is(rerr, io.ErrUnexpectedEOF) {
					readBytes := uint64(HeaderSize) + limbIdx*8 + uint64(nr)
					return 0, nil, FrameSummary{}, fmt.Errorf("fibc: truncated frame for n=%d (%d/%d bytes)", n, readBytes, byteCount)
				}
				return 0, nil, FrameSummary{}, fmt.Errorf("fibc: reading payload for n=%d: %w", n, rerr)
			}

			_, _ = frameHash.Write(chunk)
			if first {
				low64 = binary.LittleEndian.Uint64(chunk[0:8])
				first = false
			}
			topLimb = binary.LittleEndian.Uint64(chunk[(k-1)*8 : k*8])
			topLen = updateTopLimbs(&topBuf, topLen, chunk, k)

			if bits.UintSize == 64 {
				for m := range k {
					w := binary.LittleEndian.Uint64(chunk[m*8 : m*8+8])
					words = append(words, big.Word(w))
				}
			} else {
				for m := range k {
					w := binary.LittleEndian.Uint64(chunk[m*8 : m*8+8])
					words = append(words, big.Word(uint32(w)), big.Word(uint32(w>>32)))
				}
			}

			limbIdx += chunkL
			remL -= chunkL
		}

		if topLimb == 0 {
			return 0, nil, FrameSummary{}, fmt.Errorf("fibc: leading zero top limb for n=%d (numLimbs=%d)", n, numLimbs)
		}
		actualBitlen := 64*(numLimbs-1) + uint64(bits.Len64(topLimb))
		if actualBitlen != bitlen {
			return 0, nil, FrameSummary{}, fmt.Errorf("fibc: bitlen mismatch for n=%d: header=%d, actual=%d (topLimb=0x%x)",
				n, bitlen, actualBitlen, topLimb)
		}
	}

	var trailing [1]byte
	nt, err := io.ReadFull(r, trailing[:])
	if nt > 0 || err == nil {
		return 0, nil, FrameSummary{}, fmt.Errorf("fibc: unexpected trailing bytes after frame (n=%d)", n)
	}
	if !errors.Is(err, io.EOF) {
		return 0, nil, FrameSummary{}, fmt.Errorf("fibc: checking EOF after frame (n=%d): %w", n, err)
	}

	val := new(big.Int)
	if len(words) > 0 {
		val.SetBits(words)
	}

	var topLimbs []uint64
	if topLen > 0 {
		topLimbs = make([]uint64, topLen)
		copy(topLimbs, topBuf[:topLen])
	}

	summary := FrameSummary{
		N:         n,
		Bitlen:    bitlen,
		NumLimbs:  numLimbs,
		Low64:     low64,
		TopLimb:   topLimb,
		TopLimbs:  topLimbs,
		ByteCount: byteCount,
	}
	frameHash.Sum(summary.SHA256[:0])
	return n, val, summary, nil
}

// EncodeFrame encodes (n, val) as a canonical FIBC v1 frame to w.
// It rejects nil or negative values and enforces the invariant bitlen==0 iff n==0.
func EncodeFrame(w io.Writer, n uint64, val *big.Int) error {
	if val == nil {
		return errors.New("fibc: cannot encode nil value")
	}
	if val.Sign() < 0 {
		return fmt.Errorf("fibc: cannot encode negative value for n=%d", n)
	}
	bitlen := uint64(val.BitLen())
	if (bitlen == 0) != (n == 0) {
		return fmt.Errorf("fibc: invalid encode invariant n=%d bitlen=%d (bitlen==0 iff n==0)", n, bitlen)
	}

	var hdr [HeaderSize]byte
	copy(hdr[0:4], Magic)
	binary.LittleEndian.PutUint32(hdr[4:8], Version)
	binary.LittleEndian.PutUint64(hdr[8:16], n)
	binary.LittleEndian.PutUint64(hdr[16:24], bitlen)
	if _, err := w.Write(hdr[:]); err != nil {
		return fmt.Errorf("fibc: writing header: %w", err)
	}
	if bitlen == 0 {
		return nil
	}

	words := val.Bits()
	numLimbs := (bitlen-1)/64 + 1
	buf := make([]byte, min(numLimbs, uint64(streamBufLimbs))*8)

	var limbIdx uint64
	for limbIdx < numLimbs {
		chunkL := min(numLimbs-limbIdx, uint64(streamBufLimbs))
		k := int(chunkL)
		if bits.UintSize == 64 {
			for m := range k {
				binary.LittleEndian.PutUint64(buf[m*8:m*8+8], uint64(words[limbIdx+uint64(m)]))
			}
		} else {
			for m := range k {
				base := int((limbIdx + uint64(m)) * 2)
				v := uint64(words[base])
				if base+1 < len(words) {
					v |= uint64(words[base+1]) << 32
				}
				binary.LittleEndian.PutUint64(buf[m*8:m*8+8], v)
			}
		}
		if _, err := w.Write(buf[:k*8]); err != nil {
			return fmt.Errorf("fibc: writing payload for n=%d: %w", n, err)
		}
		limbIdx += chunkL
	}
	return nil
}
