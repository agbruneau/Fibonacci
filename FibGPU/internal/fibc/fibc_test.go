package fibc_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/fibc"
)

type errReader struct {
	err error
}

func (e errReader) Read(_ []byte) (int, error) {
	return 0, e.err
}

type zeroThenEOFReader struct {
	calls int
}

func (z *zeroThenEOFReader) Read(_ []byte) (int, error) {
	z.calls++
	if z.calls == 1 {
		return 0, nil
	}
	return 0, io.EOF
}

func fibBig(n int) *big.Int {
	a := big.NewInt(0)
	b := big.NewInt(1)
	for i := 0; i < n; i++ {
		a.Add(a, b)
		a, b = b, a
	}
	return a
}

func TestGoldenSHA256AndRoundTrip(t *testing.T) {
	t.Parallel()

	// Independent normative SHA-256 digests from PRD 4.1.
	vectors := []struct {
		n       uint64
		bitlen  uint64
		limbs   uint64
		sha256  string
		mod18   string
		exactF  *big.Int
		topLimb uint64
	}{
		{0, 0, 0, "67b6ceb9a5c95142a44d46cb01c1612e663d0c463bbab021d66d2ee0cf24502a", "000000000000000000", big.NewInt(0), 0},
		{1, 1, 1, "ecf68c7458b1ee81a6dc9e16bf8722e371cc2415349049f34167227be6bf19f9", "000000000000000001", big.NewInt(1), 1},
		{2, 1, 1, "04430251295ec06997aa8e10ed1c5aea631f0721650b350a96ad9de0069a036e", "000000000000000001", big.NewInt(1), 1},
		{10, 6, 1, "f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b", "000000000000000055", big.NewInt(55), 55},
		{93, 64, 1, "09d4cd1a9ef5b7c8e0f422d89e80d9cff8edeb61b338d5a3d3e874b4e318a08c", "200160415121876738", fibBig(93), 12200160415121876738},
		{94, 65, 2, "4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc", "740274219868223167", fibBig(94), 1},
	}

	primes := []uint64{5764607523034235009, 9123456789012345697}
	for _, tc := range vectors {
		gotHex, bitlen, limbs, err := fibc.SHA256FromBigInt(tc.n, tc.exactF)
		if err != nil {
			t.Fatalf("SHA256FromBigInt(%d): %v", tc.n, err)
		}
		if gotHex != tc.sha256 || bitlen != tc.bitlen || limbs != tc.limbs {
			t.Fatalf("n=%d got=(%s,%d,%d) want=(%s,%d,%d)", tc.n, gotHex, bitlen, limbs, tc.sha256, tc.bitlen, tc.limbs)
		}

		var buf bytes.Buffer
		if wErr := fibc.WriteBigInt(&buf, tc.n, tc.exactF); wErr != nil {
			t.Fatalf("WriteBigInt(%d): %v", tc.n, wErr)
		}
		if uint64(buf.Len()) != fibc.HeaderSize+8*tc.limbs {
			t.Fatalf("n=%d encoded len=%d, want %d", tc.n, buf.Len(), fibc.HeaderSize+8*tc.limbs)
		}

		sum, isZstd, aErr := fibc.AnalyzeAuto(t.Context(), bytes.NewReader(buf.Bytes()), primes, nil)
		if aErr != nil || isZstd {
			t.Fatalf("AnalyzeAuto(%d): err=%v isZstd=%t", tc.n, aErr, isZstd)
		}
		if sum.SHA256 != tc.sha256 || sum.Mod10e18 != tc.mod18 {
			t.Errorf("n=%d summary=(%s,%s) want=(%s,%s)", tc.n, sum.SHA256, sum.Mod10e18, tc.sha256, tc.mod18)
		}
		for i, p := range primes {
			wantRes := new(big.Int).Mod(tc.exactF, new(big.Int).SetUint64(p)).Uint64()
			if sum.Residues[i] != wantRes {
				t.Errorf("n=%d prime[%d] residue=%d, want %d", tc.n, i, sum.Residues[i], wantRes)
			}
		}

		gotN, gotVal, rErr := fibc.ReadBigIntAuto(t.Context(), bytes.NewReader(buf.Bytes()), nil)
		if rErr != nil || gotN != tc.n || gotVal.Cmp(tc.exactF) != 0 {
			t.Errorf("ReadBigIntAuto(%d) failed: err=%v gotN=%d cmp=%v", tc.n, rErr, gotN, gotVal.Cmp(tc.exactF))
		}
	}
}

func TestOverflowAndUniquenessRejections(t *testing.T) {
	t.Parallel()

	// bitlen in [2^64-63, 2^64-1] must yield 2^58 limbs without wrapping around to 0.
	if l64 := fibc.LimbsCount(math.MaxUint64 - 63); l64 != (uint64(1)<<58)-1 {
		t.Fatalf("LimbsCount(2^64-64) = %d, want 2^58-1", l64)
	}
	for off := uint64(0); off < 63; off++ {
		bl := math.MaxUint64 - off
		l := fibc.LimbsCount(bl)
		if l != (uint64(1) << 58) {
			t.Fatalf("LimbsCount(2^64-1-%d) = %d, want 2^58", off, l)
		}
		if expLen, err := fibc.ExpectedByteLen(bl); err != nil || expLen != fibc.HeaderSize+(uint64(1)<<61) {
			t.Fatalf("ExpectedByteLen(2^64-1-%d) = (%d, %v)", off, expLen, err)
		}

		// A 24-byte header claiming bitlen in [2^64-63, 2^64-1] must fail ErrInvalidFormat (no OOM).
		hdr, err := fibc.EncodeHeader(1, bl)
		if err != nil {
			t.Fatalf("EncodeHeader: %v", err)
		}
		if _, _, aErr := fibc.AnalyzeAuto(t.Context(), bytes.NewReader(hdr[:]), nil, nil); !errors.Is(aErr, fibc.ErrInvalidFormat) {
			t.Fatalf("AnalyzeAuto truncated huge bitlen got %v, want ErrInvalidFormat", aErr)
		}
		if _, _, rErr := fibc.ReadBigInt(bytes.NewReader(hdr[:])); !errors.Is(rErr, fibc.ErrInvalidFormat) {
			t.Fatalf("ReadBigInt truncated huge bitlen got %v, want ErrInvalidFormat", rErr)
		}
	}

	// Bad magic, bad version, bitlen==0 vs n!=0, n==0 vs bitlen!=0.
	badHeaders := make([][24]byte, 0, 4)
	makeHdr := func(magic string, ver uint32, n, bl uint64) [24]byte {
		var h [24]byte
		copy(h[0:4], magic)
		binary.LittleEndian.PutUint32(h[4:8], ver)
		binary.LittleEndian.PutUint64(h[8:16], n)
		binary.LittleEndian.PutUint64(h[16:24], bl)
		return h
	}
	badHeaders = append(badHeaders,
		makeHdr("NOPE", 1, 0, 0),
		makeHdr("FIBC", 2, 0, 0),
		makeHdr("FIBC", 1, 5, 0),
		makeHdr("FIBC", 1, 0, 1),
	)
	for i, h := range badHeaders {
		if _, _, err := fibc.AnalyzeAuto(t.Context(), bytes.NewReader(h[:]), nil, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
			t.Errorf("badHeaders[%d] got %v, want ErrInvalidFormat", i, err)
		}
	}

	// Leading zero limb violation (rule 1).
	hdr1 := makeHdr("FIBC", 1, 94, 65)
	withZeroTop := append(hdr1[:], make([]byte, 16)...)
	withZeroTop[24] = 1 // low limb non-zero, high limb zero
	if _, _, err := fibc.AnalyzeAuto(t.Context(), bytes.NewReader(withZeroTop), nil, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("leading zero limb got %v, want ErrInvalidFormat", err)
	}

	// Bitlen mismatch in top limb (rule 1: top limb has 7 bits instead of 6).
	hdr10 := makeHdr("FIBC", 1, 10, 6)
	badBitlen := make([]byte, 32)
	copy(badBitlen[:24], hdr10[:])
	binary.LittleEndian.PutUint64(badBitlen[24:32], 64)
	if _, _, err := fibc.AnalyzeAuto(t.Context(), bytes.NewReader(badBitlen), nil, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("top limb bitlen mismatch got %v, want ErrInvalidFormat", err)
	}

	// Trailing byte violation (rule 2).
	hdr0 := makeHdr("FIBC", 1, 0, 0)
	withTrailing := append(hdr0[:], 0x00)
	if _, _, err := fibc.AnalyzeAuto(t.Context(), bytes.NewReader(withTrailing), nil, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("trailing byte on n=0 got %v, want ErrInvalidFormat", err)
	}
	if _, _, err := fibc.ReadBigInt(bytes.NewReader(withTrailing)); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("ReadBigInt trailing byte got %v, want ErrInvalidFormat", err)
	}

	// Non-EOF read error maps to ErrReadIO.
	if _, _, err := fibc.AnalyzeAuto(t.Context(), errReader{err: errors.New("disk I/O failed")}, nil, nil); !errors.Is(err, fibc.ErrReadIO) {
		t.Errorf("errReader got %v, want ErrReadIO", err)
	}
	// Reader returning (0, nil) then io.EOF still succeeds on n=0.
	if nGot, vGot, err := fibc.ReadBigInt(io.MultiReader(bytes.NewReader(hdr0[:]), &zeroThenEOFReader{})); err != nil || nGot != 0 || vGot.Sign() != 0 {
		t.Errorf("zeroThenEOFReader got (%d, %v, %v)", nGot, vGot, err)
	}
}

func TestZstdSeamAndFallback(t *testing.T) {
	t.Parallel()

	if !fibc.HasZstdMagic([]byte{0x28, 0xB5, 0x2F, 0xFD, 0x00}) {
		t.Fatal("HasZstdMagic failed on valid RFC 8878 prefix")
	}
	if fibc.HasZstdMagic([]byte{0x46, 0x49, 0x42, 0x43}) {
		t.Fatal("HasZstdMagic matched FIBC header")
	}

	var rawFIBC bytes.Buffer
	if err := fibc.WriteBigInt(&rawFIBC, 10, fibBig(10)); err != nil {
		t.Fatalf("WriteBigInt: %v", err)
	}

	fakeZstdPayload := append([]byte{0x28, 0xB5, 0x2F, 0xFD, 0xAA, 0xBB}, rawFIBC.Bytes()...)

	// Case 1: zstd exits non-zero (corruption/xxHash64 failure) -> MUST return ErrInvalidFormat WITHOUT fallback.
	fallbackCalled := false
	decCorrupt := &fibc.ExternalZstdDecompressor{
		ZstdBin:     filepath.Join(t.TempDir(), "fake-zstd"),
		FibFlintBin: filepath.Join(t.TempDir(), "fake-flint"),
		RunCmd: func(_ context.Context, spec fibc.CmdSpec) (int, error) {
			if strings.Contains(spec.Path, "flint") {
				fallbackCalled = true
			}
			return 1, errors.New("corrupt zstd frame")
		},
	}
	// Create fake-zstd file so resolveExecutable finds it.
	createDummyFile(t, decCorrupt.ZstdBin)
	createDummyFile(t, decCorrupt.FibFlintBin)

	if _, _, err := fibc.AnalyzeAuto(t.Context(), bytes.NewReader(fakeZstdPayload), nil, decCorrupt); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("corrupt zstd got %v, want ErrInvalidFormat", err)
	}
	if fallbackCalled {
		t.Error("fallback to fib_flint must NOT occur when zstd is present and fails with corruption")
	}

	// Case 2: zstd missing (ErrNotFound) -> falls back to fib_flint --decompress-zstd and succeeds.
	missingZstd := filepath.Join(t.TempDir(), "missing-zstd")
	flintPath := filepath.Join(t.TempDir(), "fib_flint")
	createDummyFile(t, flintPath)
	decFallback := &fibc.ExternalZstdDecompressor{
		ZstdBin:     missingZstd,
		FibFlintBin: flintPath,
		RunCmd: func(_ context.Context, spec fibc.CmdSpec) (int, error) {
			if spec.Path != flintPath || len(spec.Args) != 1 || spec.Args[0] != "--decompress-zstd" {
				t.Errorf("unexpected fallback CmdSpec: %+v", spec)
			}
			_, _ = io.Copy(io.Discard, spec.In)
			_, err := spec.Out.Write(rawFIBC.Bytes())
			return 0, err
		},
	}
	sum, isZstd, err := fibc.AnalyzeAuto(t.Context(), bytes.NewReader(fakeZstdPayload), nil, decFallback)
	if err != nil || !isZstd || sum.N != 10 {
		t.Fatalf("fallback AnalyzeAuto got sum=%+v isZstd=%t err=%v", sum, isZstd, err)
	}
	gotN, gotBig, err := fibc.ReadBigIntAuto(t.Context(), bytes.NewReader(fakeZstdPayload), decFallback)
	if err != nil || gotN != 10 || gotBig.Cmp(fibBig(10)) != 0 {
		t.Fatalf("fallback ReadBigIntAuto got (%d, %v, %v)", gotN, gotBig, err)
	}

	// Case 3: Both zstd and fib_flint missing -> ErrZstdUnavailable (exit 4).
	decNone := &fibc.ExternalZstdDecompressor{
		ZstdBin:     missingZstd,
		FibFlintBin: filepath.Join(t.TempDir(), "missing-flint"),
	}
	if _, _, err := fibc.AnalyzeAuto(t.Context(), bytes.NewReader(fakeZstdPayload), nil, decNone); !errors.Is(err, fibc.ErrZstdUnavailable) {
		t.Errorf("missing zstd and fib_flint got %v, want ErrZstdUnavailable", err)
	}
	if _, _, err := fibc.ReadBigIntAuto(t.Context(), bytes.NewReader(fakeZstdPayload), decNone); !errors.Is(err, fibc.ErrZstdUnavailable) {
		t.Errorf("ReadBigIntAuto missing tools got %v, want ErrZstdUnavailable", err)
	}

	// Case 4: Live real zstd test when zstd binary is installed on host.
	if _, lpErr := exec.LookPath("zstd"); lpErr == nil {
		cmd := exec.CommandContext(t.Context(), "zstd", "-c")
		cmd.Stdin = bytes.NewReader(rawFIBC.Bytes())
		compressed, cErr := cmd.Output()
		if cErr != nil {
			t.Fatalf("compress with zstd: %v", cErr)
		}
		liveSum, liveZstd, lErr := fibc.AnalyzeAuto(t.Context(), bytes.NewReader(compressed), nil, nil)
		if lErr != nil || !liveZstd || liveSum.Mod10e18 != "000000000000000055" {
			t.Fatalf("live zstd AnalyzeAuto got sum=%+v isZstd=%t err=%v", liveSum, liveZstd, lErr)
		}
		// Truncated real zstd frame must fail with ErrInvalidFormat (exit 3).
		if _, _, tErr := fibc.AnalyzeAuto(t.Context(), bytes.NewReader(compressed[:len(compressed)-3]), nil, nil); !errors.Is(tErr, fibc.ErrInvalidFormat) {
			t.Errorf("truncated real zstd got %v, want ErrInvalidFormat", tErr)
		}
	}
}

func createDummyFile(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("stub"), 0o755); err != nil {
		t.Fatalf("create dummy file %s: %v", path, err)
	}
}

func TestAdditionalFibcEdgeCases(t *testing.T) {
	t.Parallel()

	// Fallback fib_flint exit 4 -> ErrZstdUnavailable; exit 3 -> ErrInvalidFormat.
	missingZstd := filepath.Join(t.TempDir(), "missing-zstd")
	flintBin := filepath.Join(t.TempDir(), "fib_flint")
	createDummyFile(t, flintBin)
	zstFrame := []byte{0x28, 0xB5, 0x2F, 0xFD, 0x00}

	dec4 := &fibc.ExternalZstdDecompressor{
		ZstdBin:     missingZstd,
		FibFlintBin: flintBin,
		RunCmd:      func(context.Context, fibc.CmdSpec) (int, error) { return 4, errors.New("infra") },
	}
	if _, _, err := fibc.AnalyzeAuto(t.Context(), bytes.NewReader(zstFrame), nil, dec4); !errors.Is(err, fibc.ErrZstdUnavailable) {
		t.Errorf("fib_flint exit 4 got %v, want ErrZstdUnavailable", err)
	}

	dec3 := &fibc.ExternalZstdDecompressor{
		ZstdBin:     missingZstd,
		FibFlintBin: flintBin,
		RunCmd:      func(context.Context, fibc.CmdSpec) (int, error) { return 3, errors.New("bad checksum") },
	}
	if _, _, err := fibc.AnalyzeAuto(t.Context(), bytes.NewReader(zstFrame), nil, dec3); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("fib_flint exit 3 got %v, want ErrInvalidFormat", err)
	}

	// Nil / negative WriteBigInt and SHA256FromBigInt reject cleanly.
	var buf bytes.Buffer
	if err := fibc.WriteBigInt(&buf, 1, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("WriteBigInt(nil) got %v", err)
	}
	if err := fibc.WriteBigInt(&buf, 1, big.NewInt(-1)); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("WriteBigInt(-1) got %v", err)
	}
	if _, _, _, err := fibc.SHA256FromBigInt(1, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("SHA256FromBigInt(nil) got %v", err)
	}

	// Multi-buffer streaming (> 4096 bytes) verifies chunk flush boundaries cleanly.
	bigVal := fibBig(60000)
	var bigBuf bytes.Buffer
	if err := fibc.WriteBigInt(&bigBuf, 60000, bigVal); err != nil {
		t.Fatalf("WriteBigInt(60000): %v", err)
	}
	gotHex, _, _, sErr := fibc.SHA256FromBigInt(60000, bigVal)
	if sErr != nil {
		t.Fatalf("SHA256FromBigInt(60000): %v", sErr)
	}
	sum, _, aErr := fibc.AnalyzeAuto(t.Context(), bytes.NewReader(bigBuf.Bytes()), []uint64{5764607523034235009}, nil)
	if aErr != nil || sum.SHA256 != gotHex {
		t.Fatalf("AnalyzeAuto(60000) got (%s, %v), want %s", sum.SHA256, aErr, gotHex)
	}
}

func buildFakeZstdHelperBinary(t *testing.T, dir string) []byte {
	t.Helper()
	srcDir := filepath.Join(dir, "helper-src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatalf("mkdir helper-src: %v", err)
	}
	src := `package main

import (
	"bytes"
	"io"
	"os"
)

func main() {
	if len(os.Args) != 2 || (os.Args[1] != "-dc" && os.Args[1] != "--decompress-zstd") {
		_, _ = os.Stderr.WriteString("unexpected args\n")
		os.Exit(9)
	}
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		_, _ = os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(2)
	}
	corruptMagic := []byte{0x28, 0xB5, 0x2F, 0xFD, 0xDE, 0xAD}
	if len(data) < 6 || bytes.HasPrefix(data, corruptMagic) {
		_, _ = os.Stderr.WriteString("corrupt zstd frame\n")
		os.Exit(1)
	}
	if _, err := os.Stdout.Write(data[6:]); err != nil {
		os.Exit(2)
	}
}
`
	srcFile := filepath.Join(srcDir, "main.go")
	if err := os.WriteFile(srcFile, []byte(src), 0o600); err != nil {
		t.Fatalf("write helper main.go: %v", err)
	}
	outName := "fake_zstd_helper"
	if runtime.GOOS == "windows" {
		outName += ".exe"
	}
	outPath := filepath.Join(dir, outName)
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", outPath, srcFile)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fake zstd helper: %v\n%s", err, string(out))
	}
	binBytes, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read compiled helper: %v", err)
	}
	return binBytes
}

func TestCustomZstdAndFlintPathsOutsidePATHAndNonExecutable(t *testing.T) {
	var rawFIBC bytes.Buffer
	if err := fibc.WriteBigInt(&rawFIBC, 10, fibBig(10)); err != nil {
		t.Fatalf("WriteBigInt: %v", err)
	}
	fakeZstdPayload := append([]byte{0x28, 0xB5, 0x2F, 0xFD, 0x01, 0x02}, rawFIBC.Bytes()...)
	corruptZstdPayload := []byte{0x28, 0xB5, 0x2F, 0xFD, 0xDE, 0xAD, 0x00}

	binDir := t.TempDir()
	helperBytes := buildFakeZstdHelperBinary(t, binDir)
	exeExt := ""
	if runtime.GOOS == "windows" {
		exeExt = ".exe"
	}

	customZstd := filepath.Join(binDir, "custom-zstd"+exeExt)
	if err := os.WriteFile(customZstd, helperBytes, 0o755); err != nil {
		t.Fatalf("write custom-zstd: %v", err)
	}

	customFlint := filepath.Join(binDir, "my_flint"+exeExt)
	if err := os.WriteFile(customFlint, helperBytes, 0o755); err != nil {
		t.Fatalf("write my_flint: %v", err)
	}

	// Hide system zstd from PATH to prove custom absolute paths execute directly.
	emptyPathDir := filepath.Join(binDir, "empty-path")
	if err := os.MkdirAll(emptyPathDir, 0o755); err != nil {
		t.Fatalf("mkdir empty-path: %v", err)
	}
	t.Setenv("PATH", emptyPathDir)

	decCustomZstd := &fibc.ExternalZstdDecompressor{ZstdBin: customZstd}
	sum, isZstd, err := fibc.AnalyzeAuto(t.Context(), bytes.NewReader(fakeZstdPayload), nil, decCustomZstd)
	if err != nil || !isZstd || sum.N != 10 {
		t.Fatalf("custom ZstdBin outside PATH failed: sum=%+v isZstd=%t err=%v", sum, isZstd, err)
	}
	if _, _, cErr := fibc.AnalyzeAuto(t.Context(), bytes.NewReader(corruptZstdPayload), nil, decCustomZstd); !errors.Is(cErr, fibc.ErrInvalidFormat) {
		t.Fatalf("corrupt custom ZstdBin got %v, want ErrInvalidFormat", cErr)
	}

	// Missing ZstdBin falls back to real custom my_flint subprocess (--decompress-zstd).
	decMissingFallback := &fibc.ExternalZstdDecompressor{
		ZstdBin:     filepath.Join(binDir, "missing-zstd"+exeExt),
		FibFlintBin: customFlint,
	}
	sumFB, isZstdFB, errFB := fibc.AnalyzeAuto(t.Context(), bytes.NewReader(fakeZstdPayload), nil, decMissingFallback)
	if errFB != nil || !isZstdFB || sumFB.N != 10 {
		t.Fatalf("missing ZstdBin fallback to my_flint failed: sum=%+v isZstd=%t err=%v", sumFB, isZstdFB, errFB)
	}

	// On POSIX systems, a non-executable 0644 ZstdBin must also be skipped so fallback succeeds.
	if runtime.GOOS != "windows" {
		nonExecZstd := filepath.Join(binDir, "nonexec-zstd")
		if err := os.WriteFile(nonExecZstd, helperBytes, 0o644); err != nil {
			t.Fatalf("write nonexec-zstd: %v", err)
		}
		decNonExecFallback := &fibc.ExternalZstdDecompressor{
			ZstdBin:     nonExecZstd,
			FibFlintBin: customFlint,
		}
		sum2, isZstd2, err2 := fibc.AnalyzeAuto(t.Context(), bytes.NewReader(fakeZstdPayload), nil, decNonExecFallback)
		if err2 != nil || !isZstd2 || sum2.N != 10 {
			t.Fatalf("0644 ZstdBin fallback to my_flint failed: sum=%+v isZstd=%t err=%v", sum2, isZstd2, err2)
		}
	}

	// Place zstd binary on PATH and exercise NewDefaultZstdDecompressor via AnalyzeAuto(..., nil).
	pathZstdDir := filepath.Join(binDir, "path-zstd")
	if err := os.MkdirAll(pathZstdDir, 0o755); err != nil {
		t.Fatalf("mkdir path-zstd: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pathZstdDir, "zstd"+exeExt), helperBytes, 0o755); err != nil {
		t.Fatalf("write PATH zstd: %v", err)
	}
	t.Setenv("PATH", pathZstdDir)
	sumDef, isZstdDef, errDef := fibc.AnalyzeAuto(t.Context(), bytes.NewReader(fakeZstdPayload), nil, nil)
	if errDef != nil || !isZstdDef || sumDef.N != 10 {
		t.Fatalf("default zstd decompressor via PATH failed: sum=%+v isZstd=%t err=%v", sumDef, isZstdDef, errDef)
	}

	// Direct Decompress call exercises runPreparedCmd with bounded stderr + WaitDelay.
	var directOut bytes.Buffer
	if dErr := decCustomZstd.Decompress(t.Context(), bytes.NewReader(fakeZstdPayload), &directOut); dErr != nil {
		t.Fatalf("direct Decompress failed: %v", dErr)
	}
	if !bytes.Equal(directOut.Bytes(), rawFIBC.Bytes()) {
		t.Fatal("direct Decompress output mismatch")
	}

	// On POSIX, fallback to $HOME/.local/bin/zstd when PATH has no zstd (GO-ANOM-17).
	if runtime.GOOS != "windows" {
		fakeHome := t.TempDir()
		localBin := filepath.Join(fakeHome, ".local", "bin")
		if err := os.MkdirAll(localBin, 0o755); err != nil {
			t.Fatalf("mkdir localBin: %v", err)
		}
		if err := os.WriteFile(filepath.Join(localBin, "zstd"), helperBytes, 0o755); err != nil {
			t.Fatalf("write ~/.local/bin/zstd: %v", err)
		}
		t.Setenv("HOME", fakeHome)
		t.Setenv("PATH", emptyPathDir)
		sumHome, isZstdHome, errHome := fibc.AnalyzeAuto(t.Context(), bytes.NewReader(fakeZstdPayload), nil, nil)
		if errHome != nil || !isZstdHome || sumHome.N != 10 {
			t.Fatalf("HOME/.local/bin/zstd fallback failed: sum=%+v isZstd=%t err=%v", sumHome, isZstdHome, errHome)
		}
	}
}

func TestParallelReducersMollerGranlundAndLargeStream(t *testing.T) {
	t.Parallel()

	// Build a deterministic 40,000-limb (> 32768 chunk boundary, > 8192 parallel threshold) FIBC v1 stream
	// with tricky bit patterns (0, MaxUint64, alternating patterns) to verify Moller-Granlund reduction
	// across shift=0, shift=1, shift=4, small primes, and degenerate moduli 0/1.
	const numLimbs = 40000
	words := make([]big.Word, numLimbs)
	rawLimbs := make([]byte, numLimbs*8)
	var state uint64 = 0x9e3779b97f4a7c15
	for i := 0; i < numLimbs; i++ {
		var v uint64
		switch i {
		case 0:
			v = math.MaxUint64
		case 1:
			v = 0
		case numLimbs - 1:
			v = (uint64(1) << 63) | 0x123456789abcdef
		default:
			state ^= state << 13
			state ^= state >> 7
			state ^= state << 17
			v = state
		}
		binary.LittleEndian.PutUint64(rawLimbs[i*8:(i+1)*8], v)
		words[i] = big.Word(v)
	}
	exactVal := new(big.Int).SetBits(words)
	hdr, err := fibc.EncodeHeader(424242, uint64(exactVal.BitLen()))
	if err != nil {
		t.Fatalf("EncodeHeader: %v", err)
	}
	streamBytes := make([]byte, fibc.HeaderSize+len(rawLimbs))
	copy(streamBytes[:fibc.HeaderSize], hdr[:])
	copy(streamBytes[fibc.HeaderSize:], rawLimbs)

	primes := []uint64{
		0,                   // GO-ANOM-11 guard (no div-by-zero)
		1,                   // GO-ANOM-11 guard
		2,                   // shift=62
		3,                   // shift=62
		1_000_000_007,       // 32-bit prime
		5764607523034235009, // shift=1 challenge prime
		9123456789012345697, // shift=1 challenge prime
		(uint64(1) << 63),   // shift=0 exact 2^63
		math.MaxUint64 - 58, // shift=0 largest 64-bit prime
		math.MaxUint64,      // shift=0 2^64-1 edge case
	}

	sum, err := fibc.Analyze(bytes.NewReader(streamBytes), primes)
	if err != nil {
		t.Fatalf("Analyze(40000 limbs): %v", err)
	}
	wantSHA, _, _, sErr := fibc.SHA256FromBigInt(424242, exactVal)
	if sErr != nil || sum.SHA256 != wantSHA {
		t.Fatalf("SHA256 mismatch: got %s (err=%v), want %s", sum.SHA256, sErr, wantSHA)
	}
	wantMod18 := new(big.Int).Mod(exactVal, new(big.Int).SetUint64(1_000_000_000_000_000_000)).Uint64()
	if gotMod18 := sum.Mod10e18; gotMod18 != pad18(wantMod18) {
		t.Fatalf("Mod10e18 = %s, want %018d", gotMod18, wantMod18)
	}
	for i, p := range primes {
		var want uint64
		if p > 1 {
			want = new(big.Int).Mod(exactVal, new(big.Int).SetUint64(p)).Uint64()
		}
		if sum.Residues[i] != want {
			t.Errorf("prime[%d]=%d residue=%d, want %d", i, p, sum.Residues[i], want)
		}
	}
	if len(sum.TopLimbs) != 8 {
		t.Fatalf("len(TopLimbs) = %d, want 8", len(sum.TopLimbs))
	}
	for i := 0; i < 8; i++ {
		wantLimb := binary.LittleEndian.Uint64(rawLimbs[(numLimbs-8+i)*8 : (numLimbs-7+i)*8])
		if sum.TopLimbs[i] != wantLimb {
			t.Errorf("TopLimbs[%d] = %x, want %x", i, sum.TopLimbs[i], wantLimb)
		}
	}

	// ReadBigInt direct-to-big.Word streaming across > 4096 limbs (GO-PERF-05).
	gotN, gotVal, rErr := fibc.ReadBigInt(bytes.NewReader(streamBytes))
	if rErr != nil || gotN != 424242 || gotVal.Cmp(exactVal) != 0 {
		t.Fatalf("ReadBigInt(40000 limbs) failed: n=%d err=%v eq=%t", gotN, rErr, gotVal != nil && gotVal.Cmp(exactVal) == 0)
	}
}

func pad18(v uint64) string {
	s := new(big.Int).SetUint64(v).String()
	if len(s) < 18 {
		return strings.Repeat("0", 18-len(s)) + s
	}
	return s
}

func TestHeaderCheckEarlyAbortAndErrorPrecedence(t *testing.T) {
	t.Parallel()

	var rawFIBC bytes.Buffer
	if err := fibc.WriteBigInt(&rawFIBC, 10, fibBig(10)); err != nil {
		t.Fatalf("WriteBigInt: %v", err)
	}
	fakeZstdPayload := append([]byte{0x28, 0xB5, 0x2F, 0xFD, 0x01, 0x02}, rawFIBC.Bytes()...)

	// 1. Header check aborts immediately on both raw and zstd streams (GO-ANOM-09).
	sentinel := errors.New("n exceeds parity limit")
	if _, _, err := fibc.AnalyzeAutoWithHeaderCheck(t.Context(), bytes.NewReader(rawFIBC.Bytes()), nil, nil, func(hdr fibc.Header) error {
		if hdr.N == 10 {
			return sentinel
		}
		return nil
	}); !errors.Is(err, sentinel) {
		t.Fatalf("raw onHeader abort got %v, want sentinel", err)
	}

	binDir := t.TempDir()
	helperBytes := buildFakeZstdHelperBinary(t, binDir)
	exeExt := ""
	if runtime.GOOS == "windows" {
		exeExt = ".exe"
	}
	customZstd := filepath.Join(binDir, "zstd-abort"+exeExt)
	if err := os.WriteFile(customZstd, helperBytes, 0o755); err != nil {
		t.Fatalf("write custom zstd: %v", err)
	}
	decReal := &fibc.ExternalZstdDecompressor{ZstdBin: customZstd}

	if _, isZstd, err := fibc.AnalyzeAutoWithHeaderCheck(t.Context(), bytes.NewReader(fakeZstdPayload), nil, decReal, func(hdr fibc.Header) error {
		if hdr.N == 10 {
			return sentinel
		}
		return nil
	}); !isZstd || !errors.Is(err, sentinel) {
		t.Fatalf("real zstd onHeader abort got (isZstd=%t, err=%v), want (true, sentinel)", isZstd, err)
	}

	// 2. Structural FIBC error inside a valid zstd stream preserves exact FIBC error (GO-ANOM-10).
	badMagicInsideZstd := append([]byte{0x28, 0xB5, 0x2F, 0xFD, 0x01, 0x02}, []byte("NOPE01234567890123456789")...)
	if _, isZstd, err := fibc.AnalyzeAuto(t.Context(), bytes.NewReader(badMagicInsideZstd), nil, decReal); !isZstd || !errors.Is(err, fibc.ErrInvalidFormat) || !strings.Contains(err.Error(), "bad magic") {
		t.Fatalf("bad magic inside zstd got (isZstd=%t, err=%v), want bad magic ErrInvalidFormat", isZstd, err)
	}

	// 3. Same early abort via custom RunCmd (io.Pipe path) must cancel decCtx and return sentinel.
	decPipe := &fibc.ExternalZstdDecompressor{
		ZstdBin: customZstd,
		RunCmd: func(ctx context.Context, spec fibc.CmdSpec) (int, error) {
			if _, wErr := spec.Out.Write(rawFIBC.Bytes()); wErr != nil {
				return 1, wErr
			}
			<-ctx.Done()
			return 1, ctx.Err()
		},
	}
	if _, isZstd, err := fibc.AnalyzeAutoWithHeaderCheck(t.Context(), bytes.NewReader(fakeZstdPayload), nil, decPipe, func(fibc.Header) error {
		return sentinel
	}); !isZstd || !errors.Is(err, sentinel) {
		t.Fatalf("pipe onHeader abort got (isZstd=%t, err=%v), want (true, sentinel)", isZstd, err)
	}

	// 4. Pre-canceled context returns context.Canceled immediately.
	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := fibc.AnalyzeWithHeaderCheck(canceledCtx, bytes.NewReader(rawFIBC.Bytes()), nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled AnalyzeWithHeaderCheck got %v, want context.Canceled", err)
	}
}
