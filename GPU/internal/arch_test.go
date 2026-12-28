// Package internal_test enforces Clean Architecture import layering and
// repository-wide deterministic invariants for FibTitan.
package internal_test

import (
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

const modulePath = "github.com/agbruneau/Fib/GPU/"

// allowedImports defines the exact 11-package / 13-edge / 4-pure-leaf module DAG (ADR-0001 v2.2 + J7 titancert-wasm).
// Both forward allowlist and reverse bijection checks are enforced strictly.
var allowedImports = map[string][]string{
	"cmd/fibtitan":       {"internal/cli"},
	"cmd/titancert-wasm": {"internal/fibc", "internal/oracle"},
	"contracts":          nil,
	"internal":           nil,
	"internal/cli":       {"internal/dag", "internal/fastpath", "internal/fibc", "internal/oracle", "internal/protocol", "internal/sysinfo"},
	"internal/dag":       nil,
	"internal/fastpath":  {"internal/fibc", "internal/oracle"},
	"internal/fibc":      nil,
	"internal/oracle":    nil,
	"internal/protocol":  {"internal/fibc", "internal/oracle"},
	"internal/sysinfo":   nil,
}

func TestArchitectureLayering(t *testing.T) {
	t.Parallel()
	graph := moduleImports(t)

	for _, violation := range validateLayering(graph, allowedImports) {
		t.Error(violation)
	}

	edgeCount := 0
	pureLeaves := 0
	for pkg, imps := range allowedImports {
		edgeCount += len(imps)
		if strings.HasPrefix(pkg, "internal/") && len(imps) == 0 {
			pureLeaves++
		}
	}
	if len(allowedImports) != 11 || edgeCount != 13 || pureLeaves != 4 {
		t.Errorf("FibTitan module graph invariant violated: packages=%d edges=%d pureLeaves=%d (want 11/13/4)",
			len(allowedImports), edgeCount, pureLeaves)
	}
}

func TestArchitectureLayeringRejectsViolations(t *testing.T) {
	t.Parallel()

	baseAllowed := map[string][]string{
		"cmd/fibtitan":      {"internal/cli"},
		"internal/cli":      {"internal/dag", "internal/fastpath", "internal/fibc"},
		"internal/dag":      nil,
		"internal/fastpath": {"internal/fibc"},
		"internal/fibc":     nil,
	}

	t.Run("ValidGraphPasses", func(t *testing.T) {
		t.Parallel()
		graph := map[string][]string{
			"cmd/fibtitan":      {"internal/cli"},
			"internal/cli":      {"internal/dag", "internal/fastpath", "internal/fibc"},
			"internal/dag":      nil,
			"internal/fastpath": {"internal/fibc"},
			"internal/fibc":     nil,
		}
		if errs := validateLayering(graph, baseAllowed); len(errs) != 0 {
			t.Errorf("expected valid graph to pass, got %v", errs)
		}
	})

	t.Run("UndeclaredEdgeRejected", func(t *testing.T) {
		t.Parallel()
		graph := map[string][]string{
			"cmd/fibtitan":      {"internal/cli"},
			"internal/cli":      {"internal/dag", "internal/fastpath", "internal/fibc"},
			"internal/dag":      nil,
			"internal/fastpath": {"internal/fibc", "internal/dag"},
			"internal/fibc":     nil,
		}
		if errs := validateLayering(graph, baseAllowed); len(errs) == 0 {
			t.Error("expected undeclared edge fastpath -> dag to be rejected")
		}
	})

	t.Run("DeadDeclaredEdgeRejected", func(t *testing.T) {
		t.Parallel()
		graph := map[string][]string{
			"cmd/fibtitan":      {"internal/cli"},
			"internal/cli":      {"internal/dag", "internal/fastpath"},
			"internal/dag":      nil,
			"internal/fastpath": {"internal/fibc"},
			"internal/fibc":     nil,
		}
		if errs := validateLayering(graph, baseAllowed); len(errs) == 0 {
			t.Error("expected dead declared edge cli -> fibc to be rejected")
		}
	})

	t.Run("UnclassifiedPackageRejected", func(t *testing.T) {
		t.Parallel()
		graph := map[string][]string{
			"cmd/fibtitan":      {"internal/cli"},
			"internal/cli":      {"internal/dag", "internal/fastpath", "internal/fibc"},
			"internal/dag":      nil,
			"internal/fastpath": {"internal/fibc"},
			"internal/fibc":     nil,
			"internal/rogue":    nil,
		}
		if errs := validateLayering(graph, baseAllowed); len(errs) == 0 {
			t.Error("expected unclassified package internal/rogue to be rejected")
		}
	})

	t.Run("MissingDeclaredPackageRejected", func(t *testing.T) {
		t.Parallel()
		graph := map[string][]string{
			"cmd/fibtitan":      {"internal/cli"},
			"internal/cli":      {"internal/fastpath", "internal/fibc"},
			"internal/fastpath": {"internal/fibc"},
			"internal/fibc":     nil,
		}
		if errs := validateLayering(graph, baseAllowed); len(errs) == 0 {
			t.Error("expected missing declared package internal/dag to be rejected")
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
				"package %s is not in allowedImports (internal/arch_test.go): add it with the internal imports it may make", pkg))
			continue
		}
		for _, imp := range imports {
			if !slices.Contains(permitted, imp) {
				violations = append(violations, fmt.Sprintf(
					"architecture violation: %s imports %s, which is not permitted by allowedImports", pkg, imp))
			}
		}
		for _, imp := range permitted {
			if !slices.Contains(imports, imp) {
				violations = append(violations, fmt.Sprintf(
					"allowedImports lists %s -> %s, which no longer exists: remove it", pkg, imp))
			}
		}
	}
	for pkg := range allowed {
		if _, ok := graph[pkg]; !ok {
			violations = append(violations, fmt.Sprintf(
				"allowedImports lists package %s, which no longer exists: remove it", pkg))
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
	out, err := exec.CommandContext(t.Context(), "go", "list", "-f",
		"{{.ImportPath}}{{range .Imports}} {{.}}{{end}}", modulePath+"...").Output()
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
