package colab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
)

// Check represents a single zero-CU diagnostic check from `colab doctor`.
type Check struct {
	ID     string
	OK     bool
	Detail string
}

// DoctorReport holds the ordered results of all `colab doctor` checks.
type DoctorReport struct {
	Checks []Check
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
	Runner      CommandRunner
	Deps        DoctorDeps
}

// RunDoctor performs the 6 zero-CU environment checks (plus optional Windows colab-mcp check)
// concurrently while preserving deterministic output order.
func RunDoctor(ctx context.Context, opts DoctorOptions) DoctorReport {
	if ctx == nil {
		ctx = context.Background()
	}
	runner := opts.Runner
	if runner == nil {
		runner = &ExecRunner{GOOS: opts.Deps.effectiveGOOS()}
	}
	client := NewClient(runner, opts.ColabConfig)

	fns := make([]func() Check, 0, 7)
	fns = append(fns,
		func() Check { return checkWSL(ctx, opts.Deps, runner) },
		func() Check { return checkColabCLI(ctx, client) },
		func() Check { return checkSSHKey(ctx, opts.Deps, runner) },
		func() Check { return checkADCScopes(ctx, client) },
		func() Check { return checkSessionsUsage(ctx, client) },
		func() Check { return checkWSLBuildTools(ctx, opts.Deps, runner) },
	)
	if opts.CheckMCP {
		fns = append(fns, func() Check { return checkColabMCP(ctx, opts.Deps, runner) })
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
	return DoctorReport{Checks: checks}
}

func checkWSL(ctx context.Context, deps DoctorDeps, runner CommandRunner) Check {
	goos := deps.effectiveGOOS()
	if goos == "windows" {
		if _, err := deps.lookPath("wsl"); err != nil {
			return Check{ID: "wsl", OK: false, Detail: "wsl.exe not found on PATH"}
		}
		res, err := runner.Run(ctx, CommandSpec{
			Program:   "bash",
			Args:      []string{"-lc", "cat /etc/os-release"},
			NullStdin: true,
		})
		if err != nil {
			return Check{ID: "wsl", OK: false, Detail: fmt.Sprintf("wsl Ubuntu 24.04 probe failed: %s", firstNonEmptyLine(combineStreams(res.Stderr, res.Stdout), err.Error()))}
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
	script := `for f in id_ed25519.pub id_ecdsa.pub id_rsa.pub; do if [ -s "$HOME/.ssh/$f" ]; then printf '%s:%s\n' "$f" "$(head -n1 "$HOME/.ssh/$f")"; fi; done`
	res, err := runner.Run(ctx, CommandSpec{
		Program:   "bash",
		Args:      []string{"-lc", script},
		NullStdin: true,
	})
	if err != nil {
		return Check{ID: "ssh_key", OK: false, Detail: fmt.Sprintf("failed to inspect WSL ~/.ssh: %s", firstNonEmptyLine(combineStreams(res.Stderr, res.Stdout), err.Error()))}
	}
	hasRSA := false
	for line := range strings.SplitSeq(normalizeLF(res.Stdout), "\n") {
		name, keyLine, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			continue
		}
		if name == "id_rsa.pub" {
			hasRSA = true
			continue
		}
		if isAcceptedSSHPubKey(strings.TrimSpace(keyLine)) {
			return Check{ID: "ssh_key", OK: true, Detail: name}
		}
	}
	if hasRSA {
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
	return Check{ID: "adc_scopes", OK: true, Detail: fmt.Sprintf("adc 4/4 scopes (%s)", info.Email)}
}

func checkSessionsUsage(ctx context.Context, client *Client) Check {
	var (
		sessions    []SessionInfo
		sessionsErr error
		usage       UsageInfo
		usageErr    error
		wg          sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		sessions, sessionsErr = client.Sessions(ctx)
	}()
	go func() {
		defer wg.Done()
		usage, usageErr = client.Usage(ctx)
	}()
	wg.Wait()

	if sessionsErr != nil {
		return Check{ID: "sessions_usage", OK: false, Detail: fmt.Sprintf("colab sessions failed: %v", sessionsErr)}
	}
	if usageErr != nil {
		return Check{ID: "sessions_usage", OK: false, Detail: fmt.Sprintf("colab usage failed: %v", usageErr)}
	}
	orphans := 0
	for i := range sessions {
		if sessions[i].Orphan {
			orphans++
		}
	}
	return Check{
		ID:     "sessions_usage",
		OK:     true,
		Detail: fmt.Sprintf("sessions=%d orphans=%d balance=%.2f rate=%.2f/hr", len(sessions), orphans, usage.Balance, usage.RatePerHour),
	}
}

func checkWSLBuildTools(ctx context.Context, deps DoctorDeps, runner CommandRunner) Check {
	if deps.effectiveGOOS() == "windows" {
		script := `export PATH="/usr/local/cuda-13.0/bin:/usr/local/cuda/bin:$PATH"; if ! command -v gcc >/dev/null 2>&1; then echo "gcc=missing"; exit 1; fi; printf 'gcc=%s\n' "$(gcc --version | head -n1)"; if command -v nvcc >/dev/null 2>&1; then printf 'nvcc=%s\n' "$(nvcc --version | tail -n1)"; else echo "nvcc=absent"; fi`
		res, err := runner.Run(ctx, CommandSpec{
			Program:   "bash",
			Args:      []string{"-lc", script},
			NullStdin: true,
		})
		if err != nil {
			return Check{ID: "wsl_build_tools", OK: false, Detail: fmt.Sprintf("gcc missing in WSL: %s", firstNonEmptyLine(combineStreams(res.Stderr, res.Stdout), err.Error()))}
		}
		return Check{ID: "wsl_build_tools", OK: true, Detail: formatBuildToolsDetail(res.Stdout)}
	}

	gccRes, gccErr := runner.Run(ctx, CommandSpec{
		Program:   "gcc",
		Args:      []string{"--version"},
		NullStdin: true,
	})
	if gccErr != nil {
		return Check{ID: "wsl_build_tools", OK: false, Detail: "gcc not found on PATH"}
	}
	gccLine := firstNonEmptyLine(gccRes.Stdout, "gcc")
	nvccDetail := probeLocalNVCC(ctx, runner)
	return Check{ID: "wsl_build_tools", OK: true, Detail: fmt.Sprintf("%s; %s", gccLine, nvccDetail)}
}

func probeLocalNVCC(ctx context.Context, runner CommandRunner) string {
	nvccRes, nvccErr := runner.Run(ctx, CommandSpec{
		Program:   "nvcc",
		Args:      []string{"--version"},
		NullStdin: true,
	})
	if nvccErr != nil {
		cudaPath := "/usr/local/cuda-13.0/bin:/usr/local/cuda/bin"
		if cur := os.Getenv("PATH"); cur != "" {
			cudaPath += ":" + cur
		}
		nvccRes, nvccErr = runner.Run(ctx, CommandSpec{
			Program:   "nvcc",
			Args:      []string{"--version"},
			Env:       map[string]string{"PATH": cudaPath},
			NullStdin: true,
		})
	}
	if nvccErr == nil {
		if last := lastNonEmptyLine(nvccRes.Stdout); last != "" {
			return "nvcc=" + last
		}
	}
	return "nvcc=absent"
}

func checkColabMCP(ctx context.Context, deps DoctorDeps, runner CommandRunner) Check {
	if deps.effectiveGOOS() == "windows" {
		return checkColabMCPWindows(deps)
	}
	return checkColabMCPViaWSLInterop(ctx, deps, runner)
}

func checkColabMCPWindows(deps DoctorDeps) Check {
	if _, err := deps.lookPath("uvx"); err != nil {
		return Check{ID: "colab-mcp", OK: false, Detail: "uvx not found on Windows PATH"}
	}
	home, err := deps.userHomeDir()
	if err != nil || home == "" {
		return Check{ID: "colab-mcp", OK: false, Detail: "cannot resolve Windows user home directory"}
	}
	cfgDir := filepath.Join(home, ".gemini", "config")
	data, err := deps.readFileInDir(cfgDir, "mcp_config.json")
	if err != nil {
		return Check{ID: "colab-mcp", OK: false, Detail: fmt.Sprintf("cannot read %s", filepath.Join(cfgDir, "mcp_config.json"))}
	}
	return validateColabMCPJSON(data, "Windows")
}

// checkColabMCPViaWSLInterop probes Windows cmd.exe/wslpath/uvx.exe when running under WSL2,
// and never reads Linux /home/<user>/.gemini/config/mcp_config.json.
func checkColabMCPViaWSLInterop(ctx context.Context, deps DoctorDeps, runner CommandRunner) Check {
	if _, err := deps.lookPath("cmd.exe"); err != nil {
		return Check{ID: "colab-mcp", OK: false, Detail: "windows host required for colab-mcp check; run build/fibgpu.exe colab doctor --check-mcp on Windows"}
	}
	if _, err := deps.lookPath("wslpath"); err != nil {
		return Check{ID: "colab-mcp", OK: false, Detail: "wslpath unavailable; run build/fibgpu.exe colab doctor --check-mcp on Windows"}
	}
	if err := probeWindowsUVX(ctx, deps, runner); err != nil {
		return Check{ID: "colab-mcp", OK: false, Detail: err.Error()}
	}
	profRes, err := runner.Run(ctx, CommandSpec{
		Program:   "cmd.exe",
		Args:      []string{"/c", "echo", "%USERPROFILE%"},
		NullStdin: true,
	})
	if err != nil {
		return Check{ID: "colab-mcp", OK: false, Detail: "failed to resolve Windows %USERPROFILE%; run build/fibgpu.exe colab doctor --check-mcp on Windows"}
	}
	winHome := firstNonEmptyLine(profRes.Stdout, "")
	if winHome == "" || winHome == "%USERPROFILE%" {
		return Check{ID: "colab-mcp", OK: false, Detail: "empty Windows %USERPROFILE%; run build/fibgpu.exe colab doctor --check-mcp on Windows"}
	}
	wslRes, err := runner.Run(ctx, CommandSpec{
		Program:   "wslpath",
		Args:      []string{"-u", winHome},
		NullStdin: true,
	})
	if err != nil {
		return Check{ID: "colab-mcp", OK: false, Detail: "failed to translate Windows %USERPROFILE% via wslpath"}
	}
	wslHome := firstNonEmptyLine(wslRes.Stdout, "")
	if wslHome == "" {
		return Check{ID: "colab-mcp", OK: false, Detail: "wslpath returned empty Windows home path"}
	}
	cfgDir := filepath.Join(wslHome, ".gemini", "config")
	data, err := deps.readFileInDir(cfgDir, "mcp_config.json")
	if err != nil {
		return Check{ID: "colab-mcp", OK: false, Detail: fmt.Sprintf("cannot read Windows mcp_config.json (%s)", filepath.Join(cfgDir, "mcp_config.json"))}
	}
	return validateColabMCPJSON(data, "WSL-interop")
}

func probeWindowsUVX(ctx context.Context, deps DoctorDeps, runner CommandRunner) error {
	if _, err := deps.lookPath("uvx.exe"); err == nil {
		return nil
	}
	res, err := runner.Run(ctx, CommandSpec{
		Program:   "cmd.exe",
		Args:      []string{"/c", "where", "uvx"},
		NullStdin: true,
	})
	if err != nil || firstNonEmptyLine(res.Stdout, "") == "" {
		return errors.New("uvx.exe not found on Windows PATH")
	}
	return nil
}

// validateColabMCPJSON inspects strictly mcpServers["colab-mcp"] (command + args only)
// without inspecting, storing, or printing any other MCP server or secret.
func validateColabMCPJSON(data []byte, scope string) Check {
	cmd, args, found, err := parseColabMCPEntry(data)
	if err != nil {
		return Check{ID: "colab-mcp", OK: false, Detail: err.Error()}
	}
	if !found {
		return Check{ID: "colab-mcp", OK: false, Detail: "mcpServers.colab-mcp missing in mcp_config.json"}
	}
	base := strings.ToLower(baseNameAnySep(strings.TrimSpace(cmd)))
	if base != "uvx" && base != "uvx.exe" {
		return Check{ID: "colab-mcp", OK: false, Detail: "mcpServers.colab-mcp command must be uvx"}
	}
	hasTarget := slices.ContainsFunc(args, func(a string) bool {
		return strings.Contains(a, "colab-mcp")
	})
	if !hasTarget {
		return Check{ID: "colab-mcp", OK: false, Detail: "mcpServers.colab-mcp args must reference colab-mcp"}
	}
	return Check{ID: "colab-mcp", OK: true, Detail: fmt.Sprintf("%s uvx + mcpServers.colab-mcp configured", scope)}
}

func parseColabMCPEntry(data []byte) (command string, args []string, found bool, err error) {
	var rawRoot map[string]json.RawMessage
	if jErr := json.Unmarshal(data, &rawRoot); jErr != nil {
		return "", nil, false, errors.New("mcp_config.json is not valid JSON")
	}
	rawServers, hasServers := rawRoot["mcpServers"]
	if !hasServers {
		return "", nil, false, nil
	}
	var servers map[string]json.RawMessage
	if jErr := json.Unmarshal(rawServers, &servers); jErr != nil {
		return "", nil, false, errors.New("mcpServers in mcp_config.json is not a JSON object")
	}
	rawEntry, hasEntry := servers["colab-mcp"]
	if !hasEntry {
		return "", nil, false, nil
	}
	var entry struct {
		Command string   `json:"command"`
		Args    []string `json:"args"`
	}
	if jErr := json.Unmarshal(rawEntry, &entry); jErr != nil {
		return "", nil, true, errors.New("mcpServers.colab-mcp entry is malformed")
	}
	return entry.Command, entry.Args, true, nil
}

func extractOSPrettyName(osRelease string) string {
	for line := range strings.SplitSeq(normalizeLF(osRelease), "\n") {
		if val, ok := strings.CutPrefix(strings.TrimSpace(line), "PRETTY_NAME="); ok {
			return strings.Trim(val, `"'`)
		}
	}
	return ""
}

func formatBuildToolsDetail(stdout string) string {
	var parts []string
	for line := range strings.SplitSeq(normalizeLF(stdout), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	if len(parts) == 0 {
		return "gcc"
	}
	return strings.Join(parts, "; ")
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

func baseNameAnySep(p string) string {
	p = strings.TrimRight(p, `/\`)
	if p == "" {
		return ""
	}
	if idx := strings.LastIndexAny(p, `/\`); idx >= 0 {
		return p[idx+1:]
	}
	return p
}
