package app

import (
	"fmt"
	"io"
	"time"

	"github.com/agbruneau/Fib/CPU/internal/apperrors"
	"github.com/agbruneau/Fib/CPU/internal/cli"
	"github.com/agbruneau/Fib/CPU/internal/config"
	"github.com/agbruneau/Fib/CPU/internal/orchestration"
	"github.com/agbruneau/Fib/CPU/internal/ui"
)

// runVerify executes standalone -verify mode on a .fibc frame stream or
// .cert.json TitanCertificate, optionally comparing against -compare-cert.
func (a *Application) runVerify(out io.Writer) int {
	res, err := cli.VerifyTarget(cli.VerifyTargetConfig{
		Path:               a.Config.VerifyPath,
		Precision:          a.Config.EffectivePrecision(),
		ChallengePrimes:    a.Config.EffectiveChallengePrimes(),
		MerkleChunkBytes:   a.Config.EffectiveMerkleChunkBytes(),
		ExpectedMerkleRoot: a.Config.ExpectedMerkleRoot,
		VerifyPubkeyPath:   a.Config.VerifyPubkey,
		RequireEd25519:     a.Config.RequireEd25519,
	})
	if err != nil {
		fmt.Fprintf(a.ErrWriter, "Verification failed: %v\n", err)
		a.emitMachineError(apperrors.ErrCodeVerifyFailed, apperrors.ExitErrorMismatch, err)
		return apperrors.ExitErrorMismatch
	}
	if !a.Config.Quiet {
		if wErr := cli.WriteVerifyReport(out, res); wErr != nil {
			fmt.Fprintf(a.ErrWriter, "Error writing verification report: %v\n", wErr)
			a.emitMachineError(apperrors.ErrorCodeFor(wErr), apperrors.ExitErrorGeneric, wErr)
			return apperrors.ExitErrorGeneric
		}
	}

	if a.Config.CompareCertPath == "" {
		return apperrors.ExitSuccess
	}
	return a.compareWithExternalCert(res, a.Config.Quiet, false, out)
}

// finalizeCryptoAndSave handles output saving and optional TitanCert creation,
// signing, and comparison after a successful single-value calculation.
// When no crypto flags are set it delegates directly to saveResultIfNeeded
// with zero overhead.
func (a *Application) finalizeCryptoAndSave(
	best *orchestration.CalculationResult,
	outputCfg cli.OutputConfig,
	rawStdout bool,
	out io.Writer,
) int {
	if !a.Config.IsCryptoActive() {
		if err := a.saveResultIfNeeded(best, outputCfg); err != nil {
			return apperrors.ExitErrorGeneric
		}
		if outputCfg.OutputFile != "" && !outputCfg.Quiet {
			fmt.Fprintf(out, "\n%s✓ Result saved to: %s%s%s\n",
				ui.ColorGreen(), ui.ColorCyan(), outputCfg.OutputFile, ui.ColorReset())
		}
		return apperrors.ExitSuccess
	}

	// If writing a binary FIBC file via -o AND certifying, stream once into -o + SHA-256 + Merkle.
	streamBinOut, code := a.prepareOutputBeforeCert(best, outputCfg)
	if code != apperrors.ExitSuccess {
		return code
	}

	certStart := time.Now()
	cert, err := cli.BuildTitanCertificate(cli.CertBuildConfig{
		N:                a.Config.N,
		Sequence:         a.Config.EffectiveSequence(),
		Result:           best.Result,
		LucasResult:      best.LucasResult,
		Algo:             best.Name,
		Duration:         best.Duration,
		Precision:        outputCfg.Precision,
		ChallengePrimes:  a.Config.EffectiveChallengePrimes(),
		MerkleChunkBytes: a.Config.EffectiveMerkleChunkBytes(),
		SignKeyPath:      a.Config.SignKey,
		CertOutPath:      a.Config.CertOut,
		BinOutPath:       streamBinOut,
	})
	if err != nil {
		fmt.Fprintf(a.ErrWriter, "Certification failed: %v\n", err)
		a.emitMachineError(apperrors.ErrCodeVerifyFailed, apperrors.ExitErrorMismatch, err)
		return apperrors.ExitErrorMismatch
	}
	if a.Config.ProgressStderr && a.Config.N >= cli.MinStderrProgressIndex {
		cli.WriteStderrWorkerProgress(a.ErrWriter, "cert", 1, 1, time.Since(certStart))
	}

	a.printSavedCryptoStatus(outputCfg, rawStdout, cert.FIBCSHA256, cert.LUCCSHA256, out)
	if a.Config.CompareCertPath == "" {
		return apperrors.ExitSuccess
	}
	return a.compareWithExternalCert(&cli.VerifyResult{Cert: cert}, outputCfg.Quiet, rawStdout && outputCfg.Format == config.FormatBin, out)
}

func (a *Application) prepareOutputBeforeCert(best *orchestration.CalculationResult, outputCfg cli.OutputConfig) (binOutPath string, exitCode int) {
	if outputCfg.OutputFile == "" {
		return "", apperrors.ExitSuccess
	}
	if outputCfg.Format == config.FormatBin {
		return outputCfg.OutputFile, apperrors.ExitSuccess
	}
	if err := a.saveResultIfNeeded(best, outputCfg); err != nil {
		return "", apperrors.ExitErrorGeneric
	}
	return "", apperrors.ExitSuccess
}

func (a *Application) printSavedCryptoStatus(outputCfg cli.OutputConfig, rawStdout bool, fibcSHA, luccSHA string, out io.Writer) {
	if outputCfg.Quiet || rawStdout {
		return
	}
	if outputCfg.OutputFile != "" {
		fmt.Fprintf(out, "\n%s✓ Result saved to: %s%s%s\n",
			ui.ColorGreen(), ui.ColorCyan(), outputCfg.OutputFile, ui.ColorReset())
	}
	if a.Config.CertOut != "" {
		switch a.Config.EffectiveSequence() {
		case config.SequenceLucas:
			fmt.Fprintf(out, "%s✓ TitanCert saved to: %s%s%s (lucc_sha256=%s)\n",
				ui.ColorGreen(), ui.ColorCyan(), a.Config.CertOut, ui.ColorReset(), luccSHA)
		case config.SequencePair:
			fmt.Fprintf(out, "%s✓ TitanCert saved to: %s%s%s (fibc_sha256=%s lucc_sha256=%s)\n",
				ui.ColorGreen(), ui.ColorCyan(), a.Config.CertOut, ui.ColorReset(), fibcSHA, luccSHA)
		default:
			fmt.Fprintf(out, "%s✓ TitanCert saved to: %s%s%s (fibc_sha256=%s)\n",
				ui.ColorGreen(), ui.ColorCyan(), a.Config.CertOut, ui.ColorReset(), fibcSHA)
		}
	}
}

func (a *Application) compareWithExternalCert(vr *cli.VerifyResult, quiet, suppressStdout bool, out io.Writer) int {
	extCert, err := cli.LoadAndVerifyCertFile(a.Config.CompareCertPath, a.Config.VerifyPubkey, a.Config.RequireEd25519)
	if err != nil {
		fmt.Fprintf(a.ErrWriter, "External certificate verification failed: %v\n", err)
		a.emitMachineError(apperrors.ErrCodeVerifyFailed, apperrors.ExitErrorMismatch, err)
		return apperrors.ExitErrorMismatch
	}
	rep, err := cli.CompareVerifyResultToCert(vr, extCert)
	if err != nil {
		fmt.Fprintf(a.ErrWriter, "Certificate comparison error: %v\n", err)
		a.emitMachineError(apperrors.ErrCodeVerifyFailed, apperrors.ExitErrorMismatch, err)
		return apperrors.ExitErrorMismatch
	}
	if !quiet && !suppressStdout {
		if wErr := cli.WriteCompareReport(out, rep); wErr != nil {
			fmt.Fprintf(a.ErrWriter, "Error writing comparison report: %v\n", wErr)
			a.emitMachineError(apperrors.ErrorCodeFor(wErr), apperrors.ExitErrorGeneric, wErr)
			return apperrors.ExitErrorGeneric
		}
	}
	if !rep.Match {
		fmt.Fprintf(a.ErrWriter, "Certificate mismatch: %d field(s) differ\n", len(rep.Diffs))
		a.emitMachineError(apperrors.ErrCodeVerifyFailed, apperrors.ExitErrorMismatch, fmt.Errorf("certificate mismatch: %d field(s) differ", len(rep.Diffs)))
		return apperrors.ExitErrorMismatch
	}
	return apperrors.ExitSuccess
}
