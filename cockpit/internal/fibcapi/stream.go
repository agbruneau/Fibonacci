package fibcapi

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"math/bits"
	"strconv"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/tests/fibc"
)

const (
	// DefaultMaxFrames is the strict multi-frame cap (0..100000 inclusive = 100 001 frames).
	DefaultMaxFrames = 100_001
	// DefaultPage is the 1-based default page index for InspectStream.
	DefaultPage = 1
	// DefaultPageSize is the default and maximum number of frames returned per page.
	DefaultPageSize = 200
	// MaxPageSize is the hard upper bound on frames returned in one InspectStream response.
	MaxPageSize = 200
	// ProgressInterval is the cadence at which OnProgress is invoked during streaming.
	ProgressInterval = 250 * time.Millisecond
	// MaxDecimalBitlen is the strict bitlen cap for DecodeDecimalBounded (PRD P3, FR-PLAY-06).
	MaxDecimalBitlen uint64 = 65536
)

// ErrInvalidFilter indicates an invalid FilterN parameter in InspectOptions.
var ErrInvalidFilter = errors.New("fibcapi: invalid filter_n value")

// ProgressInfo reports live O(1)-RAM streaming inspection progress.
type ProgressInfo struct {
	BytesStreamed   uint64
	FramesValidated int
}

// InspectOptions configures InspectStream bounds, pagination, filtering, and progress callbacks.
type InspectOptions struct {
	Precision            int
	Page                 int
	PageSize             int
	FilterN              string
	MaxDecompressedBytes int64
	MaxFrames            int
	Timeout              time.Duration
	OnProgress           func(ProgressInfo)
}

type progressReader struct {
	r          io.Reader
	bytesRead  uint64
	framesDone *int
	onProgress func(ProgressInfo)
	interval   time.Duration
	lastEmit   time.Time
	emitCount  int
	lastBytes  uint64
	lastFrames int
}

func (pr *progressReader) Read(p []byte) (int, error) {
	n, err := pr.r.Read(p)
	if n > 0 {
		pr.bytesRead += uint64(n)
		pr.maybeEmit(false)
	}
	return n, err
}

func (pr *progressReader) maybeEmit(force bool) {
	if pr.onProgress == nil {
		return
	}
	frames := *pr.framesDone
	if !force {
		if time.Since(pr.lastEmit) < pr.interval {
			return
		}
	} else if pr.emitCount > 0 && pr.bytesRead == pr.lastBytes && frames == pr.lastFrames {
		return
	}
	pr.lastEmit = time.Now()
	pr.emitCount++
	pr.lastBytes = pr.bytesRead
	pr.lastFrames = frames
	pr.onProgress(ProgressInfo{
		BytesStreamed:   pr.bytesRead,
		FramesValidated: frames,
	})
}

func parseFIBCFrameHeader(hdr *[fibc.HeaderSize]byte) (n, bitlen, numLimbs, payloadBytes, byteCount uint64, err error) {
	if string(hdr[0:4]) != fibc.Magic {
		return 0, 0, 0, 0, 0, fmt.Errorf("%w: invalid magic %q (want %q)", ErrVerifyFailed, string(hdr[0:4]), fibc.Magic)
	}
	ver := binary.LittleEndian.Uint32(hdr[4:8])
	if ver != fibc.Version {
		return 0, 0, 0, 0, 0, fmt.Errorf("%w: unsupported version %d (want %d)", ErrVerifyFailed, ver, fibc.Version)
	}
	n = binary.LittleEndian.Uint64(hdr[8:16])
	bitlen = binary.LittleEndian.Uint64(hdr[16:24])
	if (bitlen == 0) != (n == 0) {
		return 0, 0, 0, 0, 0, fmt.Errorf("%w: invalid header invariant n=%d bitlen=%d (bitlen==0 iff n==0)", ErrVerifyFailed, n, bitlen)
	}
	if bitlen > 0 {
		numLimbs = (bitlen-1)/64 + 1
	}
	hi, pBytes := bits.Mul64(numLimbs, 8)
	total, carry := bits.Add64(fibc.HeaderSize, pBytes, 0)
	if hi != 0 || carry != 0 {
		return 0, 0, 0, 0, 0, fmt.Errorf("%w: frame size overflow for bitlen=%d (numLimbs=%d)", ErrVerifyFailed, bitlen, numLimbs)
	}
	return n, bitlen, numLimbs, pBytes, total, nil
}

func parseStrictUint64(s string) (uint64, error) {
	if len(s) == 0 {
		return 0, ErrInvalidFilter
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return 0, fmt.Errorf("%w: %q must match ^[0-9]+$", ErrInvalidFilter, s)
		}
	}
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: %q: %w", ErrInvalidFilter, s, err)
	}
	return v, nil
}

// InspectStream streams and validates a single-frame or multi-frame FIBC v1
// stream (raw .fibc or pure-Go .fibc.zst) in O(1) RAM using a fixed 64 KiB
// buffer. It enforces decompression size, timeout, and frame count caps,
// computes exact stream SHA-256, checks Binet bitlen bounds and all 8 default
// challenge primes, formats sci O(1) at the requested precision, paginates
// returned frames (<= 200 per page), and notifies opts.OnProgress every 250 ms.
func InspectStream(ctx context.Context, r io.Reader, opts InspectOptions) (config.FibcInspectResponse, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if r == nil {
		return config.FibcInspectResponse{}, fmt.Errorf("%w: nil input reader", ErrInvalidFormat)
	}

	precision := opts.Precision
	if precision == 0 {
		precision = DefaultSciPrecision
	}
	if err := ValidateSciPrecision(precision); err != nil {
		return config.FibcInspectResponse{}, err
	}

	page := opts.Page
	if page <= 0 {
		page = DefaultPage
	}
	pageSize := opts.PageSize
	if pageSize <= 0 {
		pageSize = DefaultPageSize
	}
	if pageSize > MaxPageSize {
		pageSize = MaxPageSize
	}

	var (
		hasFilter bool
		filterN   uint64
	)
	if opts.FilterN != "" {
		v, err := parseStrictUint64(opts.FilterN)
		if err != nil {
			return config.FibcInspectResponse{}, err
		}
		hasFilter = true
		filterN = v
	}

	maxBytes := opts.MaxDecompressedBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxDecompressedBytes
	}
	maxFrames := opts.MaxFrames
	if maxFrames <= 0 {
		maxFrames = DefaultMaxFrames
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultInspectTimeout
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	rawBuf := bufio.NewReaderSize(&ctxReader{ctx: ctx, r: r}, StreamBufferSize)
	peek, peekErr := rawBuf.Peek(len(ZstdMagic))
	if peekErr != nil && !errors.Is(peekErr, io.EOF) {
		if errors.Is(peekErr, ErrTimeout) || errors.Is(peekErr, context.Canceled) {
			return config.FibcInspectResponse{}, peekErr
		}
		return config.FibcInspectResponse{}, fmt.Errorf("%w: peeking stream header: %w", ErrVerifyFailed, peekErr)
	}

	compressedZst := IsZstdPrefix(peek)
	var source io.Reader = rawBuf
	if compressedZst {
		dec, err := newZstdDecoder(rawBuf)
		if err != nil {
			return config.FibcInspectResponse{}, fmt.Errorf("%w: creating zstd decoder: %w", ErrVerifyFailed, err)
		}
		defer dec.Close()
		source = dec
	}

	bounded := &boundedLimitReader{
		ctx:      ctx,
		r:        source,
		maxBytes: maxBytes,
	}

	var (
		totalFrames   int
		matchedFrames int
		totalBytes    uint64
	)

	pr := &progressReader{
		r:          bounded,
		framesDone: &totalFrames,
		onProgress: opts.OnProgress,
		interval:   ProgressInterval,
		lastEmit:   time.Now(),
	}

	streamHash := sha256.New()
	streamReader := bufio.NewReaderSize(io.TeeReader(pr, streamHash), StreamBufferSize)

	startIdx := (page - 1) * pageSize
	endIdx := startIdx + pageSize
	pageFrames := make([]config.FibcFrameDTO, 0, min(pageSize, 16))

	var (
		lastSummary      fibc.FrameSummary
		lastHdr          [fibc.HeaderSize]byte
		lastOffPageF0    bool
		lastInPageFrame  *config.FibcFrameDTO
		hasLastFrameInfo bool
	)

	var hdr [fibc.HeaderSize]byte
	for {
		nh, err := io.ReadFull(streamReader, hdr[:])
		if err != nil {
			if nh == 0 && errors.Is(err, io.EOF) {
				break
			}
			return config.FibcInspectResponse{}, classifyStreamErr(err, fmt.Sprintf("truncated FIBC header (%d/%d bytes)", nh, fibc.HeaderSize))
		}

		frameIndex := totalFrames
		if frameIndex+1 > maxFrames {
			return config.FibcInspectResponse{}, fmt.Errorf("%w: stream contains more than %d frames", ErrTooManyFrames, maxFrames)
		}

		n, bitlen, numLimbs, payloadBytes, byteCount, err := parseFIBCFrameHeader(&hdr)
		if err != nil {
			return config.FibcInspectResponse{}, fmt.Errorf("frame %d: %w", frameIndex, err)
		}

		if payloadBytes > uint64(math.MaxInt64) || byteCount > uint64(maxBytes) || totalBytes+byteCount > uint64(maxBytes) {
			return config.FibcInspectResponse{}, fmt.Errorf("%w: frame %d declared size %d exceeds limit %d", ErrUploadTooLarge, frameIndex, totalBytes+byteCount, maxBytes)
		}

		matches := !hasFilter || n == filterN
		inPage := matches && matchedFrames >= startIdx && matchedFrames < endIdx
		if matches {
			matchedFrames++
		}

		var summary fibc.FrameSummary
		offPageF0 := false
		if numLimbs == 0 && !inPage {
			// Fast path for off-page F(0) frames (24-byte header already validated and hashed into streamHash).
			offPageF0 = true
			summary = fibc.FrameSummary{
				N:         n,
				Bitlen:    bitlen,
				NumLimbs:  0,
				ByteCount: byteCount,
			}
		} else {
			frameReader := io.MultiReader(
				bytes.NewReader(hdr[:]),
				io.LimitReader(streamReader, int64(payloadBytes)),
			)
			var primes []uint64
			if inPage {
				primes = fibc.DefaultPrimes[:]
			}
			summary, err = fibc.ValidateFrame(frameReader, primes)
			if err != nil {
				return config.FibcInspectResponse{}, classifyStreamErr(err, fmt.Sprintf("frame %d (n=%d)", frameIndex, n))
			}
		}

		totalFrames++
		totalBytes += byteCount

		lastSummary = summary
		lastHdr = hdr
		lastOffPageF0 = offPageF0
		hasLastFrameInfo = true

		if inPage {
			dto, err := buildFrameDTO(summary, precision)
			if err != nil {
				return config.FibcInspectResponse{}, fmt.Errorf("frame %d (n=%d): %w", frameIndex, n, err)
			}
			pageFrames = append(pageFrames, dto)
			dtoCopy := dto
			lastInPageFrame = &dtoCopy
		} else {
			lastInPageFrame = nil
		}

		pr.maybeEmit(false)
	}

	if totalFrames == 0 {
		return config.FibcInspectResponse{}, fmt.Errorf("%w: empty FIBC stream (0 frames)", ErrVerifyFailed)
	}

	// Emit final progress update so fast streams still trigger the callback once with exact totals.
	pr.maybeEmit(true)

	var lastFrameDTO *config.FibcFrameDTO
	if lastInPageFrame != nil {
		lastFrameDTO = lastInPageFrame
	} else if hasLastFrameInfo {
		if lastOffPageF0 {
			lastSummary.SHA256 = sha256.Sum256(lastHdr[:])
		}
		dto, err := buildFrameDTO(lastSummary, precision)
		if err != nil {
			return config.FibcInspectResponse{}, fmt.Errorf("last frame (n=%d): %w", lastSummary.N, err)
		}
		lastFrameDTO = &dto
	}

	var sum [32]byte
	streamHash.Sum(sum[:0])

	return config.FibcInspectResponse{
		CompressedZst: compressedZst,
		MultiFrame:    totalFrames > 1,
		TotalFrames:   totalFrames,
		StreamSHA256:  hex.EncodeToString(sum[:]),
		Page:          page,
		PageSize:      pageSize,
		Frames:        pageFrames,
		LastFrame:     lastFrameDTO,
	}, nil
}

func classifyStreamErr(err error, contextMsg string) error {
	switch {
	case errors.Is(err, ErrUploadTooLarge):
		return err
	case errors.Is(err, ErrTimeout), errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%w: %s: %w", ErrTimeout, contextMsg, err)
	case errors.Is(err, context.Canceled):
		return err
	case errors.Is(err, ErrVerifyFailed):
		return fmt.Errorf("%s: %w", contextMsg, err)
	default:
		return fmt.Errorf("%w: %s: %w", ErrVerifyFailed, contextMsg, err)
	}
}

func buildFrameDTO(summary fibc.FrameSummary, precision int) (config.FibcFrameDTO, error) {
	sci, err := FormatSciFromWindow(summary.Bitlen, summary.TopLimbs, precision)
	if err != nil {
		return config.FibcFrameDTO{}, err
	}

	minBits, maxBits := fibc.ExpectedBitlenBounds(summary.N)
	binetOK := summary.Bitlen >= minBits && summary.Bitlen <= maxBits

	topLimbs := make([]string, len(summary.TopLimbs))
	for i, limb := range summary.TopLimbs {
		topLimbs[i] = config.FormatUint64Hex(limb)
	}

	// Compute per-prime expected modular residues once so the UI can display green/red status per challenge prime.
	var residues []config.ResidueCheckDTO
	if len(summary.Residues) == len(fibc.DefaultPrimes) {
		residues = make([]config.ResidueCheckDTO, len(fibc.DefaultPrimes))
		for i, p := range fibc.DefaultPrimes {
			expected, _ := fibc.FastDoublingModPairUint64(summary.N, p)
			actual := summary.Residues[i]
			residues[i] = config.ResidueCheckDTO{
				Prime:    config.FormatUint64Decimal(p),
				Actual:   config.FormatUint64Decimal(actual),
				Expected: config.FormatUint64Decimal(expected),
				OK:       actual == expected,
			}
		}
	}

	return config.FibcFrameDTO{
		N:         config.FormatUint64Decimal(summary.N),
		Bitlen:    config.FormatUint64Decimal(summary.Bitlen),
		NumLimbs:  config.FormatUint64Decimal(summary.NumLimbs),
		ByteCount: config.FormatUint64Decimal(summary.ByteCount),
		SHA256:    hex.EncodeToString(summary.SHA256[:]),
		Low64:     config.FormatUint64Hex(summary.Low64),
		TopLimbs:  topLimbs,
		Sci:       sci,
		BinetOK:   binetOK,
		BinetBounds: config.BinetBoundsDTO{
			MinBitlen: config.FormatUint64Decimal(minBits),
			MaxBitlen: config.FormatUint64Decimal(maxBits),
		},
		Residues: residues,
	}, nil
}

// DecodeDecimalBounded decodes a single FIBC v1 frame (raw or zstd) to its
// exact base-10 decimal string strictly when bitlen <= 65536 (MaxDecimalBitlen).
// For F(0) (bitlen == 0) it returns "0". Any frame with bitlen > 65536 is
// rejected immediately after reading the 24-byte header without allocating limbs.
func DecodeDecimalBounded(r io.Reader) (string, error) {
	if r == nil {
		return "", fmt.Errorf("%w: nil input reader", ErrInvalidFormat)
	}

	const maxBoundedFrameBytes int64 = fibc.HeaderSize + int64(MaxDecimalBitlen/64)*8

	br := bufio.NewReaderSize(r, 4096)
	peek, peekErr := br.Peek(len(ZstdMagic))
	if peekErr != nil && !errors.Is(peekErr, io.EOF) {
		return "", fmt.Errorf("%w: peeking header: %w", ErrVerifyFailed, peekErr)
	}

	var src io.Reader = br
	if IsZstdPrefix(peek) {
		dec, err := newZstdDecoder(br)
		if err != nil {
			return "", fmt.Errorf("%w: creating zstd decoder: %w", ErrVerifyFailed, err)
		}
		defer dec.Close()
		src = &boundedLimitReader{
			ctx:      context.Background(),
			r:        dec,
			maxBytes: maxBoundedFrameBytes,
		}
	}

	var hdr [fibc.HeaderSize]byte
	nh, err := io.ReadFull(src, hdr[:])
	if err != nil {
		if errors.Is(err, ErrUploadTooLarge) {
			return "", fmt.Errorf("%w: compressed frame exceeds bounded decimal size", ErrDecimalCapExceeded)
		}
		return "", fmt.Errorf("%w: truncated FIBC header (%d/%d bytes): %w", ErrVerifyFailed, nh, fibc.HeaderSize, err)
	}

	_, bitlen, _, _, _, err := parseFIBCFrameHeader(&hdr)
	if err != nil {
		return "", err
	}
	if bitlen > MaxDecimalBitlen {
		return "", fmt.Errorf("%w: bitlen=%d > %d", ErrDecimalCapExceeded, bitlen, MaxDecimalBitlen)
	}

	_, val, _, err := fibc.ReadBigInt(io.MultiReader(bytes.NewReader(hdr[:]), src))
	if err != nil {
		return "", fmt.Errorf("%w: decoding bounded frame: %w", ErrVerifyFailed, err)
	}
	if val.Sign() == 0 {
		return "0", nil
	}
	return val.String(), nil
}
