package fibcapi

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/klauspost/compress/zstd"
)

const (
	// DefaultMaxDecompressedBytes is the strict anti-bomb decompression limit (2 GiB).
	DefaultMaxDecompressedBytes int64 = 2 << 30
	// DefaultInspectTimeout is the default streaming inspection / decompression timeout.
	DefaultInspectTimeout = 60 * time.Second
	// StreamBufferSize is the fixed 64 KiB streaming I/O buffer size (NFR-MEM-01).
	StreamBufferSize = 64 * 1024
	// maxZstdWindowBytes caps decoder window memory to keep RSS strictly below 128 MiB.
	maxZstdWindowBytes uint64 = 32 << 20
)

// ZstdMagic is the RFC 8878 zstandard frame magic prefix.
var ZstdMagic = [4]byte{0x28, 0xB5, 0x2F, 0xFD}

// IsZstdPrefix reports whether b begins with the 4-byte RFC 8878 zstd magic.
func IsZstdPrefix(b []byte) bool {
	return len(b) >= len(ZstdMagic) && bytes.Equal(b[:4], ZstdMagic[:])
}

// newZstdDecoder constructs a low-memory single-threaded pure-Go zstd streaming decoder.
func newZstdDecoder(r io.Reader) (*zstd.Decoder, error) {
	return zstd.NewReader(
		r,
		zstd.WithDecoderLowmem(true),
		zstd.WithDecoderConcurrency(1),
		zstd.WithDecoderMaxWindow(maxZstdWindowBytes),
	)
}

// ctxReader wraps an io.Reader and aborts reads as soon as ctx is canceled or times out.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c *ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return 0, fmt.Errorf("%w: %w", ErrTimeout, err)
		}
		return 0, err
	}
	n, err := c.r.Read(p)
	if err != nil && c.ctx.Err() != nil {
		if errors.Is(c.ctx.Err(), context.DeadlineExceeded) {
			return n, fmt.Errorf("%w: %w", ErrTimeout, c.ctx.Err())
		}
		return n, c.ctx.Err()
	}
	return n, err
}

// boundedLimitReader enforces a strict byte cap maxBytes on reads from r.
// Reading even 1 byte past maxBytes immediately returns ErrUploadTooLarge.
type boundedLimitReader struct {
	ctx       context.Context
	r         io.Reader
	maxBytes  int64
	readBytes int64
}

func (b *boundedLimitReader) Read(p []byte) (int, error) {
	if err := b.ctx.Err(); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return 0, fmt.Errorf("%w: %w", ErrTimeout, err)
		}
		return 0, err
	}
	if b.readBytes >= b.maxBytes {
		// Probe 1 byte to distinguish exact-size EOF from overflow.
		var probe [1]byte
		n, err := b.r.Read(probe[:])
		if n > 0 {
			return 0, fmt.Errorf("%w: exceeded %d bytes", ErrUploadTooLarge, b.maxBytes)
		}
		if err != nil {
			return 0, err
		}
		return 0, nil
	}

	remaining := b.maxBytes - b.readBytes
	if int64(len(p)) > remaining+1 {
		p = p[:remaining+1]
	}
	n, err := b.r.Read(p)
	if int64(n) > remaining {
		b.readBytes = b.maxBytes + 1
		return int(remaining), fmt.Errorf("%w: exceeded %d bytes", ErrUploadTooLarge, b.maxBytes)
	}
	b.readBytes += int64(n)
	return n, err
}

// DecompressZstdToFile streams a pure-Go zstd-compressed stream from src into
// dstPath using a fixed 64 KiB buffer, enforcing maxBytes (default 2 GiB) and
// a 60 s default timeout. If decompression fails or exceeds maxBytes, any
// partial output file is removed before returning.
func DecompressZstdToFile(ctx context.Context, src io.Reader, dstPath string, maxBytes int64) (written int64, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if src == nil {
		return 0, fmt.Errorf("%w: nil zstd source reader", ErrInvalidFormat)
	}
	if dstPath == "" {
		return 0, fmt.Errorf("%w: empty destination path", ErrInvalidFileID)
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxDecompressedBytes
	}

	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, DefaultInspectTimeout)
		defer cancel()
	}

	br := bufio.NewReaderSize(&ctxReader{ctx: ctx, r: src}, StreamBufferSize)
	peek, peekErr := br.Peek(len(ZstdMagic))
	if peekErr != nil && !errors.Is(peekErr, io.EOF) {
		if errors.Is(peekErr, ErrTimeout) || errors.Is(peekErr, context.Canceled) {
			return 0, peekErr
		}
		return 0, fmt.Errorf("%w: peeking zstd header: %w", ErrInvalidFormat, peekErr)
	}
	if !IsZstdPrefix(peek) {
		return 0, fmt.Errorf("%w: input does not have RFC 8878 zstd magic", ErrInvalidFormat)
	}

	dec, err := newZstdDecoder(br)
	if err != nil {
		return 0, fmt.Errorf("%w: creating zstd decoder: %w", ErrVerifyFailed, err)
	}
	defer dec.Close()

	dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, fmt.Errorf("fibcapi: creating destination %q: %w", dstPath, err)
	}

	success := false
	defer func() {
		if !success {
			_ = dst.Close()
			_ = os.Remove(dstPath)
		}
	}()

	limited := &boundedLimitReader{
		ctx:      ctx,
		r:        dec,
		maxBytes: maxBytes,
	}
	buf := make([]byte, StreamBufferSize)
	n, copyErr := io.CopyBuffer(dst, limited, buf)
	if copyErr != nil {
		if errors.Is(copyErr, ErrUploadTooLarge) || errors.Is(copyErr, ErrTimeout) || errors.Is(copyErr, context.Canceled) {
			return 0, copyErr
		}
		return 0, fmt.Errorf("%w: decompressing zstd stream: %w", ErrVerifyFailed, copyErr)
	}

	if closeErr := dst.Close(); closeErr != nil {
		return 0, fmt.Errorf("fibcapi: closing destination %q: %w", dstPath, closeErr)
	}
	success = true
	return n, nil
}
