package fibpoly

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
)

func TestTSBridgeReadOnlyBenchAndEchelleFallback(t *testing.T) {
	t.Parallel()

	// 1. Verify Node version gate (>= 24.2).
	if IsNodeBridgeSupported("v22.18.0") || IsNodeBridgeSupported("v24.1.9") || IsNodeBridgeSupported("invalid") {
		t.Fatalf("Node < 24.2 must not be supported by TS bridge")
	}
	if !IsNodeBridgeSupported("v24.2.0") || !IsNodeBridgeSupported("v26.14.0") {
		t.Fatalf("Node >= 24.2 must be supported by TS bridge")
	}

	// 2. Verify differentiel is strictly rejected (Q03: ERR_USAGE, never invoked).
	repoRoot := t.TempDir()
	bridgeFile := filepath.Join(repoRoot, "cockpit", "tools", "fibpoly_bridge.ts")
	if err := os.MkdirAll(filepath.Dir(bridgeFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bridgeFile, []byte("// fake bridge for unit test\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	adapter := newAdapterForRoot(repoRoot)
	invoked := false
	adapter.runStreamed = func(ctx context.Context, spec proc.CommandSpec, outH, errH func(io.Reader) error) (proc.ExecResult, error) {
		invoked = true
		return proc.ExecResult{}, nil
	}

	_, diffErr := adapter.RunViaTSBridge(context.Background(), "differentiel", []string{"go", "rust"})
	var ce *CodedError
	if !errors.As(diffErr, &ce) || ce.Code != config.ErrUsage {
		t.Fatalf("RunViaTSBridge(\"differentiel\") must return ERR_USAGE, got %v", diffErr)
	}
	if invoked {
		t.Fatalf("RunViaTSBridge must not spawn node for rejected kind")
	}

	// Also reject --nettoyer via bridge (K10).
	_, cleanErr := adapter.RunViaTSBridge(context.Background(), "bench", []string{"--nettoyer"})
	if !errors.As(cleanErr, &ce) || ce.Code != config.ErrUsage {
		t.Fatalf("RunViaTSBridge(\"bench\", [\"--nettoyer\"]) must return ERR_USAGE (K10), got %v", cleanErr)
	}

	// 3. Structured JSON output from fake node (>= 24.2) for echelle and bench.
	echelleJSON := `{
		"kind": "echelle",
		"source": "ts_bridge",
		"global_pass": true,
		"global_verdict": "PASS (100 % certifié)",
		"cells": [{
			"n": "1000000",
			"scale_label": "1M",
			"target": "go",
			"ok": true,
			"status": "PASS",
			"calc_ms": 11.4,
			"wall_ms": 14.2,
			"badges": {"f2000_ok": true, "mod_1e9p7_ok": true, "mod_998244353_ok": true, "low64_ok": true, "bitlen_ok": true, "exp_ok": true},
			"bitlen": "694241",
			"low64": "0xc506ab88705714bb",
			"sha256": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			"r_f2000": "0",
			"r_mod1": "918091267",
			"r_mod2": "269661717"
		}],
		"summaries": [{
			"n": "1000000",
			"scale_label": "1M",
			"bitlen": "694241",
			"parity_ok": true,
			"parity_detail": "OK (1/1)",
			"sha256": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
		}]
	}`

	adapter.enableTSBridge = true
	adapter.nodeVersionFn = func(ctx context.Context) (string, error) { return "v24.2.0", nil }
	var lastSpec proc.CommandSpec
	adapter.runStreamed = func(ctx context.Context, spec proc.CommandSpec, outH, errH func(io.Reader) error) (proc.ExecResult, error) {
		lastSpec = spec
		if outH != nil {
			_ = outH(strings.NewReader(echelleJSON))
		}
		return proc.ExecResult{ExitCode: 0}, nil
	}

	rawBridge, err := adapter.RunViaTSBridge(context.Background(), "echelle", []string{"go", "1000000"})
	if err != nil {
		t.Fatalf("RunViaTSBridge echelle: %v", err)
	}
	if !json.Valid(rawBridge) {
		t.Fatalf("expected valid JSON from RunViaTSBridge")
	}
	if len(lastSpec.Args) < 4 || lastSpec.Args[1] != "echelle" || !slices.Equal(lastSpec.Args[2:], []string{"go", "1000000"}) {
		t.Fatalf("unexpected bridge invocation args: %v", lastSpec.Args)
	}

	echelleRes, err := adapter.RunEchelle(context.Background(), EchelleRequest{
		Targets:     []string{"go"},
		Scales:      []string{"1M"},
		UseTSBridge: true,
	}, nil)
	if err != nil {
		t.Fatalf("RunEchelle via TS bridge: %v", err)
	}
	if echelleRes.Report.Source != "ts_bridge" || !echelleRes.Report.GlobalPass || len(echelleRes.Report.Cells) != 1 {
		t.Fatalf("unexpected bridge echelle report: %+v", echelleRes.Report)
	}
	if echelleRes.Report.Cells[0].Low64 != "0xc506ab88705714bb" || echelleRes.Report.Cells[0].RF2000 != "0" {
		t.Fatalf("expected raw StreamVerifier values in bridge report, got %+v", echelleRes.Report.Cells[0])
	}

	// 4. Transparent fallback to V1 CLI parser when Node < 24.2.
	echelleFixture := readFixture(t, "echelle_out.txt")
	benchABFixture := readFixture(t, "bench_ab.txt")

	fallbackAdapter := newAdapterForRoot(repoRoot)
	fallbackAdapter.enableTSBridge = true
	fallbackAdapter.nodeVersionFn = func(ctx context.Context) (string, error) { return "v22.18.0", nil }

	_, unavailErr := fallbackAdapter.RunViaTSBridge(context.Background(), "bench", []string{"go"})
	if !errors.Is(unavailErr, ErrBridgeUnavailable) {
		t.Fatalf("expected ErrBridgeUnavailable for Node v22.18.0, got %v", unavailErr)
	}

	var fallbackSpecs []proc.CommandSpec
	fallbackAdapter.runStreamed = func(ctx context.Context, spec proc.CommandSpec, outH, errH func(io.Reader) error) (proc.ExecResult, error) {
		fallbackSpecs = append(fallbackSpecs, spec)
		if spec.Bin == "git" {
			if outH != nil {
				_ = outH(strings.NewReader("a1b2c3d4e5f60718293a4b5c6d7e8f9012345678\n"))
			}
			return proc.ExecResult{ExitCode: 0}, nil
		}
		if len(spec.Args) > 0 && spec.Args[0] == "contracts/echelle.ts" {
			if outH != nil {
				_ = outH(bytes.NewReader(echelleFixture))
			}
			return proc.ExecResult{ExitCode: 1}, errors.New("exit status 1")
		}
		if len(spec.Args) > 0 && spec.Args[0] == "contracts/bench.ts" {
			if outH != nil {
				_ = outH(bytes.NewReader(benchABFixture))
			}
			return proc.ExecResult{ExitCode: 0}, nil
		}
		t.Fatalf("unexpected fallback spec: %+v", spec)
		return proc.ExecResult{}, nil
	}

	// Echelle falls back cleanly to contracts/echelle.ts CLI parser.
	fbEchelle, _ := fallbackAdapter.RunEchelle(context.Background(), EchelleRequest{
		Targets:     []string{"go"},
		Scales:      []string{"1M"},
		UseTSBridge: true,
	}, nil)
	if fbEchelle.Report.Source != "cli" || len(fbEchelle.Report.Cells) != 7 {
		t.Fatalf("expected transparent fallback to CLI echelle parser, got %+v", fbEchelle.Report)
	}

	// Bench falls back cleanly to contracts/bench.ts CLI parser.
	fbBench, err := fallbackAdapter.RunBench(context.Background(), BenchRequest{
		Targets:     []string{"go", "rust"},
		Runs:        11,
		ContreRef:   "HEAD~1",
		UseTSBridge: true,
	}, nil)
	if err != nil {
		t.Fatalf("RunBench fallback: %v", err)
	}
	if fbBench.Report.Source != "cli" || !fbBench.Report.WallOnly || !fbBench.Report.RoundedEven {
		t.Fatalf("expected transparent fallback to CLI bench A/B parser, got %+v", fbBench.Report)
	}
}

func TestTSBridgeFileDoesNotImportDifferentiel(t *testing.T) {
	t.Parallel()

	bridgePath := filepath.Join("..", "..", "..", "tools", "fibpoly_bridge.ts")
	src, err := os.ReadFile(bridgePath)
	if err != nil {
		t.Fatalf("read %s: %v", bridgePath, err)
	}
	text := string(src)
	if strings.Contains(text, "from '../../FibPolyglotte/contracts/differentiel.ts'") ||
		strings.Contains(text, `import("../../FibPolyglotte/contracts/differentiel.ts")`) {
		t.Fatalf("Q03 violation: fibpoly_bridge.ts must NEVER import differentiel.ts")
	}
	if !strings.Contains(text, "../../FibPolyglotte/contracts/bench.ts") ||
		!strings.Contains(text, "../../FibPolyglotte/contracts/echelle.ts") {
		t.Fatalf("expected fibpoly_bridge.ts to import exported functions from bench.ts and echelle.ts")
	}
}
