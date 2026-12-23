package cli

import (
	"fmt"
	"io"

	"github.com/agbruneau/Fib/Colab/internal/report"
)

func emitJSON(w io.Writer, v any) error {
	raw, err := report.MarshalCanonicalJSON(v)
	if err != nil {
		return err
	}
	_, err = w.Write(raw)
	return err
}

func emitAuthCheck(w io.Writer, rep *report.AuthCheckReport, asJSON bool) error {
	if asJSON {
		return emitJSON(w, rep)
	}
	_, err := fmt.Fprintf(w, "auth-check: ok=%t bin=%s version=%s auth=%s email=%s balance_cu=%.2f active=%d orphans=%d\n",
		rep.OK, rep.ColabBin, rep.ColabVersion, rep.AuthMode, rep.Email, rep.UsageBalanceCU, len(rep.Sessions), len(rep.OrphanSessions))
	if rep.RemediationHint != "" {
		_, _ = fmt.Fprintf(w, "remediation: %s\n", rep.RemediationHint)
	}
	return err
}

func emitPlan(w io.Writer, rep *report.PlanReport, asJSON bool) error {
	if asJSON {
		return emitJSON(w, rep)
	}
	_, err := fmt.Fprintf(w, "plan N=%d mode=%s profile=%s regime=%s strategy=%s bitlen=%d limbs=%d fibc_bytes=%d peak_ram=%d peak_disk=%d timeout=%ds est_max_cu=%.4f feasible=%t\n",
		rep.N, rep.Mode, rep.GPUProfile, rep.Regime, rep.Strategy, rep.Bitlen, rep.Limbs, rep.ResultBytes, rep.PeakRAMBytes, rep.PeakDiskBytes, rep.DerivedTimeoutSec, rep.EstimatedMaxCU, rep.Feasible)
	for _, warn := range rep.Warnings {
		_, _ = fmt.Fprintf(w, "warn: %s\n", warn)
	}
	if rep.Reason != "" {
		_, _ = fmt.Fprintf(w, "reason: %s\n", rep.Reason)
	}
	return err
}

func emitProbe(w io.Writer, rep *report.ProbeReport, asJSON bool) error {
	if asJSON {
		return emitJSON(w, rep)
	}
	_, err := fmt.Fprintf(w, "probe session=%s gpu=%s (%s cc=%s) ram_avail=%d tmp_fs=%s tmp_free=%d nvcc=%q avx2=%t bmi2=%t io_uring=%t punch_hole=%t stopped=%t ok=%t\n",
		rep.Session, rep.GPUTier, rep.GPUName, rep.GPUComputeCap, rep.RAMAvailBytes, rep.TmpFSType, rep.TmpFreeBytes, rep.NVCCVersion, rep.AVX2, rep.BMI2, rep.IOUringOK, rep.PunchHoleOK, rep.SessionStopped, rep.OK)
	return err
}

func emitRun(w io.Writer, rep *report.RunReport, asJSON bool) error {
	if asJSON {
		return emitJSON(w, rep)
	}
	_, err := fmt.Fprintf(w, "%s F(%d) = %s (status=%s, fibc_sha256=%s, ed25519=%t, session=%s, stopped=%t, purged=%t)\n",
		rep.Command, rep.N, rep.Sci, rep.ProofStatus, rep.FIBCSHA256, rep.Ed25519Verified, rep.Session, rep.SessionStopped, rep.RemotePurged)
	return err
}

func emitSession(w io.Writer, rep *report.SessionReport, asJSON bool) error {
	if asJSON {
		return emitJSON(w, rep)
	}
	switch rep.Action {
	case "url":
		_, err := fmt.Fprintf(w, "%s\n", rep.URL)
		return err
	case "stop":
		_, err := fmt.Fprintf(w, "stop: stopped=%v failed=%v ok=%t\n", rep.StoppedSessions, rep.FailedSessions, rep.OK)
		return err
	default:
		_, err := fmt.Fprintf(w, "session %s: session=%s endpoint=%s active=%d ok=%t\n",
			rep.Action, rep.Session, rep.Endpoint, len(rep.Sessions), rep.OK)
		return err
	}
}

func printHelp(w io.Writer) {
	const helpText = `fibcolab - External on-demand Google Colab orchestrator for CPU/ (fibcalc) and GPU/ (fibtitan)

Usage:
  fibcolab auth-check [--auth adc|oauth2] [--lease-file <path>] [--json]
  fibcolab plan <N> [--gpu-profile T4|L4|A100-40|A100-80|H100-80|G4-96|CPU] [--mode gpu|cpu|cross-verify] [--json]
  fibcolab probe --gpu <tier> --yes-spend-cu [--max-cu <float>] [--json]
  fibcolab run <N> --gpu <tier> [--mode gpu|cpu] --yes-spend-cu [--max-cu <float>] [flags]
  fibcolab cross-verify <N> --gpu <tier> [--remote-fibc-verify] --yes-spend-cu [--max-cu <float>] [flags]
  fibcolab session <up|status|url|stop> [-s <session>] [flags]
  fibcolab stop <-s <session|endpoint> | --orphans | --all> [--json]
  fibcolab version | -v | --version
  fibcolab help | -h | --help

Key Flags:
  --gpu <none|T4|L4|G4|A100|H100>    Strict GPU tier allowlist (mandatory on spend commands; --tpu rejected)
  --yes-spend-cu                     Explicit consent required before allocating any Colab VM
  --max-cu <float>                   Worst-case Compute Unit ceiling in (0, 50] (default: 10.0)
  --burn-rate <float>                Explicit CU/h burn rate (required for unmeasured tiers T4/G4/H100/none)
  --timeout <duration>               Synchronous timeout ceiling in (0, 50m] (derived from plan by default)
  --merkle-chunk <0|1M..64M>         RFC 6962 Merkle chunk size propagated to both engines (default: 16M)
  --challenge-primes <16..32>        Interactive 63-bit challenge prime count (default: 16; 32 in cross-verify)
  -p, --precision <1..34>            Scientific notation significant digits (default: 7; 34 in cross-verify)
  --remote-fibc-verify               In cross-verify, run 2-pass sequential .fibc verify + SHA-256 check on VM
  --pull-fibc <path>                 Opt-in .fibc download bounded by --max-pull-bytes (default: 64M)
  --cert-out <path>                  Write local TitanCert v1.1 JSON atomically
  --report-out <path>                Write canonical FibColab JSON report atomically
  --export-notebook <path>           Export session log via colab log before colab stop
  --fallback-tier / --fallback-cpu   Cheaper GPU tier fallback on 400/503 / CPU worker fallback on nvcc fail
  --high-mem                         Request Colab high-RAM machine shape (CPU/T4/A100)
  --lease-file <path>                Override persistent lease registry path (~/.config/fibcolab/leases.json)
  --json / -q, --quiet               Structured JSON stdout (all uint64 string-encoded) / quiet stderr
`
	_, _ = io.WriteString(w, helpText)
}
