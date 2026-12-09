package fibc

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// bigFib computes exact F(n) using big.Int fast doubling for test verification.
func bigFib(n uint64) *big.Int {
	a := big.NewInt(0)
	b := big.NewInt(1)
	if n == 0 {
		return a
	}
	var c, d, t1, t2 big.Int
	for i := 63; i >= 0; i-- {
		if (n>>uint(i))&1 == 0 && a.Sign() == 0 && i > 0 {
			continue
		}
		// c = a * (2*b - a)
		t1.Lsh(b, 1)
		t1.Sub(&t1, a)
		c.Mul(a, &t1)
		// d = a^2 + b^2
		t1.Mul(a, a)
		t2.Mul(b, b)
		d.Add(&t1, &t2)
		if (n>>uint(i))&1 != 0 {
			a.Set(&d)
			b.Add(&c, &d)
		} else {
			a.Set(&c)
			b.Set(&d)
		}
	}
	return a
}

// oneByteReader returns at most 1 byte per Read call to exercise io.ReadFull chunking.
type oneByteReader struct {
	data []byte
	pos  int
}

func (r *oneByteReader) Read(p []byte) (int, error) {
	if r.pos >= len(r.data) {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	p[0] = r.data[r.pos]
	r.pos++
	return 1, nil
}

func TestDefaultPrimes(t *testing.T) {
	const (
		minBound = uint64(1) << 62
		maxBound = uint64(1) << 63
	)
	forbiddenNTT := []uint64{
		0xffffffff00000001,
		0x3fff000000000001,
		998244353,
		2013265921,
		2281701377,
	}

	seen := make(map[uint64]bool, len(DefaultPrimes))
	for i, p := range DefaultPrimes {
		if p < minBound || p >= maxBound {
			t.Fatalf("DefaultPrimes[%d]=0x%x out of range [2^62, 2^63)", i, p)
		}
		if seen[p] {
			t.Fatalf("DefaultPrimes[%d]=0x%x is duplicated", i, p)
		}
		seen[p] = true

		if p%4 != 3 {
			t.Errorf("DefaultPrimes[%d]=0x%x has p%%4=%d (want 3 to avoid NTT-friendly primes)", i, p, p%4)
		}
		if slices.Contains(forbiddenNTT, p) {
			t.Fatalf("DefaultPrimes[%d]=0x%x is a forbidden NTT prime", i, p)
		}

		bp := new(big.Int).SetUint64(p)
		if !bp.ProbablyPrime(40) {
			t.Fatalf("DefaultPrimes[%d]=%d (0x%x) is NOT prime", i, p, p)
		}
	}
}

func TestRoundTripEncodeValidateReadBigInt(t *testing.T) {
	cases := []uint64{0, 1, 2, 10, 93, 94, 1000}
	primes := DefaultPrimes[:]

	for _, n := range cases {
		val := bigFib(n)

		var buf bytes.Buffer
		if err := EncodeFrame(&buf, n, val); err != nil {
			t.Fatalf("EncodeFrame(n=%d): %v", n, err)
		}
		raw := buf.Bytes()
		wantSHA := sha256.Sum256(raw)

		// Validate via normal reader and 1-byte-at-a-time reader.
		for _, mode := range []string{"bytes", "onebyte"} {
			var r io.Reader
			if mode == "bytes" {
				r = bytes.NewReader(raw)
			} else {
				r = &oneByteReader{data: raw}
			}

			sum, err := ValidateFrame(r, primes)
			if err != nil {
				t.Fatalf("ValidateFrame(n=%d, %s): %v", n, mode, err)
			}
			if sum.N != n {
				t.Errorf("n=%d (%s): got N=%d", n, mode, sum.N)
			}
			if sum.Bitlen != uint64(val.BitLen()) {
				t.Errorf("n=%d (%s): got Bitlen=%d, want %d", n, mode, sum.Bitlen, val.BitLen())
			}
			wantLimbs := uint64(0)
			if val.BitLen() > 0 {
				wantLimbs = uint64((val.BitLen()-1)/64 + 1)
			}
			if sum.NumLimbs != wantLimbs {
				t.Errorf("n=%d (%s): got NumLimbs=%d, want %d", n, mode, sum.NumLimbs, wantLimbs)
			}
			if sum.ByteCount != uint64(len(raw)) {
				t.Errorf("n=%d (%s): got ByteCount=%d, want %d", n, mode, sum.ByteCount, len(raw))
			}
			if sum.SHA256 != wantSHA {
				t.Errorf("n=%d (%s): SHA256 mismatch", n, mode)
			}
			if wantLimbs == 0 {
				if sum.Low64 != 0 || sum.TopLimb != 0 || len(sum.TopLimbs) != 0 {
					t.Errorf("n=0 (%s): expected zero limbs, got low=%d top=%d topLimbs=%v",
						mode, sum.Low64, sum.TopLimb, sum.TopLimbs)
				}
			} else {
				if sum.Low64 != val.Uint64() {
					t.Errorf("n=%d (%s): Low64=%d, want %d", n, mode, sum.Low64, val.Uint64())
				}
				wantTopLen := int(min(wantLimbs, uint64(8)))
				if len(sum.TopLimbs) != wantTopLen {
					t.Errorf("n=%d (%s): len(TopLimbs)=%d, want %d", n, mode, len(sum.TopLimbs), wantTopLen)
				}
				if sum.TopLimbs[len(sum.TopLimbs)-1] != sum.TopLimb {
					t.Errorf("n=%d (%s): TopLimbs last != TopLimb", n, mode)
				}
			}
			if err := VerifyResidues(n, primes, sum.Residues); err != nil {
				t.Errorf("VerifyResidues(n=%d, %s): %v", n, mode, err)
			}
		}

		// Round-trip ReadBigInt.
		gotN, gotVal, gotSum, err := ReadBigInt(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("ReadBigInt(n=%d): %v", n, err)
		}
		if gotN != n {
			t.Errorf("ReadBigInt(n=%d): got N=%d", n, gotN)
		}
		if gotVal.Cmp(val) != 0 {
			t.Errorf("ReadBigInt(n=%d): value mismatch", n)
		}
		if gotSum.SHA256 != wantSHA {
			t.Errorf("ReadBigInt(n=%d): SHA256 mismatch", n)
		}
	}
}

func TestMultiChunkStreamingFrame(t *testing.T) {
	// Exercise chunk boundaries: exact 1 chunk (8192 limbs), 1 chunk + 3 limbs (8195),
	// and >2 chunks (17000 limbs) so chunkBase powers and TopLimbs sliding window
	// across chunk boundaries are thoroughly tested.
	limbCounts := []int{8192, 8195, 17000}
	primes := DefaultPrimes[:]

	for _, numLimbs := range limbCounts {
		limbs := make([]uint64, numLimbs)
		for i := range numLimbs {
			// Deterministic non-trivial pattern; top limb non-zero with known bitlen.
			limbs[i] = uint64(i)*0x9e3779b97f4a7c15 ^ 0xa5a5a5a55a5a5a5a
		}
		limbs[numLimbs-1] = (uint64(1) << 53) | 0x123456789abcd // bitlen64 == 54
		bitlen := uint64(numLimbs-1)*64 + 54
		n := uint64(numLimbs)

		// Build canonical frame bytes directly.
		raw := make([]byte, HeaderSize+numLimbs*8)
		copy(raw[0:4], Magic)
		binary.LittleEndian.PutUint32(raw[4:8], Version)
		binary.LittleEndian.PutUint64(raw[8:16], n)
		binary.LittleEndian.PutUint64(raw[16:24], bitlen)
		for i, w := range limbs {
			binary.LittleEndian.PutUint64(raw[HeaderSize+i*8:HeaderSize+(i+1)*8], w)
		}

		sum, err := ValidateFrame(bytes.NewReader(raw), primes)
		if err != nil {
			t.Fatalf("ValidateFrame(numLimbs=%d): %v", numLimbs, err)
		}
		if sum.Low64 != limbs[0] {
			t.Errorf("numLimbs=%d: Low64=0x%x, want 0x%x", numLimbs, sum.Low64, limbs[0])
		}
		if sum.TopLimb != limbs[numLimbs-1] {
			t.Errorf("numLimbs=%d: TopLimb=0x%x, want 0x%x", numLimbs, sum.TopLimb, limbs[numLimbs-1])
		}
		wantTop8 := limbs[numLimbs-8:]
		if !slices.Equal(sum.TopLimbs, wantTop8) {
			t.Errorf("numLimbs=%d: TopLimbs=%x, want %x", numLimbs, sum.TopLimbs, wantTop8)
		}
		wantSHA := sha256.Sum256(raw)
		if sum.SHA256 != wantSHA {
			t.Errorf("numLimbs=%d: SHA256 mismatch", numLimbs)
		}

		// Cross-check all 8 streaming residues against big.Int.Mod via ReadBigInt.
		gotN, gotVal, gotSum, err := ReadBigInt(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("ReadBigInt(numLimbs=%d): %v", numLimbs, err)
		}
		if gotN != n || gotSum.SHA256 != wantSHA || !slices.Equal(gotSum.TopLimbs, wantTop8) {
			t.Fatalf("ReadBigInt(numLimbs=%d) summary mismatch", numLimbs)
		}
		var rem, pBig big.Int
		for j, p := range primes {
			pBig.SetUint64(p)
			rem.Mod(gotVal, &pBig)
			if sum.Residues[j] != rem.Uint64() {
				t.Fatalf("numLimbs=%d prime[%d]=%d: streaming residue=%d, big.Int=%d",
					numLimbs, j, p, sum.Residues[j], rem.Uint64())
			}
		}
	}
}

func TestGoldenFibGPUFrames(t *testing.T) {
	type goldenVec struct {
		file      string
		n         uint64
		bitlen    uint64
		numLimbs  uint64
		byteCount uint64
		sha256Hex string
	}
	vectors := []goldenVec{
		{"fib_0.fibc", 0, 0, 0, 24, "67b6ceb9a5c95142a44d46cb01c1612e663d0c463bbab021d66d2ee0cf24502a"},
		{"fib_1.fibc", 1, 1, 1, 32, "ecf68c7458b1ee81a6dc9e16bf8722e371cc2415349049f34167227be6bf19f9"},
		{"fib_2.fibc", 2, 1, 1, 32, "04430251295ec06997aa8e10ed1c5aea631f0721650b350a96ad9de0069a036e"},
		{"fib_10.fibc", 10, 6, 1, 32, "f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b"},
		{"fib_93.fibc", 93, 64, 1, 32, "09d4cd1a9ef5b7c8e0f422d89e80d9cff8edeb61b338d5a3d3e874b4e318a08c"},
		{"fib_94.fibc", 94, 65, 2, 40, "4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc"},
	}

	contractsDir := filepath.Join("..", "..", "FibGPU", "contracts")
	primes := DefaultPrimes[:]

	for _, v := range vectors {
		path := filepath.Join(contractsDir, v.file)
		f, err := os.Open(path)
		if err != nil {
			t.Fatalf("open %s: %v", path, err)
		}
		sum, err := ValidateFrame(f, primes)
		_ = f.Close()
		if err != nil {
			t.Fatalf("ValidateFrame(%s): %v", v.file, err)
		}

		if sum.N != v.n || sum.Bitlen != v.bitlen || sum.NumLimbs != v.numLimbs || sum.ByteCount != v.byteCount {
			t.Errorf("%s: got (n=%d, bitlen=%d, limbs=%d, bytes=%d), want (%d, %d, %d, %d)",
				v.file, sum.N, sum.Bitlen, sum.NumLimbs, sum.ByteCount,
				v.n, v.bitlen, v.numLimbs, v.byteCount)
		}
		gotHex := hex.EncodeToString(sum.SHA256[:])
		if gotHex != v.sha256Hex {
			t.Errorf("%s: sha256=%s, want %s", v.file, gotHex, v.sha256Hex)
		}
		if err := VerifyResidues(v.n, primes, sum.Residues); err != nil {
			t.Errorf("%s: VerifyResidues: %v", v.file, err)
		}
		minB, maxB := ExpectedBitlenBounds(v.n)
		if sum.Bitlen < minB || sum.Bitlen > maxB {
			t.Errorf("%s: bitlen=%d outside ExpectedBitlenBounds [%d, %d]", v.file, sum.Bitlen, minB, maxB)
		}

		// Verify ReadBigInt and re-encoding produce byte-identical golden file.
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile(%s): %v", path, err)
		}
		gotN, gotVal, _, err := ReadBigInt(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("ReadBigInt(%s): %v", v.file, err)
		}
		wantVal := bigFib(v.n)
		if gotN != v.n || gotVal.Cmp(wantVal) != 0 {
			t.Errorf("%s: ReadBigInt mismatch: got n=%d val=%s, want val=%s", v.file, gotN, gotVal, wantVal)
		}
		var reenc bytes.Buffer
		if err := EncodeFrame(&reenc, v.n, wantVal); err != nil {
			t.Fatalf("EncodeFrame(%s): %v", v.file, err)
		}
		if !bytes.Equal(reenc.Bytes(), raw) {
			t.Errorf("%s: EncodeFrame bytes differ from golden file", v.file)
		}
	}
}

func TestGoldenPolyglotteOracleStream(t *testing.T) {
	path := filepath.Join("..", "..", "FibPolyglotte", "contracts", "oracle.fibc")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", path, err)
	}
	wantStreamSHA := sha256.Sum256(raw)

	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("Open(%s): %v", path, err)
	}
	defer func() { _ = f.Close() }()

	primes := DefaultPrimes[:]
	listSum, err := ValidateStreamList(f, primes)
	if err != nil {
		t.Fatalf("ValidateStreamList(oracle.fibc): %v", err)
	}

	if len(listSum.Frames) != 2001 {
		t.Fatalf("oracle.fibc: got %d frames, want 2001", len(listSum.Frames))
	}
	if listSum.TotalBytes != uint64(len(raw)) {
		t.Fatalf("oracle.fibc: TotalBytes=%d, want %d", listSum.TotalBytes, len(raw))
	}
	if listSum.SHA256 != wantStreamSHA {
		t.Fatalf("oracle.fibc: stream SHA256 mismatch")
	}

	// Verify all 2001 frames against exact big.Int sequence + modular residues + Binet bounds.
	a, b, next := big.NewInt(0), big.NewInt(1), new(big.Int)
	for i, fr := range listSum.Frames {
		n := uint64(i)
		if fr.N != n {
			t.Fatalf("frame %d: got N=%d", i, fr.N)
		}
		if fr.Bitlen != uint64(a.BitLen()) {
			t.Fatalf("frame %d: Bitlen=%d, want %d", i, fr.Bitlen, a.BitLen())
		}
		if n > 0 && fr.Low64 != a.Uint64() {
			t.Fatalf("frame %d: Low64=%d, want %d", i, fr.Low64, a.Uint64())
		}
		if err := VerifyResidues(n, primes, fr.Residues); err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}
		minB, maxB := ExpectedBitlenBounds(n)
		if fr.Bitlen < minB || fr.Bitlen > maxB {
			t.Fatalf("frame %d: bitlen=%d outside [%d, %d]", i, fr.Bitlen, minB, maxB)
		}
		next.Add(a, b)
		a.Set(b)
		b.Set(next)
	}

	f2000 := listSum.Frames[2000]
	if f2000.Bitlen != 1388 || f2000.NumLimbs != 22 || len(f2000.TopLimbs) != 8 {
		t.Errorf("F(2000) summary unexpected: bitlen=%d limbs=%d len(topLimbs)=%d",
			f2000.Bitlen, f2000.NumLimbs, len(f2000.TopLimbs))
	}
}

func makeRawFrame(magic string, ver uint32, n, bitlen uint64, limbs ...uint64) []byte {
	buf := make([]byte, HeaderSize+len(limbs)*8)
	copy(buf[0:4], magic)
	binary.LittleEndian.PutUint32(buf[4:8], ver)
	binary.LittleEndian.PutUint64(buf[8:16], n)
	binary.LittleEndian.PutUint64(buf[16:24], bitlen)
	for i, w := range limbs {
		binary.LittleEndian.PutUint64(buf[HeaderSize+i*8:HeaderSize+(i+1)*8], w)
	}
	return buf
}

func TestValidateFrameNegativeCases(t *testing.T) {
	validF0 := makeRawFrame(Magic, Version, 0, 0)
	validF10 := makeRawFrame(Magic, Version, 10, 6, 55)

	cases := []struct {
		name string
		data []byte
	}{
		{"empty", nil},
		{"truncated_header_1B", validF0[:1]},
		{"truncated_header_23B", validF0[:23]},
		{"bad_magic", makeRawFrame("FIBX", Version, 0, 0)},
		{"lowercase_magic", makeRawFrame("fibc", Version, 0, 0)},
		{"version_0", makeRawFrame(Magic, 0, 0, 0)},
		{"version_2", makeRawFrame(Magic, 2, 0, 0)},
		{"bitlen_zero_n_nonzero", makeRawFrame(Magic, Version, 5, 0)},
		{"n_zero_bitlen_nonzero", makeRawFrame(Magic, Version, 0, 1, 1)},
		{"leading_zero_single_limb", makeRawFrame(Magic, Version, 1, 1, 0)},
		{"leading_zero_top_limb", makeRawFrame(Magic, Version, 94, 65, 1, 0)},
		{"bitlen_too_large_for_top_limb", makeRawFrame(Magic, Version, 10, 7, 55)},  // 55 has 6 bits
		{"bitlen_too_small_for_top_limb", makeRawFrame(Magic, Version, 10, 5, 55)},  // 55 has 6 bits
		{"bitlen_wrong_multi_limb", makeRawFrame(Magic, Version, 94, 66, 0x1, 0x1)}, // actual 65
		{"truncated_payload_missing_all", makeRawFrame(Magic, Version, 10, 6)},      // 0 limb bytes
		{"truncated_payload_missing_1B", validF10[:len(validF10)-1]},                // 31 bytes
		{"truncated_huge_bitlen", makeRawFrame(Magic, Version, 1, math.MaxUint64)},  // must not OOM
		{"trailing_garbage_after_f0", append(slices.Clone(validF0), 0x00)},          // 25 bytes
		{"trailing_garbage_after_f10", append(slices.Clone(validF10), 0xff)},        // 33 bytes
		{"two_concatenated_frames", append(slices.Clone(validF0), validF10...)},     // trailing frame
	}

	primes := DefaultPrimes[:]
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ValidateFrame(bytes.NewReader(tc.data), primes); err == nil {
				t.Errorf("ValidateFrame(%s): expected error, got nil", tc.name)
			}
			if _, _, _, err := ReadBigInt(bytes.NewReader(tc.data)); err == nil {
				t.Errorf("ReadBigInt(%s): expected error, got nil", tc.name)
			}
		})
	}

	// Invalid primes must be rejected by ValidateFrame and ValidateStreamList.
	for _, badP := range []uint64{0, 1} {
		if _, err := ValidateFrame(bytes.NewReader(validF0), []uint64{badP}); err == nil {
			t.Errorf("ValidateFrame with prime=%d: expected error", badP)
		}
		if _, err := ValidateStreamList(bytes.NewReader(validF0), []uint64{badP}); err == nil {
			t.Errorf("ValidateStreamList with prime=%d: expected error", badP)
		}
	}
}

func TestValidateStreamListNegativeCases(t *testing.T) {
	validF0 := makeRawFrame(Magic, Version, 0, 0)
	validF10 := makeRawFrame(Magic, Version, 10, 6, 55)

	cases := []struct {
		name string
		data []byte
	}{
		{"empty_stream", nil},
		{"truncated_first_header", validF0[:10]},
		{"truncated_second_header", append(slices.Clone(validF0), validF10[:12]...)},
		{"truncated_second_payload", append(slices.Clone(validF0), validF10[:len(validF10)-3]...)},
		{"malformed_second_bad_magic", append(slices.Clone(validF0), makeRawFrame("NOPE", 1, 1, 1, 1)...)},
		{"malformed_second_leading_zero", append(slices.Clone(validF0), makeRawFrame(Magic, 1, 1, 1, 0)...)},
		{"trailing_garbage_byte", append(slices.Clone(validF10), 0x42)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ValidateStreamList(bytes.NewReader(tc.data), DefaultPrimes[:]); err == nil {
				t.Errorf("ValidateStreamList(%s): expected error, got nil", tc.name)
			}
		})
	}
}

func TestEncodeFrameNegativeCases(t *testing.T) {
	var buf bytes.Buffer
	if err := EncodeFrame(&buf, 0, nil); err == nil {
		t.Error("EncodeFrame(nil): expected error")
	}
	if err := EncodeFrame(&buf, 1, big.NewInt(-1)); err == nil {
		t.Error("EncodeFrame(negative): expected error")
	}
	if err := EncodeFrame(&buf, 5, big.NewInt(0)); err == nil {
		t.Error("EncodeFrame(n=5, val=0): expected error")
	}
	if err := EncodeFrame(&buf, 0, big.NewInt(1)); err == nil {
		t.Error("EncodeFrame(n=0, val=1): expected error")
	}
}

func TestFastDoublingModVsBigIntAndCassini(t *testing.T) {
	moduli := append([]uint64{1, 2, 3, 5, 1_000_000_007, 998_244_353}, DefaultPrimes[:]...)

	// 1. Exact check vs big.Int for N = 0..2000.
	a, b, next := big.NewInt(0), big.NewInt(1), new(big.Int)
	var remA, remB, mBig big.Int
	for n := uint64(0); n <= 2000; n++ {
		for _, m := range moduli {
			mBig.SetUint64(m)
			remA.Mod(a, &mBig)
			remB.Mod(b, &mBig)
			gotA, gotB := FastDoublingModPairUint64(n, m)
			if gotA != remA.Uint64() || gotB != remB.Uint64() {
				t.Fatalf("FastDoublingModPairUint64(n=%d, mod=%d): got (%d, %d), want (%d, %d)",
					n, m, gotA, gotB, remA.Uint64(), remB.Uint64())
			}
			if got := FastDoublingModUint64(n, m); got != remA.Uint64() {
				t.Fatalf("FastDoublingModUint64(n=%d, mod=%d): got %d, want %d", n, m, got, remA.Uint64())
			}
		}
		next.Add(a, b)
		a.Set(b)
		b.Set(next)
	}

	// 2. Large N cross-checked via Cassini's identity AND addition identity mod p:
	//    Cassini:  F(n+1)*F(n-1) - F(n)^2 ≡ (-1)^n (mod p), where F(n-1) = F(n+1) - F(n)
	//    Addition: F(a+b) ≡ F(a)*F(b+1) + F(a-1)*F(b) (mod p)
	largeNs := []uint64{
		1_000_000,
		10_000_000,
		1_000_000_000,
		10_000_000_000,
		10_000_000_001,
		1_000_000_000_000_000,
		1_000_000_000_000_000_000,
		math.MaxUint64 - 2,
	}
	for _, n := range largeNs {
		for _, p := range DefaultPrimes {
			fn, fn1 := FastDoublingModPairUint64(n, p)
			fnm1 := subMod64(fn1, fn, p)
			lhs := subMod64(mulMod64(fn1, fnm1, p), mulMod64(fn, fn, p), p)
			var want uint64
			if n%2 == 0 {
				want = 1
			} else {
				want = p - 1
			}
			if lhs != want {
				t.Fatalf("Cassini identity failed for n=%d mod %d: got %d, want %d", n, p, lhs, want)
			}

			// Independent addition check: split n = a + b with a = n/3, b = n - a.
			splitA := n / 3
			splitB := n - splitA
			fa, fa1 := FastDoublingModPairUint64(splitA, p)
			fam1 := subMod64(fa1, fa, p)
			fb, fb1 := FastDoublingModPairUint64(splitB, p)
			combined := addMod64(mulMod64(fa, fb1, p), mulMod64(fam1, fb, p), p)
			if combined != fn {
				t.Fatalf("Addition identity failed for n=%d (%d+%d) mod %d: got %d, want %d",
					n, splitA, splitB, p, combined, fn)
			}
		}
	}

	// 3. Verify zero heap allocations for FastDoublingModPairUint64.
	allocs := testing.AllocsPerRun(100, func() {
		_, _ = FastDoublingModPairUint64(10_000_000_000, DefaultPrimes[0])
	})
	if allocs != 0 {
		t.Errorf("FastDoublingModPairUint64 allocated %.1f times per run, want 0", allocs)
	}
}

func TestVerifyResiduesErrors(t *testing.T) {
	primes := DefaultPrimes[:]
	good := make([]uint64, len(primes))
	for i, p := range primes {
		good[i] = FastDoublingModUint64(100, p)
	}
	if err := VerifyResidues(100, primes, good); err != nil {
		t.Fatalf("VerifyResidues(good): %v", err)
	}
	if err := VerifyResidues(100, primes, good[:len(good)-1]); err == nil {
		t.Error("VerifyResidues(length mismatch): expected error")
	}
	if err := VerifyResidues(100, []uint64{1}, []uint64{0}); err == nil {
		t.Error("VerifyResidues(prime=1): expected error")
	}
	bad := slices.Clone(good)
	bad[3] ^= 1
	if err := VerifyResidues(100, primes, bad); err == nil {
		t.Error("VerifyResidues(corrupted residue): expected error")
	}
}

func TestExpectedBitlenBounds(t *testing.T) {
	// Exact for n <= 2.
	for _, tc := range []struct {
		n, want uint64
	}{
		{0, 0},
		{1, 1},
		{2, 1},
	} {
		minB, maxB := ExpectedBitlenBounds(tc.n)
		if minB != tc.want || maxB != tc.want {
			t.Errorf("ExpectedBitlenBounds(%d) = (%d, %d), want (%d, %d)", tc.n, minB, maxB, tc.want, tc.want)
		}
	}

	// Verify exact bitlen falls within tight bounds (width <= 1) for all n = 3..2000.
	a, b, next := big.NewInt(2), big.NewInt(3), new(big.Int) // F(3)=2, F(4)=3
	for n := uint64(3); n <= 2000; n++ {
		actual := uint64(a.BitLen())
		minB, maxB := ExpectedBitlenBounds(n)
		if actual < minB || actual > maxB {
			t.Fatalf("n=%d: actual bitlen=%d outside [%d, %d]", n, actual, minB, maxB)
		}
		if maxB-minB > 1 {
			t.Fatalf("n=%d: bounds [%d, %d] wider than 1 bit", n, minB, maxB)
		}
		next.Add(a, b)
		a.Set(b)
		b.Set(next)
	}

	// Verify known large targets and uint64 max (no overflow).
	largeChecks := []struct {
		n         uint64
		knownBits uint64
	}{
		{1_000_000, 694241},
		{10_000_000, 6942418},
		{100_000_000, 69424191},
		{1_000_000_000, 694241913},
		{10_000_000_000, 6942419136},
	}
	for _, lc := range largeChecks {
		minB, maxB := ExpectedBitlenBounds(lc.n)
		if lc.knownBits < minB || lc.knownBits > maxB || maxB-minB > 1 {
			t.Errorf("n=%d: bounds [%d, %d], knownBits=%d", lc.n, minB, maxB, lc.knownBits)
		}
	}

	minMax, maxMax := ExpectedBitlenBounds(math.MaxUint64)
	if minMax == 0 || minMax > maxMax || maxMax-minMax > 1 {
		t.Errorf("ExpectedBitlenBounds(MaxUint64) = (%d, %d) invalid", minMax, maxMax)
	}
}
