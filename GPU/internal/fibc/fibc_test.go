package fibc_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math/big"
	"math/bits"
	"slices"
	"testing"

	"github.com/agbruneau/Fibonacci/FibTitan/internal/fibc"
)

type goldenVector struct {
	n      uint64
	bitlen uint64
	limbs  []uint64
	size   uint64
	sha256 string
}

var goldenVectors = []goldenVector{
	{
		n:      0,
		bitlen: 0,
		limbs:  nil,
		size:   24,
		sha256: "67b6ceb9a5c95142a44d46cb01c1612e663d0c463bbab021d66d2ee0cf24502a",
	},
	{
		n:      1,
		bitlen: 1,
		limbs:  []uint64{1},
		size:   32,
		sha256: "ecf68c7458b1ee81a6dc9e16bf8722e371cc2415349049f34167227be6bf19f9",
	},
	{
		n:      2,
		bitlen: 1,
		limbs:  []uint64{1},
		size:   32,
		sha256: "04430251295ec06997aa8e10ed1c5aea631f0721650b350a96ad9de0069a036e",
	},
	{
		n:      10,
		bitlen: 6,
		limbs:  []uint64{55},
		size:   32,
		sha256: "f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b",
	},
	{
		n:      93,
		bitlen: 64,
		limbs:  []uint64{12200160415121876738},
		size:   32,
		sha256: "09d4cd1a9ef5b7c8e0f422d89e80d9cff8edeb61b338d5a3d3e874b4e318a08c",
	},
	{
		n:      94,
		bitlen: 65,
		limbs:  []uint64{1293530146158671551, 1},
		size:   40,
		sha256: "4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc",
	},
}

const expectedF94BoundarySHA256 = "ab46655dbe63bcb73df470067b61107791c811f9a5ffd4938db51cdb1eed7b6e"

func TestWriteAndInspectGoldenVectors(t *testing.T) {
	primes := []uint64{
		(1 << 62) + 37,
		(1 << 63) - 25,
	}

	for _, gv := range goldenVectors {
		size, err := fibc.FrameByteSize(gv.bitlen)
		if err != nil {
			t.Fatalf("F(%d): FrameByteSize(%d) error: %v", gv.n, gv.bitlen, err)
		}
		if size != gv.size {
			t.Fatalf("F(%d): FrameByteSize = %d, want %d", gv.n, size, gv.size)
		}

		var buf bytes.Buffer
		digest, err := fibc.WriteFrame(&buf, gv.n, gv.bitlen, gv.limbs)
		if err != nil {
			t.Fatalf("F(%d): WriteFrame error: %v", gv.n, err)
		}
		if uint64(buf.Len()) != gv.size {
			t.Fatalf("F(%d): frame length = %d, want %d", gv.n, buf.Len(), gv.size)
		}
		if digest != gv.sha256 {
			t.Fatalf("F(%d): WriteFrame sha256 = %s, want %s", gv.n, digest, gv.sha256)
		}

		hdr, err := fibc.DecodeHeader(buf.Bytes())
		if err != nil {
			t.Fatalf("F(%d): DecodeHeader error: %v", gv.n, err)
		}
		if hdr.Version != fibc.Version || hdr.N != gv.n || hdr.Bitlen != gv.bitlen || hdr.Limbs != uint64(len(gv.limbs)) {
			t.Fatalf("F(%d): unexpected decoded header %+v", gv.n, hdr)
		}

		summary, err := fibc.InspectSingleFrame(bytes.NewReader(buf.Bytes()), primes)
		if err != nil {
			t.Fatalf("F(%d): InspectSingleFrame error: %v", gv.n, err)
		}
		if summary.N != gv.n || summary.Bitlen != gv.bitlen || summary.Limbs != uint64(len(gv.limbs)) {
			t.Fatalf("F(%d): unexpected summary metadata %+v", gv.n, summary)
		}
		if summary.FIBCSHA256 != gv.sha256 {
			t.Fatalf("F(%d): summary sha256 = %s, want %s", gv.n, summary.FIBCSHA256, gv.sha256)
		}
		if !slices.Equal(summary.LowLimbs, gv.limbs) || !slices.Equal(summary.TopLimbs, gv.limbs) {
			t.Fatalf("F(%d): boundary limbs mismatch low=%v top=%v want=%v", gv.n, summary.LowLimbs, summary.TopLimbs, gv.limbs)
		}
		wantBoundary := fibc.BoundarySHA256(gv.n, gv.bitlen, uint64(len(gv.limbs)), gv.limbs, gv.limbs)
		if summary.BoundarySHA256 != wantBoundary {
			t.Fatalf("F(%d): boundary digest mismatch got=%s want=%s", gv.n, summary.BoundarySHA256, wantBoundary)
		}
		if gv.n == 94 && summary.BoundarySHA256 != expectedF94BoundarySHA256 {
			t.Fatalf("F(94): BoundarySHA256 = %s, want %s", summary.BoundarySHA256, expectedF94BoundarySHA256)
		}

		wantBig := limbsToBigInt(gv.limbs)
		for i, p := range primes {
			wantMod := new(big.Int).Mod(wantBig, new(big.Int).SetUint64(p)).Uint64()
			if summary.Residues[i] != wantMod {
				t.Fatalf("F(%d): residue mod %d = %d, want %d", gv.n, p, summary.Residues[i], wantMod)
			}
		}
	}
}

func TestDecodeAndInspectRejectsMalformedFrames(t *testing.T) {
	if _, err := fibc.FrameByteSize(fibc.MaxBitlen + 1); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Fatalf("expected ErrInvalidFormat for oversized bitlen, got %v", err)
	}
	if _, err := fibc.EncodeHeader(0, 1); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Fatalf("expected ErrInvalidFormat for n=0 bitlen=1, got %v", err)
	}
	if _, err := fibc.EncodeHeader(1, 0); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Fatalf("expected ErrInvalidFormat for n=1 bitlen=0, got %v", err)
	}
	if _, err := fibc.EncodeHeader(1, fibc.MaxBitlen+1); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Fatalf("expected ErrInvalidFormat for bitlen > MaxBitlen, got %v", err)
	}

	validHdr, err := fibc.EncodeHeader(10, 6)
	if err != nil {
		t.Fatalf("EncodeHeader failed: %v", err)
	}

	badHeaders := []struct {
		name   string
		mutate func([]byte) []byte
	}{
		{"short", func(b []byte) []byte { return b[:23] }},
		{"bad_magic", func(b []byte) []byte { b[0] = 'X'; return b }},
		{"bad_version", func(b []byte) []byte { binary.LittleEndian.PutUint32(b[4:8], 2); return b }},
		{"n0_bitlen1", func(b []byte) []byte {
			binary.LittleEndian.PutUint64(b[8:16], 0)
			binary.LittleEndian.PutUint64(b[16:24], 1)
			return b
		}},
		{"n1_bitlen0", func(b []byte) []byte {
			binary.LittleEndian.PutUint64(b[8:16], 1)
			binary.LittleEndian.PutUint64(b[16:24], 0)
			return b
		}},
		{"bitlen_too_large", func(b []byte) []byte {
			binary.LittleEndian.PutUint64(b[16:24], fibc.MaxBitlen+1)
			return b
		}},
	}
	for _, tc := range badHeaders {
		raw := append([]byte(nil), validHdr[:]...)
		mutated := tc.mutate(raw)
		if _, err := fibc.DecodeHeader(mutated); !errors.Is(err, fibc.ErrInvalidFormat) {
			t.Fatalf("%s: expected ErrInvalidFormat, got %v", tc.name, err)
		}
	}

	// WriteFrame validation errors.
	if _, err := fibc.WriteFrame(nil, 0, 0, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Fatalf("expected ErrInvalidFormat for nil writer, got %v", err)
	}
	if _, err := fibc.WriteFrame(&bytes.Buffer{}, 10, 6, []uint64{55, 1}); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Fatalf("expected ErrInvalidFormat for limb count mismatch, got %v", err)
	}
	if _, err := fibc.WriteFrame(&bytes.Buffer{}, 10, 6, []uint64{0}); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Fatalf("expected ErrInvalidFormat for denormalized top limb 0, got %v", err)
	}
	if _, err := fibc.WriteFrame(&bytes.Buffer{}, 10, 6, []uint64{1 << 6}); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Fatalf("expected ErrInvalidFormat for bit above bitlen, got %v", err)
	}
	if _, err := fibc.WriteFrame(&bytes.Buffer{}, 0, 1, []uint64{1}); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Fatalf("expected ErrInvalidFormat for invalid header in WriteFrame, got %v", err)
	}

	// Build a valid F(10) frame and corrupt it in several ways.
	var validFrame bytes.Buffer
	if _, err := fibc.WriteFrame(&validFrame, 10, 6, []uint64{55}); err != nil {
		t.Fatalf("WriteFrame F(10): %v", err)
	}
	rawF10 := validFrame.Bytes()

	// Empty stream.
	if _, err := fibc.InspectSingleFrame(bytes.NewReader(nil), nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Fatalf("empty single frame: want ErrInvalidFormat, got %v", err)
	}
	if _, err := fibc.InspectFrameStream(bytes.NewReader(nil), nil, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Fatalf("empty stream: want ErrInvalidFormat, got %v", err)
	}
	// Nil reader.
	if _, err := fibc.InspectSingleFrame(nil, nil); !errors.Is(err, fibc.ErrReadIO) {
		t.Fatalf("nil single reader: want ErrReadIO, got %v", err)
	}
	if _, err := fibc.InspectFrameStream(nil, nil, nil); !errors.Is(err, fibc.ErrReadIO) {
		t.Fatalf("nil stream reader: want ErrReadIO, got %v", err)
	}
	// Invalid modulus (< 2).
	if _, err := fibc.InspectSingleFrame(bytes.NewReader(rawF10), []uint64{0}); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Fatalf("prime 0: want ErrInvalidFormat, got %v", err)
	}
	if _, err := fibc.InspectSingleFrame(bytes.NewReader(rawF10), []uint64{1}); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Fatalf("prime 1: want ErrInvalidFormat, got %v", err)
	}
	// Truncated header (23 bytes).
	if _, err := fibc.InspectSingleFrame(bytes.NewReader(rawF10[:23]), nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Fatalf("truncated header: want ErrInvalidFormat, got %v", err)
	}
	// Truncated payload (31 bytes).
	if _, err := fibc.InspectSingleFrame(bytes.NewReader(rawF10[:31]), nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Fatalf("truncated payload: want ErrInvalidFormat, got %v", err)
	}
	// Trailing byte in single-frame mode.
	withTrailing := append(append([]byte(nil), rawF10...), 0x00)
	if _, err := fibc.InspectSingleFrame(bytes.NewReader(withTrailing), nil); !errors.Is(err, fibc.ErrTrailingBytes) {
		t.Fatalf("trailing byte: want ErrTrailingBytes, got %v", err)
	}
	// Denormalized top limb (0) in raw frame.
	denorm := append([]byte(nil), rawF10...)
	binary.LittleEndian.PutUint64(denorm[24:32], 0)
	if _, err := fibc.InspectSingleFrame(bytes.NewReader(denorm), nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Fatalf("denormalized top limb: want ErrInvalidFormat, got %v", err)
	}
	// Bit set above bitlen in raw frame.
	aboveBit := append([]byte(nil), rawF10...)
	binary.LittleEndian.PutUint64(aboveBit[24:32], 1<<6)
	if _, err := fibc.InspectSingleFrame(bytes.NewReader(aboveBit), nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Fatalf("bit above bitlen: want ErrInvalidFormat, got %v", err)
	}
	// Truncated second frame header in multi-frame stream.
	truncSecond := append(append([]byte(nil), rawF10...), rawF10[:10]...)
	if _, err := fibc.InspectFrameStream(bytes.NewReader(truncSecond), nil, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Fatalf("truncated 2nd header: want ErrInvalidFormat, got %v", err)
	}
}

type errReader struct {
	prefix []byte
	err    error
}

func (r *errReader) Read(p []byte) (int, error) {
	if len(r.prefix) > 0 {
		n := copy(p, r.prefix)
		r.prefix = r.prefix[n:]
		return n, nil
	}
	return 0, r.err
}

type failWriter struct {
	limit int
	err   error
}

func (w *failWriter) Write(p []byte) (int, error) {
	if len(p) <= w.limit {
		w.limit -= len(p)
		return len(p), nil
	}
	n := w.limit
	w.limit = 0
	return n, w.err
}

func TestReadAndWriteIOErrors(t *testing.T) {
	ioErr := errors.New("synthetic disk error")

	var raw bytes.Buffer
	if _, err := fibc.WriteFrame(&raw, 94, 65, []uint64{1293530146158671551, 1}); err != nil {
		t.Fatalf("WriteFrame: %v", err)
	}
	frameBytes := raw.Bytes()

	// Error during header read.
	if _, err := fibc.InspectSingleFrame(&errReader{err: ioErr}, nil); !errors.Is(err, fibc.ErrReadIO) || !errors.Is(err, ioErr) {
		t.Fatalf("header I/O err: got %v", err)
	}
	// Error during payload read.
	if _, err := fibc.InspectSingleFrame(&errReader{prefix: frameBytes[:28], err: ioErr}, nil); !errors.Is(err, fibc.ErrReadIO) || !errors.Is(err, ioErr) {
		t.Fatalf("payload I/O err: got %v", err)
	}
	// Error during trailing-byte probe.
	if _, err := fibc.InspectSingleFrame(&errReader{prefix: frameBytes, err: ioErr}, nil); !errors.Is(err, fibc.ErrReadIO) || !errors.Is(err, ioErr) {
		t.Fatalf("trailing probe I/O err: got %v", err)
	}
	// Error during stream 2nd frame header probe.
	if _, err := fibc.InspectFrameStream(&errReader{prefix: frameBytes, err: ioErr}, nil, nil); !errors.Is(err, fibc.ErrReadIO) || !errors.Is(err, ioErr) {
		t.Fatalf("stream 2nd header I/O err: got %v", err)
	}
	// Error during WriteFrame header write.
	if _, err := fibc.WriteFrame(&failWriter{limit: 10, err: ioErr}, 94, 65, []uint64{1293530146158671551, 1}); !errors.Is(err, ioErr) {
		t.Fatalf("WriteFrame header write err: got %v", err)
	}
	// Error during WriteFrame payload write.
	if _, err := fibc.WriteFrame(&failWriter{limit: 28, err: ioErr}, 94, 65, []uint64{1293530146158671551, 1}); !errors.Is(err, ioErr) {
		t.Fatalf("WriteFrame payload write err: got %v", err)
	}
}

func TestInspectFrameStreamMultiFrameAndModularResidues(t *testing.T) {
	// Build a synthetic 20,000-limb frame (> StreamChunkLimbs = 16,384) to verify
	// O(1) RAM multi-window streaming, LowLimbs[0..7], TopLimbs[L-8..L-1], and modular residues.
	const largeLimbCount = 20000
	largeLimbs := make([]uint64, largeLimbCount)
	var state uint64 = 0x9e3779b97f4a7c15
	for i := range largeLimbs {
		state ^= state << 13
		state ^= state >> 7
		state ^= state << 17
		largeLimbs[i] = state
	}
	// Force top limb to have exact bitlen (64*(L-1) + 47).
	largeLimbs[largeLimbCount-1] = (uint64(1) << 46) | (largeLimbs[largeLimbCount-1] & ((uint64(1) << 46) - 1))
	largeBitlen := uint64(64*(largeLimbCount-1) + 47)

	// Also build an exact 12-limb frame (between 8 and 16 limbs) to exercise overlap window.
	medLimbs := make([]uint64, 12)
	for i := range medLimbs {
		medLimbs[i] = uint64(i+1) * 0x0102030405060708
	}
	medBitlen := uint64(64*11 + bits.Len64(medLimbs[11]))

	var stream bytes.Buffer
	expectedDigests := make([]string, 0, len(goldenVectors)+2)
	for _, gv := range goldenVectors {
		d, err := fibc.WriteFrame(&stream, gv.n, gv.bitlen, gv.limbs)
		if err != nil {
			t.Fatalf("WriteFrame golden F(%d): %v", gv.n, err)
		}
		expectedDigests = append(expectedDigests, d)
	}
	medDigest, err := fibc.WriteFrame(&stream, 1200, medBitlen, medLimbs)
	if err != nil {
		t.Fatalf("WriteFrame med: %v", err)
	}
	expectedDigests = append(expectedDigests, medDigest)

	largeDigest, err := fibc.WriteFrame(&stream, 2000000, largeBitlen, largeLimbs)
	if err != nil {
		t.Fatalf("WriteFrame large: %v", err)
	}
	expectedDigests = append(expectedDigests, largeDigest)

	primes := []uint64{
		(1 << 62) + 37,
		(1 << 63) - 25,
		0xffffffff00000001, // > 2^63 to prove full uint64 modular arithmetic
		0xffffffffffffffc5, // 2^64 - 59
	}

	var summaries []*fibc.FrameSummary
	count, err := fibc.InspectFrameStream(bytes.NewReader(stream.Bytes()), primes, func(s *fibc.FrameSummary) error {
		summaries = append(summaries, s)
		return nil
	})
	if err != nil {
		t.Fatalf("InspectFrameStream error: %v", err)
	}
	if count != len(expectedDigests) || len(summaries) != len(expectedDigests) {
		t.Fatalf("frame count = %d (collected %d), want %d", count, len(summaries), len(expectedDigests))
	}

	for i, s := range summaries {
		if s.FIBCSHA256 != expectedDigests[i] {
			t.Fatalf("frame %d: digest %s != %s", i, s.FIBCSHA256, expectedDigests[i])
		}
	}

	// Verify large frame boundary limbs and modular residues against math/big.
	largeSummary := summaries[len(summaries)-1]
	if !slices.Equal(largeSummary.LowLimbs, largeLimbs[:8]) {
		t.Fatalf("large LowLimbs mismatch")
	}
	if !slices.Equal(largeSummary.TopLimbs, largeLimbs[largeLimbCount-8:]) {
		t.Fatalf("large TopLimbs mismatch")
	}
	wantLargeBoundary := fibc.BoundarySHA256(2000000, largeBitlen, largeLimbCount, largeLimbs[:8], largeLimbs[largeLimbCount-8:])
	if largeSummary.BoundarySHA256 != wantLargeBoundary {
		t.Fatalf("large BoundarySHA256 mismatch")
	}

	largeBig := limbsToBigInt(largeLimbs)
	for i, p := range primes {
		wantMod := new(big.Int).Mod(largeBig, new(big.Int).SetUint64(p)).Uint64()
		if largeSummary.Residues[i] != wantMod {
			t.Fatalf("large residue mod %d = %d, want %d", p, largeSummary.Residues[i], wantMod)
		}
	}

	// Verify callback error propagation stops stream cleanly.
	stopErr := errors.New("stop early")
	gotCount, err := fibc.InspectFrameStream(bytes.NewReader(stream.Bytes()), primes, func(_ *fibc.FrameSummary) error {
		return stopErr
	})
	if !errors.Is(err, stopErr) || gotCount != 1 {
		t.Fatalf("callback stop: count=%d err=%v, want count=1 err=stopErr", gotCount, err)
	}
}

func limbsToBigInt(limbs []uint64) *big.Int {
	if len(limbs) == 0 {
		return new(big.Int)
	}
	be := make([]byte, len(limbs)*8)
	for i, w := range limbs {
		off := (len(limbs) - 1 - i) * 8
		binary.BigEndian.PutUint64(be[off:off+8], w)
	}
	return new(big.Int).SetBytes(be)
}
