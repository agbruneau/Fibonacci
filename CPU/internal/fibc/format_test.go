package fibc

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"math/big"
	"math/bits"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func bigIntToLimbs(v *big.Int) []uint64 {
	if v == nil || v.Sign() <= 0 {
		return nil
	}
	words := v.Bits()
	if bits.UintSize == 64 {
		out := make([]uint64, len(words))
		for i, w := range words {
			out[i] = uint64(w)
		}
		return out
	}
	nLimbs := (len(words) + 1) / 2
	out := make([]uint64, nLimbs)
	for i := range nLimbs {
		lo := uint64(words[2*i]) & 0xffffffff
		var hi uint64
		if 2*i+1 < len(words) {
			hi = uint64(words[2*i+1]) & 0xffffffff
		}
		out[i] = lo | (hi << 32)
	}
	return trimLimbs(out)
}

func limbsToBigTest(limbs []uint64) *big.Int {
	limbs = trimLimbs(limbs)
	if len(limbs) == 0 {
		return new(big.Int)
	}
	if bits.UintSize == 64 {
		words := make([]big.Word, len(limbs))
		for i, w := range limbs {
			words[i] = big.Word(w)
		}
		return new(big.Int).SetBits(words)
	}
	words := make([]big.Word, 0, len(limbs)*2)
	for _, w := range limbs {
		words = append(words, big.Word(w&0xffffffff), big.Word(w>>32))
	}
	for len(words) > 0 && words[len(words)-1] == 0 {
		words = words[:len(words)-1]
	}
	return new(big.Int).SetBits(words)
}

func decodeHexLEToLimbs(hexLE string) ([]uint64, error) {
	if hexLE == "" {
		return nil, nil
	}
	raw, err := hex.DecodeString(hexLE)
	if err != nil {
		return nil, err
	}
	if len(raw)%8 != 0 {
		return nil, errors.New("hex_le byte length not multiple of 8")
	}
	limbs := make([]uint64, len(raw)/8)
	for i := range limbs {
		limbs[i] = binary.LittleEndian.Uint64(raw[i*8 : (i+1)*8])
	}
	return trimLimbs(limbs), nil
}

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
		limbs := bigIntToLimbs(tc.val)
		var buf bytes.Buffer
		if err := WriteLimbs(&buf, tc.n, limbs); err != nil {
			t.Fatalf("WriteLimbs(n=%d): %v", tc.n, err)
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

		gotN, gotLimbs, err := ReadLimbs(bytes.NewReader(buf.Bytes()))
		if err != nil {
			t.Fatalf("ReadLimbs(n=%d): %v", tc.n, err)
		}
		if gotN != tc.n || limbsToBigTest(gotLimbs).Cmp(tc.val) != 0 {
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
		if err := sw.WriteLimbs(uint64(i), bigIntToLimbs(a)); err != nil {
			t.Fatalf("WriteLimbs(%d): %v", i, err)
		}
		a.Add(a, b)
		a, b = b, a
	}
	if err := sw.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	r := bytes.NewReader(buf.Bytes())
	for i := range count {
		gotN, gotLimbs, err := ReadFrame(r)
		if err != nil {
			t.Fatalf("ReadFrame(%d): %v", i, err)
		}
		if gotN != uint64(i) || limbsToBigTest(gotLimbs).Cmp(expected[i]) != 0 {
			t.Fatalf("frame %d mismatch: got n=%d", i, gotN)
		}
	}
	_, _, err := ReadFrame(r)
	if !errors.Is(err, io.EOF) {
		t.Fatalf("expected clean io.EOF after last frame, got %v", err)
	}
}

func TestStreamWriterZeroAllocPerFrame(t *testing.T) {
	sw := NewStreamWriter(io.Discard)
	fibLimbs := []uint64{0x123456789abcdef0, 0xfedcba9876543210, 0x0000000000000005}
	lucasLimbs := []uint64{0x0abcdef012345678, 0x0000000000000011}

	// Warm up bufio buffer before measuring per-frame allocations.
	if err := sw.WriteLimbs(200, fibLimbs); err != nil {
		t.Fatalf("warmup WriteLimbs: %v", err)
	}
	if err := sw.WriteLucasLimbs(200, lucasLimbs); err != nil {
		t.Fatalf("warmup WriteLucasLimbs: %v", err)
	}

	allocs := testing.AllocsPerRun(100, func() {
		if err := sw.WriteLimbs(200, fibLimbs); err != nil {
			t.Fatalf("WriteLimbs: %v", err)
		}
		if err := sw.WriteLucasLimbs(200, lucasLimbs); err != nil {
			t.Fatalf("WriteLucasLimbs: %v", err)
		}
	})
	if allocs != 0 {
		t.Fatalf("StreamWriter allocs/run = %v, want 0", allocs)
	}
	if err := sw.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
}

func TestFIBCAndLUCCWireRejections(t *testing.T) {
	t.Parallel()

	// Defensive trailing zero limbs trimmed for F(0) and non-zero.
	var zeroBuf bytes.Buffer
	if err := WriteLimbs(&zeroBuf, 0, []uint64{0, 0, 0}); err != nil {
		t.Fatalf("WriteLimbs(0, zeros): %v", err)
	}
	if zeroBuf.Len() != HeaderSize {
		t.Fatalf("F(0) len = %d, want %d", zeroBuf.Len(), HeaderSize)
	}
	var trimmedBuf bytes.Buffer
	if err := WriteLimbs(&trimmedBuf, 10, []uint64{55, 0, 0}); err != nil {
		t.Fatalf("WriteLimbs(10, [55,0,0]): %v", err)
	}
	if gotN, gotLimbs, err := ReadLimbs(bytes.NewReader(trimmedBuf.Bytes())); err != nil || gotN != 10 || !slices.Equal(gotLimbs, []uint64{55}) {
		t.Fatalf("ReadLimbs trimmed = (%d, %v, %v)", gotN, gotLimbs, err)
	}

	// ExpectedByteLen & EncodeHeader bounds
	if nBytes, err := ExpectedByteLen(MaxBitlen); err != nil || nBytes != HeaderSize+8*LimbsCount(MaxBitlen) {
		t.Fatalf("ExpectedByteLen(MaxBitlen): got (%d, %v)", nBytes, err)
	}
	if _, err := ExpectedByteLen(MaxBitlen + 1); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("ExpectedByteLen(MaxBitlen+1): got %v", err)
	}
	if _, err := ExpectedByteLen(math.MaxUint64); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("ExpectedByteLen(MaxUint64): got %v", err)
	}
	if _, err := EncodeHeader(1, MaxBitlen+1); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("EncodeHeader(1, MaxBitlen+1): got %v", err)
	}
	if _, err := EncodeHeader(0, 1); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("EncodeHeader(0,1): got %v", err)
	}
	if _, err := EncodeHeader(1, 0); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("EncodeHeader(1,0): got %v", err)
	}
	if LimbsBitLen(nil) != 0 || LimbsBitLen([]uint64{0, 0}) != 0 || LimbsBitLen([]uint64{0x80, 0}) != 8 {
		t.Fatal("LimbsBitLen unexpected results")
	}

	// ValidateHeader checks
	var raw [HeaderSize]byte
	copy(raw[0:4], "XXXX")
	if _, err := ValidateHeader(raw); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("bad magic: got %v", err)
	}
	copy(raw[0:4], Magic)
	binary.LittleEndian.PutUint32(raw[4:8], 2)
	if _, err := ValidateHeader(raw); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("bad version: got %v", err)
	}
	binary.LittleEndian.PutUint32(raw[4:8], Version)
	binary.LittleEndian.PutUint64(raw[8:16], 5)
	binary.LittleEndian.PutUint64(raw[16:24], 0)
	if _, err := ValidateHeader(raw); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("bitlen==0 n!=0: got %v", err)
	}
	binary.LittleEndian.PutUint64(raw[16:24], MaxBitlen)
	if hdr, err := ValidateHeader(raw); err != nil || hdr.Bitlen != MaxBitlen {
		t.Fatalf("MaxBitlen header: got (%+v, %v)", hdr, err)
	}
	binary.LittleEndian.PutUint64(raw[16:24], MaxBitlen+1)
	if _, err := ValidateHeader(raw); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("MaxBitlen+1 header: got %v", err)
	}
	binary.LittleEndian.PutUint64(raw[8:16], 0)
	binary.LittleEndian.PutUint64(raw[16:24], 1)
	if _, err := ValidateHeader(raw); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("n=0 bitlen=1: got %v", err)
	}

	// Empty 0 B & trailing byte (ErrTrailingBytes wraps ErrInvalidFormat)
	if _, _, err := ReadLimbs(bytes.NewReader(nil)); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("empty ReadLimbs: got %v", err)
	}
	var buf bytes.Buffer
	_ = WriteLimbs(&buf, 0, nil)
	buf.WriteByte(0x42)
	if _, _, err := ReadLimbs(bytes.NewReader(buf.Bytes())); !errors.Is(err, ErrTrailingBytes) || !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("trailing byte: got %v, want ErrTrailingBytes & ErrInvalidFormat", err)
	}

	// Truncated header & payload
	if _, _, err := ReadLimbs(bytes.NewReader([]byte("FIB"))); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("truncated header: got %v", err)
	}
	if _, _, err := ReadFrame(bytes.NewReader([]byte("FIB"))); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("truncated ReadFrame header: got %v", err)
	}

	hdr, _ := EncodeHeader(10, 65)
	badPayload := append(hdr[:], make([]byte, 16)...)
	if _, _, err := ReadLimbs(bytes.NewReader(badPayload)); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("leading zero limb: got %v", err)
	}

	badPayload2 := append([]byte(nil), hdr[:]...)
	limbBuf := make([]byte, 16)
	binary.LittleEndian.PutUint64(limbBuf[8:16], 3)
	badPayload2 = append(badPayload2, limbBuf...)
	if _, _, err := ReadLimbs(bytes.NewReader(badPayload2)); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("bitlen mismatch excess high bit: got %v", err)
	}

	hdr66, _ := EncodeHeader(10, 66)
	denormPayload := append([]byte(nil), hdr66[:]...)
	denormLimbs := make([]byte, 16)
	binary.LittleEndian.PutUint64(denormLimbs[8:16], 1)
	denormPayload = append(denormPayload, denormLimbs...)
	if _, _, err := ReadLimbs(bytes.NewReader(denormPayload)); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("denormalized top limb: got %v", err)
	}

	truncPayload := append([]byte(nil), hdr[:]...)
	truncPayload = append(truncPayload, make([]byte, 8)...)
	if _, _, err := ReadLimbs(bytes.NewReader(truncPayload)); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("truncated payload: got %v", err)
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

	huge := new(big.Int).Lsh(big.NewInt(1), 64*5000)
	hugeLimbs := bigIntToLimbs(huge)
	var buf bytes.Buffer
	if err := WriteLimbs(&buf, 500000, hugeLimbs); err != nil {
		t.Fatalf("WriteLimbs huge: %v", err)
	}
	gotN, gotHuge, err := ReadLimbs(bytes.NewReader(buf.Bytes()))
	if err != nil || gotN != 500000 || limbsToBigTest(gotHuge).Cmp(huge) != 0 {
		t.Fatalf("ReadLimbs huge failed: n=%d err=%v", gotN, err)
	}
	if err := WriteLimbs(&errWriter{failAfter: 0}, 1, []uint64{1}); err == nil {
		t.Fatal("expected header write error")
	}
	if err := WriteLimbs(&errWriter{failAfter: HeaderSize}, 500000, hugeLimbs); err == nil {
		t.Fatal("expected payload write error")
	}
	if err := WriteLimbs(&errWriter{failAfter: 100}, 1, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("WriteLimbs(1, nil): got %v, want ErrInvalidFormat", err)
	}
	swErr := NewStreamWriter(&errWriter{failAfter: 0})
	if err := swErr.WriteLimbs(1, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("StreamWriter.WriteLimbs(1, nil): got %v", err)
	}
	swErr2 := NewStreamWriter(&errWriter{failAfter: 0})
	_ = swErr2.WriteLimbs(500000, hugeLimbs)
	_ = swErr2.WriteLimbs(500000, hugeLimbs)
	if err := swErr2.Flush(); err == nil {
		t.Fatal("expected StreamWriter.Flush error")
	}
	if _, _, err := ReadHeader(bytes.NewReader(make([]byte, HeaderSize))); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("ReadHeader invalid magic: got %v", err)
	}
}

func TestMultiBlockRoundTripOver2MiB(t *testing.T) {
	t.Parallel()

	const limbCount = 300_003
	limbs := make([]uint64, limbCount)
	s := uint64(0x517cc1b727220a95)
	for i := range limbCount {
		s ^= s << 13
		s ^= s >> 7
		s ^= s << 17
		limbs[i] = s
	}
	limbs[limbCount-1] |= 1 << 63

	var singleBuf bytes.Buffer
	if err := WriteLimbs(&singleBuf, 30_000_000, limbs); err != nil {
		t.Fatalf("WriteLimbs(>2MiB): %v", err)
	}
	gotN, gotLimbs, err := ReadLimbs(bytes.NewReader(singleBuf.Bytes()))
	if err != nil || gotN != 30_000_000 || !slices.Equal(gotLimbs, limbs) {
		t.Fatalf("ReadLimbs(>2MiB) mismatch: n=%d err=%v", gotN, err)
	}

	var streamBuf bytes.Buffer
	sw := NewStreamWriter(&streamBuf)
	if err := sw.WriteLimbs(30_000_000, limbs); err != nil {
		t.Fatalf("StreamWriter.WriteLimbs(>2MiB): %v", err)
	}
	if err := sw.Flush(); err != nil {
		t.Fatalf("StreamWriter.Flush(>2MiB): %v", err)
	}
	if !bytes.Equal(streamBuf.Bytes(), singleBuf.Bytes()) {
		t.Fatal("StreamWriter and WriteLimbs produced different bytes for >2MiB payload")
	}

	swFail := NewStreamWriter(&errWriter{failAfter: HeaderSize + 1024})
	if err := swFail.WriteLimbs(30_000_000, limbs); err == nil {
		t.Fatal("expected mid-stream write error for >2MiB payload")
	}
}

func TestCanonicalGoldenSHA256Vectors(t *testing.T) {
	t.Parallel()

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
		if err := WriteLimbs(&buf, tc.n, bigIntToLimbs(tc.val)); err != nil {
			t.Fatalf("WriteLimbs(F(%d)): %v", tc.n, err)
		}
		if buf.Len() != tc.wantBytes {
			t.Fatalf("F(%d): byte len = %d, want %d", tc.n, buf.Len(), tc.wantBytes)
		}
		sum := sha256.Sum256(buf.Bytes())
		gotHex := hex.EncodeToString(sum[:])
		if gotHex != tc.wantSHA256 {
			t.Errorf("F(%d): SHA-256 = %s, want %s", tc.n, gotHex, tc.wantSHA256)
		}
		gotN, gotLimbs, err := ReadLimbs(bytes.NewReader(buf.Bytes()))
		if err != nil || gotN != tc.n || limbsToBigTest(gotLimbs).Cmp(tc.val) != 0 {
			t.Fatalf("ReadLimbs(F(%d)) round-trip failed: n=%d err=%v", tc.n, gotN, err)
		}
	}
}

func TestFIBCGolden26AndWireParity(t *testing.T) {
	t.Parallel()

	type goldenEntry struct {
		N          uint64 `json:"n"`
		Bitlen     uint64 `json:"bitlen"`
		FIBCSHA256 string `json:"fibc_sha256"`
		HexLE      string `json:"hex_le"`
	}

	candidates := []string{
		filepath.Join("..", "fib", "testdata", "fibonacci_golden.json"),
		filepath.Join("..", "..", "..", "CPU", "internal", "fibonacci", "testdata", "fibonacci_golden.json"),
	}
	var raw []byte
	var usedPath string
	for _, p := range candidates {
		data, err := os.ReadFile(p)
		if err == nil {
			raw = data
			usedPath = p
			break
		}
	}
	if len(raw) == 0 {
		t.Fatalf("fibonacci_golden.json not found in %v", candidates)
	}

	var entries []goldenEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		t.Fatalf("unmarshal %s: %v", usedPath, err)
	}
	if len(entries) != 26 {
		t.Fatalf("expected 26 golden entries in %s, got %d", usedPath, len(entries))
	}

	for _, e := range entries {
		limbs, err := decodeHexLEToLimbs(e.HexLE)
		if err != nil {
			t.Fatalf("N=%d decode hex_le: %v", e.N, err)
		}
		if gotBL := LimbsBitLen(limbs); gotBL != e.Bitlen {
			t.Fatalf("N=%d LimbsBitLen = %d, want %d", e.N, gotBL, e.Bitlen)
		}

		var frame bytes.Buffer
		fibcSHA, _, err := StreamFrameAndHash(&frame, e.N, limbs, 0)
		if err != nil {
			t.Fatalf("N=%d StreamFrameAndHash: %v", e.N, err)
		}
		if fibcSHA != e.FIBCSHA256 {
			t.Fatalf("N=%d fibc_sha256 = %s, want %s", e.N, fibcSHA, e.FIBCSHA256)
		}

		// Verify wire byte parity: 24-byte LE header + LE 64-bit limbs payload.
		expectedRaw, err := hex.DecodeString(e.HexLE)
		if err != nil {
			t.Fatalf("N=%d hex decode: %v", e.N, err)
		}
		var wantWire bytes.Buffer
		hdr, err := EncodeHeader(e.N, e.Bitlen)
		if err != nil {
			t.Fatalf("N=%d EncodeHeader: %v", e.N, err)
		}
		wantWire.Write(hdr[:])
		wantWire.Write(expectedRaw)
		if !bytes.Equal(frame.Bytes(), wantWire.Bytes()) {
			t.Fatalf("N=%d FIBC wire bytes mismatch", e.N)
		}
	}

	// Verify exact byte-for-byte FIBC & LUCC wire parity for N in {0, 1, 2, 3, 92, 93, 94, 500, 1000}.
	wireIndices := []uint64{0, 1, 2, 3, 92, 93, 94, 500, 1000}
	for _, n := range wireIndices {
		fibVal := fastFibTest(n)
		fibLimbs := bigIntToLimbs(fibVal)
		var fibFrame bytes.Buffer
		if err := WriteLimbs(&fibFrame, n, fibLimbs); err != nil {
			t.Fatalf("WriteLimbs(%d): %v", n, err)
		}
		wantFib := buildExpectedWireFrame(Magic, Version, n, uint64(fibVal.BitLen()), fibLimbs)
		if !bytes.Equal(fibFrame.Bytes(), wantFib) {
			t.Fatalf("N=%d FIBC wire mismatch", n)
		}

		lucasVal := iterLucasBig(n)
		lucasLimbs := bigIntToLimbs(lucasVal)
		var luccFrame bytes.Buffer
		if err := WriteLucasLimbs(&luccFrame, n, lucasLimbs); err != nil {
			t.Fatalf("WriteLucasLimbs(%d): %v", n, err)
		}
		wantLucc := buildExpectedWireFrame(LucasMagic, LucasVersion, n, uint64(lucasVal.BitLen()), lucasLimbs)
		if !bytes.Equal(luccFrame.Bytes(), wantLucc) {
			t.Fatalf("N=%d LUCC wire mismatch", n)
		}
	}
}

func buildExpectedWireFrame(magic string, ver uint32, n, bitlen uint64, limbs []uint64) []byte {
	out := make([]byte, HeaderSize+len(limbs)*8)
	copy(out[0:4], magic)
	binary.LittleEndian.PutUint32(out[4:8], ver)
	binary.LittleEndian.PutUint64(out[8:16], n)
	binary.LittleEndian.PutUint64(out[16:24], bitlen)
	for i, w := range limbs {
		binary.LittleEndian.PutUint64(out[HeaderSize+i*8:HeaderSize+(i+1)*8], w)
	}
	return out
}

func TestNilWriterAndReaderGuards(t *testing.T) {
	t.Parallel()

	if err := WriteLimbs(nil, 1, []uint64{1}); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("WriteLimbs(nil): got %v, want ErrInvalidFormat", err)
	}
	if _, _, err := ReadHeader(nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("ReadHeader(nil): got %v, want ErrInvalidFormat", err)
	}
	if _, _, err := ReadLimbs(nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("ReadLimbs(nil): got %v, want ErrInvalidFormat", err)
	}
	if _, _, err := ReadFrame(nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("ReadFrame(nil): got %v, want ErrInvalidFormat", err)
	}

	var nilSW *StreamWriter
	if err := nilSW.WriteLimbs(1, []uint64{1}); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("nil StreamWriter.WriteLimbs: got %v, want ErrInvalidFormat", err)
	}
	if err := nilSW.Flush(); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("nil StreamWriter.Flush: got %v, want ErrInvalidFormat", err)
	}

	emptySW := NewStreamWriter(nil)
	if err := emptySW.WriteLimbs(1, []uint64{1}); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("NewStreamWriter(nil).WriteLimbs: got %v, want ErrInvalidFormat", err)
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
		limbs := bigIntToLimbs(val)

		var encoded bytes.Buffer
		if err := WriteLimbs(&encoded, tc.n, limbs); err != nil {
			b.Fatal(err)
		}
		raw := encoded.Bytes()

		b.Run("WriteLimbs/"+tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(raw)))
			for i := 0; i < b.N; i++ {
				if err := WriteLimbs(io.Discard, tc.n, limbs); err != nil {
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
				if err := sw.WriteLimbs(tc.n, limbs); err != nil {
					b.Fatal(err)
				}
			}
			if err := sw.Flush(); err != nil {
				b.Fatal(err)
			}
		})

		b.Run("ReadLimbs/"+tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(raw)))
			for i := 0; i < b.N; i++ {
				if _, _, err := ReadLimbs(bytes.NewReader(raw)); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
