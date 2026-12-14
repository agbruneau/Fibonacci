// Package internal_test enforces Clean Architecture import layering and
// repository-wide deterministic invariants for FibCPUGPU.
package internal_test

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

const modulePath = "github.com/agbruneau/Fibonacci/FibCPUGPU/"

// allowedImports defines the progressive exact module DAG (PLAN.md T01 -> T13 -> T16).
// Both forward allowlist and reverse bijection checks are enforced strictly.
var allowedImports = map[string][]string{
	"cmd/fibcpugpu":     {"internal/cli"},
	"contracts":         nil,
	"internal":          nil,
	"internal/bench":    {"internal/dag", "internal/protocol"},
	"internal/cli":      {"internal/bench", "internal/colab", "internal/dag", "internal/fibc", "internal/oracle", "internal/protocol", "internal/sysinfo"},
	"internal/colab":    nil,
	"internal/dag":      nil,
	"internal/fibc":     nil,
	"internal/oracle":   nil,
	"internal/protocol": {"internal/dag", "internal/oracle"},
	"internal/sysinfo":  nil,
}

func TestArchitectureLayering(t *testing.T) {
	t.Parallel()
	graph := moduleImports(t)

	for pkg, imports := range graph {
		allowed, classified := allowedImports[pkg]
		if !classified {
			t.Errorf("package %s is not in allowedImports (internal/arch_test.go): "+
				"add it with the internal imports it may make", pkg)
			continue
		}
		for _, imp := range imports {
			if !slices.Contains(allowed, imp) {
				t.Errorf("architecture violation: %s imports %s, which is not permitted by allowedImports", pkg, imp)
			}
		}
		for _, imp := range allowed {
			if !slices.Contains(imports, imp) {
				t.Errorf("allowedImports lists %s -> %s, which no longer exists: remove it", pkg, imp)
			}
		}
	}
	for pkg := range allowedImports {
		if _, ok := graph[pkg]; !ok {
			t.Errorf("allowedImports lists package %s, which no longer exists: remove it", pkg)
		}
	}
	if err := checkNoCycles(graph); err != nil {
		t.Error(err)
	}
	edgeCount := 0
	pureLeaves := 0
	for pkg, imps := range allowedImports {
		edgeCount += len(imps)
		if strings.HasPrefix(pkg, "internal/") && len(imps) == 0 {
			pureLeaves++
		}
	}
	if len(allowedImports) != 11 || edgeCount != 12 || pureLeaves != 5 {
		t.Errorf("J5 module graph invariant violated: packages=%d edges=%d pureLeaves=%d (want 11/12/5)",
			len(allowedImports), edgeCount, pureLeaves)
	}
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
			return errCycleDetected(pkg)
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

func errCycleDetected(pkg string) error {
	return cycleError(pkg)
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
