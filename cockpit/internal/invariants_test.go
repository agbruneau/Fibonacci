package internal_test

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func cockpitRoot(t *testing.T) string {
	t.Helper()
	abs, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("resolve cockpit root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(abs, "go.mod")); err != nil {
		t.Fatalf("expected go.mod in %q: %v", abs, err)
	}
	return abs
}

func walkGoFiles(t *testing.T, root string, includeTests bool) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name == "node_modules" || name == "dist" || name == "build" || name == ".cockpit-data" || name == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		if !includeTests && strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		files = append(files, path)
		return nil
	})
	if err != nil {
		t.Fatalf("walk %q: %v", root, err)
	}
	return files
}

// TestCockpitInvariants aggregates all 5 static security, isolation, and portability invariants (Q22, AC-01).
func TestCockpitInvariants(t *testing.T) {
	t.Run("NoShellInjection", TestNoShellInjection)
	t.Run("PowerShell51ASCII", TestCockpitPS1IsPS51ASCII)
	t.Run("ZeroCULocalPaths", TestZeroCULocalPaths)
	t.Run("NoHybridFlagOutsideColab", TestNoHybridFlagOutsideColab)
	t.Run("NoNeighborInternalImports", TestNoNeighborInternalImports)
	t.Run("NoDirectRevisionsDelete", TestNoDirectRevisionsDeletion)
}

// TestNoShellInjection enforces SEC-EXEC-01: no cmd /c, powershell -Command, bash -lc, or sh -c
// with dynamic/user input anywhere in non-test Go files of cockpit/.
func TestNoShellInjection(t *testing.T) {
	root := cockpitRoot(t)
	files := walkGoFiles(t, root, false)
	fset := token.NewFileSet()

	for _, path := range files {
		rel, _ := filepath.Rel(root, path)
		relSlash := filepath.ToSlash(rel)

		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", relSlash, err)
		}

		// Track enclosing function name to allow only the single audited constant-script
		// WSL PGID wrapper in internal/proc/proc.go (BuildWSLWrappedArgs, Q06).
		var stack []string
		ast.Inspect(file, func(n ast.Node) bool {
			if n == nil {
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
				return false
			}
			if fd, ok := n.(*ast.FuncDecl); ok {
				stack = append(stack, fd.Name.Name)
			} else {
				stack = append(stack, "")
			}

			switch node := n.(type) {
			case *ast.BasicLit:
				if node.Kind == token.STRING {
					val, uErr := strconv.Unquote(node.Value)
					if uErr == nil {
						low := strings.ToLower(val)
						for _, banned := range []string{"cmd /c", "cmd.exe /c", "powershell -command", "powershell.exe -command", "bash -lc", "bash -c"} {
							if strings.Contains(low, banned) {
								t.Errorf("SEC-EXEC-01 violation in %s: forbidden shell string %q", relSlash, banned)
							}
						}
					}
				}
			case *ast.CallExpr:
				checkArgSliceForShell(t, relSlash, currentFunc(stack), node.Args, file)
			case *ast.CompositeLit:
				checkArgSliceForShell(t, relSlash, currentFunc(stack), node.Elts, file)
			}
			return true
		})
	}
}

func currentFunc(stack []string) string {
	for i := len(stack) - 1; i >= 0; i-- {
		if stack[i] != "" {
			return stack[i]
		}
	}
	return ""
}

func unquoteStringExpr(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", false
	}
	return s, true
}

func checkArgSliceForShell(t *testing.T, relSlash, fnName string, exprs []ast.Expr, file *ast.File) {
	t.Helper()
	for i := 0; i+1 < len(exprs); i++ {
		a, okA := unquoteStringExpr(exprs[i])
		b, okB := unquoteStringExpr(exprs[i+1])
		if !okA || !okB {
			continue
		}
		al := strings.ToLower(a)
		bl := strings.ToLower(b)

		switch {
		case (al == "cmd" || al == "cmd.exe") && bl == "/c":
			t.Errorf("SEC-EXEC-01 violation in %s (%s): forbidden cmd /c invocation", relSlash, fnName)
		case (al == "powershell" || al == "powershell.exe" || al == "pwsh" || al == "pwsh.exe") &&
			(bl == "-command" || bl == "-encodedcommand" || bl == "-c"):
			t.Errorf("SEC-EXEC-01 violation in %s (%s): forbidden powershell %s invocation", relSlash, fnName, b)
		case (al == "bash" || al == "bash.exe") && (bl == "-lc" || bl == "-c"):
			t.Errorf("SEC-EXEC-01 violation in %s (%s): forbidden bash %s invocation", relSlash, fnName, b)
		case al == "sh" && bl == "-c":
			// Only permitted for the fixed compile-time constant PGID wrapper in internal/proc/proc.go (Q06).
			if relSlash == "internal/proc/proc.go" && fnName == "BuildWSLWrappedArgs" &&
				i+2 < len(exprs) && isConstIdentInFunc(file, fnName, exprs[i+2]) {
				continue
			}
			t.Errorf("SEC-EXEC-01 violation in %s (%s): forbidden sh -c invocation", relSlash, fnName)
		}
	}
}

func isConstIdentInFunc(file *ast.File, fnName string, expr ast.Expr) bool {
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return false
	}
	found := false
	ast.Inspect(file, func(n ast.Node) bool {
		fd, ok := n.(*ast.FuncDecl)
		if !ok || fd.Name.Name != fnName {
			return true
		}
		ast.Inspect(fd.Body, func(inner ast.Node) bool {
			gd, ok := inner.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				return true
			}
			for _, spec := range gd.Specs {
				if vs, ok := spec.(*ast.ValueSpec); ok {
					for _, name := range vs.Names {
						if name.Name == ident.Name {
							found = true
						}
					}
				}
			}
			return false
		})
		return false
	})
	return found
}

// TestCockpitPS1IsPS51ASCII enforces NFR-PORT-01: scripts/cockpit.ps1 must be pure 7-bit ASCII,
// LF-only, no UTF-8 BOM, and compatible with Windows PowerShell 5.1 (no &&, ||, $IsWindows, Set-Content -Encoding UTF8).
func TestCockpitPS1IsPS51ASCII(t *testing.T) {
	root := cockpitRoot(t)
	ps1Path := filepath.Join(filepath.Dir(root), "scripts", "cockpit.ps1")

	data, err := os.ReadFile(ps1Path)
	if err != nil {
		t.Fatalf("read %s: %v", ps1Path, err)
	}
	if len(data) == 0 {
		t.Fatalf("%s is empty", ps1Path)
	}
	if bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}) {
		t.Errorf("%s must not contain a UTF-8 BOM", ps1Path)
	}
	if bytes.Contains(data, []byte("\r")) {
		t.Errorf("%s must use LF line endings only (found CR byte)", ps1Path)
	}
	for i, b := range data {
		if b > 0x7F {
			t.Errorf("%s contains non-ASCII byte 0x%02x at offset %d", ps1Path, b, i)
			break
		}
	}

	text := string(data)
	for _, forbidden := range []string{"&&", "||", "$IsWindows"} {
		if strings.Contains(text, forbidden) {
			t.Errorf("%s contains PowerShell 5.1-incompatible token %q", ps1Path, forbidden)
		}
	}
	low := strings.ToLower(text)
	if strings.Contains(low, "set-content") && strings.Contains(low, "-encoding utf8") {
		t.Errorf("%s must not use Set-Content -Encoding UTF8 (writes BOM on PS 5.1)", ps1Path)
	}
}

// TestZeroCULocalPaths enforces SEC-CU-01 / ADR-C04 / RF-BE-10: local packages must never import
// internal/colab nor pass Colab CLI commands or --target colab arguments.
func TestZeroCULocalPaths(t *testing.T) {
	root := cockpitRoot(t)
	localDirs := []string{
		filepath.Join(root, "internal", "discovery"),
		filepath.Join(root, "internal", "adapters"),
		filepath.Join(root, "internal", "telemetry"),
		filepath.Join(root, "internal", "fibcapi"),
		filepath.Join(root, "internal", "docsapi"),
		filepath.Join(root, "internal", "store"),
		filepath.Join(root, "internal", "proc"),
	}

	fset := token.NewFileSet()
	for _, dir := range localDirs {
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			continue
		}
		for _, path := range walkGoFiles(t, dir, false) {
			rel, _ := filepath.Rel(root, path)
			relSlash := filepath.ToSlash(rel)

			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				t.Fatalf("parse %s: %v", relSlash, err)
			}

			for _, imp := range file.Imports {
				impPath, uErr := strconv.Unquote(imp.Path.Value)
				if uErr != nil {
					continue
				}
				if impPath == "github.com/agbruneau/Fibonacci/cockpit/internal/colab" || strings.HasSuffix(impPath, "/internal/colab") {
					t.Errorf("ZeroCULocalPaths violation in %s: forbidden import %q", relSlash, impPath)
				}
			}

			ast.Inspect(file, func(n ast.Node) bool {
				switch node := n.(type) {
				case *ast.BasicLit:
					if node.Kind == token.STRING {
						val, uErr := strconv.Unquote(node.Value)
						if uErr == nil {
							lowVal := strings.ToLower(val)
							if strings.Contains(lowVal, "--target=colab") || strings.Contains(lowVal, "--target=hybrid") {
								t.Errorf("ZeroCULocalPaths violation in %s: forbidden literal %q", relSlash, val)
							}
						}
					}
				case *ast.CallExpr:
					checkColabArgs(t, relSlash, node.Args, isExecCommandCall(node.Fun))
				case *ast.CompositeLit:
					isCmdSpec := isCommandSpecType(node.Type)
					if isCmdSpec {
						checkCommandSpecForColab(t, relSlash, node)
					} else {
						checkColabArgs(t, relSlash, node.Elts, false)
					}
				}
				return true
			})
		}
	}
}

func isExecCommandCall(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	return sel.Sel.Name == "Command" || sel.Sel.Name == "CommandContext"
}

func isCommandSpecType(typ ast.Expr) bool {
	switch t := typ.(type) {
	case *ast.Ident:
		return t.Name == "CommandSpec"
	case *ast.SelectorExpr:
		return t.Sel.Name == "CommandSpec"
	}
	return false
}

func checkCommandSpecForColab(t *testing.T, relSlash string, cl *ast.CompositeLit) {
	t.Helper()
	for _, elt := range cl.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		if key.Name == "Bin" {
			if val, ok := unquoteStringExpr(kv.Value); ok {
				base := strings.ToLower(filepath.Base(val))
				if base == "colab" || base == "colab.exe" {
					t.Errorf("ZeroCULocalPaths violation in %s: forbidden Colab binary %q", relSlash, val)
				}
			}
		}
		if key.Name == "Args" {
			if argsLit, ok := kv.Value.(*ast.CompositeLit); ok {
				checkColabArgs(t, relSlash, argsLit.Elts, true)
			}
		}
	}
}

func checkColabArgs(t *testing.T, relSlash string, exprs []ast.Expr, strictSingleColab bool) {
	t.Helper()
	for i, expr := range exprs {
		val, ok := unquoteStringExpr(expr)
		if !ok {
			continue
		}
		low := strings.ToLower(val)
		if strictSingleColab && (low == "colab" || low == "colab.exe") {
			t.Errorf("ZeroCULocalPaths violation in %s: forbidden CLI arg %q", relSlash, val)
		}
		if low == "--target" && i+1 < len(exprs) {
			if next, okNext := unquoteStringExpr(exprs[i+1]); okNext {
				lowNext := strings.ToLower(next)
				if lowNext == "colab" || lowNext == "hybrid" {
					t.Errorf("ZeroCULocalPaths violation in %s: forbidden --target %s argument", relSlash, lowNext)
				}
			}
		}
	}
}

// TestNoHybridFlagOutsideColab enforces T19 isolation: `--target hybrid` / `--target=hybrid`
// MUST NEVER appear in any non-test Go file outside cockpit/internal/colab/.
func TestNoHybridFlagOutsideColab(t *testing.T) {
	root := cockpitRoot(t)
	colabDir := filepath.ToSlash(filepath.Join(root, "internal", "colab")) + "/"
	fset := token.NewFileSet()

	for _, path := range walkGoFiles(t, root, false) {
		slashPath := filepath.ToSlash(path)
		if strings.HasPrefix(slashPath, colabDir) {
			continue
		}
		rel, _ := filepath.Rel(root, path)
		relSlash := filepath.ToSlash(rel)

		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", relSlash, err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.BasicLit:
				if node.Kind == token.STRING {
					if val, uErr := strconv.Unquote(node.Value); uErr == nil {
						lowVal := strings.ToLower(val)
						if strings.Contains(lowVal, "--target=hybrid") || strings.Contains(lowVal, "--target hybrid") {
							t.Errorf("NoHybridFlagOutsideColab violation in %s: forbidden literal %q", relSlash, val)
						}
					}
				}
			case *ast.CallExpr:
				checkHybridArgsOutsideColab(t, relSlash, node.Args)
			case *ast.CompositeLit:
				checkHybridArgsOutsideColab(t, relSlash, node.Elts)
			}
			return true
		})
	}
}

func checkHybridArgsOutsideColab(t *testing.T, relSlash string, exprs []ast.Expr) {
	t.Helper()
	for i, expr := range exprs {
		val, ok := unquoteStringExpr(expr)
		if !ok {
			continue
		}
		if strings.EqualFold(val, "--target") && i+1 < len(exprs) {
			if next, okNext := unquoteStringExpr(exprs[i+1]); okNext && strings.EqualFold(next, "hybrid") {
				t.Errorf("NoHybridFlagOutsideColab violation in %s: forbidden --target hybrid argument", relSlash)
			}
		}
	}
}

// TestNoNeighborInternalImports enforces P1: cockpit/ must never import internal/ packages
// of FibCPU, FibGPU, FibPolyglotte, or tests/.
func TestNoNeighborInternalImports(t *testing.T) {
	root := cockpitRoot(t)
	files := walkGoFiles(t, root, true)
	fset := token.NewFileSet()

	forbiddenPrefixes := []string{
		"github.com/agbruneau/Fibonacci/FibCPU",
		"github.com/agbruneau/Fibonacci/FibGPU",
		"github.com/agbruneau/Fibonacci/FibCPUGPU",
		"github.com/agbruneau/Fibonacci/FibPolyglotte",
		"github.com/agbruneau/Fibonacci/tests/internal",
	}

	for _, path := range files {
		rel, _ := filepath.Rel(root, path)
		relSlash := filepath.ToSlash(rel)

		file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse imports of %s: %v", relSlash, err)
		}

		for _, imp := range file.Imports {
			impPath, uErr := strconv.Unquote(imp.Path.Value)
			if uErr != nil {
				continue
			}
			for _, prefix := range forbiddenPrefixes {
				if impPath == prefix || strings.HasPrefix(impPath, prefix+"/") {
					t.Errorf("P1 isolation violation in %s: forbidden neighbor import %q", relSlash, impPath)
				}
			}
		}
	}
}

// TestNoDirectRevisionsDeletion enforces K10 / SEC-FS-02 / RF-BE-08: Go code in cockpit/
// must never directly delete .build/revisions via os.Remove/os.RemoveAll (Windows node_modules junction).
func TestNoDirectRevisionsDeletion(t *testing.T) {
	root := cockpitRoot(t)
	files := walkGoFiles(t, root, false)
	fset := token.NewFileSet()

	for _, path := range files {
		rel, _ := filepath.Rel(root, path)
		relSlash := filepath.ToSlash(rel)

		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", relSlash, err)
		}

		ast.Inspect(file, func(n ast.Node) bool {
			fd, ok := n.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				return true
			}

			hasRemove := false
			mentionsRevisions := false
			ast.Inspect(fd.Body, func(inner ast.Node) bool {
				switch node := inner.(type) {
				case *ast.SelectorExpr:
					if id, ok := node.X.(*ast.Ident); ok && id.Name == "os" && (node.Sel.Name == "Remove" || node.Sel.Name == "RemoveAll") {
						hasRemove = true
					}
				case *ast.BasicLit:
					if node.Kind == token.STRING {
						if val, uErr := strconv.Unquote(node.Value); uErr == nil {
							low := strings.ToLower(strings.ReplaceAll(val, "\\", "/"))
							if strings.Contains(low, ".build/revisions") || low == "revisions" {
								mentionsRevisions = true
							}
						}
					}
				}
				return true
			})

			if hasRemove && mentionsRevisions {
				t.Errorf("K10/SEC-FS-02 violation in %s (%s): direct os.Remove/RemoveAll targeting .build/revisions (must use `node contracts/bench.ts --nettoyer`)", relSlash, fd.Name.Name)
			}
			return false
		})
	}
}
