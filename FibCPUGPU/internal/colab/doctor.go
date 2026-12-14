package colab

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// Check represents a single zero-CU diagnostic check from `fibcpugpu colab doctor`.
type Check struct {
	ID     string `json:"id"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// DoctorReport holds the ordered results of all `fibcpugpu colab doctor` checks.
type DoctorReport struct {
	Checks []Check `json:"checks"`
}

// AllOK reports whether every check in the report passed.
func (r DoctorReport) AllOK() bool {
	if len(r.Checks) == 0 {
		return false
	}
	for i := range r.Checks {
		if !r.Checks[i].OK {
			return false
		}
	}
	return true
}

// DoctorDeps injects host filesystem and path probes for deterministic unit testing.
type DoctorDeps struct {
	GOOS        string
	UserHomeDir func() (string, error)
	LookPath    func(string) (string, error)
	ReadFile    func(string) ([]byte, error)
	StatDir     func(string) error
}

func (d DoctorDeps) effectiveGOOS() string {
	if d.GOOS != "" {
		return d.GOOS
	}
	return runtime.GOOS
}

func (d DoctorDeps) userHomeDir() (string, error) {
	if d.UserHomeDir != nil {
		return d.UserHomeDir()
	}
	return os.UserHomeDir()
}

func (d DoctorDeps) lookPath(name string) (string, error) {
	if d.LookPath != nil {
		return d.LookPath(name)
	}
	return exec.LookPath(name)
}

func (d DoctorDeps) readFile(fullPath string) ([]byte, error) {
	if d.ReadFile != nil {
		return d.ReadFile(fullPath)
	}
	resolved, rErr := filepath.EvalSymlinks(fullPath)
	if rErr != nil {
		return nil, rErr
	}
	root, err := os.OpenRoot(filepath.Dir(resolved))
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return root.ReadFile(filepath.Base(resolved))
}

func (d DoctorDeps) readFileInDir(dir, fileName string) ([]byte, error) {
	return d.readFile(filepath.Join(dir, fileName))
}

// DoctorOptions configures `RunDoctor`.
type DoctorOptions struct {
	ColabConfig string
	CheckMCP    bool
	RepoRoot    string
	Runner      CommandRunner
	Deps        DoctorDeps
}

// RunDoctor performs zero-CU environment checks concurrently while preserving deterministic order.
// Passing CheckMCP=true is rejected statically with ErrInvalidCommand (exit 2).
func RunDoctor(ctx context.Context, opts DoctorOptions) (DoctorReport, error) {
	if opts.CheckMCP {
		return DoctorReport{}, fmt.Errorf("%w: --check-mcp is not supported in fibcpugpu colab doctor", ErrInvalidCommand)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	runner := opts.Runner
	if runner == nil {
		runner = &ExecRunner{GOOS: opts.Deps.effectiveGOOS(), LookPath: opts.Deps.LookPath}
	}
	client := NewClient(runner, opts.ColabConfig)
	repoRoot := resolveDoctorRepoRoot(opts.RepoRoot)

	fns := []func() Check{
		func() Check { return checkWSL(ctx, opts.Deps, runner) },
		func() Check { return checkColabCLI(ctx, client) },
		func() Check { return checkSSHKey(ctx, opts.Deps, runner) },
		func() Check { return checkADCScopes(ctx, client) },
		func() Check { return checkActiveSessions(ctx, client) },
		func() Check { return checkWSLBuildTools(ctx, opts.Deps, runner) },
		func() Check { return checkRemoteBuildSources(opts.Deps, repoRoot) },
	}

	checks := make([]Check, len(fns))
	var wg sync.WaitGroup
	wg.Add(len(fns))
	for i, fn := range fns {
		go func(idx int, run func() Check) {
			defer wg.Done()
			checks[idx] = run()
		}(i, fn)
	}
	wg.Wait()
	return DoctorReport{Checks: checks}, nil
}

func checkWSL(ctx context.Context, deps DoctorDeps, runner CommandRunner) Check {
	goos := deps.effectiveGOOS()
	if goos == "windows" {
		if _, err := deps.lookPath("wsl.exe"); err != nil {
			return Check{ID: "wsl", OK: false, Detail: "wsl.exe not found on PATH"}
		}
		res, err := runner.Run(ctx, CommandSpec{
			Program:   "cat",
			Args:      []string{"/etc/os-release"},
			NullStdin: true,
		})
		if err != nil || res.ExitCode != 0 {
			return Check{ID: "wsl", OK: false, Detail: fmt.Sprintf("wsl Ubuntu 24.04 probe failed: %s", firstProbeDetail(res, err))}
		}
		pretty := extractOSPrettyName(res.Stdout)
		if !strings.Contains(strings.ToLower(pretty), "ubuntu 24.04") {
			return Check{ID: "wsl", OK: false, Detail: fmt.Sprintf("expected Ubuntu 24.04 in WSL, got %q", pretty)}
		}
		return Check{ID: "wsl", OK: true, Detail: pretty}
	}

	raw, err := deps.readFile("/etc/os-release")
	if err != nil {
		return Check{ID: "wsl", OK: false, Detail: fmt.Sprintf("cannot read /etc/os-release: %v", err)}
	}
	pretty := extractOSPrettyName(string(raw))
	if pretty == "" {
		pretty = goos
	}
	return Check{ID: "wsl", OK: true, Detail: fmt.Sprintf("native %s (%s)", goos, pretty)}
}

func checkColabCLI(ctx context.Context, client *Client) Check {
	ver, err := client.Version(ctx)
	if err != nil {
		return Check{ID: "colab_cli", OK: false, Detail: fmt.Sprintf("google-colab-cli unavailable: %v", err)}
	}
	return Check{ID: "colab_cli", OK: true, Detail: "google-colab-cli " + ver}
}

func checkSSHKey(ctx context.Context, deps DoctorDeps, runner CommandRunner) Check {
	if deps.effectiveGOOS() == "windows" {
		return checkSSHKeyWSL(ctx, runner)
	}
	home, err := deps.userHomeDir()
	if err != nil || home == "" {
		return Check{ID: "ssh_key", OK: false, Detail: "cannot resolve home directory for ~/.ssh"}
	}
	sshDir := filepath.Join(home, ".ssh")
	for _, name := range []string{"id_ed25519.pub", "id_ecdsa.pub"} {
		data, rErr := deps.readFileInDir(sshDir, name)
		if rErr != nil {
			continue
		}
		line := firstNonEmptyLine(string(data), "")
		if isAcceptedSSHPubKey(line) {
			return Check{ID: "ssh_key", OK: true, Detail: name}
		}
	}
	if _, rsaErr := deps.readFileInDir(sshDir, "id_rsa.pub"); rsaErr == nil {
		return Check{ID: "ssh_key", OK: false, Detail: "only id_rsa.pub found; Colab rejects ssh-rsa (HTTP 400); run ssh-keygen -t ed25519"}
	}
	return Check{ID: "ssh_key", OK: false, Detail: "missing ~/.ssh/id_ed25519.pub or id_ecdsa.pub"}
}

func checkSSHKeyWSL(ctx context.Context, runner CommandRunner) Check {
	homeRes, err := runner.Run(ctx, CommandSpec{
		Program:   "printenv",
		Args:      []string{"HOME"},
		NullStdin: true,
	})
	if err != nil || homeRes.ExitCode != 0 {
		return Check{ID: "ssh_key", OK: false, Detail: fmt.Sprintf("failed to resolve WSL HOME: %s", firstProbeDetail(homeRes, err))}
	}
	wslHome := strings.TrimSpace(homeRes.Stdout)
	if wslHome == "" || !strings.HasPrefix(wslHome, "/") || strings.ContainsAny(wslHome, "\r\n\x00") {
		return Check{ID: "ssh_key", OK: false, Detail: fmt.Sprintf("invalid WSL HOME %q", wslHome)}
	}

	for _, name := range []string{"id_ed25519.pub", "id_ecdsa.pub"} {
		pubPath := wslHome + "/.ssh/" + name
		res, hErr := runner.Run(ctx, CommandSpec{
			Program:   "head",
			Args:      []string{"-n", "1", pubPath},
			NullStdin: true,
		})
		if hErr != nil || res.ExitCode != 0 {
			continue
		}
		if isAcceptedSSHPubKey(firstNonEmptyLine(res.Stdout, "")) {
			return Check{ID: "ssh_key", OK: true, Detail: name}
		}
	}

	rsaRes, rsaErr := runner.Run(ctx, CommandSpec{
		Program:   "head",
		Args:      []string{"-n", "1", wslHome + "/.ssh/id_rsa.pub"},
		NullStdin: true,
	})
	if rsaErr == nil && rsaRes.ExitCode == 0 && strings.TrimSpace(rsaRes.Stdout) != "" {
		return Check{ID: "ssh_key", OK: false, Detail: "only id_rsa.pub found in WSL; Colab rejects ssh-rsa (HTTP 400); run ssh-keygen -t ed25519"}
	}
	return Check{ID: "ssh_key", OK: false, Detail: "missing ~/.ssh/id_ed25519.pub or id_ecdsa.pub in WSL"}
}

func isAcceptedSSHPubKey(line string) bool {
	return strings.HasPrefix(line, "ssh-ed25519 ") ||
		strings.HasPrefix(line, "ecdsa-sha2-nistp256 ") ||
		strings.HasPrefix(line, "ecdsa-sha2-nistp384 ") ||
		strings.HasPrefix(line, "ecdsa-sha2-nistp521 ")
}

func checkADCScopes(ctx context.Context, client *Client) Check {
	info, err := client.Whoami(ctx)
	if err != nil {
		return Check{ID: "adc_scopes", OK: false, Detail: fmt.Sprintf("ADC auth failed: %v", err)}
	}
	if !info.HasAllRequiredScopes() {
		if info.AuthProvider != "adc" {
			return Check{ID: "adc_scopes", OK: false, Detail: fmt.Sprintf("expected auth provider adc, got %q", info.AuthProvider)}
		}
		return Check{ID: "adc_scopes", OK: false, Detail: fmt.Sprintf("missing ADC scopes: %s", strings.Join(info.MissingScopes, ", "))}
	}
	return Check{ID: "adc_scopes", OK: true, Detail: fmt.Sprintf("4/4 scopes (%s)", info.Email)}
}

func checkActiveSessions(ctx context.Context, client *Client) Check {
	sessions, err := client.Sessions(ctx)
	if err != nil {
		return Check{ID: "active_sessions", OK: false, Detail: fmt.Sprintf("colab sessions failed: %v", err)}
	}
	if len(sessions) > 0 {
		return Check{
			ID:     "active_sessions",
			OK:     false,
			Detail: fmt.Sprintf("%d active session(s) found; run fibcpugpu colab stop-all --yes", len(sessions)),
		}
	}
	return Check{ID: "active_sessions", OK: true, Detail: "0"}
}

func checkWSLBuildTools(ctx context.Context, deps DoctorDeps, runner CommandRunner) Check {
	gxxRes, gxxErr := runner.Run(ctx, CommandSpec{
		Program:   "g++",
		Args:      []string{"--version"},
		Env:       map[string]string{"PATH": "/usr/local/cuda-13.0/bin:/usr/local/cuda/bin:/usr/local/bin:/usr/bin:/bin"},
		NullStdin: true,
	})
	if gxxErr != nil || gxxRes.ExitCode != 0 {
		return Check{ID: "wsl_build_tools", OK: false, Detail: fmt.Sprintf("g++ missing: %s", firstProbeDetail(gxxRes, gxxErr))}
	}
	gxxLine := firstNonEmptyLine(gxxRes.Stdout, "g++")
	if deps.effectiveGOOS() != "windows" {
		nvccDetail := probeLocalNVCC(ctx, runner)
		return Check{ID: "wsl_build_tools", OK: true, Detail: fmt.Sprintf("%s; %s", gxxLine, nvccDetail)}
	}
	nvccRes, nvccErr := runner.Run(ctx, CommandSpec{
		Program:   "nvcc",
		Args:      []string{"--version"},
		Env:       map[string]string{"PATH": "/usr/local/cuda-13.0/bin:/usr/local/cuda/bin:/usr/local/bin:/usr/bin:/bin"},
		NullStdin: true,
	})
	if nvccErr == nil && nvccRes.ExitCode == 0 {
		if last := lastNonEmptyLine(nvccRes.Stdout); last != "" {
			return Check{ID: "wsl_build_tools", OK: true, Detail: fmt.Sprintf("%s; nvcc=%s", gxxLine, last)}
		}
	}
	return Check{ID: "wsl_build_tools", OK: true, Detail: fmt.Sprintf("%s; nvcc=absent", gxxLine)}
}

func probeLocalNVCC(ctx context.Context, runner CommandRunner) string {
	nvccRes, nvccErr := runner.Run(ctx, CommandSpec{
		Program:   "nvcc",
		Args:      []string{"--version"},
		Env:       map[string]string{"PATH": "/usr/local/cuda-13.0/bin:/usr/local/cuda/bin:/usr/local/bin:/usr/bin:/bin"},
		NullStdin: true,
	})
	if nvccErr == nil && nvccRes.ExitCode == 0 {
		if last := lastNonEmptyLine(nvccRes.Stdout); last != "" {
			return "nvcc=" + last
		}
	}
	return "nvcc=absent"
}

func checkRemoteBuildSources(deps DoctorDeps, repoRoot string) Check {
	if deps.StatDir != nil {
		if err := deps.StatDir(repoRoot); err != nil {
			return Check{ID: "remote_build_sources", OK: false, Detail: fmt.Sprintf("engines/{common,cuda} missing: %v", err)}
		}
		return Check{ID: "remote_build_sources", OK: true, Detail: "engines/{common,cuda}"}
	}
	if repoRoot == "" {
		return Check{ID: "remote_build_sources", OK: false, Detail: "cannot locate FibCPUGPU repository root"}
	}
	root, err := os.OpenRoot(repoRoot)
	if err != nil {
		return Check{ID: "remote_build_sources", OK: false, Detail: fmt.Sprintf("open root %q: %v", repoRoot, err)}
	}
	defer func() { _ = root.Close() }()

	fsys := root.FS()
	if _, err := fs.Stat(fsys, "engines/common"); err != nil {
		return Check{ID: "remote_build_sources", OK: false, Detail: fmt.Sprintf("engines/common missing: %v", err)}
	}
	if _, err := fs.Stat(fsys, "engines/cuda/Makefile"); err != nil {
		return Check{ID: "remote_build_sources", OK: false, Detail: fmt.Sprintf("engines/cuda/Makefile missing: %v", err)}
	}
	return Check{ID: "remote_build_sources", OK: true, Detail: "engines/{common,cuda}"}
}

func resolveDoctorRepoRoot(explicit string) string {
	if strings.TrimSpace(explicit) != "" {
		return explicit
	}
	var candidates []string
	if wd, err := os.Getwd(); err == nil && wd != "" {
		candidates = append(candidates, wd, filepath.Dir(wd), filepath.Dir(filepath.Dir(wd)), filepath.Join(wd, "FibCPUGPU"))
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates, exeDir, filepath.Dir(exeDir), filepath.Dir(filepath.Dir(exeDir)))
	}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(c, "engines", "cuda", "Makefile")); err == nil {
			if _, err2 := os.Stat(filepath.Join(c, "engines", "common")); err2 == nil {
				return c
			}
		}
	}
	return ""
}

func firstProbeDetail(res RunResult, err error) string {
	detail := firstNonEmptyLine(combineStreams(res.Stderr, res.Stdout), "")
	if detail != "" {
		return detail
	}
	if err != nil {
		return err.Error()
	}
	return fmt.Sprintf("exit %d", res.ExitCode)
}

func extractOSPrettyName(osRelease string) string {
	for line := range strings.SplitSeq(normalizeLF(osRelease), "\n") {
		if val, ok := strings.CutPrefix(strings.TrimSpace(line), "PRETTY_NAME="); ok {
			return strings.Trim(val, `"'`)
		}
	}
	return ""
}

func lastNonEmptyLine(text string) string {
	last := ""
	for line := range strings.SplitSeq(normalizeLF(text), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			last = trimmed
		}
	}
	return last
}
