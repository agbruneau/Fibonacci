package fibc

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math/big"
	"slices"
	"testing"
)

func iterLucasBig(n uint64) *big.Int {
	if n == 0 {
		return big.NewInt(2)
	}
	if n == 1 {
		return big.NewInt(1)
	}
	a := big.NewInt(2)
	b := big.NewInt(1)
	c := new(big.Int)
	for i := uint64(2); i <= n; i++ {
		c.Add(a, b)
		a.Set(b)
		b.Set(c)
	}
	return b
}

func TestLucasCanonicalVectorsRoundTrip(t *testing.T) {
	t.Parallel()

	cases := []struct {
		n          uint64
		wantBitlen uint64
		wantLimbs  uint64
		wantBytes  int
	}{
		{0, 2, 1, 32},
		{1, 1, 1, 32},
		{2, 2, 1, 32},
		{10, 7, 1, 32},
		{92, 64, 1, 32},
		{93, 65, 2, 40},
		{500, 348, 6, 72},
		{2000, 1389, 22, 200},
	}

	primes := []uint64{(1 << 63) - 25, (1 << 62) - 57, 1_000_000_007}

	for _, tc := range cases {
		val := iterLucasBig(tc.n)
		var buf bytes.Buffer
		if err := WriteLucasFrame(&buf, tc.n, val); err != nil {
			t.Fatalf("WriteLucasFrame(%d): %v", tc.n, err)
		}
		if buf.Len() != tc.wantBytes {
			t.Fatalf("L(%d) encoded size = %d, want %d", tc.n, buf.Len(), tc.wantBytes)
		}

		hdr, rawHdr, err := ReadLucasHeader(bytes.NewReader(buf.Bytes()))
		if err != nil {
			t.Fatalf("ReadLucasHeader(%d): %v", tc.n, err)
		}
		if hdr.Version != LucasVersion || hdr.N != tc.n || hdr.Bitlen != tc.wantBitlen || hdr.Limbs != tc.wantLimbs {
			t.Fatalf("ReadLucasHeader(%d) = %+v", tc.n, hdr)
		}
		decHdr, err := DecodeLucasHeader(rawHdr)
		if err != nil || decHdr != hdr {
			t.Fatalf("DecodeLucasHeader(%d) = %+v, err=%v", tc.n, decHdr, err)
		}

		gotN, gotVal, err := ReadLucasBigInt(bytes.NewReader(buf.Bytes()))
		if err != nil {
			t.Fatalf("ReadLucasBigInt(%d): %v", tc.n, err)
		}
		if gotN != tc.n || gotVal.Cmp(val) != 0 {
			t.Fatalf("ReadLucasBigInt(%d) = (%d, %s), want %s", tc.n, gotN, gotVal, val)
		}

		summary, err := InspectSingleLucasFrame(bytes.NewReader(buf.Bytes()), primes)
		if err != nil {
			t.Fatalf("InspectSingleLucasFrame(%d): %v", tc.n, err)
		}
		if summary.N != tc.n || summary.Bitlen != tc.wantBitlen || summary.Limbs != tc.wantLimbs {
			t.Fatalf("summary(%d) = %+v", tc.n, summary)
		}
		low, top := ExtractBoundaryLimbsFromWords(val.Bits())
		if !slices.Equal(summary.LowLimbs, low) || !slices.Equal(summary.TopLimbs, top) {
			t.Fatalf("boundary limbs mismatch for L(%d)", tc.n)
		}
		for i, p := range primes {
			wantMod := new(big.Int).Mod(val, new(big.Int).SetUint64(p)).Uint64()
			if summary.Residues[i] != wantMod {
				t.Fatalf("L(%d) mod %d = %d, want %d", tc.n, p, summary.Residues[i], wantMod)
			}
		}

		shaDirect, merkleDirect, err := StreamLucasFrameAndHash(nil, tc.n, val.Bits(), 1<<20)
		if err != nil {
			t.Fatalf("StreamLucasFrameAndHash(%d): %v", tc.n, err)
		}
		if shaDirect != summary.LUCCSHA256 {
			t.Fatalf("LUCCSHA256 mismatch for L(%d): %s vs %s", tc.n, shaDirect, summary.LUCCSHA256)
		}
		if len(merkleDirect) != 64 {
			t.Fatalf("expected 64-hex merkle root, got %q", merkleDirect)
		}

		sci, err := FormatScientific61(summary.Bitlen, summary.TopLimbs, summary.Limbs <= BoundaryLimbWindow, 7)
		if err != nil || sci == "" {
			t.Fatalf("FormatScientific61(L(%d)): sci=%q err=%v", tc.n, sci, err)
		}
	}
}

func TestLucasBoundaryDomainSeparation(t *testing.T) {
	t.Parallel()

	fibHash := BoundarySHA256(10, 7, 1, []uint64{123}, []uint64{123})
	lucasHash := LucasBoundarySHA256(10, 7, 1, []uint64{123}, []uint64{123})
	if fibHash == lucasHash {
		t.Fatal("LucasBoundarySHA256 must be strictly domain-separated from BoundarySHA256")
	}
}

func TestLucasStreamWriterAndConcatenatedStream(t *testing.T) {
	t.Parallel()

	indices := []uint64{0, 1, 2, 10, 92, 93}
	var buf bytes.Buffer
	sw := NewStreamWriter(&buf)
	for _, n := range indices {
		if err := sw.WriteLucasBigInt(n, iterLucasBig(n)); err != nil {
			t.Fatalf("StreamWriter.WriteLucasBigInt(%d): %v", n, err)
		}
	}
	if err := sw.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	r := bytes.NewReader(buf.Bytes())
	for _, n := range indices {
		gotN, gotVal, err := ReadLucasFrame(r)
		if err != nil {
			t.Fatalf("ReadLucasFrame(%d): %v", n, err)
		}
		if gotN != n || gotVal.Cmp(iterLucasBig(n)) != 0 {
			t.Fatalf("ReadLucasFrame(%d) mismatch", n)
		}
	}
	if _, _, err := ReadLucasFrame(r); !errors.Is(err, io.EOF) {
		t.Fatalf("expected clean io.EOF at end of stream, got %v", err)
	}

	var seen []uint64
	count, err := InspectLucasFrameStream(bytes.NewReader(buf.Bytes()), nil, func(s *LucasFrameSummary) error {
		seen = append(seen, s.N)
		return nil
	})
	if err != nil || count != len(indices) || !slices.Equal(seen, indices) {
		t.Fatalf("InspectLucasFrameStream count=%d seen=%v err=%v", count, seen, err)
	}
}

func TestPairMixedStreamAndMerkle(t *testing.T) {
	t.Parallel()

	const n = uint64(94)
	fibVal := new(big.Int)
	a, b := big.NewInt(0), big.NewInt(1)
	for range n {
		a, b = b, new(big.Int).Add(a, b)
	}
	fibVal.Set(a)
	lucasVal := iterLucasBig(n)

	var buf bytes.Buffer
	fibSHA, fibMerkle, luccSHA, lucasMerkle, err := StreamPairFramesAndHash(&buf, n, fibVal.Bits(), lucasVal.Bits(), 1<<20)
	if err != nil {
		t.Fatalf("StreamPairFramesAndHash: %v", err)
	}

	var frames []*MixedFrame
	count, err := InspectMixedFrameStreamWithMerkle(bytes.NewReader(buf.Bytes()), []uint64{(1 << 63) - 25}, 1<<20, func(f *MixedFrame) error {
		frames = append(frames, f)
		return nil
	})
	if err != nil || count != 2 || len(frames) != 2 {
		t.Fatalf("InspectMixedFrameStreamWithMerkle count=%d len=%d err=%v", count, len(frames), err)
	}
	if frames[0].Kind != FrameKindFIBC || frames[0].FIBC == nil || frames[0].LUCC != nil {
		t.Fatalf("frame 0 must be FIBC: %+v", frames[0])
	}
	if frames[1].Kind != FrameKindLUCC || frames[1].LUCC == nil || frames[1].FIBC != nil {
		t.Fatalf("frame 1 must be LUCC: %+v", frames[1])
	}
	if frames[0].FIBC.FIBCSHA256 != fibSHA || frames[0].MerkleRootSHA256 != fibMerkle {
		t.Fatalf("FIBC digest/merkle mismatch")
	}
	if frames[1].LUCC.LUCCSHA256 != luccSHA || frames[1].MerkleRootSHA256 != lucasMerkle {
		t.Fatalf("LUCC digest/merkle mismatch")
	}

	countNoMerkle, err := InspectMixedFrameStream(bytes.NewReader(buf.Bytes()), nil, nil)
	if err != nil || countNoMerkle != 2 {
		t.Fatalf("InspectMixedFrameStream count=%d err=%v", countNoMerkle, err)
	}
}

func TestLucasNegativeWitnesses(t *testing.T) {
	t.Parallel()

	t.Run("BitlenZeroRejected", func(t *testing.T) {
		t.Parallel()
		if _, err := EncodeLucasHeader(0, 0); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("expected ErrInvalidFormat for bitlen=0, got %v", err)
		}
		var raw [HeaderSize]byte
		copy(raw[0:4], LucasMagic)
		binary.LittleEndian.PutUint32(raw[4:8], LucasVersion)
		if _, err := ValidateLucasHeader(raw); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("expected ErrInvalidFormat for raw bitlen=0, got %v", err)
		}
		var buf bytes.Buffer
		if err := WriteLucasBigInt(&buf, 0, big.NewInt(0)); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("expected ErrInvalidFormat for zero Lucas value, got %v", err)
		}
		if err := WriteLucasBigInt(&buf, 0, big.NewInt(-2)); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("expected ErrInvalidFormat for negative Lucas value, got %v", err)
		}
	})

	t.Run("BitlenExceedsMaxRejected", func(t *testing.T) {
		t.Parallel()
		if _, err := EncodeLucasHeader(1, MaxBitlen+1); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("expected ErrInvalidFormat for bitlen > MaxBitlen, got %v", err)
		}
		var raw [HeaderSize]byte
		copy(raw[0:4], LucasMagic)
		binary.LittleEndian.PutUint32(raw[4:8], LucasVersion)
		binary.LittleEndian.PutUint64(raw[8:16], 1)
		binary.LittleEndian.PutUint64(raw[16:24], MaxBitlen+1)
		if _, err := ValidateLucasHeader(raw); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("expected ErrInvalidFormat for raw bitlen > MaxBitlen, got %v", err)
		}
	})

	t.Run("BadVersionAndMagicConfusion", func(t *testing.T) {
		t.Parallel()
		var fibBuf bytes.Buffer
		if err := WriteBigInt(&fibBuf, 10, big.NewInt(55)); err != nil {
			t.Fatalf("WriteBigInt: %v", err)
		}
		if _, _, err := ReadLucasBigInt(bytes.NewReader(fibBuf.Bytes())); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("LUCC reader accepted FIBC frame: %v", err)
		}
		if _, err := InspectSingleLucasFrame(bytes.NewReader(fibBuf.Bytes()), nil); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("InspectSingleLucasFrame accepted FIBC frame: %v", err)
		}

		var luccBuf bytes.Buffer
		if err := WriteLucasBigInt(&luccBuf, 10, big.NewInt(123)); err != nil {
			t.Fatalf("WriteLucasBigInt: %v", err)
		}
		if _, _, err := ReadBigInt(bytes.NewReader(luccBuf.Bytes())); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("FIBC reader accepted LUCC frame: %v", err)
		}
		if _, err := InspectSingleFrame(bytes.NewReader(luccBuf.Bytes()), nil); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("InspectSingleFrame accepted LUCC frame: %v", err)
		}

		badVer := append([]byte(nil), luccBuf.Bytes()...)
		binary.LittleEndian.PutUint32(badVer[4:8], 2)
		if _, err := InspectSingleLucasFrame(bytes.NewReader(badVer), nil); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("expected ErrInvalidFormat for version=2, got %v", err)
		}

		badMagic := append([]byte(nil), luccBuf.Bytes()...)
		copy(badMagic[0:4], "XXXX")
		if _, err := InspectMixedFrameStream(bytes.NewReader(badMagic), nil, nil); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("expected ErrInvalidFormat for unknown magic, got %v", err)
		}
	})

	t.Run("LeadingZeroLimbTruncatedAndTrailing", func(t *testing.T) {
		t.Parallel()
		var luccBuf bytes.Buffer
		if err := WriteLucasBigInt(&luccBuf, 93, iterLucasBig(93)); err != nil {
			t.Fatalf("WriteLucasBigInt: %v", err)
		}
		raw := luccBuf.Bytes()

		// Zero top limb (non-normalized)
		zeroTop := append([]byte(nil), raw...)
		binary.LittleEndian.PutUint64(zeroTop[len(zeroTop)-8:], 0)
		if _, err := InspectSingleLucasFrame(bytes.NewReader(zeroTop), nil); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("expected ErrInvalidFormat for leading zero limb, got %v", err)
		}
		if _, _, err := ReadLucasBigInt(bytes.NewReader(zeroTop)); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("expected ErrInvalidFormat for ReadLucasBigInt leading zero limb, got %v", err)
		}

		// Truncated payload
		if _, err := InspectSingleLucasFrame(bytes.NewReader(raw[:len(raw)-3]), nil); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("expected ErrInvalidFormat for truncated payload, got %v", err)
		}
		// Truncated header in stream
		if _, err := InspectLucasFrameStream(bytes.NewReader(raw[:10]), nil, nil); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("expected ErrInvalidFormat for truncated header, got %v", err)
		}
		if _, err := InspectMixedFrameStream(bytes.NewReader(raw[:10]), nil, nil); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("expected ErrInvalidFormat for mixed truncated header, got %v", err)
		}
		// Empty stream
		if _, err := InspectLucasFrameStream(bytes.NewReader(nil), nil, nil); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("expected ErrInvalidFormat for empty LUCC stream, got %v", err)
		}
		if _, err := InspectMixedFrameStream(bytes.NewReader(nil), nil, nil); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("expected ErrInvalidFormat for empty mixed stream, got %v", err)
		}

		// Trailing bytes
		trailing := append(append([]byte(nil), raw...), 0x00)
		if _, err := InspectSingleLucasFrame(bytes.NewReader(trailing), nil); !errors.Is(err, ErrTrailingBytes) {
			t.Fatalf("expected ErrTrailingBytes, got %v", err)
		}
		if _, _, err := ReadLucasBigInt(bytes.NewReader(trailing)); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("expected ErrInvalidFormat for ReadLucasBigInt trailing bytes, got %v", err)
		}
	})

	t.Run("NilAndInvalidGuards", func(t *testing.T) {
		t.Parallel()
		if _, _, err := ReadLucasHeader(nil); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("expected error for nil ReadLucasHeader, got %v", err)
		}
		if err := WriteLucasBigInt(nil, 1, big.NewInt(1)); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("expected error for nil writer, got %v", err)
		}
		if err := WriteLucasWords(nil, 1, []big.Word{1}); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("expected error for nil writer in WriteLucasWords, got %v", err)
		}
		var swNil *StreamWriter
		if err := swNil.WriteLucasBigInt(1, big.NewInt(1)); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("expected error for nil StreamWriter, got %v", err)
		}
		if err := swNil.WriteLucasWords(1, []big.Word{1}); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("expected error for nil StreamWriter.WriteLucasWords, got %v", err)
		}
		if _, _, err := ReadLucasBigInt(nil); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("expected error for nil ReadLucasBigInt, got %v", err)
		}
		if _, _, err := ReadLucasFrame(nil); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("expected error for nil ReadLucasFrame, got %v", err)
		}
		if _, err := InspectSingleLucasFrame(nil, nil); !errors.Is(err, ErrReadIO) {
			t.Fatalf("expected ErrReadIO for nil InspectSingleLucasFrame, got %v", err)
		}
		if _, err := InspectLucasFrameStream(nil, nil, nil); !errors.Is(err, ErrReadIO) {
			t.Fatalf("expected ErrReadIO for nil InspectLucasFrameStream, got %v", err)
		}
		if _, err := InspectMixedFrameStream(nil, nil, nil); !errors.Is(err, ErrReadIO) {
			t.Fatalf("expected ErrReadIO for nil InspectMixedFrameStream, got %v", err)
		}
		if _, _, err := StreamLucasFrameAndHash(nil, 1, []big.Word{1}, 123); err == nil {
			t.Fatal("expected error for invalid merkle chunk size")
		}
	})
}

type failIO struct {
	err error
}

func (f failIO) Read([]byte) (int, error)  { return 0, f.err }
func (f failIO) Write([]byte) (int, error) { return 0, f.err }

type afterReader struct {
	prefix []byte
	err    error
}

func (a *afterReader) Read(p []byte) (int, error) {
	if len(a.prefix) > 0 {
		n := copy(p, a.prefix)
		a.prefix = a.prefix[n:]
		return n, nil
	}
	return 0, a.err
}

func TestLucasErrorAndIOPaths(t *testing.T) {
	t.Parallel()

	ioBoom := errors.New("boom-io")
	cbBoom := errors.New("boom-cb")

	if _, _, err := ReadLucasHeader(failIO{err: ioBoom}); !errors.Is(err, ErrReadIO) {
		t.Fatalf("ReadLucasHeader io err: %v", err)
	}
	var fibBuf bytes.Buffer
	_ = WriteBigInt(&fibBuf, 10, big.NewInt(55))
	if _, _, err := ReadLucasHeader(bytes.NewReader(fibBuf.Bytes())); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("ReadLucasHeader bad magic: %v", err)
	}

	if err := WriteLucasWords(failIO{err: ioBoom}, 1, []big.Word{1}); !errors.Is(err, ioBoom) {
		t.Fatalf("WriteLucasWords io err: %v", err)
	}
	sw := NewStreamWriter(failIO{err: ioBoom})
	if err := sw.WriteLucasBigInt(1, big.NewInt(0)); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("StreamWriter.WriteLucasBigInt(0): %v", err)
	}
	if err := sw.WriteLucasWords(1, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("StreamWriter.WriteLucasWords(empty): %v", err)
	}

	if _, _, err := ReadLucasBigInt(failIO{err: ioBoom}); !errors.Is(err, ErrReadIO) {
		t.Fatalf("ReadLucasBigInt io err: %v", err)
	}
	if _, _, err := StreamLucasFrameAndHash(failIO{err: ioBoom}, 1, []big.Word{1}, 0); !errors.Is(err, ioBoom) {
		t.Fatalf("StreamLucasFrameAndHash io err: %v", err)
	}
	if _, _, _, _, err := StreamPairFramesAndHash(failIO{err: ioBoom}, 0, nil, []big.Word{2}, 0); !errors.Is(err, ioBoom) {
		t.Fatalf("StreamPairFramesAndHash fib io err: %v", err)
	}
	if _, _, _, _, err := StreamPairFramesAndHash(nil, 0, nil, nil, 0); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("StreamPairFramesAndHash lucas empty err: %v", err)
	}

	var luccBuf bytes.Buffer
	_ = WriteLucasBigInt(&luccBuf, 10, big.NewInt(123))
	luccRaw := luccBuf.Bytes()

	if _, err := InspectSingleLucasFrame(bytes.NewReader(luccRaw), []uint64{1}); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("InspectSingleLucasFrame bad prime: %v", err)
	}
	if _, err := InspectSingleLucasFrame(failIO{err: ioBoom}, nil); !errors.Is(err, ErrReadIO) {
		t.Fatalf("InspectSingleLucasFrame io err: %v", err)
	}
	if _, err := InspectSingleLucasFrame(&afterReader{prefix: luccRaw, err: ioBoom}, nil); !errors.Is(err, ErrReadIO) {
		t.Fatalf("InspectSingleLucasFrame trailing io err: %v", err)
	}

	if _, err := InspectLucasFrameStream(bytes.NewReader(luccRaw), []uint64{1}, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("InspectLucasFrameStream bad prime: %v", err)
	}
	if _, err := InspectLucasFrameStream(failIO{err: ioBoom}, nil, nil); !errors.Is(err, ErrReadIO) {
		t.Fatalf("InspectLucasFrameStream io err: %v", err)
	}
	if _, err := InspectLucasFrameStream(bytes.NewReader(fibBuf.Bytes()), nil, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("InspectLucasFrameStream bad header: %v", err)
	}
	if _, err := InspectLucasFrameStream(bytes.NewReader(luccRaw[:len(luccRaw)-1]), nil, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("InspectLucasFrameStream truncated body: %v", err)
	}
	if _, err := InspectLucasFrameStream(bytes.NewReader(luccRaw), nil, func(*LucasFrameSummary) error { return cbBoom }); !errors.Is(err, cbBoom) {
		t.Fatalf("InspectLucasFrameStream callback err: %v", err)
	}

	if _, err := InspectMixedFrameStreamWithMerkle(bytes.NewReader(luccRaw), []uint64{1}, 0, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("InspectMixedFrameStream bad prime: %v", err)
	}
	if _, err := InspectMixedFrameStreamWithMerkle(failIO{err: ioBoom}, nil, 0, nil); !errors.Is(err, ErrReadIO) {
		t.Fatalf("InspectMixedFrameStream io err: %v", err)
	}
	if _, err := InspectMixedFrameStreamWithMerkle(bytes.NewReader(fibBuf.Bytes()[:len(fibBuf.Bytes())-1]), nil, 0, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("InspectMixedFrameStream truncated FIBC body: %v", err)
	}
	if _, err := InspectMixedFrameStreamWithMerkle(bytes.NewReader(luccRaw[:len(luccRaw)-1]), nil, 0, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("InspectMixedFrameStream truncated LUCC body: %v", err)
	}
	badFibHdr := append([]byte(nil), fibBuf.Bytes()...)
	binary.LittleEndian.PutUint32(badFibHdr[4:8], 9)
	if _, err := InspectMixedFrameStreamWithMerkle(bytes.NewReader(badFibHdr), nil, 0, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("InspectMixedFrameStream bad FIBC hdr: %v", err)
	}
	badLuccHdr := append([]byte(nil), luccRaw...)
	binary.LittleEndian.PutUint32(badLuccHdr[4:8], 9)
	if _, err := InspectMixedFrameStreamWithMerkle(bytes.NewReader(badLuccHdr), nil, 0, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("InspectMixedFrameStream bad LUCC hdr: %v", err)
	}
	if _, err := InspectMixedFrameStreamWithMerkle(bytes.NewReader(luccRaw), nil, 123, nil); err == nil {
		t.Fatal("InspectMixedFrameStream expected error for invalid merkleChunkBytes")
	}
	if _, err := InspectMixedFrameStreamWithMerkle(bytes.NewReader(luccRaw), nil, 0, func(*MixedFrame) error { return cbBoom }); !errors.Is(err, cbBoom) {
		t.Fatalf("InspectMixedFrameStream callback err: %v", err)
	}
}
