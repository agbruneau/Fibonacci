package internal_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const modulePrefix = "github.com/agbruneau/Fib/CPU/"

var allowedImports = map[string][]string{
	"cmd/fibcalc":         {"internal/cli"},
	"cmd/generate-golden": nil,
	"internal":            nil,
	"internal/arith":      nil,
	"internal/cert":       {"internal/fibc"},
	"internal/cli":        {"internal/arith", "internal/cert", "internal/fib", "internal/fibc"},
	"internal/fib":        {"internal/arith"},
	"internal/fibc":       nil,
	"test/e2e":            nil,
}

func TestArchitectureLayering(t *testing.T) {
	graph := moduleImports(t)
	if violations := checkArchitectureGraph(graph, allowedImports); len(violations) > 0 {
		t.Fatalf("architecture layering violations:\n%s", strings.Join(violations, "\n"))
	}
}

func TestCheckArchitectureGraphRejectsViolations(t *testing.T) {
	cloneAllowed := func() map[string][]string {
		out := make(map[string][]string, len(allowedImports))
		for k, v := range allowedImports {
			if v == nil {
				out[k] = nil
				continue
			}
			cp := make([]string, len(v))
			copy(cp, v)
			out[k] = cp
		}
		return out
	}

	nominal := cloneAllowed()
	if got := checkArchitectureGraph(nominal, allowedImports); len(got) != 0 {
		t.Fatalf("nominal graph produced unexpected violations: %v", got)
	}

	unclassified := cloneAllowed()
	unclassified["internal/rogue"] = nil
	if got := checkArchitectureGraph(unclassified, allowedImports); !containsSubstr(got, "not in allowedImports") {
		t.Fatalf("expected unclassified package rejection, got %v", got)
	}

	forbiddenEdge := cloneAllowed()
	forbiddenEdge["internal/arith"] = []string{"internal/fib"}
	if got := checkArchitectureGraph(forbiddenEdge, allowedImports); !containsSubstr(got, "architecture violation") {
		t.Fatalf("expected forbidden edge rejection, got %v", got)
	}

	deadEdge := cloneAllowed()
	deadEdge["internal/fib"] = nil
	if got := checkArchitectureGraph(deadEdge, allowedImports); !containsSubstr(got, "no longer exists") {
		t.Fatalf("expected dead edge rejection, got %v", got)
	}

	missingPkg := cloneAllowed()
	delete(missingPkg, "internal/cert")
	if got := checkArchitectureGraph(missingPkg, allowedImports); !containsSubstr(got, "package \"internal/cert\" in allowedImports no longer exists") {
		t.Fatalf("expected missing package rejection, got %v", got)
	}
}

func containsSubstr(items []string, needle string) bool {
	for _, item := range items {
		if strings.Contains(item, needle) {
			return true
		}
	}
	return false
}

func moduleImports(t *testing.T) map[string][]string {
	t.Helper()
	root := findRepoRoot(t)
	cmd := exec.CommandContext(t.Context(), "go", "list", "-f", "{{.ImportPath}}{{range .Imports}} {{.}}{{end}}", "github.com/agbruneau/Fib/CPU/...")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list failed: %v\n%s", err, out)
	}

	graph := make(map[string][]string)
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		pkg := strings.TrimPrefix(fields[0], modulePrefix)
		var internalDeps []string
		for _, imp := range fields[1:] {
			if strings.HasPrefix(imp, modulePrefix) {
				internalDeps = append(internalDeps, strings.TrimPrefix(imp, modulePrefix))
			}
		}
		slices.Sort(internalDeps)
		graph[pkg] = internalDeps
	}
	return graph
}

func checkArchitectureGraph(graph, allowed map[string][]string) []string {
	var violations []string

	graphPkgs := sortedKeys(graph)
	for _, pkg := range graphPkgs {
		allowedDeps, ok := allowed[pkg]
		if !ok {
			violations = append(violations, fmt.Sprintf("package %q is not in allowedImports; classify it explicitly", pkg))
			continue
		}
		allowedSet := make(map[string]struct{}, len(allowedDeps))
		for _, dep := range allowedDeps {
			allowedSet[dep] = struct{}{}
		}
		for _, dep := range graph[pkg] {
			if _, permitted := allowedSet[dep]; !permitted {
				violations = append(violations, fmt.Sprintf("architecture violation: %q must not import %q", pkg, dep))
			}
		}
	}

	allowedPkgs := sortedKeys(allowed)
	for _, pkg := range allowedPkgs {
		actualDeps, ok := graph[pkg]
		if !ok {
			violations = append(violations, fmt.Sprintf("package %q in allowedImports no longer exists", pkg))
			continue
		}
		actualSet := make(map[string]struct{}, len(actualDeps))
		for _, dep := range actualDeps {
			actualSet[dep] = struct{}{}
		}
		for _, expectedDep := range allowed[pkg] {
			if _, present := actualSet[expectedDep]; !present {
				violations = append(violations, fmt.Sprintf("edge %q -> %q in allowedImports no longer exists", pkg, expectedDep))
			}
		}
	}

	return violations
}

func sortedKeys(m map[string][]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func findRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, statErr := os.Stat(filepath.Join(dir, "go.mod")); statErr == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("could not locate go.mod from %s", dir)
		}
		dir = parent
	}
}
