package fibc_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"testing"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/fibc"
)

func compressZstdForTest(t *testing.T, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw, err := fibc.NewZstdWriter(t.Context(), &buf)
	if err != nil {
		t.Fatalf("NewZstdWriter err=%v", err)
	}
	if _, wErr := zw.Write(raw); wErr != nil {
		_ = zw.Close()
		t.Fatalf("zw.Write err=%v", wErr)
	}
	if cErr := zw.Close(); cErr != nil {
		t.Fatalf("zw.Close err=%v", cErr)
	}
	return buf.Bytes()
}

func makePseudoRandomFrame(t *testing.T, n uint64, numLimbs int) []byte {
	t.Helper()
	bitlen := uint64(numLimbs) * 64
	hdr, err := fibc.EncodeHeader(n, bitlen)
	if err != nil {
		t.Fatalf("EncodeHeader err=%v", err)
	}
	out := make([]byte, fibc.HeaderSize+numLimbs*8)
	copy(out[:fibc.HeaderSize], hdr[:])
	// Deterministic LCG bytes so zstd output stays large and incompressible.
	state := uint64(0x9e3779b97f4a7c15)
	for i := range numLimbs {
		state = state*6364136223846793005 + 1442695040888963407
		v := state
		if i == numLimbs-1 {
			v |= 1 << 63
		}
		binary.LittleEndian.PutUint64(out[fibc.HeaderSize+i*8:], v)
	}
	return out
}

func TestZstdRoundtripAndAutoDetection(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	f0 := mustEncodeFIBC(t, 0, big.NewInt(0))
	f94 := mustEncodeFIBC(t, 94, bigFibValue(94))

	// HasZstdMagic edge cases.
	if fibc.HasZstdMagic(nil) || fibc.HasZstdMagic([]byte{0x28, 0xB5, 0x2F}) || fibc.HasZstdMagic([]byte("FIBC")) {
		t.Error("HasZstdMagic returned true on non-zstd prefix")
	}
	if !fibc.HasZstdMagic(fibc.ZstdMagic[:]) || !fibc.HasZstdMagic(append(fibc.ZstdMagic[:], 0x00)) {
		t.Error("HasZstdMagic returned false on valid RFC 8878 magic")
	}

	// File roundtrip + OpenZstdReader full read + AnalyzeAutoWithHeaderCheck.
	outPath := filepath.Join(t.TempDir(), "fib94.fibc.zst")
	fOut, err := os.Create(outPath)
	if err != nil {
		t.Fatalf("create %s: %v", outPath, err)
	}
	zw, err := fibc.NewZstdWriter(ctx, fOut)
	if err != nil {
		_ = fOut.Close()
		t.Fatalf("NewZstdWriter err=%v", err)
	}
	if _, wErr := zw.Write(f94); wErr != nil {
		t.Fatalf("zw.Write err=%v", wErr)
	}
	if cErr := zw.Close(); cErr != nil {
		t.Fatalf("zw.Close err=%v", cErr)
	}
	if cErr := fOut.Close(); cErr != nil {
		t.Fatalf("fOut.Close err=%v", cErr)
	}

	rawZst, rErr := os.ReadFile(outPath)
	if rErr != nil {
		t.Fatalf("ReadFile zst: %v", rErr)
	}
	if !fibc.HasZstdMagic(rawZst) {
		t.Fatalf("compressed file lacks zstd magic: %x", rawZst[:min(4, len(rawZst))])
	}

	zr, oErr := fibc.OpenZstdReader(ctx, bytes.NewReader(rawZst))
	if oErr != nil {
		t.Fatalf("OpenZstdReader err=%v", oErr)
	}
	decoded, dErr := io.ReadAll(zr)
	if dErr != nil {
		_ = zr.Close()
		t.Fatalf("io.ReadAll(zr) err=%v", dErr)
	}
	if cErr := zr.Close(); cErr != nil {
		t.Fatalf("zr.Close after EOF err=%v", cErr)
	}
	if !bytes.Equal(decoded, f94) {
		t.Fatalf("decoded zstd bytes differ from original F(94) (got %d B, want %d B)", len(decoded), len(f94))
	}

	sum, isZst, aErr := fibc.AnalyzeAutoWithHeaderCheck(ctx, bytes.NewReader(rawZst), []uint64{1_000_000_007}, nil)
	if aErr != nil || !isZst || sum.N != 94 || sum.Bitlen != 65 || sum.Residues[0] != bigIntModUint64(bigFibValue(94), 1_000_000_007) {
		t.Fatalf("AnalyzeAutoWithHeaderCheck zst got (%+v, isZst=%v, err=%v)", sum, isZst, aErr)
	}

	// onHeader abort on compressed stream returns callback error directly.
	abortErr := errors.New("abort zst header")
	if _, wasZst, abErr := fibc.AnalyzeAutoWithHeaderCheck(ctx, bytes.NewReader(rawZst), nil, func(fibc.Header) error {
		return abortErr
	}); !wasZst || !errors.Is(abErr, abortErr) {
		t.Errorf("zst onHeader abort got (wasZst=%v, err=%v), want (true, %v)", wasZst, abErr, abortErr)
	}

	// Multi-frame zstd & uncompressed through ValidateFIBCStreamAuto.
	multiRaw := append(append([]byte(nil), f0...), f94...)
	multiZst := compressZstdForTest(t, multiRaw)
	framesZst, wasZst, sErr := fibc.ValidateFIBCStreamAuto(ctx, bytes.NewReader(multiZst), []uint64{1_000_000_007, 2_305_843_009_213_693_951}, nil)
	if sErr != nil || !wasZst || len(framesZst) != 2 {
		t.Fatalf("ValidateFIBCStreamAuto zst got (len=%d, wasZst=%v, err=%v)", len(framesZst), wasZst, sErr)
	}
	framesPlain, plainZst, pErr := fibc.ValidateFIBCStreamAuto(ctx, bytes.NewReader(multiRaw), nil, nil)
	if pErr != nil || plainZst || len(framesPlain) != 2 {
		t.Fatalf("ValidateFIBCStreamAuto plain got (len=%d, wasZst=%v, err=%v)", len(framesPlain), plainZst, pErr)
	}
	if _, _, eErr := fibc.AnalyzeAutoWithHeaderCheck(ctx, bytes.NewReader(nil), nil, nil); !errors.Is(eErr, fibc.ErrInvalidFormat) {
		t.Errorf("AnalyzeAutoWithHeaderCheck empty got %v, want ErrInvalidFormat", eErr)
	}
}

func TestZstdWriterDstErrorPriority(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	customIOErr := errors.New("destination disk full")
	largePayload := makePseudoRandomFrame(t, 424242, 32768) // 256 KiB incompressible

	for _, tc := range []struct {
		name    string
		wantErr error
		payload []byte
	}{
		{"EPIPE_small", syscall.EPIPE, mustEncodeFIBC(t, 94, bigFibValue(94))},
		{"EPIPE_large", syscall.EPIPE, largePayload},
		{"customIO_small", customIOErr, mustEncodeFIBC(t, 94, bigFibValue(94))},
		{"customIO_large", customIOErr, largePayload},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			zw, err := fibc.NewZstdWriter(ctx, &errTestWriter{err: tc.wantErr})
			if err != nil {
				t.Fatalf("NewZstdWriter err=%v", err)
			}
			_, _ = zw.Write(tc.payload)
			closeErr := zw.Close()
			if !errors.Is(closeErr, tc.wantErr) {
				t.Fatalf("Close() err=%v, want errors.Is(_, %v)", closeErr, tc.wantErr)
			}
			if errors.Is(closeErr, fibc.ErrInvalidFormat) {
				t.Errorf("Close() must NOT classify dst I/O error as ErrInvalidFormat: %v", closeErr)
			}
		})
	}

	// Parent context cancellation takes top priority in Close().
	cCtx, cCancel := context.WithCancel(ctx)
	zw, err := fibc.NewZstdWriter(cCtx, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("NewZstdWriter err=%v", err)
	}
	_, _ = zw.Write(mustEncodeFIBC(t, 94, bigFibValue(94)))
	cCancel()
	if closeErr := zw.Close(); !errors.Is(closeErr, context.Canceled) {
		t.Errorf("Close() with canceled parent ctx got %v, want context.Canceled", closeErr)
	}
}

func TestZstdReaderEarlyCloseAndCorruptStreams(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	largeFrame := makePseudoRandomFrame(t, 50000, 50000) // ~400 KiB incompressible (> 256 KiB read buffer)
	largeZst := compressZstdForTest(t, largeFrame)

	// 1. Early Close() on valid stream before EOF returns nil (not ErrInvalidFormat).
	zr, err := fibc.OpenZstdReader(ctx, bytes.NewReader(largeZst))
	if err != nil {
		t.Fatalf("OpenZstdReader err=%v", err)
	}
	var one [1]byte
	if n, rErr := zr.Read(one[:]); rErr != nil || n != 1 {
		_ = zr.Close()
		t.Fatalf("first Read got (%d, %v)", n, rErr)
	}
	if cErr := zr.Close(); cErr != nil {
		t.Errorf("early ZstdStreamReader.Close() on valid stream got %v, want nil", cErr)
	}
	if cErr2 := zr.Close(); cErr2 != nil {
		t.Errorf("second ZstdStreamReader.Close() got %v, want nil", cErr2)
	}
	if _, postErr := zr.Read(one[:]); !errors.Is(postErr, io.ErrClosedPipe) {
		t.Errorf("Read after Close got %v, want io.ErrClosedPipe", postErr)
	}

	// 2. Early Close() when parent ctx is canceled returns context.Canceled.
	cCtx, cCancel := context.WithCancel(ctx)
	zrCancel, errC := fibc.OpenZstdReader(cCtx, bytes.NewReader(largeZst))
	if errC != nil {
		t.Fatalf("OpenZstdReader(cCtx) err=%v", errC)
	}
	_, _ = zrCancel.Read(one[:])
	cCancel()
	if cErr := zrCancel.Close(); !errors.Is(cErr, context.Canceled) {
		t.Errorf("early Close() with canceled ctx got %v, want context.Canceled", cErr)
	}

	// 3. Post-EOF Close() on corrupt stream returns ErrInvalidFormat (must not skip on OpenZstdReader error).
	zrBad, zErr := fibc.OpenZstdReader(ctx, bytes.NewReader([]byte("not-a-valid-zstd-stream")))
	if zErr != nil {
		t.Fatalf("OpenZstdReader garbage stream unexpected start err=%v", zErr)
	}
	_, readBadErr := io.ReadAll(zrBad)
	closeBadErr := zrBad.Close()
	if !errors.Is(readBadErr, fibc.ErrInvalidFormat) || errors.Is(readBadErr, fibc.ErrReadIO) {
		t.Errorf("corrupt stream ReadAll got %v, want ErrInvalidFormat without ErrReadIO", readBadErr)
	}
	if !errors.Is(closeBadErr, fibc.ErrInvalidFormat) {
		t.Errorf("post-EOF Close() on corrupt stream got %v, want ErrInvalidFormat", closeBadErr)
	}

	// 4. Corrupt zstd checksum at end of valid frame (assertEOF path): MUST match ErrInvalidFormat & NOT ErrReadIO.
	f94Zst := compressZstdForTest(t, mustEncodeFIBC(t, 94, bigFibValue(94)))
	badFooterZst := append([]byte(nil), f94Zst...)
	badFooterZst[len(badFooterZst)-1] ^= 0xFF
	if _, isZst, bErr := fibc.AnalyzeAutoWithHeaderCheck(ctx, bytes.NewReader(badFooterZst), nil, nil); !isZst || !errors.Is(bErr, fibc.ErrInvalidFormat) || errors.Is(bErr, fibc.ErrReadIO) {
		t.Errorf("corrupt zstd end checksum (assertEOF) got (isZst=%v, err=%v), want (true, ErrInvalidFormat, !ErrReadIO)", isZst, bErr)
	}
	if _, isZst, bErr := fibc.ValidateFIBCStreamAuto(ctx, bytes.NewReader(badFooterZst), nil, nil); !isZst || !errors.Is(bErr, fibc.ErrInvalidFormat) || errors.Is(bErr, fibc.ErrReadIO) {
		t.Errorf("corrupt zstd end checksum (stream) got (isZst=%v, err=%v), want (true, ErrInvalidFormat, !ErrReadIO)", isZst, bErr)
	}

	// 5. Corrupt zstd mid-stream (readExact path): MUST match ErrInvalidFormat & NOT ErrReadIO.
	badMidZst := append([]byte(nil), largeZst...)
	midOff := len(badMidZst) / 2
	for i := range 16 {
		badMidZst[midOff+i] ^= 0xA5
	}
	if _, isZst, mErr := fibc.AnalyzeAutoWithHeaderCheck(ctx, bytes.NewReader(badMidZst), nil, nil); !isZst || !errors.Is(mErr, fibc.ErrInvalidFormat) || errors.Is(mErr, fibc.ErrReadIO) {
		t.Errorf("corrupt zstd mid-stream (readExact) got (isZst=%v, err=%v), want (true, ErrInvalidFormat, !ErrReadIO)", isZst, mErr)
	}
}

func TestZstdNilZeroAndClosedGuards(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	// nil source / destination / reader checks.
	if _, err := fibc.OpenZstdReader(ctx, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("OpenZstdReader(ctx, nil) got %v, want ErrInvalidFormat", err)
	}
	if _, err := fibc.NewZstdWriter(ctx, nil); err == nil {
		t.Error("NewZstdWriter(ctx, nil) expected non-nil error")
	}
	if _, isZst, err := fibc.AnalyzeAutoWithHeaderCheck(ctx, nil, nil, nil); isZst || !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("AnalyzeAutoWithHeaderCheck(ctx, nil) got (isZst=%v, err=%v)", isZst, err)
	}
	if _, isZst, err := fibc.ValidateFIBCStreamAuto(ctx, nil, nil, nil); isZst || !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("ValidateFIBCStreamAuto(ctx, nil) got (isZst=%v, err=%v)", isZst, err)
	}

	// nil & zero-value receiver Read / Write / Close.
	var nilR *fibc.ZstdStreamReader
	var zeroR fibc.ZstdStreamReader
	var tmp [8]byte
	if _, err := nilR.Read(tmp[:]); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("nil ZstdStreamReader.Read got %v, want io.ErrClosedPipe", err)
	}
	if err := nilR.Close(); err != nil {
		t.Errorf("nil ZstdStreamReader.Close got %v, want nil", err)
	}
	if _, err := zeroR.Read(tmp[:]); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("zero ZstdStreamReader.Read got %v, want io.ErrClosedPipe", err)
	}
	if err := zeroR.Close(); err != nil {
		t.Errorf("zero ZstdStreamReader.Close got %v, want nil", err)
	}

	var nilW *fibc.ZstdStreamWriter
	var zeroW fibc.ZstdStreamWriter
	if _, err := nilW.Write(tmp[:]); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("nil ZstdStreamWriter.Write got %v, want io.ErrClosedPipe", err)
	}
	if err := nilW.Close(); err != nil {
		t.Errorf("nil ZstdStreamWriter.Close got %v, want nil", err)
	}
	if _, err := zeroW.Write(tmp[:]); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("zero ZstdStreamWriter.Write got %v, want io.ErrClosedPipe", err)
	}
	if err := zeroW.Close(); err != nil {
		t.Errorf("zero ZstdStreamWriter.Close got %v, want nil", err)
	}

	// Write after Close -> io.ErrClosedPipe; double Close -> nil.
	var out bytes.Buffer
	zw, err := fibc.NewZstdWriter(nilContext(), &out)
	if err != nil {
		t.Fatalf("NewZstdWriter(nil ctx) err=%v", err)
	}
	f94 := mustEncodeFIBC(t, 94, bigFibValue(94))
	if _, wErr := zw.Write(f94); wErr != nil {
		t.Fatalf("zw.Write err=%v", wErr)
	}
	if cErr := zw.Close(); cErr != nil {
		t.Fatalf("zw.Close err=%v", cErr)
	}
	if cErr2 := zw.Close(); cErr2 != nil {
		t.Errorf("zw double Close err=%v, want nil", cErr2)
	}
	if _, postErr := zw.Write(tmp[:]); !errors.Is(postErr, io.ErrClosedPipe) {
		t.Errorf("Write after Close got %v, want io.ErrClosedPipe", postErr)
	}

	// ctx == nil on OpenZstdReader, AnalyzeAutoWithHeaderCheck, ValidateFIBCStreamAuto.
	zr, oErr := fibc.OpenZstdReader(nilContext(), bytes.NewReader(out.Bytes()))
	if oErr != nil {
		t.Fatalf("OpenZstdReader(nil ctx) err=%v", oErr)
	}
	dec, dErr := io.ReadAll(zr)
	_ = zr.Close()
	if dErr != nil || !bytes.Equal(dec, f94) {
		t.Fatalf("OpenZstdReader(nil ctx) decode failed: err=%v len=%d", dErr, len(dec))
	}
	if sum, isZst, aErr := fibc.AnalyzeAutoWithHeaderCheck(nilContext(), bytes.NewReader(out.Bytes()), nil, nil); aErr != nil || !isZst || sum.N != 94 {
		t.Errorf("AnalyzeAutoWithHeaderCheck(nil ctx) got (%+v, %v, %v)", sum, isZst, aErr)
	}
	if frames, isZst, sErr := fibc.ValidateFIBCStreamAuto(nilContext(), bytes.NewReader(out.Bytes()), nil, nil); sErr != nil || !isZst || len(frames) != 1 {
		t.Errorf("ValidateFIBCStreamAuto(nil ctx) got (len=%d, %v, %v)", len(frames), isZst, sErr)
	}

	// Canceled ctx on all 4 entry points (checked before peeking r).
	cCtx, cCancel := context.WithCancel(ctx)
	cCancel()
	if _, cErr := fibc.OpenZstdReader(cCtx, bytes.NewReader(out.Bytes())); !errors.Is(cErr, context.Canceled) {
		t.Errorf("canceled OpenZstdReader got %v", cErr)
	}
	if _, cErr := fibc.NewZstdWriter(cCtx, &bytes.Buffer{}); !errors.Is(cErr, context.Canceled) {
		t.Errorf("canceled NewZstdWriter got %v", cErr)
	}
	if _, _, cErr := fibc.AnalyzeAutoWithHeaderCheck(cCtx, &errTestReader{err: errors.New("must not peek")}, nil, nil); !errors.Is(cErr, context.Canceled) {
		t.Errorf("canceled AnalyzeAutoWithHeaderCheck got %v", cErr)
	}
	if _, _, cErr := fibc.ValidateFIBCStreamAuto(cCtx, &errTestReader{err: errors.New("must not peek")}, nil, nil); !errors.Is(cErr, context.Canceled) {
		t.Errorf("canceled ValidateFIBCStreamAuto got %v", cErr)
	}
}

func TestZstdConcurrencyRace(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	payload := makePseudoRandomFrame(t, 16384, 16384) // 128 KiB

	// 1. Concurrent ZstdStreamWriter.Close() (8 goroutines) must never race or deadlock.
	var dst bytes.Buffer
	zw, err := fibc.NewZstdWriter(ctx, &dst)
	if err != nil {
		t.Fatalf("NewZstdWriter err=%v", err)
	}
	if _, wErr := zw.Write(payload); wErr != nil {
		t.Fatalf("zw.Write err=%v", wErr)
	}
	const closeWorkers = 8
	closeErrs := make([]error, closeWorkers)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range closeWorkers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			closeErrs[idx] = zw.Close()
		}(i)
	}
	close(start)
	wg.Wait()
	for i, ce := range closeErrs {
		if ce != nil {
			t.Errorf("concurrent Close[%d] err=%v, want nil", i, ce)
		}
	}

	// 2. Concurrent ZstdStreamReader.Read() and Close() under -race.
	compressed := dst.Bytes()
	zr, oErr := fibc.OpenZstdReader(ctx, bytes.NewReader(compressed))
	if oErr != nil {
		t.Fatalf("OpenZstdReader err=%v", oErr)
	}
	var rwg sync.WaitGroup
	rStart := make(chan struct{})
	rwg.Add(2)
	go func() {
		defer rwg.Done()
		<-rStart
		buf := make([]byte, 4096)
		for {
			_, rErr := zr.Read(buf)
			if rErr != nil {
				return
			}
		}
	}()
	go func() {
		defer rwg.Done()
		<-rStart
		_ = zr.Close()
	}()
	close(rStart)
	rwg.Wait()
}

func TestZstdMissingOnPathAndCacheIsolation(t *testing.T) {
	ctx := context.Background()
	f94 := mustEncodeFIBC(t, 94, bigFibValue(94))

	// Warm resolveWSLZstd cache (Windows) and exercise second cached invocation.
	zst1 := compressZstdForTest(t, f94)
	zst2 := compressZstdForTest(t, f94)
	if !fibc.HasZstdMagic(zst1) || !fibc.HasZstdMagic(zst2) {
		t.Fatal("cached zstd compressions missing magic")
	}

	// Save real native zstd path on Unix to exercise ~/.local/bin/zstd fallback before clearing PATH.
	var nativeZstd string
	if runtime.GOOS != "windows" {
		if p, lErr := exec.LookPath("zstd"); lErr == nil {
			nativeZstd = p
		}
	}

	// Isolate PATH="" and empty HOME: must NOT reuse any cached WSL/native path.
	t.Setenv("PATH", "")
	t.Setenv("HOME", t.TempDir())
	if _, err := fibc.OpenZstdReader(ctx, bytes.NewReader(zst1)); !errors.Is(err, fibc.ErrZstdUnavailable) {
		t.Errorf("OpenZstdReader with PATH=\"\" got %v, want ErrZstdUnavailable", err)
	}
	if _, err := fibc.NewZstdWriter(ctx, &bytes.Buffer{}); !errors.Is(err, fibc.ErrZstdUnavailable) {
		t.Errorf("NewZstdWriter with PATH=\"\" got %v, want ErrZstdUnavailable", err)
	}
	if _, isZst, err := fibc.AnalyzeAutoWithHeaderCheck(ctx, bytes.NewReader(zst1), nil, nil); !isZst || !errors.Is(err, fibc.ErrZstdUnavailable) {
		t.Errorf("AnalyzeAutoWithHeaderCheck zst with PATH=\"\" got (isZst=%v, err=%v), want (true, ErrZstdUnavailable)", isZst, err)
	}
	if _, isZst, err := fibc.ValidateFIBCStreamAuto(ctx, bytes.NewReader(zst1), nil, nil); !isZst || !errors.Is(err, fibc.ErrZstdUnavailable) {
		t.Errorf("ValidateFIBCStreamAuto zst with PATH=\"\" got (isZst=%v, err=%v), want (true, ErrZstdUnavailable)", isZst, err)
	}

	// On Unix, verify ~/.local/bin/zstd fallback resolves when PATH="".
	if runtime.GOOS != "windows" && nativeZstd != "" {
		fakeHome := t.TempDir()
		binDir := filepath.Join(fakeHome, ".local", "bin")
		if mkErr := os.MkdirAll(binDir, 0o755); mkErr != nil {
			t.Fatalf("mkdir %s: %v", binDir, mkErr)
		}
		if sErr := os.Symlink(nativeZstd, filepath.Join(binDir, "zstd")); sErr != nil {
			t.Fatalf("symlink zstd: %v", sErr)
		}
		t.Setenv("HOME", fakeHome)
		if sum, isZst, aErr := fibc.AnalyzeAutoWithHeaderCheck(ctx, bytes.NewReader(zst1), nil, nil); aErr != nil || !isZst || sum.N != 94 {
			t.Errorf("~/.local/bin/zstd fallback got (%+v, isZst=%v, err=%v)", sum, isZst, aErr)
		}
	}
}
