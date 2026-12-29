package internal_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// Note: module invariant tests depend on the monorepo root ../../scripts/verify_invariants.go;
// run go test with -count=1 locally so the test cache does not hide external file edits.

func runVerifyInvariants(t *testing.T, args ...string) {
	t.Helper()
	cmdArgs := make([]string, 0, 2+len(args))
	cmdArgs = append(cmdArgs, "run", "../../scripts/verify_invariants.go")
	cmdArgs = append(cmdArgs, args...)
	cmd := exec.CommandContext(t.Context(), "go", cmdArgs...)
	cmd.Env = envWithLocalToolchain()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go %s failed: %v\n%s", strings.Join(cmdArgs, " "), err, string(out))
	}
}

func envWithLocalToolchain() []string {
	base := os.Environ()
	env := make([]string, 0, len(base)+1)
	for _, entry := range base {
		if key, _, ok := strings.Cut(entry, "="); ok && strings.EqualFold(key, "GOTOOLCHAIN") {
			continue
		}
		env = append(env, entry)
	}
	return append(env, "GOTOOLCHAIN=local")
}

// TestRepoInvariants enforces repository-wide hygiene, safety, and isolation
// invariants across GPU/ via the unified root checker.
func TestRepoInvariants(t *testing.T) {
	t.Parallel()

	checks := []string{
		"EncodingAndLF",
		"PowerShell51Rules",
		"ZeroThirdPartyDeps",
		"NoUnsafeImports",
		"NoGoRunInContracts",
		"NoUnjustifiedNolint",
		"NoShellInjection",
		"NoNeighborInternalImports",
		"GoldenVectorsAligned",
		"NoBase10Residuals",
		"CoverageGateAndHygieneRules",
		"SkillsHygiene",
	}
	for _, check := range checks {
		t.Run(check, func(t *testing.T) {
			t.Parallel()
			runVerifyInvariants(t, "--module", "gpu", "--check", check)
		})
	}
	t.Run("ZeroCULocalPaths", TestZeroCULocalPaths)
	t.Run("MarkdownLinksValid", TestMarkdownLinksValid)
}

// TestInvariantCheckersRejectViolations proves every invariant guard can fail
// on crafted violations (negative witness tests).
func TestInvariantCheckersRejectViolations(t *testing.T) {
	t.Parallel()
	runVerifyInvariants(t, "--module", "gpu", "--self-test")
}

// TestZeroCULocalPaths enforces zero-CU and no-Colab/TPU invariants across GPU/.
func TestZeroCULocalPaths(t *testing.T) {
	t.Parallel()
	runVerifyInvariants(t, "--module", "gpu", "--check", "ZeroCULocalPaths")
}

// TestMarkdownLinksValid verifies relative Markdown links and #L line-range anchors in GPU/.
func TestMarkdownLinksValid(t *testing.T) {
	t.Parallel()
	runVerifyInvariants(t, "--module", "gpu", "--check", "MarkdownLinksValid")
}
