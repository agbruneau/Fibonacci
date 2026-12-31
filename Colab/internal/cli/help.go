package cli

import (
	"fmt"
	"io"
)

func printHelp(w io.Writer) error {
	const helpText = `fibcolab - FibColab v1.0.0 external on-demand Google Colab & SSH VM orchestrator for CPU/ (fibcalc) and GPU/ (fibtitan)

Usage:
  fibcolab auth-check [--auth adc|oauth2] [--lease-file <path>] [--json] [-q] [--progress-stderr]
  fibcolab plan <N> [--provider colab|ssh] [--sequence fib|lucas|pair] [--gpu-profile T4|L4|A100-40|A100-80|H100-80|G4-96|CPU] [--mode gpu|cpu|cross-verify] [--allow-unmeasured] [--high-mem] [--burn-rate <float>] [--hourly-rate-usd <float>] [--timeout <dur>] [--remote-fibc-verify] [--json]
  fibcolab probe [--provider colab --gpu <tier> --yes-spend-cu [--max-cu <float>] | --provider ssh --ssh-host <h> --ssh-user <u> --ssh-key <p> --yes-spend-usd --hourly-rate-usd <usd/h> [--max-usd <usd>]] [flags]
  fibcolab run <N> [--provider colab|ssh] [--sequence fib|lucas|pair] [--mode gpu|cpu] [--gpu <tier>] [budget flags] [flags]
  fibcolab cross-verify <N> [--provider colab|ssh] [--sequence fib|lucas|pair] [--gpu <tier>] [--remote-fibc-verify] [budget flags] [flags]
  fibcolab campaign --provider ssh [--sequence fib|lucas|pair] [--profile A|B] [--dry-run] [--yes-spend-usd --hourly-rate-usd <usd/h> --max-usd <usd>] [flags]
  fibcolab session <up|status|url|stop> [-s <session>] [flags]
  fibcolab stop [--provider colab|ssh] <-s <session|endpoint> | --orphans | --all> [--lease-file <path>] [--json]
  fibcolab version | -v | --version [--json]
  fibcolab help [subcommand] | -h | --help

Key Flags:
  --provider <colab|ssh>             Remote backend transport (default: colab)
  --sequence <fib|lucas|pair>        Sequence mode: F(N) (fib, default), L(N) (lucas, LUCC v1 / TitanCert v1.2), or both (pair)
  --mode <gpu|cpu|cross-verify>      Execution mode for run (gpu|cpu) and plan (gpu|cpu|cross-verify)
  --gpu <best|none|T4|L4|G4|A100|H100> Strict GPU tier allowlist ("best"/"auto" sweeps H100->G4->A100->L4->T4 using estimated rates; --tpu rejected)
  --gpu-profile <profile>            Offline hardware profile for plan (T4|L4|A100-40|A100-80|H100-80|G4-96|CPU; default: L4)
  --auth <adc|oauth2>                Colab CLI auth mode on --provider colab (default: adc)
  --yes-spend-cu                     Explicit consent required before allocating any Colab VM
  --max-cu <float>                   Worst-case Compute Unit ceiling in (0, 50] (default: 10.0)
  --burn-rate <float>                Explicit CU/h burn rate (>= 0.001; for unmeasured tiers without --allow-unmeasured; forbidden with --gpu best / --fallback-tier)
  --allow-unmeasured                 Allow conservative reference CU/h rates for unmeasured tiers (T4/G4/H100/none) and CPU scales > 100B
  --ssh-host <host|ip>               Remote SSH hostname or IP literal (required on --provider ssh)
  --ssh-port <1..65535>              Remote SSH port (default: 22)
  --ssh-user <user>                  Remote POSIX SSH username (required on --provider ssh)
  --ssh-key <path>                   Absolute path to 0600 private key (required on --provider ssh; use $HOME\.ssh\... in PowerShell)
  --ssh-known-hosts <path>           Optional explicit known_hosts file (StrictHostKeyChecking=yes always enforced)
  --remote-work-dir <posix-path>     Canonical absolute non-tmpfs work directory on SSH VM (default: /var/tmp/fibcolab)
  --yes-spend-usd                    Explicit consent required before opening any --provider ssh connection
  --hourly-rate-usd <float>          Mandatory finite USD/h VM rate (>= 0.001) on --provider ssh
  --max-usd <float>                  Worst-case USD ceiling in (0, 100.0] on --provider ssh (default: 5.00)
  --timeout <duration>               Timeout ceiling: (0, 50m] on Colab, (0, 12h] per run/step on SSH
  --campaign-timeout <duration>      Global campaign timeout ceiling in (0, 24h] on --provider ssh
  --ttl <duration>                   Session lease TTL: (0, 50m] on Colab, (0, 12h] on SSH (included in FinOps budget with --keep-session)
  -s, --session <name|endpoint>      Named session to create/reuse/inspect, or session/endpoint target for stop
  --keep-session                     Keep remote session open after probe/run/cross-verify/campaign (bounded by --ttl)
  --orphans / --all                  Stop tracked FibColab orphan sessions or all active sessions (fibcolab stop)
  --profile <A|B>                    Campaign profile for fibcolab campaign (default: B)
  --steps <N1,N2,...>                Optional comma-separated index override for fibcolab campaign
  --dry-run                          Evaluate campaign plan offline at 0 USD without SSH connection (campaign only)
  --max-tbw-gib <uint64>             Optional TBW budget ceiling passed to fibtitan campaign
  --min-nvme-gbs <float>             Optional minimum NVMe throughput floor passed to fibtitan campaign
  --leaf-limbs <uint64>              Optional OOC NTT leaf limbs override for fibcolab campaign
  --out-dir <path>                   Local directory to persist verified campaign report and TitanCert v1.1/v1.2 files
  --checkpoint / --checkpoint-policy Enable OOC checkpointing (auto|half|quarter|all|off; GPU/cross-verify/campaign)
  --resume / --resume-run-id <id>    Resume OOC checkpoint (auto-discover latest matching run or explicit fibcolab-<id>; GPU/cross-verify only)
  --merkle-chunk <0|1M..64M>         RFC 6962 Merkle chunk size propagated to engines (default: 16M)
  --challenge-primes <16..32>        Interactive 63-bit challenge prime count (default: 16; 32 in cross-verify)
  -p, --precision <1..34>            Scientific notation significant digits (default: 7; 34 in cross-verify)
  --cpu-algo <fast|matrix|all>       FibCalc Go native CPU algorithm (default: fast; gmp/fft rejected)
  --remote-fibc-verify               In cross-verify/plan, run 2-pass sequential .fibc/.lucc verify + SHA-256 check on VM
  --pull-fibc <path>                 Opt-in .fibc/.lucc download verified locally before atomic publish
  --max-pull-bytes <size>            Anti-WAN-wall byte ceiling for --pull-fibc (default: 64M)
  --cert-out <path>                  Write locally verified TitanCert v1.1/v1.2 JSON atomically (0600)
  --report-out <path>                Write canonical FibColab v1 JSON report atomically (0600)
  --export-notebook <path>           Export Colab session log via colab log before colab stop (--provider colab)
  --fallback-tier / --fallback-cpu   Cheaper GPU tier fallback on 400/503 / CPU worker fallback on nvcc or ARM64 CUDA fail
  --high-mem                         Request Colab high-RAM machine shape (CPU/T4/A100 on --provider colab)
  --lease-file <path>                Override persistent lease registry path (~/.config/fibcolab/leases.json)
  --progress-stderr                  Emit [worker] phase progress lines on stderr (also enabled when not --quiet)
  --json / -q, --quiet               Structured fibcolab-v1 JSON stdout (all uint64 string-encoded) / quiet stderr
`
	_, err := io.WriteString(w, helpText)
	return err
}

func printSubcommandHelp(w io.Writer, sub string) error {
	if sub == "" || sub == "help" {
		return printHelp(w)
	}
	var text string
	switch sub {
	case "auth-check":
		text = `Usage: fibcolab auth-check [--auth adc|oauth2] [--lease-file <path>] [--json] [-q] [--progress-stderr]
Verify local google-colab-cli (>= 0.8.1), ADC scopes, CU balance, and active/orphan sessions at 0 CU (--provider colab only).
`
	case "plan":
		text = `Usage: fibcolab plan <N> [--provider colab|ssh] [--sequence fib|lucas|pair] [--gpu-profile <profile>] [--mode gpu|cpu|cross-verify] [--allow-unmeasured] [--high-mem] [--burn-rate <float>] [--hourly-rate-usd <float>] [--timeout <dur>] [--remote-fibc-verify] [--json] [-q] [--progress-stderr]
Compute exact 128-bit sizing, R0..R3 regime, RAM/disk feasibility, and worst-case CU/USD cost offline at 0 CU / 0 USD.
`
	case "probe":
		text = `Usage: fibcolab probe [--provider colab|ssh] [--gpu <tier>] [--yes-spend-cu --max-cu <float> | --yes-spend-usd --hourly-rate-usd <usd/h> --max-usd <usd>] [--timeout <dur>] [--ttl <dur>] [-s <name>] [--keep-session] [--fallback-tier] [--fallback-cpu] [--high-mem] [--allow-unmeasured] [--burn-rate <float>] [--export-notebook <path>] [--lease-file <path>] [--json] [-q] [--progress-stderr]
Probe remote GPU/CPU/RAM/filesystem/toolchain capabilities and release the session unless --keep-session is set.
`
	case "run":
		text = `Usage: fibcolab run <N> [--provider colab|ssh] [--sequence fib|lucas|pair] [--mode gpu|cpu] [--gpu <tier>] [budget flags] [--timeout <dur>] [--ttl <dur>] [-s <name>] [--keep-session] [-p <1..34>] [--challenge-primes <16..32>] [--merkle-chunk <0|1M..64M>] [--cpu-algo fast|matrix|all] [--checkpoint] [--checkpoint-policy <auto|half|quarter|all|off>] [--resume] [--resume-run-id <fibcolab-id>] [--pull-fibc <path>] [--max-pull-bytes <size>] [--cert-out <path>] [--report-out <path>] [--export-notebook <path>] [--fallback-tier] [--fallback-cpu] [--high-mem] [--allow-unmeasured] [--lease-file <path>] [--json] [-q] [--progress-stderr]
Execute a single-engine remote computation, sign TitanCert v1.1/v1.2 in /dev/shm (0600), verify locally, and purge remote artifacts (D-08).
`
	case "cross-verify":
		text = `Usage: fibcolab cross-verify <N> [--provider colab|ssh] [--sequence fib|lucas|pair] [--gpu <tier>] [budget flags] [--remote-fibc-verify] [--timeout <dur>] [--ttl <dur>] [-s <name>] [--keep-session] [-p <1..34>] [--challenge-primes <16..32>] [--merkle-chunk <0|1M..64M>] [--cpu-algo fast|matrix|all] [--checkpoint] [--checkpoint-policy <auto|half|quarter|all|off>] [--resume] [--resume-run-id <fibcolab-id>] [--pull-fibc <path>] [--max-pull-bytes <size>] [--cert-out <path>] [--report-out <path>] [--export-notebook <path>] [--fallback-tier] [--fallback-cpu] [--high-mem] [--allow-unmeasured] [--lease-file <path>] [--json] [-q] [--progress-stderr]
Run independent CPU (fibcalc) and GPU (fibtitan) engines on the same VM, cross-verify TitanCert v1.1/v1.2 locally, and purge remote artifacts.
`
	case "campaign":
		text = `Usage: fibcolab campaign --provider ssh [--sequence fib|lucas|pair] [--profile A|B] [--steps <N1,N2,...>] [--dry-run] [--yes-spend-usd --hourly-rate-usd <usd/h> --max-usd <usd>] [--timeout <dur>] [--campaign-timeout <dur>] [--ttl <dur>] [--max-tbw-gib <uint64>] [--min-nvme-gbs <float>] [--merkle-chunk <0|1M..64M>] [--leaf-limbs <uint64>] [--checkpoint-policy <auto|half|quarter|all|off>] [--fallback-cpu] [--out-dir <path>] [--report-out <path>] [-s <name>] [--keep-session] [--lease-file <path>] [--json] [-q] [--progress-stderr]
Orchestrate multi-step fibtitan campaign over hardened OpenSSH (0 USD with --dry-run); verify TitanCert v1.1/v1.2 locally before publishing to --out-dir.
`
	case "session":
		text = `Usage: fibcolab session <up|status|url|stop> [-s <name>] [--auth adc|oauth2] [--lease-file <path>] [--json] [-q] [--progress-stderr]
  session up requires --gpu <tier> --yes-spend-cu [--max-cu <float>] [--ttl <= 50m] [--burn-rate <float>] [--allow-unmeasured] [--high-mem] [--fallback-tier]
Manage reusable Google Colab sessions (--provider colab only).
`
	case "stop":
		text = `Usage: fibcolab stop [--provider colab|ssh] <-s <session|endpoint> | --orphans | --all> [--auth adc|oauth2] [--lease-file <path>] [--json] [-q] [--progress-stderr]
Immediately release a specific session/endpoint, tracked FibColab orphans, or all active sessions at 0 CU.
`
	case "version":
		text = `Usage: fibcolab version | -v | --version [--json]
Print compiled FibColab semantic version, git commit, Go toolchain version, and CU rate table version at 0 CU.
`
	default:
		return fmt.Errorf("%w: unknown subcommand %q for help", ErrUsage, sub)
	}
	_, err := io.WriteString(w, text)
	return err
}
