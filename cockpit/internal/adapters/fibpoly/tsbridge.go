package fibpoly

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
)

// Minimum Node.js version required for native TypeScript execution with `import.meta.main` (Task 30).
const (
	MinBridgeNodeMajor = 24
	MinBridgeNodeMinor = 2
)

// ErrBridgeUnavailable indicates the optional read-only TypeScript bridge cannot be used
// (e.g., Node < 24.2, node missing, or bridge script missing), triggering transparent
// fallback to the V1 CLI parsers.
var ErrBridgeUnavailable = errors.New("fibpoly: pont TypeScript indisponible (Node >= 24.2 et cockpit/tools/fibpoly_bridge.ts requis)")

var reNodeVersion = regexp.MustCompile(`v?(\d+)\.(\d+)\.(\d+)`)

// ParseNodeVersion parses a `node --version` string (e.g. "v24.2.0" or "v26.14.0").
func ParseNodeVersion(raw string) (major, minor, patch int, ok bool) {
	m := reNodeVersion.FindStringSubmatch(strings.TrimSpace(raw))
	if len(m) != 4 {
		return 0, 0, 0, false
	}
	maj, err1 := strconv.Atoi(m[1])
	min, err2 := strconv.Atoi(m[2])
	pat, err3 := strconv.Atoi(m[3])
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, 0, 0, false
	}
	return maj, min, pat, true
}

// IsNodeBridgeSupported reports whether rawVersion satisfies Node >= 24.2.
func IsNodeBridgeSupported(rawVersion string) bool {
	maj, min, _, ok := ParseNodeVersion(rawVersion)
	if !ok {
		return false
	}
	return maj > MinBridgeNodeMajor || (maj == MinBridgeNodeMajor && min >= MinBridgeNodeMinor)
}

// RunViaTSBridge executes the optional read-only TypeScript bridge (`cockpit/tools/fibpoly_bridge.ts`)
// for kind ∈ {"bench", "echelle"} only (Q03: "differentiel" is strictly rejected with ERR_USAGE).
// If Node < 24.2 or the bridge script is unavailable, it returns ErrBridgeUnavailable so callers
// fall back transparently to the V1 CLI line-by-line parsers.
func RunViaTSBridge(ctx context.Context, kind string, args []string) ([]byte, error) {
	repoRoot := detectRepoRootFromCWD()
	return newAdapterForRoot(repoRoot).RunViaTSBridge(ctx, kind, args)
}

// RunViaTSBridge executes the read-only TypeScript bridge using this adapter's runner and repoRoot.
func (a *Adapter) RunViaTSBridge(ctx context.Context, kind string, args []string) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	// Q03: only bench.ts and echelle.ts expose read-only exported functions; differentiel.ts stays 100% CLI.
	k := strings.ToLower(strings.TrimSpace(kind))
	if k != "bench" && k != "echelle" {
		return nil, &CodedError{
			Code:    config.ErrUsage,
			Field:   "kind",
			Message: fmt.Sprintf("pont TypeScript refusé pour %q : seuls \"bench\" et \"echelle\" sont autorisés (\"differentiel\" reste 100 %% CLI)", kind),
		}
	}

	// K10 / SEC-FS-02: --nettoyer is strictly forbidden through the bridge.
	for _, arg := range args {
		if strings.TrimSpace(arg) == "--nettoyer" {
			return nil, &CodedError{
				Code:    config.ErrUsage,
				Field:   "args",
				Message: "K10 : --nettoyer doit être invoqué exclusivement via CleanRevisions (`node contracts/bench.ts --nettoyer`)",
			}
		}
	}

	// Verify Node >= 24.2 before invoking the bridge.
	nodeVer, err := a.detectNodeVersion(ctx)
	if err != nil || !IsNodeBridgeSupported(nodeVer) {
		return nil, fmt.Errorf("%w (version détectée : %q)", ErrBridgeUnavailable, strings.TrimSpace(nodeVer))
	}

	bridgePath, err := resolveBridgeScriptPath(a.effectiveRepoRoot())
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBridgeUnavailable, err)
	}

	cmdArgs := make([]string, 0, 2+len(args))
	cmdArgs = append(cmdArgs, bridgePath, k)
	cmdArgs = append(cmdArgs, args...)

	spec := proc.CommandSpec{
		Bin:  a.effectiveNodeBin(),
		Args: cmdArgs,
		Dir:  a.polyDir(),
	}

	var stdoutBuf bytes.Buffer
	execRes, execErr := a.effectiveRunner()(
		ctx,
		spec,
		func(r io.Reader) error {
			_, copyErr := io.Copy(&stdoutBuf, io.LimitReader(r, 8*1024*1024))
			return copyErr
		},
		nil,
	)

	if execRes.Canceled || errors.Is(execErr, context.Canceled) {
		return nil, &CodedError{Code: config.ErrCanceled, Message: "pont TypeScript annulé", Cause: execErr}
	}
	if execRes.TimedOut || errors.Is(execErr, context.DeadlineExceeded) {
		return nil, &CodedError{Code: config.ErrTimeout, Message: "délai dépassé dans le pont TypeScript", Cause: execErr}
	}

	trimmed := bytes.TrimSpace(stdoutBuf.Bytes())

	// Note: echelle bridge exits 1 when certification is FAIL while still emitting valid JSON.
	if execRes.ExitCode == 2 {
		msg := firstNonEmptyLine(execRes.StderrTail)
		if msg == "" {
			msg = "erreur d'usage du pont TypeScript"
		}
		return nil, &CodedError{Code: config.ErrUsage, Message: msg, Cause: execErr}
	}

	if len(trimmed) > 0 && json.Valid(trimmed) && (execRes.ExitCode == 0 || (k == "echelle" && execRes.ExitCode == 1)) {
		return trimmed, nil
	}

	if execRes.ExitCode != 0 || execErr != nil {
		return nil, fmt.Errorf("%w: exit=%d stderr=%q", ErrBridgeUnavailable, execRes.ExitCode, firstNonEmptyLine(execRes.StderrTail))
	}
	if !json.Valid(trimmed) {
		return nil, fmt.Errorf("%w: sortie JSON invalide", ErrBridgeUnavailable)
	}
	return trimmed, nil
}

func (a *Adapter) detectNodeVersion(ctx context.Context) (string, error) {
	if a.nodeVersionFn != nil {
		return a.nodeVersionFn(ctx)
	}
	spec := proc.CommandSpec{
		Bin:  a.effectiveNodeBin(),
		Args: []string{"--version"},
	}
	var stdoutBuf bytes.Buffer
	res, err := a.effectiveRunner()(
		ctx,
		spec,
		func(r io.Reader) error {
			_, copyErr := io.Copy(&stdoutBuf, io.LimitReader(r, 256))
			return copyErr
		},
		nil,
	)
	if err != nil || res.ExitCode != 0 {
		return "", fmt.Errorf("node --version failed: %w", err)
	}
	return strings.TrimSpace(stdoutBuf.String()), nil
}

func resolveBridgeScriptPath(repoRoot string) (string, error) {
	candidates := make([]string, 0, 4)
	if repoRoot != "" {
		candidates = append(candidates,
			filepath.Join(repoRoot, "cockpit", "tools", "fibpoly_bridge.ts"),
			filepath.Join(repoRoot, "tools", "fibpoly_bridge.ts"),
		)
	}
	if wd, err := os.Getwd(); err == nil {
		cur := wd
		for range 6 {
			candidates = append(candidates,
				filepath.Join(cur, "tools", "fibpoly_bridge.ts"),
				filepath.Join(cur, "cockpit", "tools", "fibpoly_bridge.ts"),
			)
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, nil
		}
	}
	return "", errors.New("script cockpit/tools/fibpoly_bridge.ts introuvable")
}

func detectRepoRootFromCWD() string {
	wd, err := os.Getwd()
	if err != nil {
		return ""
	}
	cur := wd
	for range 6 {
		if info, statErr := os.Stat(filepath.Join(cur, "FibPolyglotte")); statErr == nil && info.IsDir() {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return wd
}

// ParseBridgeEchelleJSON decodes the structured JSON emitted by `fibpoly_bridge.ts echelle`.
func ParseBridgeEchelleJSON(raw []byte) (EchelleReport, error) {
	var payload struct {
		Kind          string                `json:"kind"`
		Source        string                `json:"source"`
		GlobalPass    bool                  `json:"global_pass"`
		GlobalVerdict string                `json:"global_verdict"`
		Cells         []EchelleCell         `json:"cells"`
		Summaries     []EchelleScaleSummary `json:"summaries"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return EchelleReport{}, fmt.Errorf("fibpoly: décodage JSON pont echelle: %w", err)
	}
	if payload.Kind != "" && payload.Kind != "echelle" {
		return EchelleReport{}, fmt.Errorf("fibpoly: kind pont inattendu %q (attendu echelle)", payload.Kind)
	}
	return EchelleReport{
		Cells:         payload.Cells,
		Summaries:     payload.Summaries,
		GlobalPass:    payload.GlobalPass,
		GlobalVerdict: payload.GlobalVerdict,
		Source:        "ts_bridge",
	}, nil
}

// ParseBridgeBenchJSON decodes the structured JSON emitted by `fibpoly_bridge.ts bench`.
func ParseBridgeBenchJSON(raw []byte) (BenchReport, error) {
	var payload struct {
		Kind          string          `json:"kind"`
		Source        string          `json:"source"`
		Mode          string          `json:"mode"`
		WallOnly      bool            `json:"wall_only"`
		RequestedRuns int             `json:"requested_runs"`
		EffectiveRuns int             `json:"effective_runs"`
		RoundedEven   bool            `json:"rounded_even"`
		RoundingNote  string          `json:"rounding_note"`
		Targets       []string        `json:"targets"`
		Ref           string          `json:"ref"`
		RefSHA7       string          `json:"ref_sha7"`
		StandardRows  []BenchStdRow   `json:"standard_rows"`
		ABTargets     []BenchABTarget `json:"ab_targets"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return BenchReport{}, fmt.Errorf("fibpoly: décodage JSON pont bench: %w", err)
	}
	if payload.Kind != "" && payload.Kind != "bench" {
		return BenchReport{}, fmt.Errorf("fibpoly: kind pont inattendu %q (attendu bench)", payload.Kind)
	}
	rep := BenchReport{
		Mode:          payload.Mode,
		WallOnly:      payload.WallOnly,
		RequestedRuns: payload.RequestedRuns,
		EffectiveRuns: payload.EffectiveRuns,
		RoundedEven:   payload.RoundedEven,
		RoundingNote:  payload.RoundingNote,
		Targets:       payload.Targets,
		Ref:           payload.Ref,
		RefSHA7:       payload.RefSHA7,
		StandardRows:  payload.StandardRows,
		ABTargets:     payload.ABTargets,
		Source:        "ts_bridge",
	}
	if rep.Mode == "ab" {
		enforceBenchABWallOnly(&rep)
	}
	return rep, nil
}
