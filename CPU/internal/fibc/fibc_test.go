package fibc

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"math/big"
	"testing"
)

func TestRoundTripSingleFrames(t *testing.T) {
	t.Parallel()

	cases := []struct {
		n   uint64
		val *big.Int
	}{
		{0, big.NewInt(0)},
		{1, big.NewInt(1)},
		{2, big.NewInt(1)},
		{10, big.NewInt(55)},
		{93, new(big.Int).SetUint64(12200160415121876738)},
		{1000, new(big.Int).Lsh(big.NewInt(1), 693)},
		{100000, new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 69423), big.NewInt(12345))},
	}

	for _, tc := range cases {
		var buf bytes.Buffer
		if err := WriteBigInt(&buf, tc.n, tc.val); err != nil {
			t.Fatalf("WriteBigInt(n=%d): %v", tc.n, err)
		}

		wantLen, err := ExpectedByteLen(uint64(tc.val.BitLen()))
		if err != nil {
			t.Fatalf("ExpectedByteLen: %v", err)
		}
		if uint64(buf.Len()) != wantLen {
			t.Fatalf("n=%d: byte len = %d, want %d", tc.n, buf.Len(), wantLen)
		}

		hdr, _, err := ReadHeader(bytes.NewReader(buf.Bytes()))
		if err != nil {
			t.Fatalf("ReadHeader(n=%d): %v", tc.n, err)
		}
		if hdr.N != tc.n || hdr.Bitlen != uint64(tc.val.BitLen()) || hdr.Version != Version {
			t.Fatalf("ReadHeader(n=%d) = %+v", tc.n, hdr)
		}

		gotN, gotVal, err := ReadBigInt(bytes.NewReader(buf.Bytes()))
		if err != nil {
			t.Fatalf("ReadBigInt(n=%d): %v", tc.n, err)
		}
		if gotN != tc.n || gotVal.Cmp(tc.val) != 0 {
			t.Fatalf("round-trip mismatch for n=%d", tc.n)
		}
	}
}

func TestStreamWriterConcatenatedFrames(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	sw := NewStreamWriter(&buf)

	a := big.NewInt(0)
	b := big.NewInt(1)
	const count = 300
	expected := make([]*big.Int, count)
	for i := range count {
		expected[i] = new(big.Int).Set(a)
		if i%2 == 0 {
			if err := sw.WriteBigInt(uint64(i), a); err != nil {
				t.Fatalf("WriteBigInt(%d): %v", i, err)
			}
		} else {
			if err := sw.WriteWords(uint64(i), a.Bits()); err != nil {
				t.Fatalf("WriteWords(%d): %v", i, err)
			}
		}
		a.Add(a, b)
		a, b = b, a
	}
	if err := sw.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	r := bytes.NewReader(buf.Bytes())
	for i := range count {
		gotN, gotVal, err := ReadFrame(r)
		if err != nil {
			t.Fatalf("ReadFrame(%d): %v", i, err)
		}
		if gotN != uint64(i) || gotVal.Cmp(expected[i]) != 0 {
			t.Fatalf("frame %d mismatch: got n=%d", i, gotN)
		}
	}
	_, _, err := ReadFrame(r)
	if !errors.Is(err, io.EOF) {
		t.Fatalf("expected clean io.EOF after last frame, got %v", err)
	}
}

func TestHeaderAndValidationErrors(t *testing.T) {
	t.Parallel()

	if nBytes, err := ExpectedByteLen(MaxBitlen); err != nil || nBytes != HeaderSize+8*LimbsCount(MaxBitlen) {
		t.Fatalf("ExpectedByteLen(MaxBitlen): got (%d, %v), want exact byte len", nBytes, err)
	}
	if _, err := ExpectedByteLen(MaxBitlen + 1); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("ExpectedByteLen(MaxBitlen+1): got %v, want ErrInvalidFormat", err)
	}
	if _, err := ExpectedByteLen(math.MaxUint64); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("ExpectedByteLen(MaxUint64): got %v, want ErrInvalidFormat", err)
	}
	if _, err := EncodeHeader(1, MaxBitlen+1); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("EncodeHeader(1, MaxBitlen+1): got %v, want ErrInvalidFormat", err)
	}
	if _, err := EncodeHeader(0, 1); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("EncodeHeader(0,1): got %v, want ErrInvalidFormat", err)
	}
	if _, err := EncodeHeader(1, 0); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("EncodeHeader(1,0): got %v, want ErrInvalidFormat", err)
	}
	if WordsBitLen(nil) != 0 || WordsBitLen([]big.Word{0, 0}) != 0 || WordsBitLen([]big.Word{0x80, 0}) != 8 {
		t.Fatalf("WordsBitLen unexpected results")
	}

	var buf bytes.Buffer
	if err := WriteBigInt(&buf, 1, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("WriteBigInt nil: got %v", err)
	}
	if err := WriteBigInt(&buf, 1, big.NewInt(-1)); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("WriteBigInt neg: got %v", err)
	}
	sw := NewStreamWriter(&buf)
	if err := sw.WriteBigInt(1, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("StreamWriter.WriteBigInt nil: got %v", err)
	}

	// Bad magic
	var raw [HeaderSize]byte
	copy(raw[0:4], "NOPE")
	if _, err := ValidateHeader(raw); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("bad magic: got %v", err)
	}
	// Bad version
	copy(raw[0:4], Magic)
	binary.LittleEndian.PutUint32(raw[4:8], 2)
	if _, err := ValidateHeader(raw); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("bad version: got %v", err)
	}
	// bitlen==0 iff n==0 violated
	binary.LittleEndian.PutUint32(raw[4:8], Version)
	binary.LittleEndian.PutUint64(raw[8:16], 5)
	binary.LittleEndian.PutUint64(raw[16:24], 0)
	if _, err := ValidateHeader(raw); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("invariant violation: got %v", err)
	}
	// Boundary bitlen == MaxBitlen accepted; bitlen > MaxBitlen rejected (ARC-03).
	binary.LittleEndian.PutUint64(raw[16:24], MaxBitlen)
	if hdr, err := ValidateHeader(raw); err != nil || hdr.Bitlen != MaxBitlen {
		t.Fatalf("MaxBitlen header: got (%+v, %v)", hdr, err)
	}
	binary.LittleEndian.PutUint64(raw[16:24], MaxBitlen+1)
	if _, err := ValidateHeader(raw); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("MaxBitlen+1 header: got %v, want ErrInvalidFormat", err)
	}
	binary.LittleEndian.PutUint64(raw[16:24], math.MaxUint64)
	if _, err := ValidateHeader(raw); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("MaxUint64 bitlen header: got %v, want ErrInvalidFormat", err)
	}
	// n == 0 with non-zero bitlen rejected
	binary.LittleEndian.PutUint64(raw[8:16], 0)
	binary.LittleEndian.PutUint64(raw[16:24], 1)
	if _, err := ValidateHeader(raw); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("n=0 bitlen=1 header: got %v, want ErrInvalidFormat", err)
	}
	// Version 0 rejected
	binary.LittleEndian.PutUint32(raw[4:8], 0)
	binary.LittleEndian.PutUint64(raw[8:16], 0)
	binary.LittleEndian.PutUint64(raw[16:24], 0)
	if _, err := ValidateHeader(raw); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("version 0 header: got %v, want ErrInvalidFormat", err)
	}

	// Trailing bytes rejected by ReadBigInt
	buf.Reset()
	_ = WriteBigInt(&buf, 0, big.NewInt(0))
	buf.WriteByte(0x42)
	if _, _, err := ReadBigInt(bytes.NewReader(buf.Bytes())); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("trailing byte: got %v", err)
	}

	// Truncated header
	if _, _, err := ReadBigInt(bytes.NewReader([]byte("FIB"))); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("truncated header: got %v", err)
	}
	if _, _, err := ReadFrame(bytes.NewReader([]byte("FIB"))); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("truncated ReadFrame header: got %v", err)
	}

	// Leading zero top limb
	hdr, err := EncodeHeader(10, 65)
	if err != nil {
		t.Fatalf("EncodeHeader: %v", err)
	}
	badPayload := append(hdr[:], make([]byte, 16)...)
	if _, _, rErr := ReadBigInt(bytes.NewReader(badPayload)); !errors.Is(rErr, ErrInvalidFormat) {
		t.Fatalf("leading zero limb: got %v", rErr)
	}

	// Bitlen mismatch in top limb (excess high bit above header bitlen)
	badPayload2 := append([]byte(nil), hdr[:]...)
	limbBuf := make([]byte, 16)
	binary.LittleEndian.PutUint64(limbBuf[8:16], 3) // payload bitlen is 66 while header claims 65
	badPayload2 = append(badPayload2, limbBuf...)
	if _, _, rErr := ReadBigInt(bytes.NewReader(badPayload2)); !errors.Is(rErr, ErrInvalidFormat) {
		t.Fatalf("bitlen mismatch (excess high bit): got %v", rErr)
	}

	// Denormalized top limb (actual bitlen < header bitlen while top limb != 0)
	hdr66, err := EncodeHeader(10, 66)
	if err != nil {
		t.Fatalf("EncodeHeader(10, 66): %v", err)
	}
	denormPayload := append([]byte(nil), hdr66[:]...)
	denormLimbs := make([]byte, 16)
	binary.LittleEndian.PutUint64(denormLimbs[8:16], 1) // actual bitlen is 65 while header claims 66
	denormPayload = append(denormPayload, denormLimbs...)
	if _, _, rErr := ReadBigInt(bytes.NewReader(denormPayload)); !errors.Is(rErr, ErrInvalidFormat) {
		t.Fatalf("denormalized top limb (actual < header): got %v", rErr)
	}

	// Truncated payload
	truncPayload := append([]byte(nil), hdr[:]...)
	truncPayload = append(truncPayload, make([]byte, 8)...)
	if _, _, rErr := ReadBigInt(bytes.NewReader(truncPayload)); !errors.Is(rErr, ErrInvalidFormat) {
		t.Fatalf("truncated payload: got %v", rErr)
	}
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

type zeroThenEOFReader struct{ calls int }

func (r *zeroThenEOFReader) Read([]byte) (int, error) {
	r.calls++
	if r.calls == 1 {
		return 0, nil
	}
	return 0, io.EOF
}

type alwaysZeroReader struct{}

func (alwaysZeroReader) Read([]byte) (int, error) { return 0, nil }

type errWriter struct{ failAfter int }

func (w *errWriter) Write(p []byte) (int, error) {
	if w.failAfter <= 0 {
		return 0, errors.New("write boom")
	}
	if len(p) <= w.failAfter {
		w.failAfter -= len(p)
		return len(p), nil
	}
	n := w.failAfter
	w.failAfter = 0
	return n, errors.New("write boom")
}

func TestIOErrors(t *testing.T) {
	t.Parallel()

	ioBoom := errors.New("disk failure")
	if _, _, err := ReadHeader(errReader{err: ioBoom}); !errors.Is(err, ErrReadIO) {
		t.Fatalf("ReadHeader IO error: got %v", err)
	}
	if _, _, err := ReadFrame(errReader{err: ioBoom}); !errors.Is(err, ErrReadIO) {
		t.Fatalf("ReadFrame IO error: got %v", err)
	}
	if err := assertEOF(&zeroThenEOFReader{}); err != nil {
		t.Fatalf("zeroThenEOFReader: got %v", err)
	}
	if err := assertEOF(alwaysZeroReader{}); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("alwaysZeroReader: got %v", err)
	}
	if err := assertEOF(errReader{err: ioBoom}); !errors.Is(err, ErrReadIO) {
		t.Fatalf("assertEOF IO error: got %v", err)
	}
	if err := validateTopLimb(0, 0, 0); err != nil {
		t.Fatalf("validateTopLimb(0): %v", err)
	}

	// Write errors and large multi-chunk streaming (> 32 KiB payload)
	huge := new(big.Int).Lsh(big.NewInt(1), 64*5000)
	var buf bytes.Buffer
	if err := WriteBigInt(&buf, 500000, huge); err != nil {
		t.Fatalf("WriteBigInt huge: %v", err)
	}
	gotN, gotHuge, err := ReadBigInt(bytes.NewReader(buf.Bytes()))
	if err != nil || gotN != 500000 || gotHuge.Cmp(huge) != 0 {
		t.Fatalf("ReadBigInt huge failed: n=%d err=%v", gotN, err)
	}
	if err := WriteBigInt(&errWriter{failAfter: 0}, 1, big.NewInt(1)); err == nil {
		t.Fatalf("expected header write error")
	}
	if err := WriteBigInt(&errWriter{failAfter: HeaderSize}, 500000, huge); err == nil {
		t.Fatalf("expected payload write error")
	}
	if err := WriteWords(&errWriter{failAfter: HeaderSize}, 1, []big.Word{1, 0}); err == nil {
		t.Fatalf("expected WriteWords payload error")
	}
	if err := WriteWords(&errWriter{failAfter: 100}, 1, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("WriteWords(1, nil): got %v, want ErrInvalidFormat", err)
	}
	swErr := NewStreamWriter(&errWriter{failAfter: 0})
	if err := swErr.WriteWords(1, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("StreamWriter.WriteWords(1, nil): got %v", err)
	}
	// Trigger bufio flush error on StreamWriter with >64 KiB payload
	swErr2 := NewStreamWriter(&errWriter{failAfter: 0})
	_ = swErr2.WriteWords(500000, huge.Bits())
	_ = swErr2.WriteWords(500000, huge.Bits())
	if err := swErr2.Flush(); err == nil {
		t.Fatalf("expected StreamWriter.Flush error")
	}
	if _, _, err := ReadHeader(bytes.NewReader(make([]byte, HeaderSize))); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("ReadHeader invalid magic: got %v", err)
	}
}

func TestMultiBlockRoundTripOver2MiB(t *testing.T) {
	t.Parallel()

	// 300,003 limbs (~2.4 MiB): exceeds both 256 KiB streamWriteBufSize and
	// 32 KiB StreamWriter batch size, with a non-multiple-of-4 tail to exercise
	// both the 4x unrolled and scalar paths in encodeWordsLE64.
	const limbCount = 300_003
	rawBytes := make([]byte, limbCount*8)
	s := uint64(0x517cc1b727220a95)
	for i := range limbCount {
		s ^= s << 13
		s ^= s >> 7
		s ^= s << 17
		binary.BigEndian.PutUint64(rawBytes[i*8:(i+1)*8], s)
	}
	rawBytes[0] |= 0x80
	bigVal := new(big.Int).SetBytes(rawBytes)

	// 1. WriteBigInt / ReadBigInt round-trip.
	var singleBuf bytes.Buffer
	if err := WriteBigInt(&singleBuf, 30_000_000, bigVal); err != nil {
		t.Fatalf("WriteBigInt(>2MiB): %v", err)
	}
	gotN, gotVal, err := ReadBigInt(bytes.NewReader(singleBuf.Bytes()))
	if err != nil || gotN != 30_000_000 || gotVal.Cmp(bigVal) != 0 {
		t.Fatalf("ReadBigInt(>2MiB) mismatch: n=%d err=%v", gotN, err)
	}

	// 2. StreamWriter multi-batch round-trip.
	var streamBuf bytes.Buffer
	sw := NewStreamWriter(&streamBuf)
	if err := sw.WriteBigInt(30_000_000, bigVal); err != nil {
		t.Fatalf("StreamWriter.WriteBigInt(>2MiB): %v", err)
	}
	if err := sw.Flush(); err != nil {
		t.Fatalf("StreamWriter.Flush(>2MiB): %v", err)
	}
	if !bytes.Equal(streamBuf.Bytes(), singleBuf.Bytes()) {
		t.Fatal("StreamWriter and WriteBigInt produced different bytes for >2MiB payload")
	}

	// 3. Error propagation mid-stream on StreamWriter (> 256 KiB triggers bufio flush).
	swFail := NewStreamWriter(&errWriter{failAfter: HeaderSize + 1024})
	if err := swFail.WriteBigInt(30_000_000, bigVal); err == nil {
		t.Fatal("expected mid-stream write error for >2MiB payload")
	}
}

func TestCanonicalGoldenSHA256Vectors(t *testing.T) {
	t.Parallel()

	// Canonical FIBC v1 SHA-256 contract vectors shared with GPU/contracts/fib_*.fibc.
	f94, ok := new(big.Int).SetString("19740274219868223167", 10)
	if !ok {
		t.Fatal("failed to parse F(94)")
	}
	vectors := []struct {
		n          uint64
		val        *big.Int
		wantBytes  int
		wantSHA256 string
	}{
		{0, big.NewInt(0), 24, "67b6ceb9a5c95142a44d46cb01c1612e663d0c463bbab021d66d2ee0cf24502a"},
		{1, big.NewInt(1), 32, "ecf68c7458b1ee81a6dc9e16bf8722e371cc2415349049f34167227be6bf19f9"},
		{2, big.NewInt(1), 32, "04430251295ec06997aa8e10ed1c5aea631f0721650b350a96ad9de0069a036e"},
		{10, big.NewInt(55), 32, "f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b"},
		{93, new(big.Int).SetUint64(12200160415121876738), 32, "09d4cd1a9ef5b7c8e0f422d89e80d9cff8edeb61b338d5a3d3e874b4e318a08c"},
		{94, f94, 40, "4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc"},
	}

	for _, tc := range vectors {
		var buf bytes.Buffer
		if err := WriteBigInt(&buf, tc.n, tc.val); err != nil {
			t.Fatalf("WriteBigInt(F(%d)): %v", tc.n, err)
		}
		if buf.Len() != tc.wantBytes {
			t.Fatalf("F(%d): byte len = %d, want %d", tc.n, buf.Len(), tc.wantBytes)
		}
		sum := sha256.Sum256(buf.Bytes())
		gotHex := hex.EncodeToString(sum[:])
		if gotHex != tc.wantSHA256 {
			t.Errorf("F(%d): SHA-256 = %s, want %s", tc.n, gotHex, tc.wantSHA256)
		}
		gotN, gotVal, err := ReadBigInt(bytes.NewReader(buf.Bytes()))
		if err != nil || gotN != tc.n || gotVal.Cmp(tc.val) != 0 {
			t.Fatalf("ReadBigInt(F(%d)) round-trip failed: n=%d err=%v", tc.n, gotN, err)
		}
	}
}

func TestNilWriterAndReaderGuards(t *testing.T) {
	t.Parallel()

	if err := WriteBigInt(nil, 1, big.NewInt(1)); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("WriteBigInt(nil): got %v, want ErrInvalidFormat", err)
	}
	if err := WriteWords(nil, 1, []big.Word{1}); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("WriteWords(nil): got %v, want ErrInvalidFormat", err)
	}
	if _, _, err := ReadHeader(nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("ReadHeader(nil): got %v, want ErrInvalidFormat", err)
	}
	if _, _, err := ReadBigInt(nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("ReadBigInt(nil): got %v, want ErrInvalidFormat", err)
	}
	if _, _, err := ReadFrame(nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("ReadFrame(nil): got %v, want ErrInvalidFormat", err)
	}

	var nilSW *StreamWriter
	if err := nilSW.WriteBigInt(1, big.NewInt(1)); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("nil StreamWriter.WriteBigInt: got %v, want ErrInvalidFormat", err)
	}
	if err := nilSW.WriteWords(1, []big.Word{1}); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("nil StreamWriter.WriteWords: got %v, want ErrInvalidFormat", err)
	}
	if err := nilSW.Flush(); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("nil StreamWriter.Flush: got %v, want ErrInvalidFormat", err)
	}

	emptySW := NewStreamWriter(nil)
	if err := emptySW.WriteBigInt(1, big.NewInt(1)); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("NewStreamWriter(nil).WriteBigInt: got %v, want ErrInvalidFormat", err)
	}
	if err := emptySW.Flush(); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("NewStreamWriter(nil).Flush: got %v, want ErrInvalidFormat", err)
	}
}

func BenchmarkFIBC(b *testing.B) {
	sizes := []struct {
		name string
		n    uint64
		bits uint
	}{
		{"Small_F100", 100, 69},
		{"Medium_F1M", 1_000_000, 694_241},
		{"Large_F10M", 10_000_000, 6_942_419},
	}

	for _, tc := range sizes {
		val := new(big.Int).Lsh(big.NewInt(1), tc.bits-1)
		val.SetBit(val, 0, 1)

		var encoded bytes.Buffer
		if err := WriteBigInt(&encoded, tc.n, val); err != nil {
			b.Fatal(err)
		}
		raw := encoded.Bytes()

		b.Run("WriteBigInt/"+tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(raw)))
			for i := 0; i < b.N; i++ {
				if err := WriteBigInt(io.Discard, tc.n, val); err != nil {
					b.Fatal(err)
				}
			}
		})

		b.Run("StreamWriter/"+tc.name, func(b *testing.B) {
			sw := NewStreamWriter(io.Discard)
			b.ReportAllocs()
			b.SetBytes(int64(len(raw)))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := sw.WriteBigInt(tc.n, val); err != nil {
					b.Fatal(err)
				}
			}
			if err := sw.Flush(); err != nil {
				b.Fatal(err)
			}
		})

		b.Run("ReadBigInt/"+tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(raw)))
			for i := 0; i < b.N; i++ {
				if _, _, err := ReadBigInt(bytes.NewReader(raw)); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
