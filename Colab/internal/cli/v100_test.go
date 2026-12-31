package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/agbruneau/Fib/Colab/internal/budget"
	"github.com/agbruneau/Fib/Colab/internal/colabcli"
	"github.com/agbruneau/Fib/Colab/internal/orchestrator"
	"github.com/agbruneau/Fib/Colab/internal/report"
)

type failWriter struct {
	failAfter int
	writes    int
}

func (f *failWriter) Write(p []byte) (int, error) {
	f.writes++
	if f.writes > f.failAfter {
		return 0, errors.New("simulated stdout failure")
	}
	return len(p), nil
}

func TestVersionAndSubcommandHelpV100(t *testing.T) {
	t.Parallel()

	if Version != "1.0.0" {
		t.Errorf("default Version = %q, want 1.0.0", Version)
	}

	// resolveBuildCommit coverage across all VCS metadata combinations.
	if got := resolveBuildCommit("abc1234", nil, false); got != "abc1234" {
		t.Errorf("explicit commit = %q, want abc1234", got)
	}
	if got := resolveBuildCommit("unknown", nil, false); got != "unknown" {
		t.Errorf("nil BuildInfo commit = %q, want unknown", got)
	}
	if got := resolveBuildCommit("unknown", &debug.BuildInfo{}, true); got != "unknown" {
		t.Errorf("empty BuildInfo commit = %q, want unknown", got)
	}
	biClean := &debug.BuildInfo{Settings: []debug.BuildSetting{
		{Key: "vcs.revision", Value: "0123456789abcdef"},
		{Key: "vcs.modified", Value: "false"},
	}}
	if got := resolveBuildCommit("unknown", biClean, true); got != "0123456" {
		t.Errorf("clean vcs commit = %q, want 0123456", got)
	}
	biDirty := &debug.BuildInfo{Settings: []debug.BuildSetting{
		{Key: "vcs.revision", Value: "deadbeef1234"},
		{Key: "vcs.modified", Value: "true"},
	}}
	if got := resolveBuildCommit("", biDirty, true); got != "deadbee-dirty" {
		t.Errorf("dirty vcs commit = %q, want deadbee-dirty", got)
	}

	// version --json / -v --json / --version --json
	for _, args := range [][]string{
		{"version", "--json"},
		{"-v", "--json"},
		{"--version", "--json"},
	} {
		var out, errBuf bytes.Buffer
		if rc := Run(t.Context(), args, &out, &errBuf); rc != ExitOK {
			t.Fatalf("Run(%v) rc=%d stderr=%s", args, rc, errBuf.String())
		}
		var vr report.VersionReport
		if err := json.Unmarshal(out.Bytes(), &vr); err != nil {
			t.Fatalf("unmarshal VersionReport for %v: %v (raw=%q)", args, err, out.String())
		}
		if !vr.OK || vr.SchemaVersion != report.SchemaVersion || vr.Version != Version || vr.RateVersion != budget.RateVersion || vr.GoVersion == "" {
			t.Errorf("unexpected VersionReport for %v: %+v", args, vr)
		}
	}

	// version --help and version error cases.
	var out, errBuf bytes.Buffer
	if rc := Run(t.Context(), []string{"version", "--help"}, &out, &errBuf); rc != ExitOK || !strings.Contains(out.String(), "fibcolab version") {
		t.Fatalf("version --help rc=%d out=%q", rc, out.String())
	}
	if _, err := ParseArgs([]string{"version", "--gpu", "L4"}); !errors.Is(err, ErrUsage) {
		t.Errorf("version --gpu L4 err = %v, want ErrUsage", err)
	}

	// help <subcommand> and <subcommand> --help for every subcommand.
	subs := []string{"auth-check", "plan", "probe", "run", "cross-verify", "campaign", "session", "stop", "version", "help"}
	for _, sub := range subs {
		out.Reset()
		errBuf.Reset()
		if rc := Run(t.Context(), []string{"help", sub}, &out, &errBuf); rc != ExitOK || !strings.Contains(out.String(), "Usage:") {
			t.Errorf("help %s rc=%d out=%q err=%q", sub, rc, out.String(), errBuf.String())
		}
		out.Reset()
		if rc := Run(t.Context(), []string{sub, "-h"}, &out, &errBuf); rc != ExitOK || !strings.Contains(out.String(), "Usage:") {
			t.Errorf("%s -h rc=%d out=%q", sub, rc, out.String())
		}
	}
	if _, err := ParseArgs([]string{"help", "bogus"}); !errors.Is(err, ErrUsage) {
		t.Errorf("help bogus err = %v, want ErrUsage", err)
	}
	if _, err := ParseArgs([]string{"help", "plan", "extra"}); !errors.Is(err, ErrUsage) {
		t.Errorf("help plan extra err = %v, want ErrUsage", err)
	}
	if err := printSubcommandHelp(&out, "bogus"); !errors.Is(err, ErrUsage) {
		t.Errorf("printSubcommandHelp(bogus) err = %v, want ErrUsage", err)
	}
}

func TestHelpDocumentsAllFlags(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	if err := printHelp(&buf); err != nil {
		t.Fatalf("printHelp failed: %v", err)
	}
	text := buf.String()
	for _, flagName := range allCLIModalFlags() {
		if !strings.Contains(text, flagName) {
			t.Errorf("printHelp output is missing flag %q", flagName)
		}
	}
	if !strings.Contains(text, "estimated rates") || !strings.Contains(text, "--provider ssh") {
		t.Errorf("printHelp missing --gpu best estimated rate note or --provider ssh on probe")
	}
}

func TestStrictFlagAllowlistAndCrossConstraints(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		args     []string
		wantHint string
	}{
		{"dry_run_on_run", []string{"run", "1M", "--gpu", "L4", "--yes-spend-cu", "--dry-run"}, "campaign"},
		{"dry_run_on_probe", []string{"probe", "--gpu", "L4", "--yes-spend-cu", "--dry-run"}, "campaign"},
		{"dry_run_on_xver", []string{"cross-verify", "1M", "--gpu", "L4", "--yes-spend-cu", "--dry-run"}, "campaign"},
		{"gpu_on_plan", []string{"plan", "1M", "--gpu", "A100"}, "--gpu-profile"},
		{"gpu_profile_on_run", []string{"run", "1M", "--gpu", "L4", "--gpu-profile", "A100-80"}, "--gpu-profile"},
		{"report_out_on_probe", []string{"probe", "--gpu", "L4", "--yes-spend-cu", "--report-out", "p.json"}, "--report-out"},
		{"mode_on_xver", []string{"cross-verify", "1M", "--gpu", "L4", "--mode", "gpu"}, "--mode"},
		{"remote_fibc_verify_on_run", []string{"run", "1M", "--gpu", "L4", "--remote-fibc-verify"}, "cross-verify"},
		{"resume_on_campaign", []string{"campaign", "--provider", "ssh", "--dry-run", "--resume"}, "--checkpoint-policy"},
		{"resume_run_id_on_campaign", []string{"campaign", "--provider", "ssh", "--dry-run", "--resume-run-id", "fibcolab-1"}, "--checkpoint-policy"},
		{"checkpoint_on_cpu_run", []string{"run", "1M", "--mode", "cpu", "--gpu", "none", "--checkpoint"}, "--mode cpu"},
		{"ckpt_policy_on_cpu_run", []string{"run", "1M", "--mode", "cpu", "--gpu", "none", "--checkpoint-policy", "auto"}, "--mode cpu"},
		{"resume_on_cpu_run", []string{"run", "1M", "--mode", "cpu", "--gpu", "none", "--resume"}, "--mode cpu"},
		{"resume_run_id_on_cpu_run", []string{"run", "1M", "--mode", "cpu", "--gpu", "none", "--resume-run-id", "fibcolab-1"}, "--mode cpu"},
		{"session_up_on_ssh", []string{"session", "up", "--provider", "ssh", "--ssh-host", "10.0.0.1", "--ssh-user", "ubuntu", "--ssh-key", "/id"}, "--provider colab"},
		{"session_status_with_gpu", []string{"session", "status", "--gpu", "L4"}, "session status"},
		{"burn_rate_with_gpu_best", []string{"run", "1M", "--gpu", "best", "--burn-rate", "2.0", "--yes-spend-cu"}, "--burn-rate"},
		{"burn_rate_with_gpu_auto", []string{"probe", "--gpu", "auto", "--burn-rate", "2.0", "--yes-spend-cu"}, "--burn-rate"},
		{"burn_rate_with_fallback_tier", []string{"run", "1M", "--gpu", "L4", "--fallback-tier", "--burn-rate", "2.0", "--yes-spend-cu"}, "--burn-rate"},
		{"ssh_flag_on_colab_run", []string{"run", "1M", "--gpu", "L4", "--ssh-host", "10.0.0.1"}, "--provider ssh"},
		{"colab_flag_on_ssh_run", []string{"run", "1M", "--provider", "ssh", "--ssh-host", "10.0.0.1", "--ssh-user", "ubuntu", "--ssh-key", "/id", "--yes-spend-cu"}, "--provider colab"},
		{"auth_check_with_gpu", []string{"auth-check", "--gpu", "L4"}, "auth-check"},
		{"campaign_with_cert_out", []string{"campaign", "--provider", "ssh", "--dry-run", "--cert-out", "a.json"}, "campaign"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := ParseArgs(tc.args)
			if !errors.Is(err, ErrUsage) {
				t.Fatalf("ParseArgs(%v) err = %v, want ErrUsage", tc.args, err)
			}
			if !strings.Contains(err.Error(), tc.wantHint) {
				t.Errorf("ParseArgs(%v) err = %q, want hint containing %q", tc.args, err.Error(), tc.wantHint)
			}
		})
	}
}

func TestCockpitCompatCLIArgs(t *testing.T) {
	t.Parallel()

	// Exact invocation shapes emitted by Cockpit/internal/adapters/colab.go.
	cockpitCalls := [][]string{
		{"auth-check", "--auth", "adc", "--json"},
		{"plan", "10000000000", "--gpu-profile", "L4", "--mode", "cross-verify", "--json"},
		{"probe", "--json", "--auth", "adc", "--gpu", "L4", "-s", "fc-ckp-1", "--max-cu", "0.5", "--yes-spend-cu", "--fallback-tier", "--fallback-cpu", "--high-mem", "--allow-unmeasured", "--keep-session", "--lease-file", "leases.json", "--timeout", "180s"},
		{"probe", "--json", "--provider", "ssh", "--ssh-host", "10.0.0.42", "--ssh-port", "2222", "--ssh-user", "ubuntu", "--ssh-key", "/id", "--ssh-known-hosts", "/kh", "--remote-work-dir", "/mnt/nvme/fib", "--hourly-rate-usd", "2", "--max-usd", "5", "--yes-spend-usd", "--gpu", "L4", "-s", "fc-ssh-1", "--fallback-cpu", "--lease-file", "leases.json", "--timeout", "600s"},
		{"run", "1000000", "--mode", "gpu", "--json", "--auth", "adc", "--gpu", "L4", "-s", "fc-ckp-2", "--max-cu", "10", "--yes-spend-cu", "--merkle-chunk", "16M", "--sequence", "lucas", "-p", "12", "--challenge-primes", "20", "--checkpoint", "--cert-out", "c.cert.json"},
		{"run", "1000000", "--mode", "cpu", "--json", "--auth", "adc", "--gpu", "none", "--burn-rate", "0.1", "--max-cu", "5", "--yes-spend-cu", "--merkle-chunk", "16M", "--cpu-algo", "matrix", "--cert-out", "cpu.cert.json"},
		{"cross-verify", "1000000", "--json", "--provider", "ssh", "--ssh-host", "10.0.0.42", "--ssh-port", "2222", "--ssh-user", "ubuntu", "--ssh-key", "/id", "--ssh-known-hosts", "/kh", "--remote-work-dir", "/mnt/nvme/fib", "--hourly-rate-usd", "2", "--max-usd", "5", "--yes-spend-usd", "--gpu", "L4", "-s", "fc-ssh-1", "--fallback-cpu", "--checkpoint-policy", "auto", "--resume", "--lease-file", "leases.json", "--timeout", "43200s", "--merkle-chunk", "16M", "--cert-out", "out.cert.json"},
		{"session", "up", "--gpu", "L4", "--ttl", "900s", "--max-cu", "5", "-s", "fc-ckp-s1", "--yes-spend-cu", "--auth", "adc", "--json", "--high-mem", "--allow-unmeasured", "--lease-file", "leases.json"},
		{"session", "url", "-s", "fc-ckp-s1", "--json"},
		{"stop", "--json", "-s", "fc-ckp-s1"},
		{"stop", "--json", "--orphans", "--lease-file", "leases.json"},
		{"stop", "--json", "--all"},
	}
	for _, args := range cockpitCalls {
		if _, err := ParseArgs(args); err != nil {
			t.Errorf("Cockpit-compatible call ParseArgs(%v) failed: %v", args, err)
		}
	}
}

func TestRemoteWorkDirParityWithColabCLI(t *testing.T) {
	t.Parallel()

	samples := []string{
		"", "/", "/var", "/var/tmp/fibcolab", "/mnt/nvme/fibcolab", "/mnt/gpu-nvme/fibcolab",
		"/content/driver/fib", "/opt/fibcolab", "/data/work/",
		"//mnt/g/work", "/mnt/./g", "/mnt/g", "/mnt/g/sub",
		"/content/drive", "/content/drive/MyDrive", "/content//drive/x",
		"/tmp", "/tmp/fibcolab", "/dev", "/dev/shm", "/dev/shm/sub",
		"/etc", "/etc/fib", "/usr", "/usr/local/fib", "/root", "/root/work",
		"/home", "/home/ubuntu", "/proc/self", "/sys/fs", "/boot/x", "/bin/x", "/sbin/x", "/lib/x", "/run/x",
		"/var/tmp/../etc", "-oProxyCommand=id", "relative/path", "/var/tmp/a b", "/var/tmp/a;b", "/var/tmp/a\nb",
	}
	for _, dir := range samples {
		cliOK := validateRemoteWorkDirSyntax(dir) == nil
		colabOK := colabcli.ValidateRemoteWorkDir(dir) == nil
		if cliOK != colabOK {
			t.Errorf("RemoteWorkDir parity mismatch on %q: cli=%t colabcli=%t", dir, cliOK, colabOK)
		}
	}
}

func TestMinRateFloorStepsResumeRunIDPathsAndPOSIXSeparator(t *testing.T) {
	t.Parallel()

	// MinRateFloor enforcement in ParseArgs.
	if _, err := ParseArgs([]string{"run", "1M", "--gpu", "T4", "--burn-rate", "0.0009"}); !errors.Is(err, ErrUsage) {
		t.Errorf("burn-rate 0.0009 err = %v, want ErrUsage", err)
	}
	if _, err := ParseArgs([]string{"run", "1M", "--gpu", "T4", "--burn-rate", "0.001"}); err != nil {
		t.Errorf("burn-rate 0.001 failed: %v", err)
	}
	if _, err := ParseArgs([]string{"plan", "1M", "--provider", "ssh", "--hourly-rate-usd", "0.0009"}); !errors.Is(err, ErrUsage) {
		t.Errorf("hourly-rate-usd 0.0009 err = %v, want ErrUsage", err)
	}
	if _, err := ParseArgs([]string{"plan", "1M", "--provider", "ssh", "--hourly-rate-usd", "0.001"}); err != nil {
		t.Errorf("hourly-rate-usd 0.001 failed: %v", err)
	}

	// --steps whitespace normalization.
	camp, err := ParseArgs([]string{"campaign", "--provider", "ssh", "--dry-run", "--steps", " 1M , 2M , 3M "})
	if err != nil || camp.Steps != "1M,2M,3M" {
		t.Fatalf("normalized --steps = (%+v, %v), want 1M,2M,3M", camp, err)
	}

	// --resume-run-id validation.
	cmdRes, err := ParseArgs([]string{"run", "1M", "--gpu", "L4", "--yes-spend-cu", "--resume-run-id", "fibcolab-1700-abcd"})
	if err != nil || cmdRes.ResumeRunID != "fibcolab-1700-abcd" {
		t.Fatalf("valid --resume-run-id = (%+v, %v)", cmdRes, err)
	}
	for _, badID := range []string{"", "bad", "../fibcolab-1", "fibcolab_1", "FIBCOLAB-1", "fibcolab-"} {
		if _, rErr := ParseArgs([]string{"run", "1M", "--gpu", "L4", "--resume-run-id", badID}); !errors.Is(rErr, ErrUsage) {
			t.Errorf("--resume-run-id %q err = %v, want ErrUsage", badID, rErr)
		}
	}

	// POSIX `--` separator.
	cmdDash, err := ParseArgs([]string{"plan", "--gpu-profile", "L4", "--", "10B"})
	if err != nil || cmdDash.TargetN != 10_000_000_000 {
		t.Fatalf("plan with `--` = (%+v, %v)", cmdDash, err)
	}
	if _, hErr := ParseArgs([]string{"plan", "--", "--help"}); !errors.Is(hErr, ErrUsage) {
		t.Errorf("plan -- --help should treat --help as positional index, got %v", hErr)
	}

	// Local output path validation: empty, whitespace, leading `-`, control chars, dir-vs-file targets.
	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "existing.txt")
	if wErr := os.WriteFile(tmpFile, []byte("x"), 0o600); wErr != nil {
		t.Fatal(wErr)
	}
	badPathCases := [][]string{
		{"run", "1M", "--gpu", "L4", "--cert-out", ""},
		{"run", "1M", "--gpu", "L4", "--cert-out", "   "},
		{"run", "1M", "--gpu", "L4", "--report-out", " a.json "},
		{"run", "1M", "--gpu", "L4", "--pull-fibc", "-bad"},
		{"run", "1M", "--gpu", "L4", "--export-notebook", "nb\n.ipynb"},
		{"run", "1M", "--gpu", "L4", "--lease-file", "lease\x00.json"},
		{"run", "1M", "--gpu", "L4", "--cert-out", tmpDir},
		{"run", "1M", "--gpu", "L4", "--report-out", tmpDir},
		{"run", "1M", "--gpu", "L4", "--pull-fibc", tmpDir},
		{"run", "1M", "--gpu", "L4", "--export-notebook", tmpDir},
		{"run", "1M", "--gpu", "L4", "--lease-file", tmpDir},
		{"campaign", "--provider", "ssh", "--dry-run", "--out-dir", "   "},
		{"campaign", "--provider", "ssh", "--dry-run", "--out-dir", tmpFile},
	}
	for _, args := range badPathCases {
		if _, pErr := ParseArgs(args); !errors.Is(pErr, ErrUsage) {
			t.Errorf("bad path ParseArgs(%v) err = %v, want ErrUsage", args, pErr)
		}
	}
}

func TestScanOutputHintsQuietSyntaxErrorAndStdoutWriteFailure(t *testing.T) {
	t.Parallel()

	// --json as value of --report-out must NOT trigger JSON error output.
	if jm, qm := scanOutputHints([]string{"run", "1M", "--report-out", "--json", "--unknown"}); jm || qm {
		t.Errorf("scanOutputHints misread value --json as flag: json=%t quiet=%t", jm, qm)
	}
	if jm, qm := scanOutputHints([]string{"run", "1M", "--json=true", "--json=false", "-q"}); jm || !qm {
		t.Errorf("scanOutputHints bool override unexpected: json=%t quiet=%t", jm, qm)
	}
	if jm, qm := scanOutputHints([]string{"run", "1M", "--", "--json", "-q"}); jm || qm {
		t.Errorf("scanOutputHints ignored `--` separator: json=%t quiet=%t", jm, qm)
	}
	if jm, _ := scanOutputHints([]string{"run", "1M", "--json=maybe"}); jm {
		t.Errorf("scanOutputHints invalid bool should keep default false")
	}

	// Quiet syntax error suppresses raw "error: ..." while keeping structured [error] line.
	var out, errBuf bytes.Buffer
	if rc := Run(t.Context(), []string{"run", "1M", "--tpu", "v5e1", "-q"}, &out, &errBuf); rc != ExitUsage {
		t.Fatalf("quiet --tpu rc=%d, want 2", rc)
	}
	if strings.Contains(errBuf.String(), "error: ") || !strings.Contains(errBuf.String(), "[error] code=ERR_USAGE exit=2") {
		t.Errorf("quiet syntax stderr unexpected: %q", errBuf.String())
	}

	// JSON syntax error carries schema_version: fibcolab-v1.
	out.Reset()
	errBuf.Reset()
	if rc := Run(t.Context(), []string{"run", "1M", "--tpu", "v5e1", "--json"}, &out, &errBuf); rc != ExitUsage {
		t.Fatalf("json --tpu rc=%d, want 2", rc)
	}
	var errRep report.ErrorReport
	if err := json.Unmarshal(out.Bytes(), &errRep); err != nil || errRep.SchemaVersion != report.SchemaVersion {
		t.Fatalf("ErrorReport missing schema_version: err=%v rep=%+v", err, errRep)
	}

	// Stdout write failure returns ExitRuntimeIO (4) on version, help, and operational commands.
	for _, args := range [][]string{
		{"version"},
		{"version", "--json"},
		{"help"},
		{"plan", "1M", "--gpu-profile", "L4"},
		{"plan", "1M", "--gpu-profile", "L4", "--json"},
	} {
		errBuf.Reset()
		if rc := Run(t.Context(), args, &failWriter{failAfter: 0}, &errBuf); rc != ExitRuntimeIO {
			t.Errorf("Run(%v) with failing stdout rc=%d, want %d (stderr=%q)", args, rc, ExitRuntimeIO, errBuf.String())
		}
		if !strings.Contains(errBuf.String(), "[error] code=ERR_RUNTIME_IO exit=4") {
			t.Errorf("Run(%v) failing stdout missing [error] line: %q", args, errBuf.String())
		}
	}

	// emitJSON rejects NaN cleanly.
	if err := emitJSON(&out, report.PlanReport{EstimatedMaxCU: math.NaN()}); !errors.Is(err, report.ErrNonFiniteFloat) {
		t.Errorf("emitJSON(NaN) err = %v, want ErrNonFiniteFloat", err)
	}
}

func TestANSISanitizationUnmeasuredPlanAndFullDispatchCoverage(t *testing.T) {
	t.Parallel()

	// ANSI CSI and control bytes neutralized in single-line text formatting.
	dirty := "\x1b[31mNVIDIA\x1b[0m\r\nH100\t\x07\x7f"
	got := sanitizeText(dirty)
	if strings.ContainsAny(got, "\x1b\r\n\t\x07\x7f") || !strings.Contains(got, "NVIDIA") || !strings.Contains(got, "H100") {
		t.Errorf("sanitizeText(%q) = %q", dirty, got)
	}
	if sanitizeText("") != "" || sanitizeSlice(nil) != nil {
		t.Errorf("empty sanitize helpers unexpected")
	}

	// emitPlan displays unmeasured / unrated when burn rate or hourly USD rate is 0.
	var out bytes.Buffer
	if err := emitPlan(&out, &report.PlanReport{N: 1000, Mode: "gpu", GPUProfile: "H100-80", BurnRateCUHour: 0, Feasible: true}, false); err != nil || !strings.Contains(out.String(), "est_max_cu=unmeasured") {
		t.Errorf("emitPlan unmeasured = (%v, %q)", err, out.String())
	}
	out.Reset()
	if err := emitPlan(&out, &report.PlanReport{N: 1000, Provider: "ssh", Mode: "gpu", GPUProfile: "A100-80", HourlyRateUSD: 0, Feasible: true}, false); err != nil || !strings.Contains(out.String(), "est_max_usd=unrated") {
		t.Errorf("emitPlan unrated SSH = (%v, %q)", err, out.String())
	}

	// Secondary line write errors propagate in formatters.
	if err := emitAuthCheck(&failWriter{failAfter: 1}, &report.AuthCheckReport{RemediationHint: "fix"}, false); err == nil {
		t.Error("expected emitAuthCheck second-line write error")
	}
	if err := emitPlan(&failWriter{failAfter: 1}, &report.PlanReport{Warnings: []string{"w"}}, false); err == nil {
		t.Error("expected emitPlan warning write error")
	}
	if err := emitPlan(&failWriter{failAfter: 1}, &report.PlanReport{Reason: "r"}, false); err == nil {
		t.Error("expected emitPlan reason write error")
	}
	if err := emitProbe(&failWriter{failAfter: 1}, &report.ProbeReport{TeardownNotice: "n"}, false); err == nil {
		t.Error("expected emitProbe notice write error")
	}
	if err := emitRun(&failWriter{failAfter: 1}, &report.RunReport{TeardownNotice: "n"}, false); err == nil {
		t.Error("expected emitRun notice write error")
	}
	if err := emitCampaign(&failWriter{failAfter: 1}, &report.CampaignReport{Reason: "r"}, false); err == nil {
		t.Error("expected emitCampaign reason write error")
	}
	if err := emitCampaign(&failWriter{failAfter: 1}, &report.CampaignReport{TeardownNotice: "n"}, false); err == nil {
		t.Error("expected emitCampaign notice write error")
	}

	// Cover dispatch error branches and defaultRunner non-offline path cleanly.
	fc := colabcli.NewFakeClient()
	fc.LocalRootDir = t.TempDir()
	orch := orchestrator.New(orchestrator.Config{Client: fc, AuthMode: "adc"})
	r := &runner{
		newOrchFn: func(_ context.Context, _ *Command, _ io.Writer) (*orchestrator.Orchestrator, error) {
			return orch, nil
		},
	}
	var errBuf bytes.Buffer
	if _, _, err := r.dispatch(t.Context(), orch, &Command{Subcommand: "unknown"}, &out); orchestrator.ExitCodeOf(err) != ExitUsage {
		t.Errorf("unknown dispatch subcommand err = %v", err)
	}
	if _, _, err := dispatchSession(t.Context(), orch, &Command{Subcommand: "session", SessionAction: "bogus"}, &out); orchestrator.ExitCodeOf(err) != ExitUsage {
		t.Errorf("unknown dispatchSession action err = %v", err)
	}
	// Session status failure populates rep.ErrorCode cleanly.
	out.Reset()
	errBuf.Reset()
	if rc := r.run(t.Context(), []string{"session", "status", "-s", "fc-missing", "--json"}, &out, &errBuf); rc != ExitRuntimeIO {
		t.Errorf("session status missing rc=%d, want 4", rc)
	}
	// Stop with failing Sessions lookup returns ExitRuntimeIO with report.
	fc.SessionsErr = errors.New("simulated colab sessions failure")
	out.Reset()
	errBuf.Reset()
	if rc := r.run(t.Context(), []string{"stop", "--all", "--json"}, &out, &errBuf); rc != ExitRuntimeIO {
		t.Errorf("stop --all on SessionsErr rc=%d, want 4", rc)
	}
	fc.SessionsErr = nil
	// Campaign live without consent returns ExitUsage cleanly.
	out.Reset()
	errBuf.Reset()
	if rc := r.run(t.Context(), []string{"campaign", "--provider", "ssh", "--ssh-host", "10.0.0.1", "--ssh-user", "ubuntu", "--ssh-key", "/id", "--hourly-rate-usd", "2.0", "--json"}, &out, &errBuf); rc != ExitUsage {
		t.Errorf("campaign without consent rc=%d, want 2", rc)
	}
	// Exercise defaultRunner SSH invalid key path (0 USD, fails locally inside NewSSHClient).
	out.Reset()
	errBuf.Reset()
	if rc := Run(t.Context(), []string{"probe", "--provider", "ssh", "--ssh-host", "10.0.0.1", "--ssh-user", "ubuntu", "--ssh-key", filepath.Join(t.TempDir(), "nonexistent.key"), "--hourly-rate-usd", "2.0", "--yes-spend-usd", "--json"}, &out, &errBuf); rc != ExitUsage && rc != ExitRuntimeIO {
		t.Errorf("defaultRunner SSH nonexistent key rc=%d", rc)
	}
}

func FuzzParseArgs(f *testing.F) {
	f.Add("plan\x0010B\x00--gpu-profile\x00L4\x00--json")
	f.Add("run\x001M\x00--gpu\x00L4\x00--yes-spend-cu\x00--dry-run")
	f.Add("cross-verify\x00100k\x00--provider\x00ssh\x00--ssh-host\x0010.0.0.1\x00--ssh-user\x00ubuntu\x00--ssh-key\x00/id\x00--resume")
	f.Add("campaign\x00--provider\x00ssh\x00--profile\x00B\x00--dry-run\x00--steps\x001M, 2M")
	f.Add("version\x00--json")
	f.Add("help\x00plan")
	f.Add("session\x00up\x00--provider\x00ssh\x00--ssh-host\x0010.0.0.1\x00--ssh-user\x00ubuntu\x00--ssh-key\x00/id")

	f.Fuzz(func(t *testing.T, packed string) {
		var args []string
		if packed != "" {
			args = strings.Split(packed, "\x00")
		}
		cmd, err := ParseArgs(args)
		if err != nil {
			if !errors.Is(err, ErrUsage) {
				t.Fatalf("ParseArgs(%q) returned non-ErrUsage error: %v", args, err)
			}
			return
		}
		if cmd == nil {
			t.Fatalf("ParseArgs(%q) returned nil cmd with nil err", args)
		}
		// Security / FinOps invariants that must hold on every accepted Command.
		if cmd.DryRun && cmd.Subcommand != "campaign" {
			t.Fatalf("accepted --dry-run on non-campaign subcommand %q", cmd.Subcommand)
		}
		if cmd.Subcommand == "session" && cmd.Provider == orchestrator.ProviderSSH {
			t.Fatalf("accepted session with --provider ssh")
		}
		if cmd.BurnRate > 0 && (cmd.BurnRate < budget.MinRateFloor || cmd.GPUTier == budget.TierBest || cmd.FallbackTier) {
			t.Fatalf("accepted unsafe --burn-rate=%v with gpu=%q fallback=%t", cmd.BurnRate, cmd.GPUTier, cmd.FallbackTier)
		}
		if cmd.HourlyRateUSD > 0 && cmd.HourlyRateUSD < budget.MinRateFloor {
			t.Fatalf("accepted --hourly-rate-usd=%v below MinRateFloor", cmd.HourlyRateUSD)
		}
		if cmd.Subcommand == "run" && cmd.Mode == "cpu" && (cmd.Checkpoint || cmd.CheckpointPolicy != "" || cmd.Resume || cmd.ResumeRunID != "") {
			t.Fatalf("accepted checkpoint/resume on --mode cpu")
		}
		if cmd.Subcommand == "campaign" && (cmd.Resume || cmd.ResumeRunID != "") {
			t.Fatalf("accepted resume on campaign")
		}
	})
}

func FuzzParseIndexAndByteSize(f *testing.F) {
	f.Add("0", "16M", "16M")
	f.Add("10B", "64MiB", "1M")
	f.Add("2_500_000_000_000_000_000", "1GiB", "64M")
	f.Add("99999999999999999999", "999999999999999999G", "0")
	f.Add("-1", "0", "3M")

	f.Fuzz(func(t *testing.T, idxRaw, sizeRaw, chunkRaw string) {
		if _, err := ParseIndex(idxRaw); err != nil && !errors.Is(err, ErrUsage) {
			t.Fatalf("ParseIndex(%q) non-ErrUsage error: %v", idxRaw, err)
		}
		if sz, err := ParseByteSize(sizeRaw); err != nil {
			if !errors.Is(err, ErrUsage) {
				t.Fatalf("ParseByteSize(%q) non-ErrUsage error: %v", sizeRaw, err)
			}
		} else if sz == 0 {
			t.Fatalf("ParseByteSize(%q) accepted 0", sizeRaw)
		}
		if mc, err := ParseMerkleChunk(chunkRaw); err != nil {
			if !errors.Is(err, ErrUsage) {
				t.Fatalf("ParseMerkleChunk(%q) non-ErrUsage error: %v", chunkRaw, err)
			}
		} else if mc != "0" && !strings.HasSuffix(mc, "M") {
			t.Fatalf("ParseMerkleChunk(%q) unexpected canonical form %q", chunkRaw, mc)
		}
	})
}
