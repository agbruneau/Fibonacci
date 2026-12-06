// Package internal_test enforces Clean Architecture import layering and
// repository-wide deterministic invariants for FibAccel.
package internal_test

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

const modulePath = "github.com/agbruneau/Fibonacci/FibAccel/"

// allowedImports defines the exact 9-package, 9-edge module DAG (PLAN.md 1.4).
// Both forward allowlist and reverse bijection checks are enforced strictly.
var allowedImports = map[string][]string{
	"cmd/fibaccel": {"internal/cli"},
	"contracts":    nil,
	"internal":     nil,
	"internal/bench": {
		"internal/colab",
		"internal/protocol",
	},
	"internal/cli": {
		"internal/bench",
		"internal/colab",
		"internal/fibc",
		"internal/oracle",
		"internal/protocol",
	},
	"internal/colab":    nil,
	"internal/fibc":     nil,
	"internal/oracle":   nil,
	"internal/protocol": {"internal/oracle"},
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
