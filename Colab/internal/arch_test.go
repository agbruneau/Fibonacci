// Package internal_test enforces Clean Architecture import layering and
// repository-wide deterministic invariants for FibColab.
package internal_test

import (
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

const modulePath = "github.com/agbruneau/Fib/Colab/"

// allowedImports defines the exact 9-package / 10-edge / 5-zero-internal-leaf DAG.
// Both forward allowlist and reverse bijection checks are enforced strictly.
var allowedImports = map[string][]string{
	"cmd/fibcolab":          {"internal/cli"},
	"internal":              nil,
	"internal/cli":          {"internal/budget", "internal/orchestrator", "internal/remoteprobe", "internal/report"},
	"internal/orchestrator": {"internal/budget", "internal/bundle", "internal/colabcli", "internal/remoteprobe", "internal/report"},
	"internal/colabcli":     nil,
	"internal/bundle":       nil,
	"internal/budget":       nil,
	"internal/remoteprobe":  nil,
	"internal/report":       nil,
}

func TestArchitectureLayering(t *testing.T) {
	t.Parallel()
	graph := moduleImports(t)

	for _, violation := range validateLayering(graph, allowedImports) {
		t.Error(violation)
	}

	edgeCount := 0
	zeroInternalLeaves := 0
	for pkg, imps := range allowedImports {
		edgeCount += len(imps)
		if strings.HasPrefix(pkg, "internal/") && len(imps) == 0 {
			zeroInternalLeaves++
		}
	}
	if len(allowedImports) != 9 || edgeCount != 10 || zeroInternalLeaves != 5 {
		t.Errorf("FibColab module graph invariant violated: packages=%d edges=%d leaves=%d (want 9/10/5)",
			len(allowedImports), edgeCount, zeroInternalLeaves)
	}
}

func TestArchitectureLayeringRejectsViolations(t *testing.T) {
	t.Parallel()

	baseAllowed := map[string][]string{
		"cmd/fibcolab":          {"internal/cli"},
		"internal/cli":          {"internal/orchestrator", "internal/budget"},
		"internal/orchestrator": {"internal/colabcli", "internal/budget"},
		"internal/colabcli":     nil,
		"internal/budget":       nil,
	}

	t.Run("ValidGraphPasses", func(t *testing.T) {
		t.Parallel()
		if errs := validateLayering(baseAllowed, baseAllowed); len(errs) != 0 {
			t.Errorf("expected valid graph to pass, got %v", errs)
		}
	})

	t.Run("UndeclaredEdgeRejected", func(t *testing.T) {
		t.Parallel()
		graph := map[string][]string{
			"cmd/fibcolab":          {"internal/cli"},
			"internal/cli":          {"internal/orchestrator", "internal/budget", "internal/colabcli"},
			"internal/orchestrator": {"internal/colabcli", "internal/budget"},
			"internal/colabcli":     nil,
			"internal/budget":       nil,
		}
		if errs := validateLayering(graph, baseAllowed); len(errs) == 0 {
			t.Error("expected undeclared edge cli -> colabcli to be rejected")
		}
	})

	t.Run("DeadDeclaredEdgeRejected", func(t *testing.T) {
		t.Parallel()
		graph := map[string][]string{
			"cmd/fibcolab":          {"internal/cli"},
			"internal/cli":          {"internal/orchestrator"},
			"internal/orchestrator": {"internal/colabcli", "internal/budget"},
			"internal/colabcli":     nil,
			"internal/budget":       nil,
		}
		if errs := validateLayering(graph, baseAllowed); len(errs) == 0 {
			t.Error("expected dead declared edge cli -> budget to be rejected")
		}
	})

	t.Run("UnclassifiedPackageRejected", func(t *testing.T) {
		t.Parallel()
		graph := map[string][]string{
			"cmd/fibcolab":          {"internal/cli"},
			"internal/cli":          {"internal/orchestrator", "internal/budget"},
			"internal/orchestrator": {"internal/colabcli", "internal/budget"},
			"internal/colabcli":     nil,
			"internal/budget":       nil,
			"internal/rogue":        nil,
		}
		if errs := validateLayering(graph, baseAllowed); len(errs) == 0 {
			t.Error("expected unclassified package internal/rogue to be rejected")
		}
	})

	t.Run("MissingDeclaredPackageRejected", func(t *testing.T) {
		t.Parallel()
		graph := map[string][]string{
			"cmd/fibcolab":          {"internal/cli"},
			"internal/cli":          {"internal/orchestrator"},
			"internal/orchestrator": {"internal/colabcli"},
			"internal/colabcli":     nil,
		}
		if errs := validateLayering(graph, baseAllowed); len(errs) == 0 {
			t.Error("expected missing declared package internal/budget to be rejected")
		}
	})

	t.Run("CycleRejected", func(t *testing.T) {
		t.Parallel()
		cyclic := map[string][]string{
			"internal/a": {"internal/b"},
			"internal/b": {"internal/a"},
		}
		if errs := validateLayering(cyclic, cyclic); len(errs) == 0 {
			t.Error("expected cycle A -> B -> A to be rejected")
		}
	})
}

func validateLayering(graph, allowed map[string][]string) []string {
	var violations []string
	for pkg, imports := range graph {
		permitted, classified := allowed[pkg]
		if !classified {
			violations = append(violations, fmt.Sprintf(
				"package %s is not in allowedImports (internal/arch_test.go)", pkg))
			continue
		}
		for _, imp := range imports {
			if !slices.Contains(permitted, imp) {
				violations = append(violations, fmt.Sprintf(
					"architecture violation: %s imports %s, which is not permitted", pkg, imp))
			}
		}
		for _, imp := range permitted {
			if !slices.Contains(imports, imp) {
				violations = append(violations, fmt.Sprintf(
					"allowedImports lists %s -> %s, which no longer exists", pkg, imp))
			}
		}
	}
	for pkg := range allowed {
		if _, ok := graph[pkg]; !ok {
			violations = append(violations, fmt.Sprintf(
				"allowedImports lists package %s, which no longer exists", pkg))
		}
	}
	if err := checkNoCycles(graph); err != nil {
		violations = append(violations, err.Error())
	}
	return violations
}

func checkNoCycles(graph map[string][]string) error {
	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)
	state := make(map[string]int, len(graph))
	var visit func(pkg string) error
	visit = func(pkg string) error {
		switch state[pkg] {
		case visiting:
			return cycleError(pkg)
		case visited:
			return nil
		}
		state[pkg] = visiting
		for _, dep := range graph[pkg] {
			if err := visit(dep); err != nil {
				return err
			}
		}
		state[pkg] = visited
		return nil
	}
	for pkg := range graph {
		if state[pkg] == unvisited {
			if err := visit(pkg); err != nil {
				return err
			}
		}
	}
	return nil
}

type cycleError string

func (e cycleError) Error() string {
	return "architecture cycle detected involving package " + string(e)
}

func moduleImports(t *testing.T) map[string][]string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "go", "list", "-f",
		"{{.ImportPath}}{{range .Imports}} {{.}}{{end}}", modulePath+"...")
	cmd.Env = envWithLocalToolchain()
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list %s... failed: %v", modulePath, err)
	}
	graph := map[string][]string{}
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		pkg := strings.TrimPrefix(fields[0], modulePath)
		graph[pkg] = []string{}
		for _, imp := range fields[1:] {
			if rel, ok := strings.CutPrefix(imp, modulePath); ok {
				graph[pkg] = append(graph[pkg], rel)
			}
		}
	}
	return graph
}
