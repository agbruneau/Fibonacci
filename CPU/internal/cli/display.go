package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"math/bits"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/agbruneau/Fib/CPU/internal/cert"
	"github.com/agbruneau/Fib/CPU/internal/fib"
	"github.com/agbruneau/Fib/CPU/internal/fibc"
)

const fileWriteBufferSize = 256 << 10

type calcResult struct {
	Name     string
	Res      fib.Result
	Duration time.Duration
	Err      error
}

type indicators struct {
	BitsPerSecond        float64
	DigitsPerSecond      float64
	DoublingSteps        int
	StepsPerSecond       float64
	GoldenRatioDeviation float64
	IsEven               bool
}

func computeIndicators(bitLen, n uint64, duration time.Duration) indicators {
	doublingSteps := bits.Len64(n)
	ind := indicators{
		DoublingSteps: doublingSteps,
		IsEven:        n%3 == 0,
	}
	if duration > 0 {
		seconds := duration.Seconds()
		estimatedDigits := float64(bitLen) * math.Log10(2)
		ind.BitsPerSecond = float64(bitLen) / seconds
		ind.DigitsPerSecond = estimatedDigits / seconds
		ind.StepsPerSecond = float64(doublingSteps) / seconds
	}
	if n > 1 {
		theoretical := float64(n) * fib.GrowthFactor
		ind.GoldenRatioDeviation = math.Abs(float64(bitLen)-theoretical) / theoretical * 100
	}
	return ind
}

func formatBitsPerSecond(bps float64) string {
	if math.IsNaN(bps) || math.IsInf(bps, 0) || bps < 0 {
		return "0 bit/s"
	}
	switch {
	case bps >= 1e9:
		return fmt.Sprintf("%.2f Gbit/s", bps/1e9)
	case bps >= 1e6:
		return fmt.Sprintf("%.2f Mbit/s", bps/1e6)
	case bps >= 1e3:
		return fmt.Sprintf("%.2f Kbit/s", bps/1e3)
	default:
		return fmt.Sprintf("%.0f bit/s", bps)
	}
}

func formatDigitsPerSecond(dps float64) string {
	if math.IsNaN(dps) || math.IsInf(dps, 0) || dps < 0 {
		return "0 digits/s"
	}
	switch {
	case dps >= 1e9:
		return fmt.Sprintf("%.2f G digits/s", dps/1e9)
	case dps >= 1e6:
		return fmt.Sprintf("%.2f M digits/s", dps/1e6)
	case dps >= 1e3:
		return fmt.Sprintf("%.2f K digits/s", dps/1e3)
	default:
		return fmt.Sprintf("%.0f digits/s", dps)
	}
}

func formatExecutionDuration(d time.Duration) string {
	if d < 0 {
		if d == math.MinInt64 {
			return d.String()
		}
		return "-" + formatExecutionDuration(-d)
	}
	if d < time.Millisecond {
		return fmt.Sprintf("%d\u00b5s", d.Microseconds())
	}
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return d.String()
}

func formatNumberString(s string) string {
	if s == "" {
		return ""
	}
	prefix := ""
	if s[0] == '-' || s[0] == '+' {
		prefix = s[:1]
		s = s[1:]
	}
	n := len(s)
	if n <= 3 {
		return prefix + s
	}
	var builder strings.Builder
	builder.Grow(len(prefix) + n + (n-1)/3)
	builder.WriteString(prefix)

	firstGroupLen := n % 3
	if firstGroupLen == 0 {
		firstGroupLen = 3
	}
	builder.WriteString(s[:firstGroupLen])
	for i := firstGroupLen; i < n; i += 3 {
		builder.WriteByte(',')
		builder.WriteString(s[i : i+3])
	}
	return builder.String()
}

func formatThreshold(v int) string {
	if v == fib.ThresholdDisabled {
		return "disabled"
	}
	return fmt.Sprintf("%d bits", v)
}

func printExecutionConfig(cfg AppConfig, pal palette, out io.Writer) {
	_, _ = fmt.Fprintf(out, "--- Execution Configuration ---\n")
	targetLabel := fmt.Sprintf("F(%d)", cfg.N)
	switch cfg.EffectiveSequence() {
	case SequenceLucas:
		targetLabel = fmt.Sprintf("L(%d)", cfg.N)
	case SequencePair:
		targetLabel = fmt.Sprintf("F(%d) and L(%d)", cfg.N, cfg.N)
	}
	_, _ = fmt.Fprintf(out, "Calculating %s%s%s with a timeout of %s%s%s.\n",
		pal.info, targetLabel, pal.reset, pal.warning, cfg.Timeout, pal.reset)
	_, _ = fmt.Fprintf(out, "Environment: %s%d%s logical processors, Go %s%s%s.\n",
		pal.primary, max(runtime.GOMAXPROCS(0), 1), pal.reset, pal.primary, runtime.Version(), pal.reset)
	_, _ = fmt.Fprintf(out, "Optimization thresholds: Parallelism=%s%s%s, FFT=%s%s%s.\n",
		pal.primary, formatThreshold(cfg.Threshold), pal.reset,
		pal.primary, formatThreshold(cfg.FFTThreshold), pal.reset)
}

func printExecutionMode(names []string, pal palette, out io.Writer) {
	if len(names) == 0 {
		return
	}
	var modeDesc string
	if len(names) > 1 {
		modeDesc = "Parallel comparison of all algorithms"
	} else {
		modeDesc = fmt.Sprintf("Single calculation with the %s%s%s algorithm",
			pal.success, names[0], pal.reset)
	}
	_, _ = fmt.Fprintf(out, "Execution mode: %s.\n", modeDesc)
	_, _ = fmt.Fprintf(out, "\n--- Starting Execution ---\n")
}

func presentComparisonTable(results []calcResult, pal palette, out io.Writer) {
	_, _ = fmt.Fprintf(out, "\n--- Comparison Summary ---\n")

	maxNameLen := 9
	maxDurationLen := 8
	durations := make([]string, len(results))
	for i, res := range results {
		if nameLen := utf8.RuneCountInString(res.Name); nameLen > maxNameLen {
			maxNameLen = nameLen
		}
		durations[i] = formatExecutionDuration(res.Duration)
		if res.Duration == 0 {
			durations[i] = "< 1µs"
		}
		if durLen := utf8.RuneCountInString(durations[i]); durLen > maxDurationLen {
			maxDurationLen = durLen
		}
	}
	pad := func(n int) string { return strings.Repeat(" ", max(n, 0)) }

	_, _ = fmt.Fprintf(out, "%sAlgorithm%s%s   %sDuration%s%s   %sStatus%s\n",
		pal.underline, pal.reset, pad(maxNameLen-9),
		pal.underline, pal.reset, pad(maxDurationLen-8),
		pal.underline, pal.reset)

	for i, res := range results {
		var status string
		if res.Err != nil {
			status = fmt.Sprintf("%s❌ Failure (%v)%s", pal.errColor, res.Err, pal.reset)
		} else {
			status = fmt.Sprintf("%s✅ Success%s", pal.success, pal.reset)
		}
		_, _ = fmt.Fprintf(out, "%s%s%s%s   %s%s%s%s   %s\n",
			pal.primary, res.Name, pal.reset, pad(maxNameLen-utf8.RuneCountInString(res.Name)),
			pal.warning, durations[i], pal.reset, pad(maxDurationLen-utf8.RuneCountInString(durations[i])),
			status)
	}
}

func selectPrimaryLimbs(res fib.Result, sequence string) (limbs []uint64, label string) {
	if sequence == SequenceLucas {
		if len(res.Lucas) > 0 {
			return res.Lucas, "L"
		}
		return res.Fib, "L"
	}
	return res.Fib, "F"
}

func writeDisplayResult(
	res fib.Result,
	sequence string,
	n uint64,
	duration time.Duration,
	verbose, details, showValue bool,
	precision int,
	pal palette,
	out io.Writer,
) error {
	primary, label := selectPrimaryLimbs(res, sequence)
	bitLen := fibc.LimbsBitLen(primary)
	if _, err := fmt.Fprintf(out, "Result binary size: %s%s%s bits.\n",
		pal.primary, formatNumberString(strconv.FormatUint(bitLen, 10)), pal.reset); err != nil {
		return fmt.Errorf("failed to write result header: %w", err)
	}

	var numDigits int64
	var sci string
	if details || showValue || verbose {
		numDigits, sci = fibc.FormatScientific(primary, precision)
	}
	if details {
		if err := displayDetailedWithIndicators(out, pal, bitLen, n, numDigits, sci, duration); err != nil {
			return err
		}
	}
	if showValue || verbose {
		if err := displayScientificValueWithLabel(out, pal, label, sci, bitLen, n); err != nil {
			return fmt.Errorf("failed to write calculated value: %w", err)
		}
		if sequence == SequencePair && len(res.Lucas) > 0 {
			return displayPairLucasLine(out, pal, res.Lucas, n, precision)
		}
	}
	return nil
}

func displayDetailedWithIndicators(
	out io.Writer,
	pal palette,
	bitLen, n uint64,
	numDigits int64,
	sci string,
	duration time.Duration,
) error {
	if _, err := fmt.Fprintf(out, "\n%s--- Detailed result analysis ---%s\n", pal.bold, pal.reset); err != nil {
		return fmt.Errorf("failed to write result analysis: %w", err)
	}
	durationStr := formatExecutionDuration(duration)
	if duration == 0 {
		durationStr = "< 1µs"
	}
	if _, err := fmt.Fprintf(out, "Calculation time        : %s%s%s\n", pal.success, durationStr, pal.reset); err != nil {
		return fmt.Errorf("failed to write result analysis: %w", err)
	}
	if _, err := fmt.Fprintf(out, "Number of digits        : %s%s%s\n",
		pal.primary, formatNumberString(strconv.FormatInt(numDigits, 10)), pal.reset); err != nil {
		return fmt.Errorf("failed to write result analysis: %w", err)
	}
	if _, err := fmt.Fprintf(out, "Scientific notation     : %s%s%s\n", pal.primary, sci, pal.reset); err != nil {
		return fmt.Errorf("failed to write result analysis: %w", err)
	}
	if duration > 0 {
		ind := computeIndicators(bitLen, n, duration)
		if err := displayIndicators(out, pal, ind); err != nil {
			return fmt.Errorf("failed to write result indicators: %w", err)
		}
	}
	return nil
}

func displayIndicators(out io.Writer, pal palette, ind indicators) error {
	if _, err := fmt.Fprintf(out, "\n%s--- Indicators of interest ---%s\n", pal.bold, pal.reset); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "Throughput (bits)       : %s%s%s\n",
		pal.success, formatBitsPerSecond(ind.BitsPerSecond), pal.reset); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "Throughput (digits)     : %s%s%s\n",
		pal.success, formatDigitsPerSecond(ind.DigitsPerSecond), pal.reset); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "Doubling steps          : %s%d%s  (%s%.2f steps/s%s)\n",
		pal.primary, ind.DoublingSteps, pal.reset,
		pal.primary, ind.StepsPerSecond, pal.reset); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "Golden ratio deviation  : %s%.4f%%%s\n",
		pal.info, ind.GoldenRatioDeviation, pal.reset); err != nil {
		return err
	}
	parity := "odd"
	if ind.IsEven {
		parity = "even"
	}
	_, err := fmt.Fprintf(out, "Parity                  : %s%s%s\n", pal.info, parity, pal.reset)
	return err
}

func displayScientificValueWithLabel(out io.Writer, pal palette, label, sci string, bitLen, n uint64) error {
	if _, err := fmt.Fprintf(out, "\n%s--- Calculated value ---%s\n", pal.bold, pal.reset); err != nil {
		return err
	}
	if bitLen == 0 {
		_, err := fmt.Fprintf(out, "%s(%s%d%s) = %s0%s\n",
			label, pal.info, n, pal.reset, pal.success, pal.reset)
		return err
	}
	_, err := fmt.Fprintf(out, "%s(%s%d%s) ≈ %s%s%s (%s%s%s bits)\n",
		label, pal.info, n, pal.reset,
		pal.success, sci, pal.reset,
		pal.primary, formatNumberString(strconv.FormatUint(bitLen, 10)), pal.reset)
	return err
}

func displayPairLucasLine(out io.Writer, pal palette, lucasLimbs []uint64, n uint64, precision int) error {
	_, lSci := fibc.FormatScientific(lucasLimbs, precision)
	lBits := fibc.LimbsBitLen(lucasLimbs)
	if _, err := fmt.Fprintf(out, "L(%s%d%s) ≈ %s%s%s (%s%s%s bits)\n",
		pal.info, n, pal.reset,
		pal.success, lSci, pal.reset,
		pal.primary, formatNumberString(strconv.FormatUint(lBits, 10)), pal.reset); err != nil {
		return fmt.Errorf("failed to write Lucas value: %w", err)
	}
	return nil
}

func writeFormattedOutput(out io.Writer, res fib.Result, n uint64, sequence, formatMode string, precision int) error {
	switch sequence {
	case SequenceLucas:
		val := res.Lucas
		if len(val) == 0 {
			val = res.Fib
		}
		return writeFormattedSingle(out, val, n, true, formatMode, precision)
	case SequencePair:
		return writeFormattedPair(out, res.Fib, res.Lucas, n, formatMode, precision)
	default:
		return writeFormattedSingle(out, res.Fib, n, false, formatMode, precision)
	}
}

func writeFormattedSingle(out io.Writer, limbs []uint64, n uint64, isLucas bool, formatMode string, precision int) error {
	switch formatMode {
	case FormatBin:
		if isLucas {
			if err := fibc.WriteLucasLimbs(out, n, limbs); err != nil {
				return fmt.Errorf("failed to write LUCC v1 output: %w", err)
			}
			return nil
		}
		if err := fibc.WriteLimbs(out, n, limbs); err != nil {
			return fmt.Errorf("failed to write FIBC v1 output: %w", err)
		}
		return nil
	case FormatSci:
		_, sci := fibc.FormatScientific(limbs, precision)
		if _, err := io.WriteString(out, sci+"\n"); err != nil {
			return fmt.Errorf("failed to write scientific output: %w", err)
		}
		return nil
	default:
		return nil
	}
}

func writeFormattedPair(out io.Writer, fibLimbs, lucasLimbs []uint64, n uint64, formatMode string, precision int) error {
	switch formatMode {
	case FormatBin:
		if err := fibc.WriteLimbs(out, n, fibLimbs); err != nil {
			return fmt.Errorf("failed to write FIBC v1 output: %w", err)
		}
		if err := fibc.WriteLucasLimbs(out, n, lucasLimbs); err != nil {
			return fmt.Errorf("failed to write LUCC v1 output: %w", err)
		}
		return nil
	case FormatSci:
		_, fSci := fibc.FormatScientific(fibLimbs, precision)
		_, lSci := fibc.FormatScientific(lucasLimbs, precision)
		if _, err := io.WriteString(out, fSci+"\n"+lSci+"\n"); err != nil {
			return fmt.Errorf("failed to write scientific output: %w", err)
		}
		return nil
	default:
		return nil
	}
}

func writeMetadataReport(w io.Writer, res fib.Result, seq string, n uint64, duration time.Duration, algo string, precision int) error {
	if seq == "" || seq == SequenceFib {
		return writeFibMetadataReport(w, res.Fib, n, duration, algo, precision)
	}
	return writeLucasPairMetadataReport(w, res, seq, n, duration, algo, precision)
}

func writeFibMetadataReport(w io.Writer, fibLimbs []uint64, n uint64, duration time.Duration, algo string, precision int) error {
	bw := bufio.NewWriterSize(w, fileWriteBufferSize)
	bitLen := fibc.LimbsBitLen(fibLimbs)
	numDigits, sci := fibc.FormatScientific(fibLimbs, precision)
	_, _ = fmt.Fprintf(bw, "# Fibonacci Calculation Result\n")
	_, _ = fmt.Fprintf(bw, "# Generated: %s\n", time.Now().Format(time.RFC3339))
	_, _ = fmt.Fprintf(bw, "# Algorithm: %s\n", algo)
	_, _ = fmt.Fprintf(bw, "# Duration: %s\n", duration)
	_, _ = fmt.Fprintf(bw, "# N: %d\n", n)
	_, _ = fmt.Fprintf(bw, "# Bits: %d\n", bitLen)
	_, _ = fmt.Fprintf(bw, "# Digits: %d\n", numDigits)
	_, _ = fmt.Fprintf(bw, "# Scientific: %s\n", sci)
	_, _ = fmt.Fprintf(bw, "\n")
	if bitLen == 0 {
		_, _ = fmt.Fprintf(bw, "F(%d) = 0\n", n)
	} else {
		_, _ = fmt.Fprintf(bw, "F(%d) ≈ %s\n", n, sci)
	}
	if err := bw.Flush(); err != nil {
		return fmt.Errorf("failed to write result: %w", err)
	}
	return nil
}

func writeLucasPairMetadataReport(w io.Writer, res fib.Result, seq string, n uint64, duration time.Duration, algo string, precision int) error {
	lucasLimbs := res.Lucas
	if len(lucasLimbs) == 0 && seq == SequenceLucas {
		lucasLimbs = res.Fib
	}
	bw := bufio.NewWriterSize(w, fileWriteBufferSize)
	_, _ = fmt.Fprintf(bw, "# Lucas/Fibonacci Calculation Result\n")
	_, _ = fmt.Fprintf(bw, "# Generated: %s\n", time.Now().Format(time.RFC3339))
	_, _ = fmt.Fprintf(bw, "# Algorithm: %s\n", algo)
	_, _ = fmt.Fprintf(bw, "# Sequence: %s\n", seq)
	_, _ = fmt.Fprintf(bw, "# Duration: %s\n", duration)
	_, _ = fmt.Fprintf(bw, "# N: %d\n", n)
	if seq == SequencePair {
		fBits := fibc.LimbsBitLen(res.Fib)
		fDigits, fSci := fibc.FormatScientific(res.Fib, precision)
		_, _ = fmt.Fprintf(bw, "# Fib Bits: %d\n", fBits)
		_, _ = fmt.Fprintf(bw, "# Fib Digits: %d\n", fDigits)
		_, _ = fmt.Fprintf(bw, "# Fib Scientific: %s\n", fSci)
	}
	lBits := fibc.LimbsBitLen(lucasLimbs)
	lDigits, lSci := fibc.FormatScientific(lucasLimbs, precision)
	_, _ = fmt.Fprintf(bw, "# Lucas Bits: %d\n", lBits)
	_, _ = fmt.Fprintf(bw, "# Lucas Digits: %d\n", lDigits)
	_, _ = fmt.Fprintf(bw, "# Lucas Scientific: %s\n", lSci)
	_, _ = fmt.Fprintf(bw, "\n")
	if seq == SequencePair {
		_, fSci := fibc.FormatScientific(res.Fib, precision)
		if fibc.LimbsBitLen(res.Fib) == 0 {
			_, _ = fmt.Fprintf(bw, "F(%d) = 0\n", n)
		} else {
			_, _ = fmt.Fprintf(bw, "F(%d) ≈ %s\n", n, fSci)
		}
	}
	_, _ = fmt.Fprintf(bw, "L(%d) ≈ %s\n", n, lSci)
	if err := bw.Flush(); err != nil {
		return fmt.Errorf("failed to write result: %w", err)
	}
	return nil
}

func writeCalculationStatus(out io.Writer, err error, duration time.Duration, pal palette) int {
	if err == nil {
		return ExitSuccess
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		suffix := ""
		if duration > 0 {
			suffix = fmt.Sprintf(" after %s%s%s", pal.warning, duration, pal.reset)
		}
		_, _ = fmt.Fprintf(out, "Status: Failure (Timeout). The execution limit was reached%s.\n", suffix)
	case errors.Is(err, context.Canceled):
		suffix := ""
		if duration > 0 {
			suffix = fmt.Sprintf(" after %s", duration)
		}
		_, _ = fmt.Fprintf(out, "%sStatus: Canceled%s.%s\n", pal.warning, suffix, pal.reset)
	default:
		_, _ = fmt.Fprintf(out, "Status: Failure. An unexpected error occurred: %v\n", err)
	}
	if d := calculationDiagnostic(err); d != "" {
		_, _ = fmt.Fprintf(out, "Diagnostic: %s\n", d)
	}
	return ExitCodeFor(err)
}

func durationToUint64MS(d time.Duration) uint64 {
	ms := d.Milliseconds()
	if ms <= 0 {
		return 0
	}
	return uint64(ms)
}

func writeVerifyReport(out io.Writer, res *cert.VerifyResult) error {
	if res == nil {
		return nil
	}
	if res.Sequence == SequenceLucas {
		return writeLucasVerifyReport(out, res)
	}
	if _, err := fmt.Fprintf(out, "%s: kind=%s items=%d N=%d bitlen=%d limbs=%d fibc_sha256=%s\n",
		res.Status, res.TargetKind, res.Items, res.N, res.Bitlen, res.Limbs, res.FIBCSHA256); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "boundary_sha256=%s sci=%s primes=%d verify_ms=%d\n",
		res.BoundarySHA256, res.Sci, res.ChallengePrimesCount, durationToUint64MS(res.VerifyDuration)); err != nil {
		return err
	}
	if res.Sequence == SequencePair {
		if err := writePairLucasVerifyLines(out, res); err != nil {
			return err
		}
	}
	if res.MerkleRootSHA256 != "" {
		if _, err := fmt.Fprintf(out, "merkle_chunk_bytes=%d merkle_root_sha256=%s merkle_verified=%t\n",
			res.MerkleChunkBytes, res.MerkleRootSHA256, res.MerkleVerified); err != nil {
			return err
		}
	}
	if res.Ed25519Verified {
		if _, err := fmt.Fprintf(out, "ed25519_verified=true\n"); err != nil {
			return err
		}
	}
	if res.Notice != "" {
		if _, err := fmt.Fprintf(out, "notice: %s\n", res.Notice); err != nil {
			return err
		}
	}
	return nil
}

func writeLucasVerifyReport(out io.Writer, res *cert.VerifyResult) error {
	if _, err := fmt.Fprintf(out, "%s: kind=%s sequence=%s items=%d N=%d lucas_bitlen=%d lucas_limbs=%d lucc_sha256=%s\n",
		res.Status, res.TargetKind, res.Sequence, res.Items, res.N, res.LucasBitlen, res.LucasLimbs, res.LUCCSHA256); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "lucas_boundary_sha256=%s lucas_sci=%s lucas_identity_ok=%t primes=%d verify_ms=%d\n",
		res.LucasBoundarySHA256, res.LucasSci, res.LucasIdentityOK, res.ChallengePrimesCount, durationToUint64MS(res.VerifyDuration)); err != nil {
		return err
	}
	if res.LucasMerkleRootSHA256 != "" {
		if _, err := fmt.Fprintf(out, "merkle_chunk_bytes=%d lucas_merkle_root_sha256=%s merkle_verified=%t\n",
			res.MerkleChunkBytes, res.LucasMerkleRootSHA256, res.MerkleVerified); err != nil {
			return err
		}
	}
	if res.Ed25519Verified {
		if _, err := fmt.Fprintf(out, "ed25519_verified=true\n"); err != nil {
			return err
		}
	}
	if res.Notice != "" {
		if _, err := fmt.Fprintf(out, "notice: %s\n", res.Notice); err != nil {
			return err
		}
	}
	return nil
}

func writePairLucasVerifyLines(out io.Writer, res *cert.VerifyResult) error {
	if _, err := fmt.Fprintf(out, "sequence=%s lucas_bitlen=%d lucas_limbs=%d lucc_sha256=%s\n",
		res.Sequence, res.LucasBitlen, res.LucasLimbs, res.LUCCSHA256); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "lucas_boundary_sha256=%s lucas_sci=%s lucas_identity_ok=%t\n",
		res.LucasBoundarySHA256, res.LucasSci, res.LucasIdentityOK); err != nil {
		return err
	}
	if res.LucasMerkleRootSHA256 != "" {
		if _, err := fmt.Fprintf(out, "lucas_merkle_root_sha256=%s\n", res.LucasMerkleRootSHA256); err != nil {
			return err
		}
	}
	return nil
}

func writeCompareReport(out io.Writer, rep *cert.CompareReport) error {
	if rep == nil {
		return nil
	}
	for _, line := range formatCompareReportLines(rep) {
		if _, err := io.WriteString(out, line); err != nil {
			return err
		}
	}
	return nil
}

func formatCompareReportLines(rep *cert.CompareReport) []string {
	status := "MATCH"
	if !rep.Match {
		status = "MISMATCH"
	}
	leftEngine := certEngineOrDefault(rep.LeftCert, "left")
	rightEngine := certEngineOrDefault(rep.RightCert, "right")

	lines := make([]string, 0, 14+len(rep.Diffs))
	lines = append(lines,
		fmt.Sprintf("CERT_COMPARE: %s (%s vs %s)\n", status, leftEngine, rightEngine),
		fmt.Sprintf("  n                  : %d\n", rep.N),
	)
	if rep.Sequence != "" && rep.Sequence != SequenceFib {
		lines = append(lines, fmt.Sprintf("  sequence           : %s\n", rep.Sequence))
	}
	if rep.Sequence != SequenceLucas {
		lines = append(lines, fmt.Sprintf("  bitlen / limbs     : %d / %d\n", rep.Bitlen, rep.Limbs))
	}
	if rep.Sequence == SequenceLucas || rep.Sequence == SequencePair {
		lines = append(lines, fmt.Sprintf("  lucas bitlen/limbs : %d / %d\n", rep.LucasBitlen, rep.LucasLimbs))
	}
	lines = append(lines, fmt.Sprintf("  witness M1 / M2    : %d / %d\n", rep.M1, rep.M2))
	lines = appendCertDigestLines(lines, rep)
	lines = append(lines, fmt.Sprintf("  shared_primes      : %d\n", rep.SharedChallengePrimes))
	for _, d := range rep.Diffs {
		lines = append(lines, fmt.Sprintf("  DIFF %-18s left=%s right=%s\n", d.Field, d.Left, d.Right))
	}
	return lines
}

func appendCertDigestLines(lines []string, rep *cert.CompareReport) []string {
	if rep.LeftCert == nil {
		return lines
	}
	if rep.Sequence != SequenceLucas {
		lines = append(lines,
			fmt.Sprintf("  fibc_sha256        : %s\n", rep.LeftCert.FIBCSHA256),
			fmt.Sprintf("  boundary_sha256    : %s\n", rep.LeftCert.BoundarySHA256),
		)
		if rep.LeftCert.MerkleRootSHA256 != "" {
			lines = append(lines,
				fmt.Sprintf("  merkle_chunk_bytes : %d\n", rep.LeftCert.MerkleChunkBytes),
				fmt.Sprintf("  merkle_root_sha256 : %s\n", rep.LeftCert.MerkleRootSHA256),
			)
		}
		lines = append(lines, fmt.Sprintf("  sci (P=%d)         : %s\n", rep.LeftCert.SciPrecision, rep.LeftCert.Sci))
	}
	if rep.Sequence == SequenceLucas || rep.Sequence == SequencePair {
		lines = append(lines,
			fmt.Sprintf("  lucc_sha256        : %s\n", rep.LeftCert.LUCCSHA256),
			fmt.Sprintf("  lucas_boundary_sha : %s\n", rep.LeftCert.LucasBoundarySHA256),
		)
		if rep.LeftCert.LucasMerkleRootSHA256 != "" {
			lines = append(lines, fmt.Sprintf("  lucas_merkle_root  : %s\n", rep.LeftCert.LucasMerkleRootSHA256))
		}
		lines = append(lines, fmt.Sprintf("  lucas_sci (P=%d)   : %s\n", rep.LeftCert.SciPrecision, rep.LeftCert.LucasSci))
	}
	return lines
}

func certEngineOrDefault(c *cert.TitanCertificate, fallback string) string {
	if c != nil && c.Engine != "" {
		return c.Engine
	}
	return fallback
}

func writeMachineError(w io.Writer, code string, exitCode int, err error) {
	if w == nil {
		return
	}
	if code == "" {
		code = ErrCodeRuntimeIO
	}
	msg := ""
	if err != nil {
		msg = strings.Join(strings.Fields(err.Error()), " ")
	}
	if msg == "" {
		msg = code
	}
	_, _ = fmt.Fprintf(w, "[error] code=%s exit=%d msg=%s\n", code, exitCode, msg)
}

func displayListSummary(out io.Writer, spec ListSpec, count uint64, duration time.Duration, formatMode string, pal palette) {
	durStr := formatExecutionDuration(duration)
	if duration == 0 {
		durStr = "< 1µs"
	}
	if spec.IsRange {
		_, _ = fmt.Fprintf(out, "Computed %s%d%s Fibonacci terms (%s%d..%d%s, format=%s) in %s%s%s.\n",
			pal.primary, count, pal.reset,
			pal.info, spec.Start, spec.End, pal.reset,
			formatMode,
			pal.success, durStr, pal.reset)
		return
	}
	_, _ = fmt.Fprintf(out, "Computed %s%d%s Fibonacci terms (arbitrary list, format=%s) in %s%s%s.\n",
		pal.primary, count, pal.reset,
		formatMode,
		pal.success, durStr, pal.reset)
}
