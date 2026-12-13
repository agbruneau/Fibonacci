package cli

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/fibc"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/oracle"
)

const (
	maxFibCPUParityN     uint64 = 100_000_000
	fibCPUWaitDelay             = 5 * time.Second
	maxFibCPUStderrBytes        = 64 * 1024
)

var (
	errFibCPUNotFound  = errors.New("fibcalc binary not found")
	errParityLimitOver = errors.New("invalid --parity target")
)

// VerifyFIBCItem represents one verified frame entry in verify --json FIBC-v1 output.
type VerifyFIBCItem struct {
	N      uint64 `json:"n"`
	Bitlen uint64 `json:"bitlen"`
	SHA256 string `json:"sha256"`
	Sci    string `json:"sci"`
}

// VerifyFIBCResult is the canonical schema_version=1 JSON payload for FIBC-v1 verify.
type VerifyFIBCResult struct {
	SchemaVersion        int              `json:"schema_version"`
	Command              string           `json:"command"`
	File                 string           `json:"file"`
	Format               string           `json:"format"`
	FrameCount           int              `json:"frame_count"`
	Verified             bool             `json:"verified"`
	ChallengePrimesCount int              `json:"challenge_primes_count"`
	FibCPUCrossCheck     *bool            `json:"fibcpu_cross_check"`
	ParityOK             *bool            `json:"parity_ok"`
	Items                []VerifyFIBCItem `json:"items"`
	VerifyMS             float64          `json:"verify_ms"`
}

// VerifyFIBSResult is the canonical schema_version=1 JSON payload for FIBS-v1 verify.
type VerifyFIBSResult struct {
	SchemaVersion  int     `json:"schema_version"`
	Command        string  `json:"command"`
	File           string  `json:"file"`
	Format         string  `json:"format"`
	Start          uint64  `json:"start"`
	End            uint64  `json:"end"`
	Count          uint64  `json:"count"`
	Precision      uint8   `json:"precision"`
	MantissaBytes  uint8   `json:"mantissa_bytes"`
	SHA256FooterOK bool    `json:"sha256_footer_ok"`
	Verified       bool    `json:"verified"`
	VerifyMS       float64 `json:"verify_ms"`
}

// VerifyFIBMResult is the canonical schema_version=1 JSON payload for FIBM-v1 verify.
type VerifyFIBMResult struct {
	SchemaVersion  int     `json:"schema_version"`
	Command        string  `json:"command"`
	File           string  `json:"file"`
	Format         string  `json:"format"`
	Start          uint64  `json:"start"`
	End            uint64  `json:"end"`
	Count          uint64  `json:"count"`
	ModulusID      uint8   `json:"modulus_id"`
	ModulusValue   uint64  `json:"modulus_value"`
	WordBytes      uint8   `json:"word_bytes"`
	SHA256FooterOK bool    `json:"sha256_footer_ok"`
	Verified       bool    `json:"verified"`
	VerifyMS       float64 `json:"verify_ms"`
}

func runVerify(ctx context.Context, cfg VerifyConfig, stdout, stderr io.Writer) int {
	if ctx.Err() != nil {
		RenderError(stderr, "canceled")
		return ExitCanceled
	}
	start := time.Now()

	f, code, msg := openVerifyInput(cfg.File)
	if msg != "" {
		RenderError(stderr, msg)
		return code
	}
	defer func() { _ = f.Close() }()

	br := bufio.NewReaderSize(f, 256*1024)
	magic, mErr := peekVerifyMagic(br)
	if mErr != nil {
		RenderError(stderr, mErr.Error())
		return ExitInfra
	}

	kind := detectVerifyKind(cfg.File, magic)
	if kind == "fibs" || kind == "fibm" {
		if cfg.PrecisionSet {
			RenderError(stderr, fmt.Sprintf("invalid options: --precision is forbidden on .%s files", kind))
			return ExitUsage
		}
		if cfg.Parity {
			RenderError(stderr, fmt.Sprintf("invalid options: --parity is forbidden on .%s files", kind))
			return ExitUsage
		}
	}

	if !cfg.Quiet {
		RenderProgress(stderr, fmt.Sprintf("verifying %s", cfg.File))
	}

	switch magic {
	case fibc.FIBSMagic:
		return runVerifyFIBS(ctx, cfg, br, start, stdout, stderr)
	case fibc.FIBMMagic:
		return runVerifyFIBM(ctx, cfg, br, start, stdout, stderr)
	default:
		return runVerifyFIBC(ctx, cfg, br, start, stdout, stderr)
	}
}

func openVerifyInput(path string) (f *os.File, code int, msg string) {
	info, sErr := os.Stat(path)
	if sErr != nil {
		if errors.Is(sErr, os.ErrNotExist) {
			return nil, ExitUsage, fmt.Sprintf("invalid verify path %q: %v", path, sErr)
		}
		return nil, ExitInfra, fmt.Sprintf("cannot read %q: %v", path, sErr)
	}
	if info.IsDir() {
		return nil, ExitInfra, fmt.Sprintf("cannot verify directory %q", path)
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ExitUsage, fmt.Sprintf("invalid verify path %q: %v", path, err)
		}
		return nil, ExitInfra, fmt.Sprintf("cannot open %q: %v", path, err)
	}
	return f, ExitOK, ""
}

func peekVerifyMagic(br *bufio.Reader) (string, error) {
	prefix, err := br.Peek(4)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return string(prefix), nil
}

func detectVerifyKind(path, magic string) string {
	if magic == fibc.FIBSMagic {
		return "fibs"
	}
	if magic == fibc.FIBMMagic {
		return "fibm"
	}
	lower := strings.ToLower(path)
	if strings.HasSuffix(lower, ".fibs") {
		return "fibs"
	}
	if strings.HasSuffix(lower, ".fibm") {
		return "fibm"
	}
	return "fibc"
}

func mapVerifyStreamError(ctx context.Context, err error) (code int, msg string) {
	if errors.Is(err, errParityLimitOver) {
		return ExitUsage, err.Error()
	}
	if (ctx != nil && ctx.Err() != nil) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return ExitCanceled, "canceled"
	}
	if errors.Is(err, fibc.ErrInvalidFormat) {
		return ExitVerify, "verification failed: " + err.Error()
	}
	return ExitInfra, err.Error()
}

func runVerifyFIBS(ctx context.Context, cfg VerifyConfig, r io.Reader, start time.Time, stdout, stderr io.Writer) int {
	sum, err := fibc.ValidateFIBS(ctx, r)
	if err != nil {
		code, msg := mapVerifyStreamError(ctx, err)
		RenderError(stderr, msg)
		return code
	}
	res := VerifyFIBSResult{
		SchemaVersion:  SchemaVersion,
		Command:        "verify",
		File:           cfg.File,
		Format:         "FIBS-v1",
		Start:          sum.Header.Start,
		End:            sum.Header.End,
		Count:          sum.Count,
		Precision:      sum.Header.Precision,
		MantissaBytes:  sum.Header.MantissaBytes,
		SHA256FooterOK: sum.SHA256FooterOK,
		Verified:       true,
		VerifyMS:       elapsedMS(start),
	}
	return renderVerifyResult(cfg.JSON, stdout, stderr, res, fmt.Sprintf(
		"FIBS-v1 OK file=%s range=%d..%d count=%d P=%d sha256=%s\n",
		cfg.File, res.Start, res.End, res.Count, res.Precision, sum.SHA256Footer,
	))
}

func runVerifyFIBM(ctx context.Context, cfg VerifyConfig, r io.Reader, start time.Time, stdout, stderr io.Writer) int {
	sum, err := fibc.ValidateFIBM(ctx, r)
	if err != nil {
		code, msg := mapVerifyStreamError(ctx, err)
		RenderError(stderr, msg)
		return code
	}
	res := VerifyFIBMResult{
		SchemaVersion:  SchemaVersion,
		Command:        "verify",
		File:           cfg.File,
		Format:         "FIBM-v1",
		Start:          sum.Header.Start,
		End:            sum.Header.End,
		Count:          sum.Count,
		ModulusID:      sum.Header.ModulusID,
		ModulusValue:   sum.Header.ModulusValue,
		WordBytes:      sum.Header.WordBytes,
		SHA256FooterOK: sum.SHA256FooterOK,
		Verified:       true,
		VerifyMS:       elapsedMS(start),
	}
	return renderVerifyResult(cfg.JSON, stdout, stderr, res, fmt.Sprintf(
		"FIBM-v1 OK file=%s range=%d..%d count=%d mod_id=%d mod=%d word=%d sha256=%s\n",
		cfg.File, res.Start, res.End, res.Count, res.ModulusID, res.ModulusValue, res.WordBytes, sum.SHA256Footer,
	))
}

func runVerifyFIBC(ctx context.Context, cfg VerifyConfig, r io.Reader, start time.Time, stdout, stderr io.Writer) int {
	precision := cfg.Precision
	if precision == 0 {
		precision = DefaultSciPrecision
	}
	primes, pErr := oracle.SampleChallengePrimes(oracle.ChallengePrimeCount)
	if pErr != nil {
		RenderError(stderr, pErr.Error())
		return ExitInfra
	}

	var onHeader func(fibc.Header) error
	if cfg.Parity {
		onHeader = func(h fibc.Header) error {
			if h.N > maxFibCPUParityN {
				return fmt.Errorf("%w: N=%d exceeds max %d", errParityLimitOver, h.N, maxFibCPUParityN)
			}
			return nil
		}
	}

	frames, _, err := fibc.ValidateFIBCStreamAuto(ctx, r, primes, onHeader)
	if err != nil {
		code, msg := mapVerifyStreamError(ctx, err)
		RenderError(stderr, msg)
		return code
	}

	items, maxN, vCode, vMsg := verifyFIBCFramesAgainstOracle(frames, primes, precision)
	if vMsg != "" {
		RenderError(stderr, vMsg)
		return vCode
	}

	if cfg.Parity && maxN > maxFibCPUParityN {
		RenderError(stderr, fmt.Sprintf("invalid --parity target: N=%d exceeds max %d", maxN, maxFibCPUParityN))
		return ExitUsage
	}

	cross, parityOK, pCode, pMsg := crossCheckFIBCWithFibCPU(ctx, cfg, frames, maxN)
	if pMsg != "" {
		RenderError(stderr, pMsg)
		return pCode
	}

	res := VerifyFIBCResult{
		SchemaVersion:        SchemaVersion,
		Command:              "verify",
		File:                 cfg.File,
		Format:               "FIBC-v1",
		FrameCount:           len(items),
		Verified:             true,
		ChallengePrimesCount: len(primes),
		FibCPUCrossCheck:     cross,
		ParityOK:             parityOK,
		Items:                items,
		VerifyMS:             elapsedMS(start),
	}
	last := items[len(items)-1]
	return renderVerifyResult(cfg.JSON, stdout, stderr, res, fmt.Sprintf(
		"FIBC-v1 OK file=%s frames=%d last_n=%d bitlen=%d sci=%s sha256=%s\n",
		cfg.File, res.FrameCount, last.N, last.Bitlen, last.Sci, last.SHA256,
	))
}

func verifyFIBCFramesAgainstOracle(
	frames []fibc.Summary,
	primes []uint64,
	precision int,
) (items []VerifyFIBCItem, maxN uint64, code int, msg string) {
	items = make([]VerifyFIBCItem, 0, len(frames))
	for _, s := range frames {
		if s.N > maxN {
			maxN = s.N
		}
		wantBL, wantSci, bErr := oracle.ExpectedBitLenAndSci(s.N, precision)
		if bErr != nil {
			return nil, 0, ExitInfra, bErr.Error()
		}
		if s.Bitlen != wantBL {
			return nil, 0, ExitVerify, fmt.Sprintf("verification failed: bitlen mismatch for n=%d: got %d, want %d", s.N, s.Bitlen, wantBL)
		}
		fileSci, sErr := fibc.FormatScientificFromTopLimbs(s.Bitlen, s.TopLimbs, precision)
		if sErr != nil {
			return nil, 0, ExitVerify, "verification failed: " + sErr.Error()
		}
		if fileSci != wantSci {
			return nil, 0, ExitVerify, fmt.Sprintf("verification failed: sci mismatch for n=%d: got %q, want %q", s.N, fileSci, wantSci)
		}
		if len(s.Residues) != len(primes) {
			return nil, 0, ExitInfra, fmt.Sprintf("residue count mismatch: got %d, want %d", len(s.Residues), len(primes))
		}
		for i, p := range primes {
			wantFn := oracle.FastDoublingModUint64(s.N, p)
			if s.Residues[i] != wantFn {
				return nil, 0, ExitVerify, fmt.Sprintf("verification failed: challenge residue mismatch on prime[%d]=%d for n=%d: got %d, want %d",
					i, p, s.N, s.Residues[i], wantFn)
			}
		}
		items = append(items, VerifyFIBCItem{
			N:      s.N,
			Bitlen: s.Bitlen,
			SHA256: s.SHA256,
			Sci:    fileSci,
		})
	}
	return items, maxN, ExitOK, ""
}

func crossCheckFIBCWithFibCPU(
	ctx context.Context,
	cfg VerifyConfig,
	frames []fibc.Summary,
	maxN uint64,
) (cross, parity *bool, code int, msg string) {
	if cfg.NoFibCPU || maxN > maxFibCPUParityN {
		return nil, nil, ExitOK, ""
	}
	bin, rErr := resolveFibCPUBin(cfg.FibCPUBin)
	if rErr != nil {
		return nil, nil, ExitInfra, rErr.Error()
	}
	for _, fr := range frames {
		gotSHA, cErr := computeFibCPUSHA256(ctx, bin, fr.N)
		if cErr != nil {
			if ctx.Err() != nil {
				return nil, nil, ExitCanceled, "canceled"
			}
			return nil, nil, ExitInfra, cErr.Error()
		}
		if gotSHA != fr.SHA256 {
			return nil, nil, ExitVerify, fmt.Sprintf(
				"verification failed: FibCPU SHA-256 mismatch for n=%d: file=%s fibcalc=%s",
				fr.N, fr.SHA256, gotSHA,
			)
		}
	}
	crossVal := true
	if cfg.Parity {
		parityVal := true
		return &crossVal, &parityVal, ExitOK, ""
	}
	return &crossVal, nil, ExitOK, ""
}

func resolveFibCPUBin(explicit string) (string, error) {
	if explicit != "" {
		return checkFibCPUBinPath(explicit)
	}
	binName := "fibcalc"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	if exe, err := os.Executable(); err == nil {
		if resolved, sErr := filepath.EvalSymlinks(exe); sErr == nil {
			exe = resolved
		}
		dir := filepath.Dir(exe)
		if filepath.Base(dir) == "build" {
			cand := filepath.Join(filepath.Dir(filepath.Dir(dir)), "FibCPU", binName)
			if verified, cErr := checkFibCPUBinPath(cand); cErr == nil {
				return verified, nil
			}
		}
	}
	for _, rel := range []string{
		filepath.Join("..", "FibCPU", binName),
		filepath.Join("..", "..", "FibCPU", binName),
		filepath.Join("..", "..", "..", "FibCPU", binName),
	} {
		if verified, cErr := checkFibCPUBinPath(rel); cErr == nil {
			return verified, nil
		}
	}
	return "", fmt.Errorf("%w: pass --fibcpu-bin PATH or --no-fibcpu", errFibCPUNotFound)
}

func checkFibCPUBinPath(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return "", fmt.Errorf("%w (%s): pass --fibcpu-bin PATH or --no-fibcpu", errFibCPUNotFound, path)
	}
	return path, nil
}

func computeFibCPUSHA256(ctx context.Context, bin string, n uint64) (string, error) {
	args := []string{"-n", strconv.FormatUint(n, 10), "-algo", "fast", "-format", "bin", "-q"}
	cmd := exec.CommandContext(ctx, "./fibcalc")
	cmd.Path = bin
	cmd.Args = append([]string{bin}, args...)
	cmd.WaitDelay = fibCPUWaitDelay

	var errBuf bytes.Buffer
	cmd.Stderr = &limitedWriter{buf: &errBuf, max: maxFibCPUStderrBytes}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return "", fmt.Errorf("fibcalc stdout pipe: %w", err)
	}
	if sErr := cmd.Start(); sErr != nil {
		return "", fmt.Errorf("start fibcalc: %w", sErr)
	}

	shaHex, hErr := hashValidatedSingleFIBC(ctx, stdoutPipe, n)
	wErr := cmd.Wait()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if wErr != nil {
		return "", fmt.Errorf("fibcalc exited with error: %w (%s)", wErr, strings.TrimSpace(errBuf.String()))
	}
	if hErr != nil {
		return "", hErr
	}
	return shaHex, nil
}

func hashValidatedSingleFIBC(ctx context.Context, r io.Reader, expectedN uint64) (string, error) {
	pr, pw := io.Pipe()
	type sumRes struct {
		sum fibc.Summary
		err error
	}
	done := make(chan sumRes, 1)
	go func() {
		sum, err := fibc.ValidateFIBCFrame(ctx, pr, nil, func(h fibc.Header) error {
			if h.N != expectedN {
				return fmt.Errorf("fibcalc n=%d != expected %d", h.N, expectedN)
			}
			return nil
		})
		_ = pr.Close()
		done <- sumRes{sum: sum, err: err}
	}()

	hasher := sha256.New()
	_, cpErr := io.Copy(io.MultiWriter(pw, hasher), r)
	_ = pw.CloseWithError(cpErr)
	res := <-done
	if cpErr != nil {
		return "", cpErr
	}
	if res.err != nil {
		return "", res.err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

type limitedWriter struct {
	buf *bytes.Buffer
	max int
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	rem := w.max - w.buf.Len()
	if rem > 0 {
		if len(p) <= rem {
			_, _ = w.buf.Write(p)
		} else {
			_, _ = w.buf.Write(p[:rem])
		}
	}
	return len(p), nil
}

func renderVerifyResult(asJSON bool, stdout, stderr io.Writer, payload any, textLine string) int {
	var err error
	if asJSON {
		err = WriteJSON(stdout, payload)
	} else {
		err = writeASCII(stdout, textLine)
	}
	if err != nil {
		RenderError(stderr, err.Error())
		return ExitInfra
	}
	return ExitOK
}

func elapsedMS(start time.Time) float64 {
	return float64(time.Since(start).Microseconds()) / 1000.0
}
