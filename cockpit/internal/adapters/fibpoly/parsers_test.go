package fibpoly

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return b
}

func TestDifferentielExit3MapsToSuiteFailed(t *testing.T) {
	t.Parallel()

	repoRoot := t.TempDir()
	adapter := newAdapterForRoot(repoRoot)
	adapter.goos = "linux"
	adapter.runStreamed = func(ctx context.Context, spec proc.CommandSpec, outH, errH func(io.Reader) error) (proc.ExecResult, error) {
		msg := "differentiel: le témoin rougit, la recherche n’a pas lieu : assertion failed\n"
		if errH != nil {
			_ = errH(strings.NewReader(msg))
		}
		return proc.ExecResult{
			ExitCode:   3,
			StderrTail: msg,
			Duration:   3 * time.Millisecond,
		}, errors.New("exit status 3")
	}

	res, err := adapter.RunDifferentiel(context.Background(), DifferentielRequest{
		Targets:    []string{"go", "rust"},
		Dimensions: []string{"grammaire"},
	}, nil)
	if err == nil {
		t.Fatalf("expected error on exit 3")
	}
	if res.ExitCode != 3 {
		t.Fatalf("ExitCode = %d, want 3", res.ExitCode)
	}
	if res.ErrorCode != config.ErrSuiteFailed {
		t.Fatalf("exit 3 of differentiel.ts must map to ERR_SUITE_FAILED (not ERR_MISMATCH), got %q", res.ErrorCode)
	}
	var ce *CodedError
	if !errors.As(err, &ce) || ce.Code != config.ErrSuiteFailed {
		t.Fatalf("expected CodedError ERR_SUITE_FAILED, got %v", err)
	}
}

func TestParseDifferentielGroupsFromFixture(t *testing.T) {
	t.Parallel()

	raw := readFixture(t, "differentiel_out.txt")
	rep, err := ParseDifferentielOutput(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("ParseDifferentielOutput: %v", err)
	}
	if !rep.WitnessPassed {
		t.Fatalf("expected WitnessPassed=true")
	}
	if !slices.Equal(rep.Targets, []string{"go", "rust", "ts", "py"}) {
		t.Fatalf("Targets = %v, want [go rust ts py]", rep.Targets)
	}
	if rep.Source != "arbre de travail" {
		t.Fatalf("Source = %q, want arbre de travail", rep.Source)
	}
	if len(rep.Gaps) != 3 {
		t.Fatalf("len(Gaps) = %d, want 3", len(rep.Gaps))
	}

	// Verify strictly symmetric groups (no arbiter) on gap 0 and hex preview on gap 2.
	g0 := rep.Gaps[0]
	if g0.Dimension != "grammaire" || len(g0.Groups) != 2 {
		t.Fatalf("unexpected gap 0: %+v", g0)
	}
	if !slices.Equal(g0.Groups[0].Targets, []string{"go", "rust"}) || !slices.Equal(g0.Groups[1].Targets, []string{"ts", "py"}) {
		t.Fatalf("unexpected symmetric groups: %+v", g0.Groups)
	}
	if g0.Groups[0].ExitCode == nil || *g0.Groups[0].ExitCode != 2 {
		t.Fatalf("expected exit code 2, got %+v", g0.Groups[0])
	}

	g2 := rep.Gaps[2]
	if g2.Dimension != "environnement" || len(g2.Groups) != 2 {
		t.Fatalf("unexpected gap 2: %+v", g2)
	}
	if g2.Groups[0].StdoutKind != "hex" || !strings.HasPrefix(g2.Groups[0].StdoutHead, "46494243") || g2.Groups[0].StdoutBytes != 32 {
		t.Fatalf("expected hex stdout preview for FIBC frame, got %+v", g2.Groups[0])
	}

	if len(rep.Dimensions) != 4 || rep.TotalEntries != 835 || rep.TotalGaps != 3 {
		t.Fatalf("unexpected summaries: dims=%+v total=%d/%d", rep.Dimensions, rep.TotalEntries, rep.TotalGaps)
	}

	// K09: Windows must reject dimension "descripteurs" with ERR_USAGE before launching node.
	winAdapter := newAdapterForRoot(t.TempDir())
	winAdapter.goos = "windows"
	called := false
	winAdapter.runStreamed = func(ctx context.Context, spec proc.CommandSpec, outH, errH func(io.Reader) error) (proc.ExecResult, error) {
		called = true
		return proc.ExecResult{}, nil
	}
	_, winErr := winAdapter.RunDifferentiel(context.Background(), DifferentielRequest{
		Targets:    []string{"go", "rust"},
		Dimensions: []string{"valeurs", "descripteurs"},
	}, nil)
	if called {
		t.Fatalf("subprocess should not be invoked when descripteurs is rejected on Windows (K09)")
	}
	var ce *CodedError
	if !errors.As(winErr, &ce) || ce.Code != config.ErrUsage {
		t.Fatalf("expected ERR_USAGE on Windows for descripteurs, got %v", winErr)
	}

	// Linux allows repeatable --dimension, --jetons K, and validated --revision REF.
	var capturedSpecs []proc.CommandSpec
	linuxAdapter := newAdapterForRoot(t.TempDir())
	linuxAdapter.goos = "linux"
	linuxAdapter.runStreamed = func(ctx context.Context, spec proc.CommandSpec, outH, errH func(io.Reader) error) (proc.ExecResult, error) {
		capturedSpecs = append(capturedSpecs, spec)
		if spec.Bin == "git" {
			if outH != nil {
				_ = outH(strings.NewReader("a1b2c3d4e5f60718293a4b5c6d7e8f9012345678\n"))
			}
			return proc.ExecResult{ExitCode: 0}, nil
		}
		if outH != nil {
			_ = outH(bytes.NewReader(raw))
		}
		return proc.ExecResult{ExitCode: 1}, errors.New("exit status 1")
	}

	tokens := 1
	res, err := linuxAdapter.RunDifferentiel(context.Background(), DifferentielRequest{
		Targets:    []string{"poly:go", "poly:py"},
		Dimensions: []string{"grammaire", "descripteurs"},
		Tokens:     &tokens,
		Revision:   "HEAD~1",
	}, nil)
	if !errors.As(err, &ce) || ce.Code != config.ErrSuiteFailed {
		t.Fatalf("expected ERR_SUITE_FAILED on exit 1 (gaps found), got %v", err)
	}
	if len(capturedSpecs) != 2 {
		t.Fatalf("expected 2 commands (git rev-parse + node differentiel.ts), got %d", len(capturedSpecs))
	}
	wantNodeArgs := []string{"contracts/differentiel.ts", "go", "py", "--dimension", "grammaire", "--dimension", "descripteurs", "--jetons", "1", "--revision", "HEAD~1"}
	if !slices.Equal(capturedSpecs[1].Args, wantNodeArgs) {
		t.Fatalf("node args = %v, want %v", capturedSpecs[1].Args, wantNodeArgs)
	}
	if len(res.Report.Gaps) != 3 {
		t.Fatalf("expected parsed gaps preserved on exit 1, got %d", len(res.Report.Gaps))
	}
}

func TestEchelleConvertsScaleLabelsToDecimalIntegers(t *testing.T) {
	t.Parallel()

	converted, err := ConvertScaleLabels([]string{"1M", "10M", "100M", "1B", "10B"})
	if err != nil {
		t.Fatalf("ConvertScaleLabels: %v", err)
	}
	want := []string{"1000000", "10000000", "100000000", "1000000000", "10000000000"}
	if !slices.Equal(converted, want) {
		t.Fatalf("ConvertScaleLabels = %v, want %v", converted, want)
	}

	if _, badErr := ConvertScaleLabels([]string{"5M"}); badErr == nil {
		t.Fatalf("expected error for non-certified scale 5M")
	}

	raw := readFixture(t, "echelle_out.txt")
	rep, err := ParseEchelleOutput(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("ParseEchelleOutput: %v", err)
	}
	if len(rep.Cells) != 7 {
		t.Fatalf("len(Cells) = %d, want 7", len(rep.Cells))
	}
	if rep.GlobalPass || rep.GlobalVerdict != "FAIL" {
		t.Fatalf("expected GlobalPass=false Verdict=FAIL, got pass=%v verdict=%q", rep.GlobalPass, rep.GlobalVerdict)
	}

	c0 := rep.Cells[0]
	if c0.N != "1000000" || c0.ScaleLabel != "1M" || c0.Target != "go" || !c0.OK || c0.Status != "PASS" {
		t.Fatalf("unexpected cell 0: %+v", c0)
	}
	if c0.CalcMS == nil || *c0.CalcMS != 12.3 || c0.WallMS == nil || *c0.WallMS != 15.8 {
		t.Fatalf("unexpected cell 0 timings: calc=%v wall=%v", c0.CalcMS, c0.WallMS)
	}
	if !c0.Badges.F2000OK || !c0.Badges.Mod1e9p7OK || !c0.Badges.Low64OK || c0.Badges.ExpOK == nil || !*c0.Badges.ExpOK {
		t.Fatalf("unexpected cell 0 badges: %+v", c0.Badges)
	}

	c5 := rep.Cells[5]
	if c5.OK || c5.Status != "FAIL" || len(c5.Errors) != 2 || c5.Badges.Low64OK || c5.Badges.Mod1e9p7OK || !c5.Badges.Mod998OK {
		t.Fatalf("unexpected cell 5 failure/badges: %+v", c5)
	}

	c6 := rep.Cells[6]
	if c6.CalcMS != nil || c6.WallMS == nil || *c6.WallMS != 2410.5 {
		t.Fatalf("expected nil CalcMS for em-dash cell 6, got calc=%v wall=%v", c6.CalcMS, c6.WallMS)
	}

	if len(rep.Summaries) != 3 || !rep.Summaries[0].ParityOK || rep.Summaries[1].ParityOK || rep.Summaries[1].SHA256 != "" {
		t.Fatalf("unexpected summaries: %+v", rep.Summaries)
	}

	// Verify RunEchelle passes decimal integers to `node contracts/echelle.ts`.
	var gotSpec proc.CommandSpec
	adapter := newAdapterForRoot(t.TempDir())
	adapter.runStreamed = func(ctx context.Context, spec proc.CommandSpec, outH, errH func(io.Reader) error) (proc.ExecResult, error) {
		gotSpec = spec
		if outH != nil {
			_ = outH(bytes.NewReader(raw))
		}
		return proc.ExecResult{ExitCode: 1}, errors.New("exit status 1")
	}

	res, runErr := adapter.RunEchelle(context.Background(), EchelleRequest{
		Targets: []string{"go", "rust"},
		Scales:  []string{"1M", "10M", "100M"},
	}, nil)
	if runErr == nil || res.ErrorCode != config.ErrSuiteFailed {
		t.Fatalf("expected ERR_SUITE_FAILED for FAIL fixture, got err=%v code=%q", runErr, res.ErrorCode)
	}
	wantArgs := []string{"contracts/echelle.ts", "go", "rust", "1000000", "10000000", "100000000"}
	if !slices.Equal(gotSpec.Args, wantArgs) {
		t.Fatalf("echelle args = %v, want %v", gotSpec.Args, wantArgs)
	}
}

func TestBenchABPairedEvenRoundingAndWallOnly(t *testing.T) {
	t.Parallel()

	// 1. Parse standard bench fixture.
	stdRaw := readFixture(t, "bench_std.txt")
	stdRep, err := ParseBenchStandardOutput(bytes.NewReader(stdRaw))
	if err != nil {
		t.Fatalf("ParseBenchStandardOutput: %v", err)
	}
	if stdRep.Mode != "standard" || stdRep.WallOnly || stdRep.EffectiveRuns != 11 || len(stdRep.StandardRows) != 10 {
		t.Fatalf("unexpected standard bench report: %+v", stdRep)
	}
	if stdRep.StandardRows[2].Scenario != "terme (1000000, fast)" || len(stdRep.StandardRows[2].Entries) != 2 {
		t.Fatalf("unexpected row 2: %+v", stdRep.StandardRows[2])
	}
	if stdRep.StandardRows[2].Entries[0].WallMS != 13.4 || stdRep.StandardRows[2].Entries[0].ComputeMS == nil || *stdRep.StandardRows[2].Entries[0].ComputeMS != 11.8 {
		t.Fatalf("unexpected row 2 entry 0: %+v", stdRep.StandardRows[2].Entries[0])
	}

	// 2. Parse A/B fixture directly and verify wall-only (ComputeMS == nil).
	abRaw := readFixture(t, "bench_ab.txt")
	abRep, err := ParseBenchABOutput(bytes.NewReader(abRaw))
	if err != nil {
		t.Fatalf("ParseBenchABOutput: %v", err)
	}
	if abRep.Mode != "ab" || !abRep.WallOnly || abRep.EffectiveRuns != 12 || abRep.Ref != "HEAD~1" || abRep.RefSHA7 != "a1b2c3d" {
		t.Fatalf("unexpected A/B header: %+v", abRep)
	}
	if len(abRep.ABTargets) != 2 || len(abRep.ABTargets[0].Rows) != 10 || len(abRep.ABTargets[1].Rows) != 10 {
		t.Fatalf("unexpected A/B target row counts: %+v", abRep.ABTargets)
	}
	for _, tgt := range abRep.ABTargets {
		for _, row := range tgt.Rows {
			if row.ComputeMS != nil {
				t.Fatalf("Q18 violation: bench --contre must be wall-only (ComputeMS==nil), got %v for %s/%s", *row.ComputeMS, tgt.Target, row.Scenario)
			}
		}
	}

	// 3. Reject invalid git refs (--evil, a..b) with ERR_USAGE before calling git/node.
	adapter := newAdapterForRoot(t.TempDir())
	for _, badRef := range []string{"--evil", "a..b", "main@{0}", "branch.lock"} {
		_, badErr := adapter.RunBench(context.Background(), BenchRequest{
			Targets:   []string{"go"},
			Runs:      10,
			ContreRef: badRef,
		}, nil)
		var ce *CodedError
		if !errors.As(badErr, &ce) || ce.Code != config.ErrUsage {
			t.Fatalf("ref %q should fail with ERR_USAGE, got %v", badRef, badErr)
		}
	}

	// 4. Odd --runs (11) under --contre rounds to even >= 2 (12), verifies git commit, and returns wall-only report.
	var captured []proc.CommandSpec
	adapter.runStreamed = func(ctx context.Context, spec proc.CommandSpec, outH, errH func(io.Reader) error) (proc.ExecResult, error) {
		captured = append(captured, spec)
		if spec.Bin == "git" {
			if outH != nil {
				_ = outH(strings.NewReader("a1b2c3d4e5f60718293a4b5c6d7e8f9012345678\n"))
			}
			return proc.ExecResult{ExitCode: 0}, nil
		}
		if outH != nil {
			_ = outH(bytes.NewReader(abRaw))
		}
		return proc.ExecResult{ExitCode: 0, Duration: 10 * time.Millisecond}, nil
	}

	res, err := adapter.RunBench(context.Background(), BenchRequest{
		Targets:   []string{"go", "rust"},
		Runs:      11,
		ContreRef: "HEAD~1",
	}, nil)
	if err != nil {
		t.Fatalf("RunBench A/B: %v", err)
	}
	if len(captured) != 2 {
		t.Fatalf("expected git + node calls, got %d", len(captured))
	}
	wantGit := []string{"rev-parse", "--verify", "--end-of-options", "HEAD~1^{commit}"}
	if !slices.Equal(captured[0].Args, wantGit) {
		t.Fatalf("git args = %v, want %v", captured[0].Args, wantGit)
	}
	wantNode := []string{"contracts/bench.ts", "go", "rust", "--runs", "12", "--contre", "HEAD~1"}
	if !slices.Equal(captured[1].Args, wantNode) {
		t.Fatalf("node bench args = %v, want %v", captured[1].Args, wantNode)
	}
	if !res.Report.RoundedEven || res.Report.RequestedRuns != 11 || res.Report.EffectiveRuns != 12 || !res.Report.WallOnly {
		t.Fatalf("expected even rounding 11->12 and wall-only, got %+v", res.Report)
	}
}

func TestCleanRevisionsInvokesBenchNettoyerOnly(t *testing.T) {
	t.Parallel()

	repoRoot := t.TempDir()
	polyDir := filepath.Join(repoRoot, "FibPolyglotte")
	revsDir := filepath.Join(polyDir, ".build", "revisions", "deadbeef")
	if err := os.MkdirAll(revsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	var gotSpec proc.CommandSpec
	adapter := newAdapterForRoot(repoRoot)
	adapter.runStreamed = func(ctx context.Context, spec proc.CommandSpec, outH, errH func(io.Reader) error) (proc.ExecResult, error) {
		gotSpec = spec
		if outH != nil {
			_ = outH(strings.NewReader("2 entrées supprimées de FibPolyglotte/.build/revisions\n"))
		}
		return proc.ExecResult{ExitCode: 0, Duration: 2 * time.Millisecond}, nil
	}

	res, err := adapter.CleanRevisions(context.Background())
	if err != nil {
		t.Fatalf("CleanRevisions: %v", err)
	}
	if gotSpec.Bin != "node" {
		t.Fatalf("bin = %q, want node", gotSpec.Bin)
	}
	wantArgs := []string{"contracts/bench.ts", "--nettoyer"}
	if !slices.Equal(gotSpec.Args, wantArgs) {
		t.Fatalf("K10 violation: CleanRevisions must pass ONLY %v, got %v", wantArgs, gotSpec.Args)
	}
	if gotSpec.Dir != polyDir {
		t.Fatalf("cwd = %q, want %q", gotSpec.Dir, polyDir)
	}
	if res.RemovedEntries != 2 {
		t.Fatalf("RemovedEntries = %d, want 2", res.RemovedEntries)
	}
	// Verify CleanRevisions did NOT delete .build/revisions directly in Go (K10 / SEC-FS-02).
	if _, statErr := os.Stat(revsDir); statErr != nil {
		t.Fatalf("K10 violation: Go code must never directly delete .build/revisions (fake node did not delete it): %v", statErr)
	}
}
