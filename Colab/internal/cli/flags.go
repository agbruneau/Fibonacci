package cli

import (
	"fmt"
	"slices"

	"github.com/agbruneau/Fib/Colab/internal/orchestrator"
)

// canonicalFlagName maps short aliases to their canonical long flag name.
func canonicalFlagName(name string) string {
	switch name {
	case "-q":
		return "--quiet"
	case "-s":
		return "--session"
	case "-p":
		return "--precision"
	default:
		return name
	}
}

// isValueFlag reports whether name is a known flag requiring a value argument.
func isValueFlag(name string) bool {
	switch canonicalFlagName(name) {
	case "--provider", "--ssh-host", "--ssh-port", "--ssh-user", "--ssh-key",
		"--ssh-known-hosts", "--remote-work-dir", "--mode", "--sequence",
		"--gpu", "--gpu-profile", "--auth", "--cpu-algo", "--merkle-chunk",
		"--profile", "--steps", "--checkpoint-policy", "--resume-run-id", "--out-dir",
		"--session", "--pull-fibc", "--cert-out", "--report-out", "--export-notebook",
		"--lease-file", "--max-cu", "--burn-rate", "--timeout", "--ttl",
		"--hourly-rate-usd", "--max-usd", "--campaign-timeout",
		"--max-tbw-gib", "--min-nvme-gbs", "--leaf-limbs",
		"--precision", "--challenge-primes", "--max-pull-bytes":
		return true
	default:
		return false
	}
}

// allCLIModalFlags lists every supported flag (and short aliases) for help synchronization tests.
func allCLIModalFlags() []string {
	return []string{
		"--provider", "--sequence", "--mode", "--gpu", "--gpu-profile", "--auth",
		"--yes-spend-cu", "--max-cu", "--burn-rate", "--allow-unmeasured",
		"--ssh-host", "--ssh-port", "--ssh-user", "--ssh-key", "--ssh-known-hosts", "--remote-work-dir",
		"--yes-spend-usd", "--hourly-rate-usd", "--max-usd",
		"--timeout", "--campaign-timeout", "--ttl",
		"-s", "--session", "--keep-session", "--orphans", "--all",
		"--profile", "--steps", "--dry-run", "--max-tbw-gib", "--min-nvme-gbs", "--leaf-limbs", "--out-dir",
		"--checkpoint", "--checkpoint-policy", "--resume", "--resume-run-id",
		"--merkle-chunk", "--challenge-primes", "-p", "--precision", "--cpu-algo",
		"--remote-fibc-verify", "--pull-fibc", "--max-pull-bytes",
		"--cert-out", "--report-out", "--export-notebook",
		"--fallback-tier", "--fallback-cpu", "--high-mem",
		"--lease-file", "--progress-stderr", "--json", "-q", "--quiet",
	}
}

var (
	commonOpFlags = []string{"--json", "--quiet", "--progress-stderr"}

	sshConnFlags = []string{
		"--ssh-host", "--ssh-port", "--ssh-user", "--ssh-key",
		"--ssh-known-hosts", "--remote-work-dir",
	}
	sshBudgetFlags = []string{
		"--yes-spend-usd", "--hourly-rate-usd", "--max-usd",
	}
	colabBudgetFlags = []string{
		"--auth", "--gpu", "--yes-spend-cu", "--max-cu", "--burn-rate",
		"--allow-unmeasured", "--high-mem", "--fallback-tier",
	}
	computeCommonFlags = []string{
		"--provider", "--sequence", "--timeout", "--ttl", "--session", "--keep-session",
		"--precision", "--challenge-primes", "--merkle-chunk", "--cpu-algo",
		"--checkpoint", "--checkpoint-policy", "--resume", "--resume-run-id",
		"--pull-fibc", "--max-pull-bytes", "--cert-out", "--report-out",
		"--lease-file", "--fallback-cpu",
	}
	planBaseFlags = []string{
		"--provider", "--sequence", "--gpu-profile", "--mode",
		"--remote-fibc-verify", "--allow-unmeasured", "--timeout",
	}
	probeBaseFlags = []string{
		"--provider", "--timeout", "--ttl", "--session", "--keep-session",
		"--lease-file", "--fallback-cpu",
	}
	campaignFlags = []string{
		"--provider", "--sequence", "--profile", "--steps", "--dry-run",
		"--max-tbw-gib", "--min-nvme-gbs", "--merkle-chunk", "--leaf-limbs",
		"--out-dir", "--report-out", "--checkpoint-policy", "--fallback-cpu",
		"--timeout", "--campaign-timeout", "--ttl", "--session", "--keep-session",
		"--lease-file",
	}
)

func addFlagGroups(dst map[string]bool, groups ...[]string) {
	for _, g := range groups {
		for _, f := range g {
			dst[f] = true
		}
	}
}

func addProviderComputeFlags(dst map[string]bool, ssh bool) {
	if ssh {
		addFlagGroups(dst, sshConnFlags, sshBudgetFlags, []string{"--gpu", "--allow-unmeasured"})
		return
	}
	addFlagGroups(dst, colabBudgetFlags, []string{"--export-notebook"})
}

func allowedFlagsFor(cmd *Command) map[string]bool {
	allowed := make(map[string]bool, 40)
	ssh := cmd.Provider == orchestrator.ProviderSSH
	switch cmd.Subcommand {
	case "version":
		addFlagGroups(allowed, []string{"--json"})
	case "auth-check":
		addFlagGroups(allowed, commonOpFlags, []string{"--provider", "--auth", "--lease-file"})
	case "plan":
		addPlanFlags(allowed, ssh)
	case "probe":
		addProbeFlags(allowed, ssh)
	case "run":
		addFlagGroups(allowed, commonOpFlags, computeCommonFlags, []string{"--mode"})
		addProviderComputeFlags(allowed, ssh)
	case "cross-verify":
		addFlagGroups(allowed, commonOpFlags, computeCommonFlags, []string{"--remote-fibc-verify"})
		addProviderComputeFlags(allowed, ssh)
	case "campaign":
		addFlagGroups(allowed, commonOpFlags, sshConnFlags, sshBudgetFlags, campaignFlags)
	case "session":
		addSessionFlags(allowed, cmd.SessionAction)
	case "stop":
		addStopFlags(allowed, ssh)
	}
	return allowed
}

func addPlanFlags(dst map[string]bool, ssh bool) {
	addFlagGroups(dst, commonOpFlags, planBaseFlags)
	if ssh {
		addFlagGroups(dst, []string{"--hourly-rate-usd"})
		return
	}
	addFlagGroups(dst, []string{"--high-mem", "--burn-rate"})
}

func addProbeFlags(dst map[string]bool, ssh bool) {
	addFlagGroups(dst, commonOpFlags, probeBaseFlags)
	if ssh {
		addFlagGroups(dst, sshConnFlags, sshBudgetFlags, []string{"--gpu"})
		return
	}
	addFlagGroups(dst, colabBudgetFlags, []string{"--export-notebook"})
}

func addSessionFlags(dst map[string]bool, action string) {
	addFlagGroups(dst, commonOpFlags, []string{"--provider", "--auth", "--session", "--lease-file"})
	if action == "up" {
		addFlagGroups(dst, colabBudgetFlags, []string{"--ttl"})
	}
}

func addStopFlags(dst map[string]bool, ssh bool) {
	addFlagGroups(dst, commonOpFlags, []string{"--provider", "--session", "--orphans", "--all", "--lease-file"})
	if ssh {
		addFlagGroups(dst, sshConnFlags)
		return
	}
	addFlagGroups(dst, []string{"--auth"})
}

func validateFlagAllowlist(cmd *Command, seenFlags map[string]bool) error {
	allowed := allowedFlagsFor(cmd)
	flags := make([]string, 0, len(seenFlags))
	for f := range seenFlags {
		flags = append(flags, f)
	}
	slices.Sort(flags)
	for _, f := range flags {
		if !allowed[f] {
			return fmt.Errorf("%w: %s", ErrUsage, flagRejectionHint(cmd, f))
		}
	}
	return nil
}

func flagRejectionHint(cmd *Command, flagName string) string {
	sub := cmd.Subcommand
	if sub == "session" && cmd.SessionAction != "" {
		sub = "session " + cmd.SessionAction
	}
	if hint := specificFlagHint(cmd.Subcommand, sub, flagName); hint != "" {
		return hint
	}
	if isSSHOnlyFlag(flagName) && cmd.Provider != orchestrator.ProviderSSH {
		return fmt.Sprintf("flag %s requires --provider ssh (not valid for %s with --provider %s)", flagName, sub, cmd.Provider)
	}
	if isColabOnlyFlag(flagName) && cmd.Provider == orchestrator.ProviderSSH {
		return fmt.Sprintf("flag %s is only valid with --provider colab (not supported for %s with --provider ssh)", flagName, sub)
	}
	return fmt.Sprintf("flag %s is not supported for %s (provider=%s)", flagName, sub, cmd.Provider)
}

func specificFlagHint(subcommand, displaySub, flagName string) string {
	switch flagName {
	case "--gpu":
		if subcommand == "plan" {
			return fmt.Sprintf("flag --gpu is not valid for %s (use --gpu-profile <T4|L4|A100-40|A100-80|H100-80|G4-96|CPU>)", displaySub)
		}
	case "--gpu-profile":
		return fmt.Sprintf("flag --gpu-profile is only valid for plan (use --gpu for %s)", displaySub)
	case "--dry-run":
		return fmt.Sprintf("flag --dry-run is only supported for campaign (use 'fibcolab plan' for offline 0-CU/0-USD sizing instead of %s)", displaySub)
	case "--mode":
		if subcommand == "cross-verify" {
			return "flag --mode is not valid for cross-verify (cross-verify always runs both CPU and GPU engines)"
		}
	case "--remote-fibc-verify":
		if subcommand == "run" {
			return "flag --remote-fibc-verify is only supported for cross-verify and plan"
		}
	case "--resume", "--resume-run-id":
		if subcommand == "campaign" {
			return fmt.Sprintf("flag %s is not supported for campaign (use --checkpoint-policy instead)", flagName)
		}
	case "--report-out":
		if subcommand == "probe" {
			return "flag --report-out is not supported for probe (use --json and redirect stdout)"
		}
	}
	return ""
}

func isSSHOnlyFlag(name string) bool {
	return slices.Contains(sshConnFlags, name) || slices.Contains(sshBudgetFlags, name) || name == "--campaign-timeout"
}

func isColabOnlyFlag(name string) bool {
	switch name {
	case "--auth", "--yes-spend-cu", "--max-cu", "--burn-rate", "--high-mem", "--fallback-tier", "--export-notebook":
		return true
	default:
		return false
	}
}
