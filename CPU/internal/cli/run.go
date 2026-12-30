package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"sort"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/agbruneau/Fib/CPU/internal/arith"
	"github.com/agbruneau/Fib/CPU/internal/cert"
	"github.com/agbruneau/Fib/CPU/internal/fib"
	"github.com/agbruneau/Fib/CPU/internal/fibc"
)

const mismatchMessage = "Global Status: CRITICAL ERROR! An inconsistency was detected between the results of the algorithms."

type mismatchError struct{}

func (mismatchError) Error() string { return mismatchMessage }

// Main executes the fibcalc CLI against os.Stdout and os.Stderr, returning a
// POSIX exit status code.
func Main(args []string, info BuildInfo) int {
	return Run(context.Background(), args, info, os.Stdout, os.Stderr)
}

// Run executes the fibcalc CLI with explicit context, build info, and streams,
// returning a POSIX exit status code.
func Run(ctx context.Context, args []string, info BuildInfo, stdout, stderr io.Writer) int {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	if ctx == nil {
		ctx = context.Background()
	}

	if HasVersionFlag(args) {
		PrintVersion(stdout, info)
		return ExitSuccess
	}

	machineHint := HasMachineOutput(args)
	cfg, err := ParseConfig("fibcalc", args, stderr, defaultAvailableAlgos)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitSuccess
		}
		if machineHint {
			code := ErrorCodeFor(err)
			if code == ErrCodeRuntimeIO {
				code = ErrCodeUsage
			}
			writeMachineError(stderr, code, ExitErrorConfig, err)
		}
		return ExitErrorConfig
	}

	cfg = ApplyAdaptiveThresholds(cfg)
	logger := newDiagnosticLogger(cfg.LogLevel, cfg.MachineOutput, stderr)
	pal := newPalette(cfg.Quiet || cfg.MachineOutput)

	defer startProfiling(cfg, stderr)()

	ctx, stopSignals := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stopSignals()

	if cfg.VerifyPath != "" {
		return runVerify(cfg, stdout, stderr)
	}
	if cfg.IsListMode() {
		return runList(ctx, cfg, logger, pal, stdout, stderr)
	}
	return runSingle(ctx, cfg, logger, pal, stdout, stderr)
}

func emitMachineError(machine bool, stderr io.Writer, code string, exitCode int, err error) {
	if !machine {
		return
	}
	writeMachineError(stderr, code, exitCode, err)
}

func validatePreflight(cfg *AppConfig, probes preflightProbes, rawStdout bool, stdout, stderr io.Writer) int {
	report, err := validateMemoryBudget(*cfg, probes)
	if err == nil {
		if diskErr := validateOutputDiskSpace(*cfg, probes); diskErr != nil {
			_, _ = fmt.Fprintf(stderr, "Configuration error: %v.\n", diskErr)
			emitMachineError(cfg.MachineOutput, stderr, ErrorCodeFor(diskErr), ExitErrorConfig, diskErr)
			return ExitErrorConfig
		}
		if cfg.MemoryLimit != "" {
			cfg.MemoryLimitBytes = report.LimitBytes
			if !cfg.Quiet && !rawStdout {
				_, _ = fmt.Fprintf(stdout, "Memory estimate: %s (limit: %s)\n",
					fib.FormatMemoryEstimate(report.Estimate), report.LimitRaw)
			}
		}
		return ExitSuccess
	}
	reportMemoryBudgetError(cfg.MachineOutput, stderr, report, err)
	return ExitErrorConfig
}

func reportMemoryBudgetError(machine bool, stderr io.Writer, report memoryBudgetReport, err error) {
	var tooLarge IndexTooLargeError
	var parseErr MemoryLimitParseError
	var memErr fib.MemoryError
	switch {
	case errors.As(err, &tooLarge):
		_, _ = fmt.Fprintf(stderr, "Configuration error: %v.\n", tooLarge)
	case errors.As(err, &parseErr):
		_, _ = fmt.Fprintf(stderr, "Invalid --memory-limit: %v\n", parseErr.Cause)
	case errors.As(err, &memErr):
		_, _ = fmt.Fprintf(stderr, "Estimated memory %s exceeds limit %s.\n",
			fib.FormatMemoryEstimate(report.Estimate), report.LimitRaw)
	default:
		_, _ = fmt.Fprintf(stderr, "Memory budget validation failed: %v\n", err)
	}
	emitMachineError(machine, stderr, ErrorCodeFor(err), ExitErrorConfig, err)
}

func buildFibOptions(cfg AppConfig, logger *slog.Logger) fib.Options {
	return fib.Options{
		Sequence:          fib.Sequence(cfg.EffectiveSequence()),
		ParallelThreshold: cfg.Threshold,
		FFTThreshold:      cfg.FFTThreshold,
		StrassenThreshold: cfg.StrassenThreshold,
		MemoryLimitBytes:  cfg.MemoryLimitBytes,
		GCMode:            fib.GCMode(cfg.GCControl),
		Logger:            logger,
	}
}

func runVerify(cfg AppConfig, stdout, stderr io.Writer) int {
	res, err := cert.VerifyFile(cert.VerifyFileConfig{
		Path:               cfg.VerifyPath,
		Precision:          cfg.EffectivePrecision(),
		ChallengePrimes:    cfg.EffectiveChallengePrimes(),
		MerkleChunkBytes:   cfg.EffectiveMerkleChunkBytes(),
		ExpectedMerkleRoot: cfg.ExpectedMerkleRoot,
		VerifyPubkeyPath:   cfg.VerifyPubkey,
		RequireEd25519:     cfg.RequireEd25519,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "Verification failed: %v\n", err)
		emitMachineError(cfg.MachineOutput, stderr, ErrCodeVerifyFailed, ExitErrorMismatch, err)
		return ExitErrorMismatch
	}
	if !cfg.Quiet {
		if wErr := writeVerifyReport(stdout, res); wErr != nil {
			_, _ = fmt.Fprintf(stderr, "Error writing verification report: %v\n", wErr)
			emitMachineError(cfg.MachineOutput, stderr, ErrorCodeFor(wErr), ExitErrorGeneric, wErr)
			return ExitErrorGeneric
		}
	}
	if cfg.CompareCertPath == "" {
		return ExitSuccess
	}
	return compareWithExternalCert(cfg, res, cfg.Quiet, false, stdout, stderr)
}

func runList(ctx context.Context, cfg AppConfig, logger *slog.Logger, pal palette, stdout, stderr io.Writer) int {
	formatMode := cfg.EffectiveFormat()
	rawStdout := cfg.OutputFile == "" && (formatMode == FormatBin || formatMode == FormatSci)
	if code := validatePreflight(&cfg, defaultPreflightProbes(), rawStdout, stdout, stderr); code != ExitSuccess {
		return code
	}

	spec, err := cfg.ParsedListSpec()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "Configuration error: %v\n", err)
		emitMachineError(cfg.MachineOutput, stderr, ErrCodeUsage, ExitErrorConfig, err)
		return ExitErrorConfig
	}

	ctx, cancelTimeout := context.WithTimeout(ctx, cfg.Timeout)
	defer cancelTimeout()

	eng := arith.NewEngine(arith.EngineConfig{})
	defer eng.Close()
	runner := fib.NewRunner(eng)

	opts := buildFibOptions(cfg, logger)
	if cfg.Algo == "" || cfg.Algo == "all" {
		opts.Algo = fib.AlgorithmFast
	} else {
		opts.Algo = fib.Algorithm(cfg.Algo)
	}

	prec := cfg.EffectivePrecision()
	seq := cfg.EffectiveSequence()

	if cfg.OutputFile != "" {
		return runListToFile(ctx, runner, cfg, spec, opts, formatMode, seq, prec, pal, stdout, stderr)
	}

	start := nowStamp()
	count, err := executeListStream(ctx, runner, spec, opts, stdout, formatMode, seq, prec)
	dur := start.since()
	if err != nil {
		code := writeCalculationStatus(stderr, err, dur, pal)
		emitMachineError(cfg.MachineOutput, stderr, ErrorCodeFor(err), code, err)
		return code
	}
	if formatMode == FormatNone && !cfg.Quiet {
		displayListSummary(stdout, spec, count, dur, formatMode, pal)
	}
	return ExitSuccess
}

func runListToFile(
	ctx context.Context,
	runner *fib.Runner,
	cfg AppConfig,
	spec ListSpec,
	opts fib.Options,
	formatMode, seq string,
	prec int,
	pal palette,
	stdout, stderr io.Writer,
) int {
	effectiveFmt := formatMode
	if effectiveFmt == FormatNone {
		effectiveFmt = FormatBin
	}

	var (
		count   uint64
		calcErr error
	)
	start := nowStamp()
	fileErr := writeAtomicFile(cfg.OutputFile, func(w io.Writer) error {
		count, calcErr = executeListStream(ctx, runner, spec, opts, w, effectiveFmt, seq, prec)
		return calcErr
	})
	dur := start.since()

	if calcErr != nil {
		code := writeCalculationStatus(stderr, calcErr, dur, pal)
		emitMachineError(cfg.MachineOutput, stderr, ErrorCodeFor(calcErr), code, calcErr)
		return code
	}
	if fileErr != nil {
		_, _ = fmt.Fprintf(stderr, "Error saving list result: %v\n", fileErr)
		emitMachineError(cfg.MachineOutput, stderr, ErrorCodeFor(fileErr), ExitErrorGeneric, fileErr)
		return ExitErrorGeneric
	}
	if !cfg.Quiet {
		displayListSummary(stdout, spec, count, dur, effectiveFmt, pal)
		_, _ = fmt.Fprintf(stdout, "\n%s✓ Result saved to: %s%s%s\n",
			pal.success, pal.primary, cfg.OutputFile, pal.reset)
	}
	return ExitSuccess
}

func executeListStream(
	ctx context.Context,
	runner *fib.Runner,
	spec ListSpec,
	opts fib.Options,
	out io.Writer,
	formatMode, seq string,
	prec int,
) (uint64, error) {
	innerEmit, flush := streamListSink(out, formatMode, seq, prec)
	var count uint64
	emit := func(n uint64, f, l arith.Nat) error {
		count++
		if innerEmit != nil {
			return innerEmit(n, f, l)
		}
		return nil
	}

	var err error
	if spec.IsRange {
		err = runner.StreamRange(ctx, spec.Start, spec.End, opts, emit)
	} else {
		err = runner.StreamIndices(ctx, spec.Indices, opts, emit)
	}
	if err != nil {
		return count, err
	}
	if flush != nil {
		if fErr := flush(); fErr != nil {
			return count, fErr
		}
	}
	return count, nil
}

func streamListSink(out io.Writer, formatMode, seq string, prec int) (emit fib.EmitFunc, flush func() error) {
	switch formatMode {
	case FormatBin:
		sw := fibc.NewStreamWriter(out)
		switch seq {
		case SequenceLucas:
			return func(n uint64, _, l arith.Nat) error {
				return sw.WriteLucasLimbs(n, l)
			}, sw.Flush
		case SequencePair:
			return func(n uint64, f, l arith.Nat) error {
				if err := sw.WriteLimbs(n, f); err != nil {
					return err
				}
				return sw.WriteLucasLimbs(n, l)
			}, sw.Flush
		default:
			return func(n uint64, f, _ arith.Nat) error {
				return sw.WriteLimbs(n, f)
			}, sw.Flush
		}
	case FormatSci:
		bw := bufio.NewWriterSize(out, fileWriteBufferSize)
		scratch := make([]byte, 0, 192)
		switch seq {
		case SequenceLucas:
			return func(_ uint64, _, l arith.Nat) error {
				scratch, _ = fibc.AppendScientific(scratch[:0], l, prec)
				scratch = append(scratch, '\n')
				_, err := bw.Write(scratch)
				return err
			}, bw.Flush
		case SequencePair:
			return func(_ uint64, f, l arith.Nat) error {
				scratch, _ = fibc.AppendScientific(scratch[:0], f, prec)
				scratch = append(scratch, '\n')
				scratch, _ = fibc.AppendScientific(scratch, l, prec)
				scratch = append(scratch, '\n')
				_, err := bw.Write(scratch)
				return err
			}, bw.Flush
		default:
			return func(_ uint64, f, _ arith.Nat) error {
				scratch, _ = fibc.AppendScientific(scratch[:0], f, prec)
				scratch = append(scratch, '\n')
				_, err := bw.Write(scratch)
				return err
			}, bw.Flush
		}
	default:
		return nil, nil
	}
}

func runSingle(ctx context.Context, cfg AppConfig, logger *slog.Logger, pal palette, stdout, stderr io.Writer) int {
	formatMode := cfg.EffectiveFormat()
	rawStdout := cfg.OutputFile == "" && (formatMode == FormatBin || formatMode == FormatSci)
	if code := validatePreflight(&cfg, defaultPreflightProbes(), rawStdout, stdout, stderr); code != ExitSuccess {
		return code
	}

	ctx, cancelTimeout := context.WithTimeout(ctx, cfg.Timeout)
	defer cancelTimeout()

	eng := arith.NewEngine(arith.EngineConfig{})
	defer eng.Close()
	runner := fib.NewRunner(eng)

	results := executeSingleAlgos(ctx, runner, cfg, logger, pal, rawStdout, stdout, stderr)
	bestPtr := findBestResult(results)
	var best *calcResult
	if bestPtr != nil {
		v := *bestPtr
		best = &v
	}

	exitCode := presentSingle(results, bestPtr, cfg, formatMode, rawStdout, pal, stdout, stderr)
	if best != nil && exitCode == ExitSuccess {
		return finalizeCryptoAndSave(cfg, best, formatMode, rawStdout, pal, stdout, stderr)
	}
	return exitCode
}

func selectAlgos(algo string) []fib.Algorithm {
	if algo == "" || algo == "all" {
		return []fib.Algorithm{fib.AlgorithmFast, fib.AlgorithmMatrix}
	}
	return []fib.Algorithm{fib.Algorithm(algo)}
}

func algoDisplayName(algo fib.Algorithm) string {
	if algo == fib.AlgorithmMatrix {
		return "Matrix Exponentiation"
	}
	return "Fast Doubling"
}

func executeSingleAlgos(
	ctx context.Context,
	runner *fib.Runner,
	cfg AppConfig,
	logger *slog.Logger,
	pal palette,
	rawStdout bool,
	stdout, stderr io.Writer,
) []calcResult {
	algos := selectAlgos(cfg.Algo)
	silentUI := cfg.Quiet || rawStdout
	if !silentUI {
		printExecutionConfig(cfg, pal, stdout)
		names := make([]string, len(algos))
		for i, a := range algos {
			names[i] = algoDisplayName(a)
		}
		printExecutionMode(names, pal, stdout)
	}

	progressChan := make(chan progressUpdate, max(len(algos)*32, 32))
	var displayWg sync.WaitGroup
	displayWg.Add(1)
	switch {
	case cfg.ProgressStderr && cfg.N >= MinStderrProgressIndex:
		rep := NewStderrProgressReporter(cfg.N)
		go rep.DisplayProgress(&displayWg, progressChan, len(algos), stderr)
	case silentUI || cfg.MachineOutput:
		go func() {
			defer displayWg.Done()
			drainProgressChannel(progressChan)
		}()
	default:
		go displayProgress(&displayWg, progressChan, len(algos), stdout)
	}

	results := runAlgosConcurrent(ctx, runner, algos, cfg, logger, progressChan)
	close(progressChan)
	displayWg.Wait()
	return results
}

func runAlgosConcurrent(
	ctx context.Context,
	runner *fib.Runner,
	algos []fib.Algorithm,
	cfg AppConfig,
	logger *slog.Logger,
	progressChan chan<- progressUpdate,
) []calcResult {
	results := make([]calcResult, len(algos))
	baseOpts := buildFibOptions(cfg, logger)

	if len(algos) == 1 {
		results[0] = runOneAlgo(ctx, runner, algos[0], 0, cfg.N, baseOpts, progressChan)
		return results
	}

	g, groupCtx := errgroup.WithContext(ctx)
	for i, a := range algos {
		idx, algo := i, a
		g.Go(func() error {
			res := runOneAlgo(groupCtx, runner, algo, idx, cfg.N, baseOpts, progressChan)
			results[idx] = res
			return res.Err
		})
	}
	_ = g.Wait()
	return results
}

func runOneAlgo(
	ctx context.Context,
	runner *fib.Runner,
	algo fib.Algorithm,
	idx int,
	n uint64,
	opts fib.Options,
	progressChan chan<- progressUpdate,
) calcResult {
	opts.Algo = algo
	start := nowStamp()
	res, err := runner.Calculate(ctx, n, opts, func(p float64) {
		progressChan <- progressUpdate{calcIndex: idx, value: p}
	})
	return calcResult{
		Name:     algoDisplayName(algo),
		Res:      res,
		Duration: start.since(),
		Err:      wrapCalculationFailure(err, n, opts),
	}
}

func findBestResult(results []calcResult) *calcResult {
	var best *calcResult
	for i := range results {
		if results[i].Err == nil {
			if best == nil || results[i].Duration < best.Duration {
				best = &results[i]
			}
		}
	}
	return best
}

func hasResultMismatch(results []calcResult) bool {
	var (
		firstFib, firstLucas arith.Nat
		hasFirst             bool
	)
	for i := range results {
		if results[i].Err != nil {
			continue
		}
		if !hasFirst {
			firstFib = results[i].Res.Fib
			firstLucas = results[i].Res.Lucas
			hasFirst = true
			continue
		}
		if results[i].Res.Fib.Cmp(firstFib) != 0 || results[i].Res.Lucas.Cmp(firstLucas) != 0 {
			return true
		}
	}
	return false
}

func firstRootCalculationError(results []calcResult) (time.Duration, error) {
	var (
		firstErr error
		firstDur time.Duration
	)
	for i := range results {
		if results[i].Err == nil {
			continue
		}
		if firstErr == nil || (errors.Is(firstErr, context.Canceled) && !errors.Is(results[i].Err, context.Canceled)) {
			firstErr = results[i].Err
			firstDur = results[i].Duration
		}
	}
	if firstErr == nil {
		return 0, errors.New("calculation failed")
	}
	return firstDur, firstErr
}

func presentSingle(
	results []calcResult,
	best *calcResult,
	cfg AppConfig,
	formatMode string,
	rawStdout bool,
	pal palette,
	stdout, stderr io.Writer,
) int {
	seq := cfg.EffectiveSequence()
	prec := cfg.EffectivePrecision()
	if (cfg.Quiet || rawStdout) && best != nil {
		return presentQuietOrRaw(results, best, cfg, seq, formatMode, prec, stdout, stderr)
	}

	sort.Slice(results, func(i, j int) bool {
		if (results[i].Err == nil) != (results[j].Err == nil) {
			return results[i].Err == nil
		}
		return results[i].Duration < results[j].Duration
	})

	tableOut := stdout
	if cfg.Quiet || rawStdout {
		tableOut = io.Discard
	}
	presentComparisonTable(results, pal, tableOut)

	firstValid := findBestResult(results)
	if firstValid == nil {
		_, _ = fmt.Fprintf(stderr, "\nGlobal Status: Failure. No algorithm could complete the calculation.\n")
		rootDur, rootErr := firstRootCalculationError(results)
		code := writeCalculationStatus(stderr, rootErr, rootDur, pal)
		emitMachineError(cfg.MachineOutput, stderr, ErrorCodeFor(rootErr), code, rootErr)
		return code
	}

	if hasResultMismatch(results) {
		_, _ = fmt.Fprintf(stderr, "\n%s\n", mismatchMessage)
		emitMachineError(cfg.MachineOutput, stderr, ErrCodeVerifyFailed, ExitErrorMismatch, mismatchError{})
		return ExitErrorMismatch
	}

	_, _ = fmt.Fprintf(tableOut, "\nGlobal Status: Success. All valid results are consistent.\n")
	if err := writeDisplayResult(firstValid.Res, seq, cfg.N, firstValid.Duration, cfg.Verbose, cfg.Details, cfg.ShowValue, prec, pal, tableOut); err != nil {
		_, _ = fmt.Fprintf(stderr, "Error writing result: %v\n", err)
		emitMachineError(cfg.MachineOutput, stderr, ErrorCodeFor(err), ExitErrorGeneric, err)
		return ExitErrorGeneric
	}
	return ExitSuccess
}

func presentQuietOrRaw(
	results []calcResult,
	best *calcResult,
	cfg AppConfig,
	seq, formatMode string,
	prec int,
	stdout, stderr io.Writer,
) int {
	if hasResultMismatch(results) {
		_, _ = fmt.Fprintf(stderr, "%s\n", mismatchMessage)
		emitMachineError(cfg.MachineOutput, stderr, ErrCodeVerifyFailed, ExitErrorMismatch, mismatchError{})
		return ExitErrorMismatch
	}
	if cfg.OutputFile != "" && formatMode == FormatBin {
		return ExitSuccess
	}
	stdoutFmt := formatMode
	if stdoutFmt == FormatNone && cfg.Quiet && !cfg.FormatExplicit {
		stdoutFmt = FormatSci
	}
	if err := writeFormattedOutput(stdout, best.Res, cfg.N, seq, stdoutFmt, prec); err != nil {
		_, _ = fmt.Fprintf(stderr, "Error writing result: %v\n", err)
		emitMachineError(cfg.MachineOutput, stderr, ErrorCodeFor(err), ExitErrorGeneric, err)
		return ExitErrorGeneric
	}
	return ExitSuccess
}

func saveSingleResultFile(cfg AppConfig, best *calcResult, seq, formatMode string, prec int) error {
	if cfg.OutputFile == "" {
		return nil
	}
	return writeAtomicFile(cfg.OutputFile, func(w io.Writer) error {
		switch formatMode {
		case FormatBin, FormatSci:
			return writeFormattedOutput(w, best.Res, cfg.N, seq, formatMode, prec)
		default:
			return writeMetadataReport(w, best.Res, seq, cfg.N, best.Duration, best.Name, prec)
		}
	})
}

func finalizeCryptoAndSave(
	cfg AppConfig,
	best *calcResult,
	formatMode string,
	rawStdout bool,
	pal palette,
	stdout, stderr io.Writer,
) int {
	seq := cfg.EffectiveSequence()
	prec := cfg.EffectivePrecision()

	if !cfg.IsCryptoActive() {
		if err := saveSingleResultFile(cfg, best, seq, formatMode, prec); err != nil {
			_, _ = fmt.Fprintf(stderr, "Error saving result: %v\n", err)
			emitMachineError(cfg.MachineOutput, stderr, ErrorCodeFor(err), ExitErrorGeneric, err)
			return ExitErrorGeneric
		}
		if cfg.OutputFile != "" && !cfg.Quiet {
			_, _ = fmt.Fprintf(stdout, "\n%s✓ Result saved to: %s%s%s\n",
				pal.success, pal.primary, cfg.OutputFile, pal.reset)
		}
		return ExitSuccess
	}

	streamBin := cfg.OutputFile != "" && formatMode == FormatBin
	if cfg.OutputFile != "" && !streamBin {
		if err := saveSingleResultFile(cfg, best, seq, formatMode, prec); err != nil {
			_, _ = fmt.Fprintf(stderr, "Error saving result: %v\n", err)
			emitMachineError(cfg.MachineOutput, stderr, ErrorCodeFor(err), ExitErrorGeneric, err)
			return ExitErrorGeneric
		}
	}

	certStart := nowStamp()
	builtCert, err := buildAndWriteCert(cfg, best, seq, prec, streamBin)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "Certification failed: %v\n", err)
		emitMachineError(cfg.MachineOutput, stderr, ErrCodeVerifyFailed, ExitErrorMismatch, err)
		return ExitErrorMismatch
	}
	if cfg.ProgressStderr && cfg.N >= MinStderrProgressIndex {
		writeStderrWorkerProgress(stderr, "cert", 1, 1, certStart.since())
	}

	printSavedCryptoStatus(cfg, rawStdout, pal, builtCert.FIBCSHA256, builtCert.LUCCSHA256, stdout)
	if cfg.CompareCertPath == "" {
		return ExitSuccess
	}
	return compareWithExternalCert(cfg, &cert.VerifyResult{Cert: builtCert}, cfg.Quiet, rawStdout, stdout, stderr)
}

func buildAndWriteCert(cfg AppConfig, best *calcResult, seq string, prec int, streamBin bool) (*cert.TitanCertificate, error) {
	buildCfg := cert.BuildConfig{
		N:                cfg.N,
		Sequence:         seq,
		FibLimbs:         best.Res.Fib,
		LucasLimbs:       best.Res.Lucas,
		Algo:             best.Name,
		Duration:         best.Duration,
		Precision:        prec,
		ChallengePrimes:  cfg.EffectiveChallengePrimes(),
		MerkleChunkBytes: cfg.EffectiveMerkleChunkBytes(),
		SignKeyPath:      cfg.SignKey,
	}

	var builtCert *cert.TitanCertificate
	if streamBin {
		err := writeAtomicFile(cfg.OutputFile, func(w io.Writer) error {
			buildCfg.BinOut = w
			var bErr error
			builtCert, bErr = cert.Build(buildCfg)
			return bErr
		})
		if err != nil {
			return nil, err
		}
	} else {
		var err error
		builtCert, err = cert.Build(buildCfg)
		if err != nil {
			return nil, err
		}
	}

	if cfg.CertOut != "" {
		encoded, err := cert.EncodeJSON(builtCert)
		if err != nil {
			return nil, err
		}
		if err := writeAtomicFile(cfg.CertOut, func(w io.Writer) error {
			_, wErr := w.Write(encoded)
			return wErr
		}); err != nil {
			return nil, err
		}
	}
	return builtCert, nil
}

func printSavedCryptoStatus(cfg AppConfig, rawStdout bool, pal palette, fibcSHA, luccSHA string, out io.Writer) {
	if cfg.Quiet || rawStdout {
		return
	}
	if cfg.OutputFile != "" {
		_, _ = fmt.Fprintf(out, "\n%s✓ Result saved to: %s%s%s\n",
			pal.success, pal.primary, cfg.OutputFile, pal.reset)
	}
	if cfg.CertOut != "" {
		switch cfg.EffectiveSequence() {
		case SequenceLucas:
			_, _ = fmt.Fprintf(out, "%s✓ TitanCert saved to: %s%s%s (lucc_sha256=%s)\n",
				pal.success, pal.primary, cfg.CertOut, pal.reset, luccSHA)
		case SequencePair:
			_, _ = fmt.Fprintf(out, "%s✓ TitanCert saved to: %s%s%s (fibc_sha256=%s lucc_sha256=%s)\n",
				pal.success, pal.primary, cfg.CertOut, pal.reset, fibcSHA, luccSHA)
		default:
			_, _ = fmt.Fprintf(out, "%s✓ TitanCert saved to: %s%s%s (fibc_sha256=%s)\n",
				pal.success, pal.primary, cfg.CertOut, pal.reset, fibcSHA)
		}
	}
}

func compareWithExternalCert(cfg AppConfig, vr *cert.VerifyResult, quiet, suppressStdout bool, stdout, stderr io.Writer) int {
	extCert, err := cert.LoadAndVerifyFile(cfg.CompareCertPath, cfg.VerifyPubkey, cfg.RequireEd25519)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "External certificate verification failed: %v\n", err)
		emitMachineError(cfg.MachineOutput, stderr, ErrCodeVerifyFailed, ExitErrorMismatch, err)
		return ExitErrorMismatch
	}
	rep, err := cert.CompareResult(vr, extCert)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "Certificate comparison error: %v\n", err)
		emitMachineError(cfg.MachineOutput, stderr, ErrCodeVerifyFailed, ExitErrorMismatch, err)
		return ExitErrorMismatch
	}
	if !quiet && !suppressStdout {
		if wErr := writeCompareReport(stdout, rep); wErr != nil {
			_, _ = fmt.Fprintf(stderr, "Error writing comparison report: %v\n", wErr)
			emitMachineError(cfg.MachineOutput, stderr, ErrorCodeFor(wErr), ExitErrorGeneric, wErr)
			return ExitErrorGeneric
		}
	}
	if !rep.Match {
		_, _ = fmt.Fprintf(stderr, "Certificate mismatch: %d field(s) differ\n", len(rep.Diffs))
		emitMachineError(cfg.MachineOutput, stderr, ErrCodeVerifyFailed, ExitErrorMismatch,
			fmt.Errorf("certificate mismatch: %d field(s) differ", len(rep.Diffs)))
		return ExitErrorMismatch
	}
	return ExitSuccess
}
