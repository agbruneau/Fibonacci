package fibcapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/tests/fibc"
	"github.com/klauspost/compress/zstd"
)

func compressZstdBytes(t *testing.T, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	enc, err := zstd.NewWriter(&buf)
	if err != nil {
		t.Fatalf("zstd.NewWriter: %v", err)
	}
	if _, err := enc.Write(raw); err != nil {
		t.Fatalf("zstd Write: %v", err)
	}
	if err := enc.Close(); err != nil {
		t.Fatalf("zstd Close: %v", err)
	}
	return buf.Bytes()
}

func TestInspectStreamSingleAndMultiFrame(t *testing.T) {
	t.Parallel()

	// 1. Single frame: FibGPU/contracts/fib_94.fibc (raw and zstd-compressed).
	fib94Path := filepath.Join("..", "..", "..", "FibGPU", "contracts", "fib_94.fibc")
	fib94Raw, err := os.ReadFile(fib94Path)
	if err != nil {
		t.Fatalf("read fib_94.fibc: %v", err)
	}
	fib94Sum := sha256.Sum256(fib94Raw)
	wantFib94SHA := hex.EncodeToString(fib94Sum[:])

	for _, tc := range []struct {
		name       string
		payload    []byte
		compressed bool
	}{
		{"raw", fib94Raw, false},
		{"zstd", compressZstdBytes(t, fib94Raw), true},
	} {
		t.Run("fib_94_"+tc.name, func(t *testing.T) {
			var progressCalls int
			var lastProgress ProgressInfo
			resp, err := InspectStream(t.Context(), bytes.NewReader(tc.payload), InspectOptions{
				Precision: 7,
				OnProgress: func(p ProgressInfo) {
					progressCalls++
					lastProgress = p
				},
			})
			if err != nil {
				t.Fatalf("InspectStream(fib_94 %s): %v", tc.name, err)
			}
			if resp.CompressedZst != tc.compressed {
				t.Errorf("CompressedZst=%v, want %v", resp.CompressedZst, tc.compressed)
			}
			if resp.MultiFrame {
				t.Error("expected MultiFrame=false for single frame")
			}
			if resp.TotalFrames != 1 {
				t.Errorf("TotalFrames=%d, want 1", resp.TotalFrames)
			}
			if resp.StreamSHA256 != wantFib94SHA {
				t.Errorf("StreamSHA256=%s, want %s", resp.StreamSHA256, wantFib94SHA)
			}
			if len(resp.Frames) != 1 {
				t.Fatalf("len(Frames)=%d, want 1", len(resp.Frames))
			}
			fr := resp.Frames[0]
			if fr.N != "94" || fr.Bitlen != "65" || fr.NumLimbs != "2" || fr.ByteCount != "40" {
				t.Errorf("unexpected header DTO: %+v", fr)
			}
			if fr.SHA256 != wantFib94SHA {
				t.Errorf("frame SHA256=%s, want %s", fr.SHA256, wantFib94SHA)
			}
			if fr.Sci != "1.974027e+19" {
				t.Errorf("frame Sci=%q, want 1.974027e+19", fr.Sci)
			}
			minB, maxB := fibc.ExpectedBitlenBounds(94)
			if !fr.BinetOK || fr.BinetBounds.MinBitlen != config.FormatUint64Decimal(minB) || fr.BinetBounds.MaxBitlen != config.FormatUint64Decimal(maxB) {
				t.Errorf("unexpected Binet check: ok=%v bounds=%+v want [%d,%d]", fr.BinetOK, fr.BinetBounds, minB, maxB)
			}
			if len(fr.Residues) != 8 {
				t.Fatalf("len(Residues)=%d, want 8", len(fr.Residues))
			}
			for i, res := range fr.Residues {
				if !res.OK {
					t.Errorf("residue[%d] failed: %+v", i, res)
				}
			}
			if progressCalls == 0 || lastProgress.BytesStreamed != uint64(len(fib94Raw)) || lastProgress.FramesValidated != 1 {
				t.Errorf("unexpected progress: calls=%d last=%+v", progressCalls, lastProgress)
			}
		})
	}

	// 2. Multi-frame: FibPolyglotte/contracts/oracle.fibc (2 001 frames, page=1, page_size=200).
	oraclePath := filepath.Join("..", "..", "..", "FibPolyglotte", "contracts", "oracle.fibc")
	oracleRaw, err := os.ReadFile(oraclePath)
	if err != nil {
		t.Fatalf("read oracle.fibc: %v", err)
	}
	oracleSum := sha256.Sum256(oracleRaw)
	wantOracleSHA := hex.EncodeToString(oracleSum[:])

	var oracleProgressCalls int
	var oracleLastProgress ProgressInfo
	resp, err := InspectStream(t.Context(), bytes.NewReader(oracleRaw), InspectOptions{
		Page:     1,
		PageSize: 200,
		OnProgress: func(p ProgressInfo) {
			oracleProgressCalls++
			oracleLastProgress = p
		},
	})
	if err != nil {
		t.Fatalf("InspectStream(oracle.fibc): %v", err)
	}
	if resp.CompressedZst {
		t.Error("expected CompressedZst=false for raw oracle.fibc")
	}
	if !resp.MultiFrame {
		t.Error("expected MultiFrame=true for oracle.fibc")
	}
	if resp.TotalFrames != 2001 {
		t.Errorf("TotalFrames=%d, want 2001", resp.TotalFrames)
	}
	if resp.StreamSHA256 != wantOracleSHA {
		t.Errorf("StreamSHA256=%s, want %s", resp.StreamSHA256, wantOracleSHA)
	}
	if resp.Page != 1 || resp.PageSize != 200 {
		t.Errorf("pagination got page=%d page_size=%d, want 1/200", resp.Page, resp.PageSize)
	}
	if len(resp.Frames) != 200 {
		t.Fatalf("len(Frames)=%d, want 200", len(resp.Frames))
	}
	if resp.Frames[0].N != "0" || resp.Frames[0].Sci != "0" || len(resp.Frames[0].TopLimbs) != 0 {
		t.Errorf("unexpected frame[0]: %+v", resp.Frames[0])
	}
	if resp.Frames[199].N != "199" || !resp.Frames[199].BinetOK {
		t.Errorf("unexpected frame[199]: %+v", resp.Frames[199])
	}
	for i, fr := range resp.Frames {
		if !fr.BinetOK {
			t.Fatalf("oracle frame %d BinetOK=false", i)
		}
		for j, r := range fr.Residues {
			if !r.OK {
				t.Fatalf("oracle frame %d residue %d failed: %+v", i, j, r)
			}
		}
	}
	if oracleProgressCalls == 0 || oracleLastProgress.FramesValidated != 2001 || oracleLastProgress.BytesStreamed != uint64(len(oracleRaw)) {
		t.Errorf("oracle progress got calls=%d last=%+v", oracleProgressCalls, oracleLastProgress)
	}

	// Last page (page 11 -> single frame F(2000)) and FilterN="94".
	lastPageResp, err := InspectStream(t.Context(), bytes.NewReader(oracleRaw), InspectOptions{
		Page:     11,
		PageSize: 500, // must clamp to 200
	})
	if err != nil {
		t.Fatalf("InspectStream(oracle page 11): %v", err)
	}
	if lastPageResp.PageSize != 200 || len(lastPageResp.Frames) != 1 || lastPageResp.Frames[0].N != "2000" {
		t.Errorf("page 11 unexpected: pageSize=%d len=%d first=%+v", lastPageResp.PageSize, len(lastPageResp.Frames), lastPageResp.Frames)
	}

	filterResp, err := InspectStream(t.Context(), bytes.NewReader(oracleRaw), InspectOptions{
		FilterN: "94",
	})
	if err != nil {
		t.Fatalf("InspectStream(oracle filter 94): %v", err)
	}
	if filterResp.TotalFrames != 2001 || len(filterResp.Frames) != 1 || filterResp.Frames[0].N != "94" || filterResp.Frames[0].SHA256 != wantFib94SHA {
		t.Errorf("filter 94 unexpected: total=%d frames=%+v", filterResp.TotalFrames, filterResp.Frames)
	}

	if _, err := InspectStream(t.Context(), bytes.NewReader(oracleRaw), InspectOptions{FilterN: "-1"}); !errors.Is(err, ErrInvalidFilter) || ErrorCodeOf(err) != config.ErrUsage {
		t.Errorf("invalid FilterN got (%v, code=%s), want ErrInvalidFilter / ERR_USAGE", err, ErrorCodeOf(err))
	}

	// 3. DecompressZstdToFile roundtrip on compressed oracle.fibc.
	oracleZst := compressZstdBytes(t, oracleRaw)
	dstPath := filepath.Join(t.TempDir(), "oracle.fibc")
	written, err := DecompressZstdToFile(t.Context(), bytes.NewReader(oracleZst), dstPath, DefaultMaxDecompressedBytes)
	if err != nil {
		t.Fatalf("DecompressZstdToFile: %v", err)
	}
	if written != int64(len(oracleRaw)) {
		t.Errorf("DecompressZstdToFile written=%d, want %d", written, len(oracleRaw))
	}
	gotFile, err := os.ReadFile(dstPath)
	if err != nil || !bytes.Equal(gotFile, oracleRaw) {
		t.Fatalf("decompressed file mismatch (err=%v)", err)
	}

	// Non-zstd input rejected cleanly by DecompressZstdToFile.
	badDst := filepath.Join(t.TempDir(), "not-zst.fibc")
	if _, err := DecompressZstdToFile(t.Context(), bytes.NewReader(fib94Raw), badDst, DefaultMaxDecompressedBytes); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("DecompressZstdToFile non-zstd got %v, want ErrInvalidFormat", err)
	}
}

func TestInspectStreamRejectsZstdBombOver2GiB(t *testing.T) {
	t.Parallel()

	// Assert default constant is strictly 2 GiB (RF-BE-04, AC-10).
	if DefaultMaxDecompressedBytes != int64(2)<<30 {
		t.Fatalf("DefaultMaxDecompressedBytes=%d, want %d (2 GiB)", DefaultMaxDecompressedBytes, int64(2)<<30)
	}

	// Build a highly compressible zstd stream of valid F(0) frames exceeding 1 MiB (~1.2 MiB = 52 000 frames).
	var f0Frame bytes.Buffer
	if err := fibc.EncodeFrame(&f0Frame, 0, big.NewInt(0)); err != nil {
		t.Fatalf("EncodeFrame(0): %v", err)
	}
	repeated := bytes.Repeat(f0Frame.Bytes(), 52_000) // 1,248,000 bytes > 1 MiB
	bombZst := compressZstdBytes(t, repeated)

	const testCap int64 = 1 << 20 // 1 MiB test cap
	_, err := InspectStream(t.Context(), bytes.NewReader(bombZst), InspectOptions{
		MaxDecompressedBytes: testCap,
	})
	if !errors.Is(err, ErrUploadTooLarge) || ErrorCodeOf(err) != config.ErrUploadTooLarge {
		t.Fatalf("InspectStream zstd multi-frame bomb got (%v, code=%s), want ErrUploadTooLarge / ERR_UPLOAD_TOO_LARGE", err, ErrorCodeOf(err))
	}

	// Also test single-frame header claiming > testCap inside zstd (rejected immediately on 24-byte header).
	var bigHdr [fibc.HeaderSize]byte
	copy(bigHdr[0:4], fibc.Magic)
	binary.LittleEndian.PutUint32(bigHdr[4:8], fibc.Version)
	binary.LittleEndian.PutUint64(bigHdr[8:16], 100_000_000)
	binary.LittleEndian.PutUint64(bigHdr[16:24], 69_424_191) // ~8.28 MiB > 1 MiB
	hdrBombZst := compressZstdBytes(t, bigHdr[:])
	_, err = InspectStream(t.Context(), bytes.NewReader(hdrBombZst), InspectOptions{
		MaxDecompressedBytes: testCap,
	})
	if !errors.Is(err, ErrUploadTooLarge) || ErrorCodeOf(err) != config.ErrUploadTooLarge {
		t.Fatalf("InspectStream zstd header bomb got (%v, code=%s), want ErrUploadTooLarge / ERR_UPLOAD_TOO_LARGE", err, ErrorCodeOf(err))
	}

	// DecompressZstdToFile rejects a 2 MiB zero bomb under 1 MiB cap and deletes partial destination file.
	zeroBombZst := compressZstdBytes(t, make([]byte, 2<<20))
	dstPath := filepath.Join(t.TempDir(), "bomb.out")
	_, err = DecompressZstdToFile(t.Context(), bytes.NewReader(zeroBombZst), dstPath, testCap)
	if !errors.Is(err, ErrUploadTooLarge) {
		t.Fatalf("DecompressZstdToFile bomb got %v, want ErrUploadTooLarge", err)
	}
	if _, statErr := os.Stat(dstPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("expected partial bomb destination file %s to be deleted, statErr=%v", dstPath, statErr)
	}
}

func TestInspectStreamRejectsHeaderLengthMismatch(t *testing.T) {
	t.Parallel()

	// 1. Forged 24-byte header declaring bitlen=256 (32 payload bytes) with only 8 payload bytes -> ERR_VERIFY_FAILED.
	truncated := make([]byte, fibc.HeaderSize+8)
	copy(truncated[0:4], fibc.Magic)
	binary.LittleEndian.PutUint32(truncated[4:8], fibc.Version)
	binary.LittleEndian.PutUint64(truncated[8:16], 370)
	binary.LittleEndian.PutUint64(truncated[16:24], 256)
	binary.LittleEndian.PutUint64(truncated[24:32], 1)

	_, err := InspectStream(t.Context(), bytes.NewReader(truncated), InspectOptions{})
	if !errors.Is(err, ErrVerifyFailed) || ErrorCodeOf(err) != config.ErrVerifyFailed {
		t.Errorf("truncated payload got (%v, code=%s), want ErrVerifyFailed / ERR_VERIFY_FAILED", err, ErrorCodeOf(err))
	}

	// 2. Forged 24-byte header declaring bitlen=66 when topLimb=1 (actual bitlen=65) -> ERR_VERIFY_FAILED.
	badBitlen := make([]byte, fibc.HeaderSize+16)
	copy(badBitlen[0:4], fibc.Magic)
	binary.LittleEndian.PutUint32(badBitlen[4:8], fibc.Version)
	binary.LittleEndian.PutUint64(badBitlen[8:16], 94)
	binary.LittleEndian.PutUint64(badBitlen[16:24], 66)
	binary.LittleEndian.PutUint64(badBitlen[24:32], 0x11ed09bead87c037)
	binary.LittleEndian.PutUint64(badBitlen[32:40], 1)

	_, err = InspectStream(t.Context(), bytes.NewReader(badBitlen), InspectOptions{})
	if !errors.Is(err, ErrVerifyFailed) || ErrorCodeOf(err) != config.ErrVerifyFailed {
		t.Errorf("bitlen mismatch got (%v, code=%s), want ErrVerifyFailed / ERR_VERIFY_FAILED", err, ErrorCodeOf(err))
	}

	// 3. Invalid header invariant (n=0, bitlen=1) and bad magic.
	badInv := make([]byte, fibc.HeaderSize)
	copy(badInv[0:4], fibc.Magic)
	binary.LittleEndian.PutUint32(badInv[4:8], fibc.Version)
	binary.LittleEndian.PutUint64(badInv[8:16], 0)
	binary.LittleEndian.PutUint64(badInv[16:24], 1)
	if _, err := InspectStream(t.Context(), bytes.NewReader(badInv), InspectOptions{}); !errors.Is(err, ErrVerifyFailed) {
		t.Errorf("n=0 bitlen=1 got %v, want ErrVerifyFailed", err)
	}

	badMagic := []byte("NOPE\x01\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00")
	if _, err := InspectStream(t.Context(), bytes.NewReader(badMagic), InspectOptions{}); !errors.Is(err, ErrVerifyFailed) {
		t.Errorf("bad magic got %v, want ErrVerifyFailed", err)
	}

	// 4. Empty stream rejected.
	if _, err := InspectStream(t.Context(), bytes.NewReader(nil), InspectOptions{}); !errors.Is(err, ErrVerifyFailed) {
		t.Errorf("empty stream got %v, want ErrVerifyFailed", err)
	}

	// 5. Corrupted zstd payload rejected as ErrVerifyFailed.
	corruptZst := append([]byte(nil), ZstdMagic[:]...)
	corruptZst = append(corruptZst, 0xFF, 0xFF, 0xFF, 0xFF)
	if _, err := InspectStream(t.Context(), bytes.NewReader(corruptZst), InspectOptions{}); !errors.Is(err, ErrVerifyFailed) {
		t.Errorf("corrupt zstd got %v, want ErrVerifyFailed", err)
	}

	// 6. Structurally valid frame with flipped data bit reports residue mismatch (OK=false).
	var valid10 bytes.Buffer
	if err := fibc.EncodeFrame(&valid10, 10, big.NewInt(55)); err != nil {
		t.Fatalf("EncodeFrame(10): %v", err)
	}
	corruptedVal := append([]byte(nil), valid10.Bytes()...)
	corruptedVal[fibc.HeaderSize] ^= 0x01 // 55 -> 54 (still bitlen=6, structurally valid)
	resp, err := InspectStream(t.Context(), bytes.NewReader(corruptedVal), InspectOptions{})
	if err != nil {
		t.Fatalf("InspectStream(corrupted value): %v", err)
	}
	failedResidues := 0
	for _, r := range resp.Frames[0].Residues {
		if !r.OK {
			failedResidues++
		}
	}
	if failedResidues != 8 {
		t.Errorf("expected 8/8 failed residues on corrupted F(10), got %d", failedResidues)
	}
}

func TestInspectStreamRejectsOver100001Frames(t *testing.T) {
	t.Parallel()

	var f0 bytes.Buffer
	if err := fibc.EncodeFrame(&f0, 0, big.NewInt(0)); err != nil {
		t.Fatalf("EncodeFrame(0): %v", err)
	}
	frameBytes := f0.Bytes()

	// Exactly 100 001 frames succeeds.
	okStream := &repeatingReader{chunk: frameBytes, remaining: 100_001}
	resp, err := InspectStream(t.Context(), okStream, InspectOptions{Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("100 001 frames unexpectedly failed: %v", err)
	}
	if resp.TotalFrames != 100_001 || len(resp.Frames) != 10 {
		t.Errorf("100 001 frames got total=%d pageLen=%d", resp.TotalFrames, len(resp.Frames))
	}

	// 100 002 frames rejected strictly at frame 100 002.
	overStream := &repeatingReader{chunk: frameBytes, remaining: 100_002}
	_, err = InspectStream(t.Context(), overStream, InspectOptions{Page: 1, PageSize: 10})
	if !errors.Is(err, ErrTooManyFrames) || ErrorCodeOf(err) != config.ErrVerifyFailed {
		t.Fatalf("100 002 frames got (%v, code=%s), want ErrTooManyFrames / ERR_VERIFY_FAILED", err, ErrorCodeOf(err))
	}
}

type repeatingReader struct {
	chunk     []byte
	offset    int
	remaining int
}

func (r *repeatingReader) Read(p []byte) (int, error) {
	if r.remaining <= 0 {
		return 0, io.EOF
	}
	written := 0
	for written < len(p) && r.remaining > 0 {
		n := copy(p[written:], r.chunk[r.offset:])
		written += n
		r.offset += n
		if r.offset == len(r.chunk) {
			r.offset = 0
			r.remaining--
		}
	}
	return written, nil
}

// syntheticSingleFrameReader streams one large canonical FIBC v1 frame on the fly
// without holding the entire payload in memory.
type syntheticSingleFrameReader struct {
	hdr          [fibc.HeaderSize]byte
	hdrOff       int
	limbsWritten uint64
	numLimbs     uint64
	limbBuf      [8]byte
	limbOff      int
	hasLimb      bool
}

func newSyntheticSingleFrameReader(n uint64, numLimbs uint64) *syntheticSingleFrameReader {
	r := &syntheticSingleFrameReader{numLimbs: numLimbs}
	copy(r.hdr[0:4], fibc.Magic)
	binary.LittleEndian.PutUint32(r.hdr[4:8], fibc.Version)
	binary.LittleEndian.PutUint64(r.hdr[8:16], n)
	binary.LittleEndian.PutUint64(r.hdr[16:24], numLimbs*64) // MSB bit 63 set on top limb
	return r
}

func (r *syntheticSingleFrameReader) Read(p []byte) (int, error) {
	written := 0
	if r.hdrOff < len(r.hdr) {
		n := copy(p, r.hdr[r.hdrOff:])
		r.hdrOff += n
		written += n
		if written == len(p) {
			return written, nil
		}
	}
	for written < len(p) {
		if !r.hasLimb {
			if r.limbsWritten >= r.numLimbs {
				if written > 0 {
					return written, nil
				}
				return 0, io.EOF
			}
			val := uint64(0x0123456789abcdef) ^ r.limbsWritten
			if r.limbsWritten == r.numLimbs-1 {
				val |= uint64(1) << 63 // exact bitlen = numLimbs*64
			}
			binary.LittleEndian.PutUint64(r.limbBuf[:], val)
			r.limbOff = 0
			r.hasLimb = true
			r.limbsWritten++
		}
		n := copy(p[written:], r.limbBuf[r.limbOff:])
		written += n
		r.limbOff += n
		if r.limbOff == len(r.limbBuf) {
			r.hasLimb = false
		}
	}
	return written, nil
}

func TestInspectStreamO1Memory(t *testing.T) {
	// Not parallel so runtime.MemStats reflects this test's allocations cleanly.
	const numLimbs = 2 * 1024 * 1024 // 2M limbs = 16 MiB synthetic single frame
	stream := newSyntheticSingleFrameReader(200_000_000, numLimbs)

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)

	var progressCalls int
	var prevBytes uint64
	resp, err := InspectStream(t.Context(), stream, InspectOptions{
		OnProgress: func(p ProgressInfo) {
			if p.BytesStreamed < prevBytes {
				t.Errorf("non-monotonic BytesStreamed: %d < %d", p.BytesStreamed, prevBytes)
			}
			prevBytes = p.BytesStreamed
			progressCalls++
		},
	})
	if err != nil {
		t.Fatalf("InspectStream(16 MiB synthetic frame): %v", err)
	}
	if resp.TotalFrames != 1 || len(resp.Frames) != 1 {
		t.Fatalf("unexpected frame count: total=%d len=%d", resp.TotalFrames, len(resp.Frames))
	}
	if progressCalls == 0 || prevBytes != uint64(fibc.HeaderSize)+numLimbs*8 {
		t.Fatalf("unexpected progress: calls=%d bytes=%d", progressCalls, prevBytes)
	}

	runtime.GC()
	runtime.ReadMemStats(&after)

	var delta uint64
	if after.HeapAlloc > before.HeapAlloc {
		delta = after.HeapAlloc - before.HeapAlloc
	}
	const maxDelta uint64 = 32 << 20 // 32 MiB ceiling (RF-BE-04)
	if delta >= maxDelta {
		t.Fatalf("HeapAlloc delta = %d bytes (>= 32 MiB); streaming is not O(1) RAM", delta)
	}
}

func TestDecodeDecimalBoundedCap65536(t *testing.T) {
	t.Parallel()

	// 1. F(0) -> "0".
	var f0 bytes.Buffer
	if err := fibc.EncodeFrame(&f0, 0, big.NewInt(0)); err != nil {
		t.Fatalf("EncodeFrame(0): %v", err)
	}
	got0, err := DecodeDecimalBounded(bytes.NewReader(f0.Bytes()))
	if err != nil || got0 != "0" {
		t.Fatalf("DecodeDecimalBounded(F0) = (%q, %v), want \"0\"", got0, err)
	}

	// 2. F(94) raw and zstd -> "19740274219868223167".
	fib94Path := filepath.Join("..", "..", "..", "FibGPU", "contracts", "fib_94.fibc")
	fib94Raw, err := os.ReadFile(fib94Path)
	if err != nil {
		t.Fatalf("read fib_94.fibc: %v", err)
	}
	got94, err := DecodeDecimalBounded(bytes.NewReader(fib94Raw))
	if err != nil || got94 != "19740274219868223167" {
		t.Fatalf("DecodeDecimalBounded(F94 raw) = (%q, %v)", got94, err)
	}
	got94Zst, err := DecodeDecimalBounded(bytes.NewReader(compressZstdBytes(t, fib94Raw)))
	if err != nil || got94Zst != "19740274219868223167" {
		t.Fatalf("DecodeDecimalBounded(F94 zst) = (%q, %v)", got94Zst, err)
	}

	// 3. Exact cap bitlen=65536 -> succeeds.
	exactCapVal := new(big.Int).Lsh(big.NewInt(1), 65535) // BitLen() == 65536
	var capBuf bytes.Buffer
	if err := fibc.EncodeFrame(&capBuf, 94400, exactCapVal); err != nil {
		t.Fatalf("EncodeFrame(bitlen=65536): %v", err)
	}
	gotCap, err := DecodeDecimalBounded(bytes.NewReader(capBuf.Bytes()))
	if err != nil {
		t.Fatalf("DecodeDecimalBounded(bitlen=65536) failed: %v", err)
	}
	if gotCap != exactCapVal.String() {
		t.Fatalf("DecodeDecimalBounded(bitlen=65536) mismatch (len=%d vs %d)", len(gotCap), len(exactCapVal.String()))
	}

	// 4. Over cap bitlen=65537 -> rejected immediately with ErrDecimalCapExceeded.
	var overHdr [fibc.HeaderSize]byte
	copy(overHdr[0:4], fibc.Magic)
	binary.LittleEndian.PutUint32(overHdr[4:8], fibc.Version)
	binary.LittleEndian.PutUint64(overHdr[8:16], 94401)
	binary.LittleEndian.PutUint64(overHdr[16:24], 65537)
	_, err = DecodeDecimalBounded(bytes.NewReader(overHdr[:]))
	if !errors.Is(err, ErrDecimalCapExceeded) || ErrorCodeOf(err) != config.ErrUsage {
		t.Fatalf("DecodeDecimalBounded(bitlen=65537) got (%v, code=%s), want ErrDecimalCapExceeded / ERR_USAGE", err, ErrorCodeOf(err))
	}
}

func TestInspectStreamRespectsCanceledContext(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	var f0 bytes.Buffer
	_ = fibc.EncodeFrame(&f0, 0, big.NewInt(0))
	_, err := InspectStream(ctx, bytes.NewReader(f0.Bytes()), InspectOptions{Timeout: 5 * time.Second})
	if !errors.Is(err, context.Canceled) || ErrorCodeOf(err) != config.ErrCanceled {
		t.Fatalf("canceled InspectStream got (%v, code=%s), want context.Canceled / ERR_CANCELED", err, ErrorCodeOf(err))
	}
}

func TestInspectStreamTracksTrueLastFrameBeyond200FramesAndComputesResiduesOnce(t *testing.T) {
	t.Parallel()

	// Build a 250-frame synthetic FIBC stream: F(0)..F(249).
	var stream bytes.Buffer
	a, b := big.NewInt(0), big.NewInt(1)
	var lastFrameRaw []byte
	for n := uint64(0); n < 250; n++ {
		var frameBuf bytes.Buffer
		if err := fibc.EncodeFrame(&frameBuf, n, a); err != nil {
			t.Fatalf("EncodeFrame(%d): %v", n, err)
		}
		stream.Write(frameBuf.Bytes())
		if n == 249 {
			lastFrameRaw = append([]byte(nil), frameBuf.Bytes()...)
		}
		next := new(big.Int).Add(a, b)
		a, b = b, next
	}
	wantLastSum := sha256.Sum256(lastFrameRaw)
	wantLastSHA := hex.EncodeToString(wantLastSum[:])

	resp, err := InspectStream(t.Context(), bytes.NewReader(stream.Bytes()), InspectOptions{
		Page:     1,
		PageSize: 200,
	})
	if err != nil {
		t.Fatalf("InspectStream(250 frames): %v", err)
	}
	if resp.TotalFrames != 250 || len(resp.Frames) != 200 {
		t.Fatalf("got total=%d pageFrames=%d, want 250/200", resp.TotalFrames, len(resp.Frames))
	}
	if resp.LastFrame == nil {
		t.Fatalf("expected LastFrame != nil for 250-frame stream")
	}
	if resp.LastFrame.N != "249" {
		t.Fatalf("LastFrame.N = %q, want \"249\"", resp.LastFrame.N)
	}
	if resp.LastFrame.SHA256 != wantLastSHA {
		t.Fatalf("LastFrame.SHA256 = %q, want %q", resp.LastFrame.SHA256, wantLastSHA)
	}
	if !resp.LastFrame.BinetOK {
		t.Fatalf("expected LastFrame.BinetOK == true")
	}
}
