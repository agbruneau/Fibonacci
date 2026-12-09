package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/oracle"
	"github.com/agbruneau/Fibonacci/FibGPU/internal/protocol"
)

type listDeps struct {
	resolveWorkerBin func(target, engine string) (string, error)
	startWorker      func(ctx context.Context, bin string, args []string) (workerProcess, error)
}

func defaultListDeps() listDeps {
	return listDeps{
		resolveWorkerBin: resolveLocalWorkerBin,
		startWorker:      startOSWorker,
	}
}

func listSubcommand(ctx context.Context, cfg ListConfig, streams IO) int {
	return listWithDeps(ctx, cfg, streams, defaultListDeps())
}

func listWithDeps(ctx context.Context, cfg ListConfig, streams IO, deps listDeps) int {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		RenderError(streams.Err, ctx.Err().Error())
		return ExitTimeoutOrCanceled
	}
	if cfg.Target != TargetLocal {
		RenderError(streams.Err, "--target colab is not supported for list; use --target local")
		return ExitUsage
	}
	if cfg.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, cfg.Timeout)
		defer cancel()
	}

	start := time.Now()
	workerBin, tmpBin, err := prepareListExecution(cfg, deps)
	if err != nil {
		RenderError(streams.Err, err.Error())
		return ExitInfra
	}
	committed := false
	defer func() {
		if committed || tmpBin == "" {
			return
		}
		_ = os.Remove(tmpBin)
	}()

	if !cfg.Quiet {
		RenderProgress(streams.Err, formatListProgress(cfg))
	}

	rawStdout := cfg.Format == ListFormatSci || (cfg.Format == ListFormatBin && cfg.ExportBin == "")
	summary, code, failErr := executeListWorker(ctx, cfg, workerBin, tmpBin, rawStdout, streams.Out, deps)
	if code != ExitOK {
		RenderError(streams.Err, failErr.Error())
		return code
	}

	if fErr := finalizeExportRename(tmpBin, cfg.ExportBin); fErr != nil {
		RenderError(streams.Err, fErr.Error())
		return ExitInfra
	}
	committed = true

	if rawStdout {
		return ExitOK
	}

	res := buildListResult(cfg, summary, time.Since(start))
	if wErr := RenderList(streams.Out, res, cfg.JSON); wErr != nil {
		RenderError(streams.Err, wErr.Error())
		return ExitInfra
	}
	return ExitOK
}

func prepareListExecution(cfg ListConfig, deps listDeps) (workerBin, tmpBin string, err error) {
	workerBin, err = resolveListWorker(cfg, deps)
	if err != nil {
		return "", "", err
	}
	if dErr := validateExportDest(cfg.ExportBin); dErr != nil {
		return "", "", dErr
	}
	tmpBin, err = prepareLocalExportTemp(cfg.ExportBin)
	if err != nil {
		return "", "", err
	}
	return workerBin, tmpBin, nil
}

func executeListWorker(
	ctx context.Context,
	cfg ListConfig,
	workerBin string,
	tmpBin string,
	rawStdout bool,
	out io.Writer,
	deps listDeps,
) (protocol.ListResultMessage, int, error) {
	args := buildListWorkerArgs(cfg, tmpBin)
	starter := deps.startWorker
	if starter == nil {
		starter = startOSWorker
	}
	proc, sErr := starter(ctx, workerBin, args)
	if sErr != nil {
		if ctx.Err() != nil {
			return protocol.ListResultMessage{}, ExitTimeoutOrCanceled, ctx.Err()
		}
		return protocol.ListResultMessage{}, ExitInfra, fmt.Errorf("start worker %s: %w", workerBin, sErr)
	}

	stdinErrCh := feedListStdin(cfg, proc.Stdin())
	var summary protocol.ListResultMessage
	var readErr error
	if rawStdout {
		readErr = copyListStdout(out, proc.Stdout())
	} else {
		summary, readErr = readListResultMessage(proc.Stdout())
	}
	if readErr != nil {
		_ = proc.Kill()
	}

	stdinErr := <-stdinErrCh
	workerCode, waitErr := proc.Wait()
	code, failErr := checkListWorkerOutcome(ctx, readErr, stdinErr, workerCode, waitErr, proc.StderrText())
	return summary, code, failErr
}

func resolveListWorker(cfg ListConfig, deps listDeps) (string, error) {
	resolveWorker := deps.resolveWorkerBin
	if resolveWorker == nil {
		resolveWorker = resolveLocalWorkerBin
	}
	return resolveWorker(cfg.Target, cfg.EffectiveEngine)
}

func formatListProgress(cfg ListConfig) string {
	if cfg.Mode == ListModeRange {
		return fmt.Sprintf("computing Fibonacci range %d..%d with %s (format=%s)", cfg.Start, cfg.End, cfg.EffectiveEngine, cfg.Format)
	}
	return fmt.Sprintf("computing %d Fibonacci terms with %s (format=%s)", len(cfg.Values), cfg.EffectiveEngine, cfg.Format)
}

func buildListWorkerArgs(cfg ListConfig, tmpBin string) []string {
	var args []string
	switch cfg.EffectiveEngine {
	case EngineCUDACuFFT:
		args = append(args, "--mode", "cufft")
	case EngineCUDANTT:
		args = append(args, "--mode", "ntt")
	default:
		if cfg.Threads > 0 {
			args = append(args, "--threads", strconv.Itoa(cfg.Threads))
		}
	}
	if cfg.Mode == ListModeRange {
		args = append(args, "--list-range", fmt.Sprintf("%d..%d", cfg.Start, cfg.End))
	} else {
		args = append(args, "--list-stdin")
	}
	args = append(args, "--format", cfg.Format)
	if cfg.Precision > 0 && cfg.Precision != oracle.DefaultSciPrecision {
		args = append(args, "--precision", strconv.Itoa(cfg.Precision))
	}
	if tmpBin != "" {
		args = append(args, "--export-bin", tmpBin)
	}
	return args
}

func feedListStdin(cfg ListConfig, stdin io.WriteCloser) <-chan error {
	ch := make(chan error, 1)
	if stdin == nil {
		ch <- nil
		return ch
	}
	if cfg.Mode != ListModeValues {
		_ = stdin.Close()
		ch <- nil
		return ch
	}
	go func() {
		defer close(ch)
		bw := bufio.NewWriterSize(stdin, 64*1024)
		var writeErr error
		for _, n := range cfg.Values {
			if _, err := fmt.Fprintf(bw, "%d\n", n); err != nil {
				writeErr = err
				break
			}
		}
		if writeErr == nil {
			writeErr = bw.Flush()
		}
		closeErr := stdin.Close()
		if writeErr != nil {
			ch <- writeErr
			return
		}
		ch <- closeErr
	}()
	return ch
}

func copyListStdout(dst io.Writer, src io.Reader) error {
	if dst == nil {
		dst = io.Discard
	}
	_, err := io.Copy(dst, src)
	return err
}

func readListResultMessage(r io.Reader) (protocol.ListResultMessage, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 8192), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		return protocol.DecodeListResult([]byte(line + "\n"))
	}
	if err := scanner.Err(); err != nil {
		return protocol.ListResultMessage{}, err
	}
	return protocol.ListResultMessage{}, protocol.ErrUnexpectedWorkerEOF
}

func checkListWorkerOutcome(
	ctx context.Context,
	readErr error,
	stdinErr error,
	workerCode int,
	waitErr error,
	stderrText string,
) (int, error) {
	if ctx.Err() != nil || errors.Is(readErr, context.Canceled) || errors.Is(readErr, context.DeadlineExceeded) {
		return ExitTimeoutOrCanceled, formatWorkerFailure(ctx.Err(), waitErr, stderrText)
	}
	if workerCode == ExitUsage {
		return ExitUsage, formatWorkerFailure(readErr, waitErr, stderrText)
	}
	if readErr != nil {
		mapped := protocol.MapWorkerExit(workerCode, false, readErr)
		if mapped == ExitOK {
			mapped = ExitInfra
		}
		return mapped, formatWorkerFailure(readErr, waitErr, stderrText)
	}
	if workerCode != 0 || waitErr != nil {
		mapped := protocol.MapWorkerExit(workerCode, false, nil)
		if mapped == ExitOK {
			mapped = ExitInfra
		}
		return mapped, formatWorkerFailure(nil, waitErr, stderrText)
	}
	if stdinErr != nil {
		return ExitInfra, fmt.Errorf("write list stdin: %w", stdinErr)
	}
	return ExitOK, nil
}

func buildListResult(cfg ListConfig, msg protocol.ListResultMessage, elapsed time.Duration) ListResult {
	precision := cfg.Precision
	if precision == 0 {
		precision = oracle.DefaultSciPrecision
	}
	firstN := cfg.Start
	if cfg.Mode == ListModeValues && len(cfg.Values) > 0 {
		firstN = cfg.Values[0]
	}
	return ListResult{
		Engine:     msg.Engine,
		Target:     cfg.Target,
		Mode:       cfg.Mode,
		Format:     cfg.Format,
		Precision:  precision,
		Count:      msg.Count,
		FirstN:     firstN,
		LastN:      msg.LastN,
		LastBitlen: msg.LastBitlen,
		LastSci:    msg.LastSci,
		TotalBits:  msg.TotalBits,
		ExportBin:  cfg.ExportBin,
		ComputeMS:  msg.ComputeMS,
		WallMS:     float64(elapsed.Microseconds()) / 1000.0,
	}
}
