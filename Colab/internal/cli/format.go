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
	seqSuffix := ""
	if rep.Sequence != "" {
		seqSuffix = fmt.Sprintf(" sequence=%s lucas_bitlen=%d lucas_limbs=%d", rep.Sequence, rep.LucasBitlen, rep.LucasLimbs)
	}
	var err error
	if rep.Provider == "ssh" {
		_, err = fmt.Fprintf(w, "plan N=%d provider=ssh mode=%s%s profile=%s regime=%s strategy=%s bitlen=%d limbs=%d fibc_bytes=%d peak_ram=%d peak_disk=%d timeout=%ds est_max_usd=%.4f feasible=%t\n",
			rep.N, rep.Mode, seqSuffix, rep.GPUProfile, rep.Regime, rep.Strategy, rep.Bitlen, rep.Limbs, rep.ResultBytes, rep.PeakRAMBytes, rep.PeakDiskBytes, rep.DerivedTimeoutSec, rep.EstimatedMaxUSD, rep.Feasible)
	} else {
		_, err = fmt.Fprintf(w, "plan N=%d mode=%s%s profile=%s regime=%s strategy=%s bitlen=%d limbs=%d fibc_bytes=%d peak_ram=%d peak_disk=%d timeout=%ds est_max_cu=%.4f feasible=%t\n",
			rep.N, rep.Mode, seqSuffix, rep.GPUProfile, rep.Regime, rep.Strategy, rep.Bitlen, rep.Limbs, rep.ResultBytes, rep.PeakRAMBytes, rep.PeakDiskBytes, rep.DerivedTimeoutSec, rep.EstimatedMaxCU, rep.Feasible)
	}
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
	_, err := fmt.Fprintf(w, "probe session=%s gpu=%s (%s cc=%s) ram_avail=%d tmp_fs=%s tmp_free=%d nvcc=%q avx2=%t bmi2=%t io_uring=%t punch_hole=%t io_backend=%s arch=%s stopped=%t ok=%t\n",
		rep.Session, rep.GPUTier, rep.GPUName, rep.GPUComputeCap, rep.RAMAvailBytes, rep.TmpFSType, rep.TmpFreeBytes, rep.NVCCVersion, rep.AVX2, rep.BMI2, rep.IOUringOK, rep.PunchHoleOK, rep.IOBackendMode, rep.RemoteArch, rep.SessionStopped, rep.OK)
	if rep.TeardownNotice != "" {
		_, _ = fmt.Fprintf(w, "notice: %s\n", rep.TeardownNotice)
	}
	return err
}

func emitRun(w io.Writer, rep *report.RunReport, asJSON bool) error {
	if asJSON {
		return emitJSON(w, rep)
	}
	var err error
	switch rep.Sequence {
	case "lucas":
		_, err = fmt.Fprintf(w, "%s L(%d) = %s (status=%s, lucc_sha256=%s, ed25519=%t, session=%s, stopped=%t, purged=%t)\n",
			rep.Command, rep.N, rep.LucasSci, rep.ProofStatus, rep.LUCCSHA256, rep.Ed25519Verified, rep.Session, rep.SessionStopped, rep.RemotePurged)
	case "pair":
		_, err = fmt.Fprintf(w, "%s F(%d) = %s, L(%d) = %s (status=%s, fibc_sha256=%s, lucc_sha256=%s, ed25519=%t, session=%s, stopped=%t, purged=%t)\n",
			rep.Command, rep.N, rep.Sci, rep.N, rep.LucasSci, rep.ProofStatus, rep.FIBCSHA256, rep.LUCCSHA256, rep.Ed25519Verified, rep.Session, rep.SessionStopped, rep.RemotePurged)
	default:
		_, err = fmt.Fprintf(w, "%s F(%d) = %s (status=%s, fibc_sha256=%s, ed25519=%t, session=%s, stopped=%t, purged=%t)\n",
			rep.Command, rep.N, rep.Sci, rep.ProofStatus, rep.FIBCSHA256, rep.Ed25519Verified, rep.Session, rep.SessionStopped, rep.RemotePurged)
	}
	if rep.TeardownNotice != "" {
		_, _ = fmt.Fprintf(w, "notice: %s\n", rep.TeardownNotice)
	}
	return err
}

func emitCampaign(w io.Writer, rep *report.CampaignReport, asJSON bool) error {
	if asJSON {
		return emitJSON(w, rep)
	}
	seqSuffix := ""
	if rep.Sequence != "" {
		seqSuffix = " sequence=" + rep.Sequence
	}
	_, err := fmt.Fprintf(w, "campaign provider=%s profile=%s%s dry_run=%t status=%s steps=%d arch=%s io_backend=%s est_max_usd=%.4f purged=%t ok=%t\n",
		rep.Provider, rep.Profile, seqSuffix, rep.DryRun, rep.OverallStatus, len(rep.Steps), rep.RemoteArch, rep.IOBackendMode, rep.EstimatedMaxUSD, rep.RemotePurged, rep.OK)
	if rep.Reason != "" {
		_, _ = fmt.Fprintf(w, "reason: %s\n", rep.Reason)
	}
	if rep.TeardownNotice != "" {
		_, _ = fmt.Fprintf(w, "notice: %s\n", rep.TeardownNotice)
	}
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
	const helpText = `fibcolab - External on-demand Google Colab & SSH VM orchestrator for CPU/ (fibcalc) and GPU/ (fibtitan)

Usage:
  fibcolab auth-check [--auth adc|oauth2] [--lease-file <path>] [--json]
  fibcolab plan <N> [--provider colab|ssh] [--sequence fib|lucas|pair] [--gpu-profile T4|L4|A100-40|A100-80|H100-80|G4-96|CPU] [--mode gpu|cpu|cross-verify] [--json]
  fibcolab probe [--provider colab|ssh] --gpu <tier> --yes-spend-cu [--max-cu <float>] [--json]
  fibcolab run <N> [--provider colab|ssh] [--sequence fib|lucas|pair] [--gpu <tier>] [--mode gpu|cpu] [budget flags] [flags]
  fibcolab cross-verify <N> [--provider colab|ssh] [--sequence fib|lucas|pair] [--gpu <tier>] [--remote-fibc-verify] [budget flags] [flags]
  fibcolab campaign --provider ssh [--sequence fib|lucas|pair] [--profile A|B] [--dry-run] [--yes-spend-usd --hourly-rate-usd <usd/h> --max-usd <usd>] [flags]
  fibcolab session <up|status|url|stop> [-s <session>] [flags]
  fibcolab stop <-s <session|endpoint> | --orphans | --all> [--json]
  fibcolab version | -v | --version
  fibcolab help | -h | --help

Key Flags:
  --provider <colab|ssh>             Remote backend transport (default: colab)
  --sequence <fib|lucas|pair>        Sequence mode: F(N) (fib, default), L(N) (lucas, LUCC v1 / TitanCert v1.2), or both (pair)
  --gpu <best|none|T4|L4|G4|A100|H100> Strict GPU tier allowlist ("best"/"auto" sweeps H100->G4->A100->L4->T4 within --max-cu; --tpu rejected)
  --yes-spend-cu                     Explicit consent required before allocating any Colab VM
  --max-cu <float>                   Worst-case Compute Unit ceiling in (0, 50] (default: 10.0)
  --burn-rate <float>                Explicit CU/h burn rate (required for unmeasured tiers T4/G4/H100/none)
  --ssh-host <host|ip>               Remote SSH hostname or IP literal (required on --provider ssh)
  --ssh-port <1..65535>              Remote SSH port (default: 22)
  --ssh-user <user>                  Remote POSIX SSH username (required on --provider ssh)
  --ssh-key <path>                   Absolute path to 0600 private key (required on --provider ssh)
  --ssh-known-hosts <path>           Optional explicit known_hosts file (StrictHostKeyChecking=yes always enforced)
  --remote-work-dir <posix-path>     Remote non-tmpfs work directory on SSH VM (default: /var/tmp/fibcolab)
  --yes-spend-usd                    Explicit consent required before opening any --provider ssh connection
  --hourly-rate-usd <float>          Mandatory finite USD/h VM rate on --provider ssh
  --max-usd <float>                  Worst-case USD ceiling in (0, 100.0] on --provider ssh (default: 5.00)
  --timeout <duration>               Timeout ceiling: (0, 50m] on Colab, (0, 12h] per run/step on SSH
  --campaign-timeout <duration>      Global campaign timeout ceiling in (0, 24h] on --provider ssh
  --profile <A|B>                    Campaign profile for fibcolab campaign (default: B)
  --steps <N1,N2,...>                Optional comma-separated index override for fibcolab campaign
  --dry-run                          Evaluate campaign plan offline at 0 USD without SSH connection
  --max-tbw-gib <uint64>             Optional TBW budget ceiling passed to fibtitan campaign
  --min-nvme-gbs <float>             Optional minimum NVMe throughput floor passed to fibtitan campaign
  --out-dir <path>                   Local directory to persist pulled campaign report and TitanCert v1.1/v1.2 files
  --checkpoint / --checkpoint-policy Enable OOC checkpointing (auto|half|quarter|all|off)
  --resume                           Resume from preserved checkpoints under <remote-work-dir>/<run_id>/ckpt
  --merkle-chunk <0|1M..64M>         RFC 6962 Merkle chunk size propagated to both engines (default: 16M)
  --challenge-primes <16..32>        Interactive 63-bit challenge prime count (default: 16; 32 in cross-verify)
  -p, --precision <1..34>            Scientific notation significant digits (default: 7; 34 in cross-verify)
  --remote-fibc-verify               In cross-verify, run 2-pass sequential .fibc/.lucc verify + SHA-256 check on VM
  --pull-fibc <path>                 Opt-in .fibc/.lucc download bounded by --max-pull-bytes (default: 64M)
  --cert-out <path>                  Write local TitanCert v1.1/v1.2 JSON atomically
  --report-out <path>                Write canonical FibColab JSON report atomically
  --export-notebook <path>           Export session log via colab log before colab stop
  --fallback-tier / --fallback-cpu   Cheaper GPU tier fallback on 400/503 / CPU worker fallback on nvcc fail
  --high-mem                         Request Colab high-RAM machine shape (CPU/T4/A100)
  --lease-file <path>                Override persistent lease registry path (~/.config/fibcolab/leases.json)
  --progress-stderr                  Emit [worker] phase progress lines on stderr (also enabled when not --quiet)
  --json / -q, --quiet               Structured JSON stdout (all uint64 string-encoded) / quiet stderr
`
	_, _ = io.WriteString(w, helpText)
}
