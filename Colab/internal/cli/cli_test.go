package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fib/Colab/internal/colabcli"
	"github.com/agbruneau/Fib/Colab/internal/orchestrator"
	"github.com/agbruneau/Fib/Colab/internal/report"
)

func TestParseIndexAndSizes(t *testing.T) {
	t.Parallel()

	idxCases := []struct {
		raw  string
		want uint64
	}{
		{"0", 0},
		{"93", 93},
		{"1_000_000", 1_000_000},
		{"1k", 1_000},
		{"50M", 50_000_000},
		{"10B", 10_000_000_000},
		{"10g", 10_000_000_000},
		{"2T", 2_000_000_000_000},
	}
	for _, tc := range idxCases {
		got, err := ParseIndex(tc.raw)
		if err != nil || got != tc.want {
			t.Errorf("ParseIndex(%q) = (%d, %v), want (%d, nil)", tc.raw, got, err, tc.want)
		}
	}
	for _, bad := range []string{"", "01", "1__0", "1_", "-5", "1x", "3000000T", "99999999999999999999"} {
		if _, err := ParseIndex(bad); !errors.Is(err, ErrUsage) {
			t.Errorf("ParseIndex(%q) err = %v, want ErrUsage", bad, err)
		}
	}

	if sz, err := ParseByteSize("64M"); err != nil || sz != 64<<20 {
		t.Errorf("ParseByteSize(64M) = (%d, %v)", sz, err)
	}
	if sz, err := ParseByteSize("1GiB"); err != nil || sz != 1<<30 {
		t.Errorf("ParseByteSize(1GiB) = (%d, %v)", sz, err)
	}
	if sz, err := ParseByteSize("4KiB"); err != nil || sz != 4<<10 {
		t.Errorf("ParseByteSize(4KiB) = (%d, %v)", sz, err)
	}
	if _, err := ParseByteSize("0"); !errors.Is(err, ErrUsage) {
		t.Errorf("ParseByteSize(0) err = %v", err)
	}

	if mc, err := ParseMerkleChunk("0"); err != nil || mc != "0" {
		t.Errorf("ParseMerkleChunk(0) = (%q, %v)", mc, err)
	}
	if mc, err := ParseMerkleChunk("16MiB"); err != nil || mc != "16M" {
		t.Errorf("ParseMerkleChunk(16MiB) = (%q, %v)", mc, err)
	}
	if _, err := ParseMerkleChunk("3M"); !errors.Is(err, ErrUsage) {
		t.Errorf("ParseMerkleChunk(3M) err = %v", err)
	}

	if err := ValidateSessionName("fc-123-ab"); err != nil {
		t.Errorf("ValidateSessionName valid err = %v", err)
	}
	for _, bad := range []string{"", "A", "-bad", "bad;rm", "a", strings.Repeat("a", 40)} {
		if err := ValidateSessionName(bad); !errors.Is(err, ErrUsage) {
			t.Errorf("ValidateSessionName(%q) err = %v", bad, err)
		}
	}
}

func TestParseArgsValidationAndTPURejection(t *testing.T) {
	t.Parallel()

	// Strict --tpu rejection (ARC-07 ExitUsage = 2).
	for _, args := range [][]string{
		{"run", "1M", "--tpu", "v5e1"},
		{"probe", "--tpu=v6e1"},
		{"plan", "1M", "--tpu"},
	} {
		if _, err := ParseArgs(args); !errors.Is(err, ErrUsage) {
			t.Errorf("ParseArgs(%v) err = %v, want ErrUsage", args, err)
		}
	}

	// Unsupported --with-gmp / --cpu-algo gmp / --cpu-algo fft rejection (FibCalc v6.0.0).
	if _, err := ParseArgs([]string{"run", "1M", "--gpu", "L4", "--with-gmp"}); !errors.Is(err, ErrUsage) {
		t.Errorf("expected --with-gmp rejection, got %v", err)
	}
	if _, err := ParseArgs([]string{"run", "1M", "--gpu", "L4", "--cpu-algo", "gmp"}); !errors.Is(err, ErrUsage) {
		t.Errorf("expected --cpu-algo gmp rejection, got %v", err)
	}
	if _, err := ParseArgs([]string{"run", "1M", "--gpu", "L4", "--cpu-algo", "fft"}); !errors.Is(err, ErrUsage) {
		t.Errorf("expected --cpu-algo fft rejection, got %v", err)
	}

	// Cross-verify defaults: precision=34, challenge-primes=32, merkle-chunk=16M, max-cu=10.0.
	defCmd, defErr := ParseArgs([]string{"cross-verify", "10B", "--gpu", "L4", "--yes-spend-cu"})
	if defErr != nil || defCmd.MaxCU != 10.0 || defCmd.Precision != 34 || defCmd.ChallengePrimes != 32 || defCmd.MerkleChunk != "16M" {
		t.Fatalf("ParseArgs cross-verify defaults unexpected: cmd=%+v err=%v", defCmd, defErr)
	}

	cmd, err := ParseArgs([]string{
		"cross-verify", "10B", "--gpu", "L4", "--yes-spend-cu", "--max-cu=10.0",
		"--fallback-tier", "--fallback-cpu", "--high-mem", "--remote-fibc-verify",
		"--checkpoint", "--merkle-chunk", "16M", "--cert-out", "a.cert.json",
		"--report-out", "r.json", "--export-notebook", "n.ipynb", "--lease-file", "l.json",
		"--json", "-q",
	})
	if err != nil {
		t.Fatalf("ParseArgs cross-verify failed: %v", err)
	}
	if cmd.TargetN != 10_000_000_000 || cmd.Precision != 34 || cmd.ChallengePrimes != 32 || !cmd.RemoteFIBCVerify || !cmd.HighMem {
		t.Fatalf("unexpected cross-verify cmd: %+v", cmd)
	}

	// Error matrix.
	badCases := [][]string{
		{},
		{"unknown"},
		{"version", "extra"},
		{"plan"},
		{"plan", "1M", "--gpu-profile", "TPU"},
		{"run", "1M"}, // missing --gpu
		{"run", "1M", "--gpu", "L4", "--mode", "cross-verify"},
		{"run", "1B", "--gpu", "L4", "--pull-fibc", "a.fibc", "--max-pull-bytes", "1M"},
		{"probe"}, // missing --gpu
		{"probe", "--gpu", "L4", "--timeout", "55m"},
		{"probe", "--gpu", "L4", "--ttl", "55m"},
		{"probe", "--gpu", "L4", "--max-cu", "99"},
		{"probe", "--gpu", "L4", "--burn-rate", "0"},
		{"probe", "--gpu", "L4", "--auth", "magic"},
		{"probe", "--gpu", "L4", "--yes-spend-cu=maybe"},
		{"probe", "--gpu", "L4", "--precision", "35"},
		{"probe", "--gpu", "L4", "--challenge-primes", "8"},
		{"probe", "--gpu", "L4", "--unknown-flag"},
		{"probe", "--gpu"},
		{"session"},
		{"session", "bogus"},
		{"session", "up"},
		{"session", "url"},
		{"stop"},
		{"stop", "--orphans", "--all"},
		{"stop", "-s", "bad;id"},
		{"auth-check", "extra"},
	}
	for _, args := range badCases {
		if _, err := ParseArgs(args); !errors.Is(err, ErrUsage) {
			t.Errorf("ParseArgs(%v) err = %v, want ErrUsage", args, err)
		}
	}
}

func TestCLIRunSubcommandsWithFakeOrchestrator(t *testing.T) {
	t.Parallel()

	fc := colabcli.NewFakeClient()
	fc.LocalRootDir = t.TempDir()
	orch := orchestrator.New(orchestrator.Config{Client: fc, AuthMode: "adc"})

	r := &runner{
		newOrchFn: func(_ context.Context, _ *Command, _ io.Writer) (*orchestrator.Orchestrator, error) {
			return orch, nil
		},
	}

	// version and help
	var out, errBuf bytes.Buffer
	if rc := r.run(t.Context(), []string{"version"}, &out, &errBuf); rc != ExitOK || !strings.Contains(out.String(), "fibcolab") {
		t.Fatalf("version rc=%d out=%q", rc, out.String())
	}
	out.Reset()
	if rc := r.run(t.Context(), []string{"help"}, &out, &errBuf); rc != ExitOK || !strings.Contains(out.String(), "cross-verify") {
		t.Fatalf("help rc=%d", rc)
	}
	out.Reset()
	if rc := r.run(t.Context(), []string{"plan", "--help"}, &out, &errBuf); rc != ExitOK || !strings.Contains(out.String(), "Usage:") {
		t.Fatalf("plan --help rc=%d", rc)
	}

	// plan --json (0 CU)
	out.Reset()
	if rc := r.run(t.Context(), []string{"plan", "10B", "--gpu-profile", "L4", "--mode", "cross-verify", "--json"}, &out, &errBuf); rc != ExitOK {
		t.Fatalf("plan 10B rc=%d err=%s", rc, errBuf.String())
	}
	var planRep report.PlanReport
	if err := json.Unmarshal(out.Bytes(), &planRep); err != nil || planRep.N != 10_000_000_000 || !planRep.Feasible {
		t.Fatalf("plan JSON decode failed: %v %+v", err, planRep)
	}

	// plan text & infeasible N=2T -> ExitRuntimeIO = 4
	out.Reset()
	if rc := r.run(t.Context(), []string{"plan", "2T", "--gpu-profile", "A100-80"}, &out, &errBuf); rc != ExitRuntimeIO {
		t.Fatalf("plan 2T rc=%d, want 4", rc)
	}

	// auth-check (text and JSON)
	out.Reset()
	if rc := r.run(t.Context(), []string{"auth-check", "--json"}, &out, &errBuf); rc != ExitOK {
		t.Fatalf("auth-check --json rc=%d err=%s", rc, errBuf.String())
	}
	out.Reset()
	if rc := r.run(t.Context(), []string{"auth-check"}, &out, &errBuf); rc != ExitOK || !strings.Contains(out.String(), "auth-check: ok=true") {
		t.Fatalf("auth-check text rc=%d out=%q", rc, out.String())
	}

	// probe (text, JSON, and --gpu best / --gpu auto / --allow-unmeasured)
	out.Reset()
	if rc := r.run(t.Context(), []string{"probe", "--gpu", "L4", "--yes-spend-cu", "--max-cu", "0.5", "--json"}, &out, &errBuf); rc != ExitOK {
		t.Fatalf("probe --json rc=%d err=%s", rc, errBuf.String())
	}
	out.Reset()
	if rc := r.run(t.Context(), []string{"probe", "--gpu", "best", "--yes-spend-cu", "--max-cu", "2.0", "--json"}, &out, &errBuf); rc != ExitOK {
		t.Fatalf("probe --gpu best rc=%d err=%s", rc, errBuf.String())
	}
	out.Reset()
	if rc := r.run(t.Context(), []string{"probe", "--gpu", "auto", "--yes-spend-cu", "--max-cu", "1.0", "--json"}, &out, &errBuf); rc != ExitOK {
		t.Fatalf("probe --gpu auto rc=%d err=%s", rc, errBuf.String())
	}
	out.Reset()
	if rc := r.run(t.Context(), []string{"probe", "--gpu", "H100", "--allow-unmeasured", "--yes-spend-cu", "--max-cu", "2.0"}, &out, &errBuf); rc != ExitOK {
		t.Fatalf("probe --gpu H100 --allow-unmeasured rc=%d err=%s", rc, errBuf.String())
	}
	out.Reset()
	if rc := r.run(t.Context(), []string{"probe", "--gpu", "L4", "--yes-spend-cu", "--max-cu", "0.5"}, &out, &errBuf); rc != ExitOK {
		t.Fatalf("probe text rc=%d err=%s", rc, errBuf.String())
	}

	// session up / status / url / stop and top-level stop --all
	out.Reset()
	if rc := r.run(t.Context(), []string{"session", "up", "-s", "fc-sess", "--gpu", "L4", "--yes-spend-cu", "--max-cu", "1.0", "--ttl", "10m"}, &out, &errBuf); rc != ExitOK {
		t.Fatalf("session up rc=%d err=%s", rc, errBuf.String())
	}
	out.Reset()
	if rc := r.run(t.Context(), []string{"session", "status", "-s", "fc-sess"}, &out, &errBuf); rc != ExitOK {
		t.Fatalf("session status rc=%d err=%s", rc, errBuf.String())
	}
	out.Reset()
	if rc := r.run(t.Context(), []string{"session", "url", "-s", "fc-sess"}, &out, &errBuf); rc != ExitOK || !strings.Contains(out.String(), "https://") {
		t.Fatalf("session url rc=%d out=%q", rc, out.String())
	}
	out.Reset()
	if rc := r.run(t.Context(), []string{"session", "stop", "-s", "fc-sess"}, &out, &errBuf); rc != ExitOK {
		t.Fatalf("session stop rc=%d err=%s", rc, errBuf.String())
	}
	out.Reset()
	if rc := r.run(t.Context(), []string{"stop", "--all", "--json"}, &out, &errBuf); rc != ExitOK {
		t.Fatalf("stop --all rc=%d err=%s", rc, errBuf.String())
	}

	// Default Run() offline plan smoke (0 CU, nil writers safe).
	if rc := Run(t.Context(), []string{"plan", "1M", "--gpu-profile", "L4", "--json"}, nil, nil); rc != ExitOK {
		t.Fatalf("Run(plan 1M) rc=%d", rc)
	}
	if rc := Run(t.Context(), []string{"run", "1M", "--tpu", "v5e1"}, nil, nil); rc != ExitUsage {
		t.Fatalf("Run(--tpu) rc=%d, want 2", rc)
	}

	// Cover run/cross-verify dispatch, emitRun, and error formatting.
	out.Reset()
	errBuf.Reset()
	if rc := r.run(t.Context(), []string{"run", "1M", "--gpu", "L4", "--max-cu", "1.0"}, &out, &errBuf); rc != ExitUsage {
		t.Errorf("run without consent rc=%d, want 2", rc)
	}
	out.Reset()
	if rc := r.run(t.Context(), []string{"cross-verify", "1M", "--gpu", "L4", "--max-cu", "1.0"}, &out, &errBuf); rc != ExitUsage {
		t.Errorf("cross-verify without consent rc=%d, want 2", rc)
	}
	if eErr := emitRun(&out, &report.RunReport{
		Command: "cross-verify", N: 1_000_000, Sci: "1.95e+208987",
		ProofStatus: report.ProofRemoteDualEngine, FIBCSHA256: "abc", Ed25519Verified: true, Session: "fc-1", SessionStopped: true, RemotePurged: true,
	}, false); eErr != nil || !strings.Contains(out.String(), "REMOTE_DUAL_ENGINE_AGREEMENT") {
		t.Errorf("emitRun text = (%v, %q)", eErr, out.String())
	}
	out.Reset()
	if eErr := emitRun(&out, &report.RunReport{Command: "run", N: 100, OK: true}, true); eErr != nil || !strings.Contains(out.String(), `"n": "100"`) {
		t.Errorf("emitRun JSON = (%v, %q)", eErr, out.String())
	}
	out.Reset()
	if eErr := emitAuthCheck(&out, &report.AuthCheckReport{OK: false, RemediationHint: "gcloud auth"}, false); eErr != nil || !strings.Contains(out.String(), "remediation:") {
		t.Errorf("emitAuthCheck hint = (%v, %q)", eErr, out.String())
	}
	out.Reset()
	if eErr := emitSession(&out, &report.SessionReport{Action: "stop", StoppedSessions: []string{"m-s-1"}, OK: true}, false); eErr != nil || !strings.Contains(out.String(), "stop:") {
		t.Errorf("emitSession stop = (%v, %q)", eErr, out.String())
	}

	// Cover parseStrictBool false/0/1, stop -s endpoint, and newOrchFn failure.
	if b, bErr := parseStrictBool("false"); bErr != nil || b {
		t.Errorf("parseStrictBool(false) = (%t, %v)", b, bErr)
	}
	if b, bErr := parseStrictBool("1"); bErr != nil || !b {
		t.Errorf("parseStrictBool(1) = (%t, %v)", b, bErr)
	}
	if cmdStop, sErr := ParseArgs([]string{"stop", "-s", "m-s-abc123"}); sErr != nil || cmdStop.SessionName != "m-s-abc123" {
		t.Errorf("ParseArgs stop endpoint = (%+v, %v)", cmdStop, sErr)
	}
	if cmdBoolFalse, bErr := ParseArgs([]string{"run", "1M", "--gpu", "L4", "--yes-spend-cu=false"}); bErr != nil || cmdBoolFalse.YesSpendCU {
		t.Errorf("ParseArgs --yes-spend-cu=false = (%+v, %v)", cmdBoolFalse, bErr)
	}
	if _, badStopErr := ParseArgs([]string{"stop", "-s", "m-s-abc123", "--yes-spend-cu=false"}); !errors.Is(badStopErr, ErrUsage) {
		t.Errorf("stop --yes-spend-cu=false err = %v, want ErrUsage", badStopErr)
	}
	failRunner := &runner{
		newOrchFn: func(_ context.Context, _ *Command, _ io.Writer) (*orchestrator.Orchestrator, error) {
			return nil, orchestrator.WithExitCode(ExitRuntimeIO, errors.New("no colab"))
		},
	}
	if rc := failRunner.run(t.Context(), []string{"auth-check"}, &out, &errBuf); rc != ExitRuntimeIO {
		t.Errorf("newOrchFn fail rc=%d, want 4", rc)
	}

	// Cover remaining parser branches (ParseByteSize, setCPUAlgo, valid crypto/budget flags, emitPlan warnings).
	for _, tc := range []struct {
		raw  string
		want uint64
	}{
		{"1024", 1024},
		{"2K", 2 << 10},
		{"3MiB", 3 << 20},
		{"1G", 1 << 30},
	} {
		if got, pErr := ParseByteSize(tc.raw); pErr != nil || got != tc.want {
			t.Errorf("ParseByteSize(%q) = (%d, %v), want %d", tc.raw, got, pErr, tc.want)
		}
	}
	for _, badSz := range []string{"", "bad", "999999999999999999G"} {
		if _, pErr := ParseByteSize(badSz); !errors.Is(pErr, ErrUsage) {
			t.Errorf("ParseByteSize(%q) err = %v", badSz, pErr)
		}
	}
	if _, pErr := ParseArgs([]string{
		"run", "1M", "--mode", "cpu", "--gpu", "none", "--cpu-algo", "matrix",
		"--auth", "oauth2", "--burn-rate", "0.5", "--timeout", "4m", "--ttl", "10m",
		"-p", "15", "--challenge-primes", "20", "--max-pull-bytes", "16M",
		"--allow-unmeasured", "--keep-session", "-s", "fc-cpu1", "--yes-spend-cu",
	}); pErr != nil {
		t.Errorf("valid full cpu run ParseArgs failed: %v", pErr)
	}
	if _, pErr := ParseArgs([]string{"run", "1M", "--gpu", "L4", "--cpu-algo", "bogus"}); !errors.Is(pErr, ErrUsage) {
		t.Errorf("bad cpu-algo err = %v", pErr)
	}
	if _, pErr := ParseArgs([]string{"run", "1M", "--gpu", "L4", "--mode", "bogus"}); !errors.Is(pErr, ErrUsage) {
		t.Errorf("bad mode err = %v", pErr)
	}
	if _, pErr := ParseArgs([]string{"run", "1M", "--gpu", "L4", "--merkle-chunk", "bad"}); !errors.Is(pErr, ErrUsage) {
		t.Errorf("bad merkle-chunk err = %v", pErr)
	}
	if _, pErr := ParseArgs([]string{"run", "1M", "--gpu", "L4", "--max-pull-bytes", "0"}); !errors.Is(pErr, ErrUsage) {
		t.Errorf("bad max-pull-bytes err = %v", pErr)
	}
	out.Reset()
	if pErr := emitPlan(&out, &report.PlanReport{
		N: 1000, Feasible: false, Warnings: []string{"cold boot"}, Reason: "too big",
	}, false); pErr != nil || !strings.Contains(out.String(), "warn:") || !strings.Contains(out.String(), "reason:") {
		t.Errorf("emitPlan warnings/reason = (%v, %q)", pErr, out.String())
	}
}

func TestParseArgsSSHAndCampaign(t *testing.T) {
	t.Parallel()

	// Default provider remains colab; 51m rejected on colab.
	defRun, err := ParseArgs([]string{"run", "1M", "--gpu", "L4", "--yes-spend-cu"})
	if err != nil || defRun.Provider != orchestrator.ProviderColab || defRun.MaxUSD != 5.0 || defRun.SSHPort != 22 {
		t.Fatalf("default provider ParseArgs = (%+v, %v)", defRun, err)
	}
	if _, pErr := ParseArgs([]string{"run", "1M", "--provider", "colab", "--gpu", "L4", "--timeout", "51m"}); !errors.Is(pErr, ErrUsage) {
		t.Errorf("colab --timeout 51m err = %v, want ErrUsage", pErr)
	}
	if _, pErr := ParseArgs([]string{"campaign", "--profile", "B", "--dry-run"}); !errors.Is(pErr, ErrUsage) {
		t.Errorf("campaign without --provider ssh err = %v, want ErrUsage", pErr)
	}

	// SSH allows --timeout 12h regardless of flag order and --campaign-timeout 24h.
	sshRun, err := ParseArgs([]string{
		"run", "4390B",
		"--timeout", "12h",
		"--provider", "ssh",
		"--ssh-host", "gpu-nvme-01.example.com",
		"--ssh-port", "2222",
		"--ssh-user", "ubuntu",
		"--ssh-key", "/home/user/.ssh/id_ed25519",
		"--ssh-known-hosts", "/home/user/.ssh/known_hosts",
		"--remote-work-dir", "/mnt/nvme/fibcolab",
		"--hourly-rate-usd", "2.75",
		"--max-usd", "100.0",
		"--yes-spend-usd",
		"--checkpoint-policy", "auto",
		"--resume",
	})
	if err != nil {
		t.Fatalf("valid SSH run ParseArgs failed: %v", err)
	}
	if sshRun.Provider != orchestrator.ProviderSSH || sshRun.Timeout != 12*time.Hour || sshRun.SSHPort != 2222 || !sshRun.Resume || sshRun.CheckpointPolicy != "auto" || sshRun.MaxUSD != 100.0 {
		t.Fatalf("unexpected SSH run cmd: %+v", sshRun)
	}

	campCmd, err := ParseArgs([]string{
		"campaign",
		"--provider", "ssh",
		"--profile", "b",
		"--steps", "3210B,4T,4390B",
		"--timeout", "8h",
		"--campaign-timeout", "24h",
		"--max-tbw-gib", "2500",
		"--min-nvme-gbs", "3.0",
		"--leaf-limbs", "64",
		"--out-dir", "./camp_out",
		"--dry-run",
		"--hourly-rate-usd", "1.80",
	})
	if err != nil {
		t.Fatalf("valid campaign --dry-run ParseArgs failed: %v", err)
	}
	if campCmd.Subcommand != "campaign" || campCmd.Profile != "B" || !campCmd.DryRun || campCmd.CampaignTimeout != 24*time.Hour || campCmd.MaxTBWGiB != 2500 || campCmd.LeafLimbs != 64 {
		t.Fatalf("unexpected campaign cmd: %+v", campCmd)
	}

	// PROTO-04 negative witnesses for SSH / USD / campaign CLI parsing (all ExitUsage).
	badSSHCases := [][]string{
		{"run", "1M", "--provider", "bogus"},
		{"auth-check", "--provider", "ssh"},
		{"run", "1M", "--provider", "ssh"}, // missing --ssh-host/user/key
		{"run", "1M", "--provider", "ssh", "--ssh-host", "10.0.0.1"},
		{"run", "1M", "--provider", "ssh", "--ssh-host", "10.0.0.1", "--ssh-user", "ubuntu"},
		{"run", "1M", "--provider", "ssh", "--ssh-host", "-oProxyCommand=id", "--ssh-user", "ubuntu", "--ssh-key", "/id"},
		{"run", "1M", "--provider", "ssh", "--ssh-host", "10.0.0.1%eth0", "--ssh-user", "ubuntu", "--ssh-key", "/id"},
		{"run", "1M", "--provider", "ssh", "--ssh-host", "10.0.0.1", "--ssh-user", "Root", "--ssh-key", "/id"},
		{"run", "1M", "--provider", "ssh", "--ssh-host", "10.0.0.1", "--ssh-port", "70000", "--ssh-user", "ubuntu", "--ssh-key", "/id"},
		{"run", "1M", "--provider", "ssh", "--ssh-host", "10.0.0.1", "--ssh-user", "ubuntu", "--ssh-key", "relative/id"},
		{"run", "1M", "--provider", "ssh", "--ssh-host", "10.0.0.1", "--ssh-user", "ubuntu", "--ssh-key", "/id", "--ssh-known-hosts", "-bad"},
		{"run", "1M", "--provider", "ssh", "--ssh-host", "10.0.0.1", "--ssh-user", "ubuntu", "--ssh-key", "/id", "--remote-work-dir", "/mnt/g"},
		{"run", "1M", "--provider", "ssh", "--ssh-host", "10.0.0.1", "--ssh-user", "ubuntu", "--ssh-key", "/id", "--remote-work-dir", "/tmp"},
		{"run", "1M", "--provider", "ssh", "--ssh-host", "10.0.0.1", "--ssh-user", "ubuntu", "--ssh-key", "/id", "--remote-work-dir", "/var/tmp/../etc"},
		{"run", "1M", "--provider", "ssh", "--ssh-host", "10.0.0.1", "--ssh-user", "ubuntu", "--ssh-key", "/id", "--timeout", "12h1s"},
		{"run", "1M", "--provider", "ssh", "--ssh-host", "10.0.0.1", "--ssh-user", "ubuntu", "--ssh-key", "/id", "--ttl", "12h1s"},
		{"run", "1M", "--provider", "ssh", "--ssh-host", "10.0.0.1", "--ssh-user", "ubuntu", "--ssh-key", "/id", "--max-usd", "100.01"},
		{"run", "1M", "--provider", "ssh", "--ssh-host", "10.0.0.1", "--ssh-user", "ubuntu", "--ssh-key", "/id", "--max-usd", "0"},
		{"run", "1M", "--provider", "ssh", "--ssh-host", "10.0.0.1", "--ssh-user", "ubuntu", "--ssh-key", "/id", "--hourly-rate-usd", "0"},
		{"run", "1M", "--provider", "ssh", "--ssh-host", "10.0.0.1", "--ssh-user", "ubuntu", "--ssh-key", "/id", "--checkpoint-policy", "invalid"},
		{"run", "1M", "--provider", "ssh", "--mode", "cross-verify", "--ssh-host", "10.0.0.1", "--ssh-user", "ubuntu", "--ssh-key", "/id"},
		{"campaign", "--provider", "ssh", "--dry-run", "extra"},
		{"campaign", "--provider", "ssh", "--dry-run", "--profile", "C"},
		{"campaign", "--provider", "ssh", "--dry-run", "--steps", ""},
		{"campaign", "--provider", "ssh", "--dry-run", "--steps", "bad"},
		{"campaign", "--provider", "ssh", "--dry-run", "--campaign-timeout", "24h1s"},
		{"campaign", "--provider", "ssh", "--dry-run", "--max-tbw-gib", "0"},
		{"campaign", "--provider", "ssh", "--dry-run", "--min-nvme-gbs", "0"},
		{"campaign", "--provider", "ssh", "--dry-run", "--leaf-limbs", "0"},
		{"campaign", "--provider", "ssh", "--dry-run", "--out-dir", "   "},
		{"campaign", "--provider", "ssh", "--profile", "B"}, // live without --ssh-host
	}
	for _, args := range badSSHCases {
		if _, err := ParseArgs(args); !errors.Is(err, ErrUsage) {
			t.Errorf("ParseArgs(%v) err = %v, want ErrUsage", args, err)
		}
	}
}

func TestCLIRunSSHAndCampaignFormatting(t *testing.T) {
	t.Parallel()

	// Offline `Run()` for `campaign --provider ssh --profile B --dry-run --json` (0 USD).
	var out, errBuf bytes.Buffer
	rc := Run(t.Context(), []string{
		"campaign", "--provider", "ssh", "--profile", "B", "--dry-run",
		"--hourly-rate-usd", "2.0", "--timeout", "4h", "--json",
	}, &out, &errBuf)
	if rc != ExitOK {
		t.Fatalf("Run(campaign --dry-run --json) rc=%d err=%s", rc, errBuf.String())
	}
	var campRep report.CampaignReport
	if err := json.Unmarshal(out.Bytes(), &campRep); err != nil || !campRep.OK || !campRep.DryRun || len(campRep.Steps) != 3 {
		t.Fatalf("campaign JSON decode failed: %v %+v", err, campRep)
	}

	// Text output of offline campaign --dry-run + SSH plan + notices.
	out.Reset()
	if rc := Run(t.Context(), []string{"campaign", "--provider", "ssh", "--profile", "A", "--dry-run"}, &out, &errBuf); rc != ExitOK || !strings.Contains(out.String(), "campaign provider=ssh") || !strings.Contains(out.String(), "notice:") {
		t.Fatalf("Run(campaign --dry-run text) rc=%d out=%q", rc, out.String())
	}
	out.Reset()
	if rc := Run(t.Context(), []string{"plan", "4390B", "--provider", "ssh", "--gpu-profile", "A100-80", "--hourly-rate-usd", "2.5"}, &out, &errBuf); rc != ExitOK || !strings.Contains(out.String(), "provider=ssh") || !strings.Contains(out.String(), "est_max_usd=") {
		t.Fatalf("Run(plan 4390B --provider ssh) rc=%d out=%q err=%s", rc, out.String(), errBuf.String())
	}

	out.Reset()
	if err := emitProbe(&out, &report.ProbeReport{Session: "ssh-1", OK: true, RemoteArch: "aarch64", IOBackendMode: "io_uring_direct", TeardownNotice: report.DefaultSSHTeardownNotice}, false); err != nil || !strings.Contains(out.String(), "notice:") {
		t.Errorf("emitProbe SSH notice = (%v, %q)", err, out.String())
	}
	out.Reset()
	if err := emitRun(&out, &report.RunReport{Command: "run", N: 100, TeardownNotice: report.DefaultSSHTeardownNotice}, false); err != nil || !strings.Contains(out.String(), "notice:") {
		t.Errorf("emitRun SSH notice = (%v, %q)", err, out.String())
	}
	out.Reset()
	if err := emitCampaign(&out, &report.CampaignReport{Provider: "ssh", Profile: "B", OverallStatus: "FAIL", Reason: "aborted", TeardownNotice: report.DefaultSSHTeardownNotice}, false); err != nil || !strings.Contains(out.String(), "reason:") || !strings.Contains(out.String(), "notice:") {
		t.Errorf("emitCampaign fail = (%v, %q)", err, out.String())
	}
	out.Reset()
	if err := printHelp(&out); err != nil {
		t.Fatalf("printHelp failed: %v", err)
	}
	if !strings.Contains(out.String(), "fibcolab campaign") || !strings.Contains(out.String(), "--yes-spend-usd") || !strings.Contains(out.String(), "--progress-stderr") {
		t.Errorf("help text missing campaign, --yes-spend-usd, or --progress-stderr: %s", out.String())
	}
}

func TestCLIProgressStderrFlagParsing(t *testing.T) {
	t.Parallel()

	cmd, err := ParseArgs([]string{"run", "1M", "--gpu", "L4", "--yes-spend-cu", "--progress-stderr", "--json"})
	if err != nil || !cmd.ProgressStderr || !cmd.JSON || cmd.Quiet {
		t.Fatalf("ParseArgs --progress-stderr = (%+v, %v)", cmd, err)
	}
	cmdQuietProg, err := ParseArgs([]string{"cross-verify", "1M", "--gpu", "L4", "--yes-spend-cu", "-q", "--progress-stderr=true", "--json"})
	if err != nil || !cmdQuietProg.Quiet || !cmdQuietProg.ProgressStderr {
		t.Fatalf("ParseArgs -q --progress-stderr=true = (%+v, %v)", cmdQuietProg, err)
	}
	cmdOff, err := ParseArgs([]string{"run", "1M", "--gpu", "L4", "--yes-spend-cu", "--progress-stderr=false"})
	if err != nil || cmdOff.ProgressStderr {
		t.Fatalf("ParseArgs --progress-stderr=false = (%+v, %v)", cmdOff, err)
	}
	if _, bErr := ParseArgs([]string{"run", "1M", "--gpu", "L4", "--progress-stderr=maybe"}); !errors.Is(bErr, ErrUsage) {
		t.Errorf("ParseArgs --progress-stderr=maybe err = %v, want ErrUsage", bErr)
	}

	// Verify --progress-stderr with --json never pollutes stdout JSON on offline plan.
	var out, errBuf bytes.Buffer
	rc := Run(t.Context(), []string{"plan", "1M", "--progress-stderr", "--json"}, &out, &errBuf)
	if rc != ExitOK {
		t.Fatalf("Run(plan 1M --progress-stderr --json) rc=%d err=%s", rc, errBuf.String())
	}
	var planRep report.PlanReport
	if uErr := json.Unmarshal(out.Bytes(), &planRep); uErr != nil || !planRep.Feasible {
		t.Fatalf("plan JSON polluted or invalid: err=%v out=%q", uErr, out.String())
	}
}

func TestCLISequenceFlagParsingAndFormatting(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{
		{"plan", "1M", "--sequence", "lucas"},
		{"plan", "1M", "--sequence=pair"},
		{"run", "1M", "--sequence", "lucas", "--gpu", "L4", "--yes-spend-cu"},
		{"cross-verify", "1M", "--sequence", "pair", "--gpu", "L4", "--yes-spend-cu"},
		{"campaign", "--provider", "ssh", "--sequence", "lucas", "--profile", "B", "--dry-run"},
	} {
		cmd, err := ParseArgs(args)
		if err != nil {
			t.Errorf("ParseArgs(%v) failed: %v", args, err)
			continue
		}
		if cmd.Sequence != "lucas" && cmd.Sequence != "pair" {
			t.Errorf("ParseArgs(%v) sequence = %q", args, cmd.Sequence)
		}
	}

	// PROTO-04: unknown --sequence rejected in ExitUsage.
	if _, err := ParseArgs([]string{"run", "1M", "--sequence", "pell", "--gpu", "L4"}); !errors.Is(err, ErrUsage) {
		t.Errorf("ParseArgs(--sequence pell) err = %v, want ErrUsage", err)
	}

	// Pair doubles frame size: N=500M fib (~41.4 MiB) fits 64M, pair (~82.8 MiB) exceeds 64M.
	if _, err := ParseArgs([]string{"run", "500M", "--sequence", "fib", "--gpu", "L4", "--pull-fibc", "a.fibc"}); err != nil {
		t.Errorf("500M fib pull should fit 64M, got: %v", err)
	}
	if _, err := ParseArgs([]string{"run", "500M", "--sequence", "pair", "--gpu", "L4", "--pull-fibc", "a.fibc"}); !errors.Is(err, ErrUsage) {
		t.Errorf("500M pair pull should exceed 64M, got: %v", err)
	}

	// Offline plan --sequence lucas & campaign --dry-run --sequence lucas (0 CU / 0 USD).
	var out, errBuf bytes.Buffer
	if rc := Run(t.Context(), []string{"plan", "1M", "--sequence", "lucas", "--gpu-profile", "L4"}, &out, &errBuf); rc != ExitOK || !strings.Contains(out.String(), "sequence=lucas") || !strings.Contains(out.String(), "lucas_bitlen=694242") {
		t.Fatalf("Run(plan 1M --sequence lucas) rc=%d out=%q err=%s", rc, out.String(), errBuf.String())
	}
	out.Reset()
	if rc := Run(t.Context(), []string{"campaign", "--provider", "ssh", "--sequence", "lucas", "--profile", "B", "--dry-run"}, &out, &errBuf); rc != ExitOK || !strings.Contains(out.String(), "sequence=lucas") {
		t.Fatalf("Run(campaign --sequence lucas --dry-run) rc=%d out=%q err=%s", rc, out.String(), errBuf.String())
	}

	out.Reset()
	if err := emitRun(&out, &report.RunReport{
		Command: "run", Sequence: "lucas", N: 10, LucasSci: "1.230000e+2", LUCCSHA256: "deadbeef",
		ProofStatus: report.ProofRemoteCertConsistent, Ed25519Verified: true, Session: "fc-1",
	}, false); err != nil || !strings.Contains(out.String(), "L(10) = 1.230000e+2") || !strings.Contains(out.String(), "lucc_sha256=deadbeef") {
		t.Errorf("emitRun(lucas) = (%v, %q)", err, out.String())
	}
	out.Reset()
	if err := emitRun(&out, &report.RunReport{
		Command: "cross-verify", Sequence: "pair", N: 10, Sci: "5.500000e+1", LucasSci: "1.230000e+2",
		FIBCSHA256: "aaa", LUCCSHA256: "bbb", ProofStatus: report.ProofRemoteDualEngine, Ed25519Verified: true, Session: "fc-1",
	}, false); err != nil || !strings.Contains(out.String(), "F(10) = 5.500000e+1, L(10) = 1.230000e+2") {
		t.Errorf("emitRun(pair) = (%v, %q)", err, out.String())
	}
	out.Reset()
	if err := printHelp(&out); err != nil {
		t.Fatalf("printHelp failed: %v", err)
	}
	if !strings.Contains(out.String(), "--sequence <fib|lucas|pair>") {
		t.Errorf("help text missing --sequence flag")
	}
}

func TestColabClassifyErrorCodeAndJSONErrorReport(t *testing.T) {
	t.Parallel()

	// 1. ParseArgs failure with --json emits report.ErrorReport + [error] line on stderr.
	var parseOut, parseErr bytes.Buffer
	if rc := Run(t.Context(), []string{"run", "1M", "--tpu", "v5e1", "--json"}, &parseOut, &parseErr); rc != ExitUsage {
		t.Fatalf("ParseArgs failure rc=%d, want %d", rc, ExitUsage)
	}
	var errRep report.ErrorReport
	if err := json.Unmarshal(parseOut.Bytes(), &errRep); err != nil {
		t.Fatalf("unmarshal report.ErrorReport: %v (raw=%q)", err, parseOut.String())
	}
	if errRep.OK || errRep.ErrorCode != orchestrator.ErrCodeUsage || errRep.ExitCode != ExitUsage {
		t.Errorf("unexpected ParseArgs ErrorReport: %+v", errRep)
	}
	if !strings.Contains(parseErr.String(), "[error] code=ERR_USAGE exit=2") {
		t.Errorf("stderr missing [error] line, got %q", parseErr.String())
	}

	// 2. newOrchFn failure with --json emits report.ErrorReport + [error] line on stderr.
	rFailOrch := &runner{
		newOrchFn: func(context.Context, *Command, io.Writer) (*orchestrator.Orchestrator, error) {
			return nil, orchestrator.WithExitCode(ExitRuntimeIO, colabcli.ErrAuthRequired)
		},
	}
	var orchOut, orchErr bytes.Buffer
	if rc := rFailOrch.run(t.Context(), []string{"auth-check", "--json"}, &orchOut, &orchErr); rc != ExitRuntimeIO {
		t.Fatalf("newOrchFn failure rc=%d, want %d", rc, ExitRuntimeIO)
	}
	var orchRep report.ErrorReport
	if err := json.Unmarshal(orchOut.Bytes(), &orchRep); err != nil {
		t.Fatalf("unmarshal newOrchFn ErrorReport: %v (raw=%q)", err, orchOut.String())
	}
	if orchRep.OK || orchRep.ErrorCode != orchestrator.ErrCodeAuthColab || orchRep.ExitCode != ExitRuntimeIO {
		t.Errorf("unexpected newOrchFn ErrorReport: %+v", orchRep)
	}
	if !strings.Contains(orchErr.String(), "[error] code=ERR_AUTH_COLAB exit=4") {
		t.Errorf("stderr missing [error] line for newOrchFn, got %q", orchErr.String())
	}

	// 3. rep == nil on dispatch failure (run without consent) emits report.ErrorReport + [error] line on stderr.
	fc := colabcli.NewFakeClient()
	orch := orchestrator.New(orchestrator.Config{Client: fc, AuthMode: "adc"})
	rOK := &runner{
		newOrchFn: func(context.Context, *Command, io.Writer) (*orchestrator.Orchestrator, error) {
			return orch, nil
		},
	}
	var runOut, runErr bytes.Buffer
	if rc := rOK.run(t.Context(), []string{"run", "1M", "--gpu", "L4", "--json"}, &runOut, &runErr); rc != ExitUsage {
		t.Fatalf("run without consent rc=%d, want %d", rc, ExitUsage)
	}
	var runErrRep report.ErrorReport
	if err := json.Unmarshal(runOut.Bytes(), &runErrRep); err != nil {
		t.Fatalf("unmarshal run ErrorReport: %v (raw=%q)", err, runOut.String())
	}
	if runErrRep.OK || runErrRep.ErrorCode != orchestrator.ErrCodeUsage {
		t.Errorf("unexpected run ErrorReport: %+v", runErrRep)
	}
	if !strings.Contains(runErr.String(), "[error] code=ERR_USAGE exit=2") {
		t.Errorf("stderr missing [error] line for run, got %q", runErr.String())
	}

	// 4. rep != nil && err != nil populates rep.ErrorCode on emitted report (e.g. plan 2T --json).
	var planOut, planErr bytes.Buffer
	if rc := rOK.run(t.Context(), []string{"plan", "2T", "--gpu-profile", "A100-80", "--json"}, &planOut, &planErr); rc != ExitRuntimeIO {
		t.Fatalf("plan 2T rc=%d, want %d", rc, ExitRuntimeIO)
	}
	var planRep report.PlanReport
	if err := json.Unmarshal(planOut.Bytes(), &planRep); err != nil {
		t.Fatalf("unmarshal planRep: %v (raw=%q)", err, planOut.String())
	}
	if planRep.Feasible || planRep.ErrorCode != orchestrator.ErrCodePreflightDisk {
		t.Errorf("expected planRep.ErrorCode=ERR_PREFLIGHT_DISK, got %+v", planRep)
	}
	if !strings.Contains(planErr.String(), "[error] code=ERR_PREFLIGHT_DISK exit=4") {
		t.Errorf("stderr missing [error] line for plan, got %q", planErr.String())
	}

	// 5. All 6 report.*Report structs carry ErrorCode JSON field.
	for _, rep := range []any{
		report.AuthCheckReport{ErrorCode: orchestrator.ErrCodeAuthColab},
		report.PlanReport{ErrorCode: orchestrator.ErrCodePreflightRAM},
		report.ProbeReport{ErrorCode: orchestrator.ErrCodeToolchainMissing},
		report.RunReport{ErrorCode: orchestrator.ErrCodeVerifyFailed},
		report.SessionReport{ErrorCode: orchestrator.ErrCodeQuotaColab},
		report.CampaignReport{ErrorCode: orchestrator.ErrCodeTimeout},
	} {
		raw, err := json.Marshal(rep)
		if err != nil {
			t.Fatalf("marshal %T: %v", rep, err)
		}
		if !strings.Contains(string(raw), `"error_code":"ERR_`) {
			t.Errorf("%T JSON missing error_code field: %s", rep, string(raw))
		}
	}
}
