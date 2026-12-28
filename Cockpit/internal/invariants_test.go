package internal_test

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

const expectedModule = "github.com/agbruneau/Fib/Cockpit"

func cockpitRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("resolve Cockpit root: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(root, "go.mod")); statErr != nil {
		t.Fatalf("go.mod missing at %s: %v", root, statErr)
	}
	return root
}

func TestRepoInvariants(t *testing.T) {
	t.Parallel()
	root := cockpitRoot(t)

	t.Run("EncodingAndLF", func(t *testing.T) {
		t.Parallel()
		files := walkRepoFiles(t, root)
		if len(files) == 0 {
			t.Fatal("no repository files found")
		}
		for _, rel := range files {
			if isBinaryPath(rel) {
				continue
			}
			data, err := os.ReadFile(filepath.Join(root, rel))
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			if vErr := checkEncodingAndLF(rel, data); vErr != nil {
				t.Error(vErr)
			}
		}
	})

	t.Run("PowerShell51Rules", func(t *testing.T) {
		t.Parallel()
		ps1Files := findFilesWithExt(t, root, ".ps1")
		if len(ps1Files) == 0 {
			t.Fatal("expected scripts/check.ps1")
		}
		for _, rel := range ps1Files {
			data, err := os.ReadFile(filepath.Join(root, rel))
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			if vErr := checkPowerShell51(rel, data); vErr != nil {
				t.Error(vErr)
			}
		}
	})

	t.Run("ZeroThirdPartyDeps", func(t *testing.T) {
		t.Parallel()
		data, err := os.ReadFile(filepath.Join(root, "go.mod"))
		if err != nil {
			t.Fatalf("read go.mod: %v", err)
		}
		if vErr := checkGoMod(data); vErr != nil {
			t.Error(vErr)
		}
		if _, sumErr := os.Stat(filepath.Join(root, "go.sum")); !errors.Is(sumErr, os.ErrNotExist) {
			t.Errorf("go.sum must not exist in zero-dependency module (stat err=%v)", sumErr)
		}
	})

	t.Run("NoUnsafeImports", func(t *testing.T) {
		t.Parallel()
		for _, rel := range findFilesWithExt(t, root, ".go") {
			data, err := os.ReadFile(filepath.Join(root, rel))
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			if vErr := checkNoUnsafeImports(rel, data); vErr != nil {
				t.Error(vErr)
			}
		}
	})

	t.Run("NoNolintOrTodoComments", func(t *testing.T) {
		t.Parallel()
		for _, rel := range findFilesWithExt(t, root, ".go") {
			data, err := os.ReadFile(filepath.Join(root, rel))
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			if vErr := checkGoComments(rel, data); vErr != nil {
				t.Error(vErr)
			}
		}
		for _, rel := range findScriptAndConfigFiles(t, root) {
			data, err := os.ReadFile(filepath.Join(root, rel))
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			if vErr := checkHashComments(rel, data); vErr != nil {
				t.Error(vErr)
			}
		}
	})

	t.Run("NoShellInjection", func(t *testing.T) {
		t.Parallel()
		for _, rel := range findFilesWithExt(t, root, ".go") {
			if strings.HasSuffix(rel, "_test.go") {
				continue
			}
			data, err := os.ReadFile(filepath.Join(root, rel))
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			if vErr := checkNoShellInjection(rel, data); vErr != nil {
				t.Error(vErr)
			}
		}
	})

	t.Run("NoNeighborModuleImports", func(t *testing.T) {
		t.Parallel()
		for _, rel := range findFilesWithExt(t, root, ".go") {
			data, err := os.ReadFile(filepath.Join(root, rel))
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			if vErr := checkNeighborImports(rel, data); vErr != nil {
				t.Error(vErr)
			}
		}
	})

	t.Run("NoInlineStyleJSX", func(t *testing.T) {
		t.Parallel()
		for _, rel := range findFilesWithExt(t, root, ".tsx") {
			if !strings.HasPrefix(rel, "web/src/") {
				continue
			}
			data, err := os.ReadFile(filepath.Join(root, rel))
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			if vErr := checkNoInlineStyleJSX(rel, data); vErr != nil {
				t.Error(vErr)
			}
		}
	})

	t.Run("ZeroCUAutomatedGates", func(t *testing.T) {
		t.Parallel()
		for _, rel := range []string{"Makefile", "scripts/check.sh", "scripts/check.ps1"} {
			data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			if vErr := checkZeroCUGateScript(rel, data); vErr != nil {
				t.Error(vErr)
			}
		}
	})

	t.Run("MarkdownLinksValid", func(t *testing.T) {
		t.Parallel()
		mdFiles := findFilesWithExt(t, root, ".md")
		if len(mdFiles) == 0 {
			t.Fatal("no markdown files found")
		}
		for _, rel := range mdFiles {
			data, err := os.ReadFile(filepath.Join(root, rel))
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			if vErr := checkMarkdownLinks(root, rel, data); vErr != nil {
				t.Error(vErr)
			}
		}
	})

	t.Run("CoverageGateAndHygieneRules", func(t *testing.T) {
		t.Parallel()
		lintData, err := os.ReadFile(filepath.Join(root, ".golangci.yml"))
		if err != nil {
			t.Fatalf("read .golangci.yml: %v", err)
		}
		ignoreData, err := os.ReadFile(filepath.Join(root, ".gitignore"))
		if err != nil {
			t.Fatalf("read .gitignore: %v", err)
		}
		shData, err := os.ReadFile(filepath.Join(root, "scripts", "check.sh"))
		if err != nil {
			t.Fatalf("read scripts/check.sh: %v", err)
		}
		psData, err := os.ReadFile(filepath.Join(root, "scripts", "check.ps1"))
		if err != nil {
			t.Fatalf("read scripts/check.ps1: %v", err)
		}
		if vErr := checkCoverageGateAndHygiene(lintData, ignoreData, shData, psData); vErr != nil {
			t.Error(vErr)
		}
	})
}

func TestInvariantCheckersRejectViolations(t *testing.T) {
	t.Parallel()

	// 1. EncodingAndLF negative cases.
	if err := checkEncodingAndLF("bad.txt", []byte{0xEF, 0xBB, 0xBF, 'a', '\n'}); err == nil {
		t.Error("expected UTF-8 BOM rejection")
	}
	if err := checkEncodingAndLF("bad.txt", []byte("a\r\nb\n")); err == nil {
		t.Error("expected CRLF rejection")
	}
	if err := checkEncodingAndLF("bad.txt", []byte{0xff, 0xfe, '\n'}); err == nil {
		t.Error("expected invalid UTF-8 rejection")
	}

	// 2. PowerShell51Rules negative cases.
	psHeader := "$ErrorActionPreference = 'Stop'\nSet-StrictMode -Version Latest\n# InvariantCulture\n"
	if err := checkPowerShell51("bad.ps1", []byte(psHeader+"# \xc3\xa9\n")); err == nil {
		t.Error("expected non-ASCII rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte(psHeader+"a "+string([]byte{'&', '&'})+" b\n")); err == nil {
		t.Error("expected && rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte(psHeader+"if ($Is"+"Windows) {}\n")); err == nil {
		t.Error("expected $IsWindows rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte(psHeader+"Set-"+"Content -Path a -Encoding UTF8\n")); err == nil {
		t.Error("expected Set-Content -Encoding UTF8 rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte(psHeader+"go test -cover"+"profile=coverage.out ./...\n")); err == nil {
		t.Error("expected -coverprofile= rejection in .ps1")
	}

	// 3. ZeroThirdPartyDeps negative cases.
	for _, directive := range []string{"require foo v1.0.0", "replace a => b", "toolchain go1.27.5", "tool example.com/x"} {
		if err := checkGoMod([]byte("module " + expectedModule + "\ngo 1.26.1\n" + directive + "\n")); err == nil {
			t.Errorf("expected %q rejection in go.mod", directive)
		}
	}

	// 4. NoUnsafeImports negative cases (outside proc_windows.go & disallowed ops inside proc_windows.go).
	if err := checkNoUnsafeImports("internal/domain/bad.go", []byte("package domain\nimport \"unsafe\"\nvar _ = unsafe.Sizeof(0)\n")); err == nil {
		t.Error("expected import unsafe rejection outside proc_windows.go")
	}
	if err := checkNoUnsafeImports("internal/adapters/proc_windows.go", []byte("package adapters\nimport \"unsafe\"\nvar _ = unsafe.Sizeof(0)\n")); err == nil {
		t.Error("expected missing //go:build windows rejection in proc_windows.go")
	}
	badSlice := "//go:build windows\npackage adapters\nimport \"unsafe\"\nfunc f(p *byte) []byte { return unsafe.Slice(p, 1) }\n"
	if err := checkNoUnsafeImports("internal/adapters/proc_windows.go", []byte(badSlice)); err == nil {
		t.Error("expected unsafe.Slice rejection in proc_windows.go")
	}
	badArith := "//go:build windows\npackage adapters\nimport \"unsafe\"\nfunc f(x *int) uintptr { return uintptr(unsafe.Pointer(x)) + 8 }\n"
	if err := checkNoUnsafeImports("internal/adapters/proc_windows.go", []byte(badArith)); err == nil {
		t.Error("expected pointer arithmetic rejection in proc_windows.go")
	}

	// 5. Lint suppression and task marker negative cases.
	if err := checkGoComments("p/a.go", []byte("package p\n//nol"+"int:gosec\nfunc f() {}\n")); err == nil {
		t.Error("expected nolint rejection")
	}
	if err := checkGoComments("p/b.go", []byte("package p\n// "+("TO"+"DO")+": finish later\nfunc f() {}\n")); err == nil {
		t.Error("expected TODO rejection")
	}
	if err := checkGoComments("p/c.go", []byte("package p\n// "+("FIX"+"ME")+" broken\nfunc f() {}\n")); err == nil {
		t.Error("expected FIXME rejection")
	}
	if err := checkHashComments("scripts/bad.sh", []byte("# quick "+"hack\n")); err == nil {
		t.Error("expected script excuse comment rejection")
	}

	// 6. NoShellInjection negative cases (SEC-EXEC-01).
	for _, badShell := range []string{
		"package p\nimport \"os/exec\"\nfunc f() { _ = exec.Command(\"sh\", \"-\"+\"c\", \"x\") }\n",
		"package p\nimport \"os/exec\"\nfunc f() { _ = exec.Command(\"bash\", \"-\"+\"lc\", \"x\") }\n",
		"package p\nimport \"os/exec\"\nfunc f() { _ = exec.Command(\"cmd\", \"/\"+\"c\", \"dir\") }\n",
		"package p\nimport \"os/exec\"\nfunc f() { _ = exec.Command(\"powershell\", \"-\"+\"command\", \"x\") }\n",
		"package p\nimport \"os/exec\"\nfunc f() { cmd := &exec.Cmd{Path: \"sh\"}; _ = cmd }\n",
		"package p\nimport \"os\"\nfunc f() { _, _ = os.StartProcess(\"/bin/sh\", nil, nil) }\n",
		"package p\nimport \"syscall\"\nfunc f() { _ = syscall.Exec(\"/bin/sh\", nil, nil) }\n",
		"package p\nvar s = \"Invoke-\" + \"Expression\"\n",
	} {
		if err := checkNoShellInjection("p/shell.go", []byte(badShell)); err == nil {
			t.Errorf("expected SEC-EXEC-01 rejection for %q", badShell)
		}
	}

	// 7. NoNeighborModuleImports negative cases.
	for _, imp := range []string{
		"github.com/agbruneau/Fib/CPU/internal/fibc",
		"github.com/agbruneau/Fib/GPU/internal/oracle",
		"github.com/agbruneau/Fib/Colab/internal/budget",
	} {
		src := "package p\nimport _ \"" + imp + "\"\n"
		if err := checkNeighborImports("p/a.go", []byte(src)); err == nil {
			t.Errorf("expected neighbor import %s rejection", imp)
		}
	}

	// 8. NoInlineStyleJSX negative case.
	if err := checkNoInlineStyleJSX("web/src/Bad.tsx", []byte(`export const X = () => <div style={{ color: "red" }} />;`+"\n")); err == nil {
		t.Error("expected inline style JSX rejection")
	}

	// 9. ZeroCUAutomatedGates negative cases (CU and USD).
	if err := checkZeroCUGateScript("scripts/check.sh", []byte("fibcolab run 1M --yes-"+"spend-cu\n")); err == nil {
		t.Error("expected --yes-spend-cu rejection in automated gate")
	}
	if err := checkZeroCUGateScript("scripts/check.sh", []byte("fibcolab run 1M --yes-"+"spend-usd\n")); err == nil {
		t.Error("expected --yes-spend-usd rejection in automated gate")
	}
	if err := checkZeroCUGateScript("scripts/check.ps1", []byte("$env:FIBCOLAB_"+"LIVE_SSH='1'\n")); err == nil {
		t.Error("expected fibcolab_live_ssh=1 rejection in automated gate")
	}

	// 10. MarkdownLinksValid negative cases.
	tmpMD := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpMD, "ok.md"), []byte("line1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := checkMarkdownLinks(tmpMD, "doc.md", []byte("[ok](ok.md#L1)\n")); err != nil {
		t.Errorf("expected valid markdown link to pass, got %v", err)
	}
	if err := checkMarkdownLinks(tmpMD, "doc.md", []byte("[broken](missing.md)\n")); err == nil {
		t.Error("expected broken relative link rejection")
	}
	if err := checkMarkdownLinks(tmpMD, "doc.md", []byte("[oob](ok.md#L1-L99)\n")); err == nil {
		t.Error("expected out-of-range line anchor rejection")
	}

	// 11. CoverageGateAndHygieneRules negative cases.
	if err := checkCoverageGateAndHygiene([]byte("version: \"1\"\n"), nil, nil, nil); err == nil {
		t.Error("expected non-v2 golangci-lint config rejection")
	}
	if err := checkCoverageGateAndHygiene([]byte("version: \"2\"\n"), []byte("/coverage.*\ncoverage.out\ninternal/webui/dist/\n*.key\n*.pem\n*.seed\n*.pub\n*.fibc\n*.cert.json\n"), nil, nil); err == nil {
		t.Error("expected missing *.lucc .gitignore hygiene entry rejection")
	}
}

func walkRepoFiles(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, wErr error) error {
		if wErr != nil {
			return wErr
		}
		rel, rErr := filepath.Rel(root, path)
		if rErr != nil {
			return rErr
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			switch {
			case rel == ".git", rel == "build", rel == "internal/webui/dist",
				rel == "web/node_modules", rel == "web/coverage", rel == "web/test-results",
				rel == "web/playwright-report", rel == "web/.vite",
				rel == "__pycache__", strings.HasSuffix(rel, "/__pycache__"):
				return filepath.SkipDir
			}
			return nil
		}
		if isIgnoredOutput(rel) {
			return nil
		}
		out = append(out, rel)
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	return out
}

func isIgnoredOutput(rel string) bool {
	if strings.HasPrefix(rel, "coverage.") {
		return true
	}
	for _, suffix := range []string{".exe", ".test", ".tmp", ".out", ".pyc"} {
		if strings.HasSuffix(rel, suffix) {
			return true
		}
	}
	return false
}

func isBinaryPath(rel string) bool {
	for _, suffix := range []string{".fibc", ".lucc", ".png", ".ico", ".tar.gz", ".zip", ".woff2"} {
		if strings.HasSuffix(rel, suffix) {
			return true
		}
	}
	return false
}

func findFilesWithExt(t *testing.T, root, ext string) []string {
	t.Helper()
	var out []string
	for _, rel := range walkRepoFiles(t, root) {
		if strings.HasSuffix(rel, ext) {
			out = append(out, rel)
		}
	}
	return out
}

func findScriptAndConfigFiles(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	for _, rel := range walkRepoFiles(t, root) {
		if rel == ".golangci.yml" ||
			filepath.Base(rel) == "Makefile" ||
			strings.HasSuffix(rel, ".sh") ||
			strings.HasSuffix(rel, ".ps1") ||
			strings.HasSuffix(rel, ".py") ||
			strings.HasSuffix(rel, ".env") {
			out = append(out, rel)
		}
	}
	return out
}

func checkEncodingAndLF(rel string, data []byte) error {
	if bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}) {
		return fmt.Errorf("%s contains UTF-8 BOM", rel)
	}
	if bytes.HasPrefix(data, []byte{0xFF, 0xFE}) || bytes.HasPrefix(data, []byte{0xFE, 0xFF}) {
		return fmt.Errorf("%s contains UTF-16 BOM", rel)
	}
	if !utf8.Valid(data) {
		return fmt.Errorf("%s is not valid UTF-8", rel)
	}
	if bytes.Contains(data, []byte{'\r'}) {
		return fmt.Errorf("%s contains CR/CRLF line endings", rel)
	}
	return nil
}

var (
	ps1StrictModeRe      = regexp.MustCompile(`(?m)^\s*Set-StrictMode\s+-Version\s+Latest\b`)
	ps1ErrorActionStopRe = regexp.MustCompile(`(?m)^\s*\$ErrorActionPreference\s*=\s*['"]Stop['"]\s*$`)
	ps1SetContentUTF8Re  = regexp.MustCompile(`(?i)\bset-content\b[^\n]*-encoding\s+['"]?utf8\b`)
	ps1IsWindowsRe       = regexp.MustCompile(`(?i)\$IsWindows\b`)
	ps1CoverProfileEqRe  = regexp.MustCompile(`(?i)-coverprofile=`)
	jsxInlineStyleRe     = regexp.MustCompile(`\bstyle\s*=\s*\{`)
)

func checkPowerShell51(rel string, data []byte) error {
	if err := checkEncodingAndLF(rel, data); err != nil {
		return err
	}
	for i, b := range data {
		if b >= 0x80 {
			return fmt.Errorf("%s byte %d (0x%02x) is non-ASCII; PowerShell 5.1 scripts must be pure 7-bit ASCII", rel, i, b)
		}
	}
	text := string(data)
	if !ps1StrictModeRe.MatchString(text) {
		return fmt.Errorf("%s missing Set-StrictMode -Version Latest", rel)
	}
	if !ps1ErrorActionStopRe.MatchString(text) {
		return fmt.Errorf("%s missing $ErrorActionPreference = 'Stop'", rel)
	}
	if !strings.Contains(text, "InvariantCulture") {
		return fmt.Errorf("%s missing InvariantCulture numeric parsing", rel)
	}
	andAnd := string([]byte{'&', '&'})
	orOr := string([]byte{'|', '|'})
	if strings.Contains(text, andAnd) {
		return fmt.Errorf("%s uses forbidden %s operator", rel, andAnd)
	}
	if strings.Contains(text, orOr) {
		return fmt.Errorf("%s uses forbidden %s operator", rel, orOr)
	}
	if ps1SetContentUTF8Re.MatchString(text) {
		return fmt.Errorf("%s uses Set-Content with UTF8 encoding", rel)
	}
	if ps1IsWindowsRe.MatchString(text) {
		return fmt.Errorf("%s uses $IsWindows (undefined under StrictMode on PS 5.1)", rel)
	}
	if ps1CoverProfileEqRe.MatchString(text) {
		return fmt.Errorf("%s uses -coverprofile= (must be space-separated)", rel)
	}
	return nil
}

func checkGoMod(data []byte) error {
	var seenModule, seenGo bool
	for line := range strings.SplitSeq(string(data), "\n") {
		if idx := strings.Index(line, "//"); idx >= 0 {
			line = line[:idx]
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		fields := strings.Fields(trimmed)
		switch fields[0] {
		case "module":
			if len(fields) != 2 || fields[1] != expectedModule {
				return fmt.Errorf("go.mod module = %q, want %q", trimmed, expectedModule)
			}
			seenModule = true
		case "go":
			if len(fields) != 2 || fields[1] != "1.26.1" {
				return fmt.Errorf("go.mod go directive = %q, want go 1.26.1", trimmed)
			}
			seenGo = true
		case "require", "replace", "exclude", "retract", "toolchain", "tool":
			return fmt.Errorf("forbidden go.mod directive %q", fields[0])
		default:
			return fmt.Errorf("unexpected go.mod line %q", trimmed)
		}
	}
	if !seenModule || !seenGo {
		return errors.New("go.mod missing required module or go directive")
	}
	return nil
}

func checkNoUnsafeImports(rel string, data []byte) error {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, data, parser.ParseComments)
	if err != nil {
		return fmt.Errorf("parse %s: %w", rel, err)
	}
	unsafeAlias := ""
	hasUnsafe := false
	for _, imp := range file.Imports {
		impPath, uErr := strconv.Unquote(imp.Path.Value)
		if uErr != nil || impPath != "unsafe" {
			continue
		}
		hasUnsafe = true
		if imp.Name != nil {
			unsafeAlias = imp.Name.Name
		} else {
			unsafeAlias = "unsafe"
		}
	}
	if !hasUnsafe {
		return nil
	}
	if rel != "internal/adapters/proc_windows.go" {
		return fmt.Errorf("NoUnsafeImports violation in %s: import \"unsafe\" is strictly confined to internal/adapters/proc_windows.go", rel)
	}
	if !hasWindowsBuildTag(file) {
		return fmt.Errorf("NoUnsafeImports violation in %s: missing //go:build windows constraint", rel)
	}
	if unsafeAlias == "." || unsafeAlias == "_" {
		return fmt.Errorf("NoUnsafeImports violation in %s: unsafe import alias %q is forbidden", rel, unsafeAlias)
	}

	allowedProcs := []string{"procSetInformationJobObject"}
	allowedPtrArgs := map[ast.Node]bool{}
	var violation error

	ast.Inspect(file, func(n ast.Node) bool {
		if violation != nil {
			return false
		}
		switch node := n.(type) {
		case *ast.CallExpr:
			if sel, ok := node.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Call" {
				if id, okID := sel.X.(*ast.Ident); okID && slices.Contains(allowedProcs, id.Name) {
					for _, arg := range node.Args {
						if ptrCall := extractUnsafePointerInUintptr(arg, unsafeAlias); ptrCall != nil {
							allowedPtrArgs[ptrCall] = true
						}
					}
				}
			}
		case *ast.BinaryExpr:
			if containsUnsafePointer(node, unsafeAlias) {
				violation = fmt.Errorf("NoUnsafeImports violation in %s: pointer arithmetic is forbidden", rel)
				return false
			}
		}
		return true
	})
	if violation != nil {
		return violation
	}

	ast.Inspect(file, func(n ast.Node) bool {
		if violation != nil {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok || id.Name != unsafeAlias {
			return true
		}
		switch sel.Sel.Name {
		case "Sizeof":
			return true
		case "Pointer":
			if !allowedPtrArgs[call] {
				violation = fmt.Errorf("NoUnsafeImports violation in %s: unsafe.Pointer allowed only inside allowlisted Win32 syscall Call args", rel)
				return false
			}
		default:
			violation = fmt.Errorf("NoUnsafeImports violation in %s: unsafe.%s is forbidden", rel, sel.Sel.Name)
			return false
		}
		return true
	})
	return violation
}

func hasWindowsBuildTag(file *ast.File) bool {
	for _, cg := range file.Comments {
		if cg.Pos() > file.Package {
			continue
		}
		for _, c := range cg.List {
			if strings.TrimSpace(c.Text) == "//go:build windows" {
				return true
			}
		}
	}
	return false
}

func extractUnsafePointerInUintptr(expr ast.Expr, unsafeAlias string) *ast.CallExpr {
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return nil
	}
	id, ok := call.Fun.(*ast.Ident)
	if !ok || id.Name != "uintptr" {
		return nil
	}
	inner, ok := call.Args[0].(*ast.CallExpr)
	if !ok {
		return nil
	}
	sel, ok := inner.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Pointer" {
		return nil
	}
	uid, ok := sel.X.(*ast.Ident)
	if !ok || uid.Name != unsafeAlias {
		return nil
	}
	return inner
}

func containsUnsafePointer(expr ast.Expr, unsafeAlias string) bool {
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		if found {
			return false
		}
		if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "Pointer" {
			if id, okID := sel.X.(*ast.Ident); okID && id.Name == unsafeAlias {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

var (
	excusePatternRe = regexp.MustCompile(`(?i)\b(` +
		strings.Join([]string{
			"temporary " + "workaround",
			"quick " + "hack",
			"hack to " + "make",
			"just to " + "pass",
			"skip for " + "now",
			"too hard " + "to",
			"not worth " + "fixing",
			"silence " + "linter",
		}, "|") + `)\b`)
	todoFixmeRe = regexp.MustCompile(`(?i)\b(` + "TO" + "DO" + `|` + "FIX" + "ME" + `)\b`)
)

func checkGoComments(rel string, data []byte) error {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, data, parser.ParseComments)
	if err != nil {
		return fmt.Errorf("parse %s: %w", rel, err)
	}
	for _, cg := range file.Comments {
		for _, c := range cg.List {
			if err := validateCommentLine(rel, c.Text); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkHashComments(rel string, data []byte) error {
	for line := range strings.SplitSeq(string(data), "\n") {
		idx := strings.IndexByte(line, '#')
		if idx < 0 {
			continue
		}
		if err := validateCommentLine(rel, line[idx:]); err != nil {
			return err
		}
	}
	return nil
}

func validateCommentLine(rel, text string) error {
	if excusePatternRe.MatchString(text) {
		return fmt.Errorf("%s contains banned excuse comment: %q", rel, text)
	}
	if todoFixmeRe.MatchString(text) {
		return fmt.Errorf("%s contains forbidden marker in comment: %q", rel, text)
	}
	low := strings.ToLower(text)
	if strings.Contains(low, "nol"+"int") {
		return fmt.Errorf("%s contains forbidden lint suppression %q", rel, text)
	}
	if strings.Contains(low, "nos"+"ec") {
		return fmt.Errorf("%s contains forbidden security suppression %q", rel, text)
	}
	return nil
}

func checkNoShellInjection(rel string, data []byte) error {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, data, 0)
	if err != nil {
		return fmt.Errorf("parse %s: %w", rel, err)
	}

	execAliases := map[string]bool{}
	osAliases := map[string]bool{}
	syscallAliases := map[string]bool{}
	for _, imp := range file.Imports {
		impPath, uErr := strconv.Unquote(imp.Path.Value)
		if uErr != nil {
			continue
		}
		alias := ""
		if imp.Name != nil {
			alias = imp.Name.Name
		}
		switch impPath {
		case "os/exec":
			if alias == "" {
				alias = "exec"
			}
			execAliases[alias] = true
		case "os":
			if alias == "" {
				alias = "os"
			}
			osAliases[alias] = true
		case "syscall":
			if alias == "" {
				alias = "syscall"
			}
			syscallAliases[alias] = true
		}
	}

	hasExec := len(execAliases) > 0
	bannedLits := []string{
		"cmd " + "/c",
		"cmd.exe " + "/c",
		"powershell " + "-command",
		"powershell.exe " + "-command",
		"pwsh " + "-command",
		"invoke-" + "expression",
		"bash " + "-lc",
		"bash " + "-c",
		"sh " + "-c",
	}

	var violation error
	ast.Inspect(file, func(n ast.Node) bool {
		if violation != nil {
			return false
		}
		switch node := n.(type) {
		case *ast.BasicLit, *ast.BinaryExpr:
			if expr, ok := n.(ast.Expr); ok {
				if val, okU := unquoteStringExpr(expr); okU {
					low := strings.ToLower(val)
					for _, banned := range bannedLits {
						if strings.Contains(low, banned) {
							violation = fmt.Errorf("SEC-EXEC-01 violation in %s: forbidden shell string %q", rel, banned)
							return false
						}
					}
				}
			}
		case *ast.AssignStmt:
			if hasExec {
				for _, lhs := range node.Lhs {
					if sel, ok := lhs.(*ast.SelectorExpr); ok && sel.Sel.Name == "Path" {
						violation = fmt.Errorf("SEC-EXEC-01 violation in %s: direct *.Path assignment forbidden", rel)
						return false
					}
				}
			}
		case *ast.CompositeLit:
			if vErr := checkSliceForShell(rel, node.Elts); vErr != nil {
				violation = vErr
				return false
			}
			if hasExec && isExecCmdType(node.Type, execAliases) {
				violation = fmt.Errorf("SEC-EXEC-01 violation in %s: direct exec.Cmd{} literal forbidden", rel)
				return false
			}
		case *ast.CallExpr:
			if vErr := checkSliceForShell(rel, node.Args); vErr != nil {
				violation = vErr
				return false
			}
			if sel, ok := node.Fun.(*ast.SelectorExpr); ok {
				if id, okID := sel.X.(*ast.Ident); okID {
					if osAliases[id.Name] && sel.Sel.Name == "StartProcess" {
						violation = fmt.Errorf("SEC-EXEC-01 violation in %s: os.StartProcess forbidden", rel)
						return false
					}
					if syscallAliases[id.Name] && (sel.Sel.Name == "Exec" || sel.Sel.Name == "ForkExec" || sel.Sel.Name == "StartProcess") {
						violation = fmt.Errorf("SEC-EXEC-01 violation in %s: syscall.%s forbidden", rel, sel.Sel.Name)
						return false
					}
				}
			}
		}
		return true
	})
	return violation
}

func isExecCmdType(t ast.Expr, execAliases map[string]bool) bool {
	if sel, ok := t.(*ast.SelectorExpr); ok {
		if id, okID := sel.X.(*ast.Ident); okID && execAliases[id.Name] && sel.Sel.Name == "Cmd" {
			return true
		}
	}
	return false
}

func checkSliceForShell(rel string, exprs []ast.Expr) error {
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
			return fmt.Errorf("SEC-EXEC-01 violation in %s: forbidden cmd /c", rel)
		case (al == "powershell" || al == "powershell.exe" || al == "pwsh") && (bl == "-command" || bl == "-c"):
			return fmt.Errorf("SEC-EXEC-01 violation in %s: forbidden powershell %s", rel, b)
		case (al == "bash" || al == "bash.exe") && (bl == "-lc" || bl == "-c"):
			return fmt.Errorf("SEC-EXEC-01 violation in %s: forbidden bash %s", rel, b)
		case al == "sh" && bl == "-c":
			return fmt.Errorf("SEC-EXEC-01 violation in %s: forbidden sh -c", rel)
		}
	}
	return nil
}

func unquoteStringExpr(expr ast.Expr) (string, bool) {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(e.Value)
		return s, err == nil
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return "", false
		}
		l, okL := unquoteStringExpr(e.X)
		r, okR := unquoteStringExpr(e.Y)
		if !okL || !okR {
			return "", false
		}
		return l + r, true
	}
	return "", false
}

func checkNeighborImports(rel string, data []byte) error {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, data, parser.ImportsOnly)
	if err != nil {
		return fmt.Errorf("parse imports of %s: %w", rel, err)
	}
	forbidden := []string{
		"github.com/agbruneau/Fib/CPU",
		"github.com/agbruneau/Fib/GPU",
		"github.com/agbruneau/Fib/Colab",
		"github.com/agbruneau/Fibonacci/",
	}
	for _, imp := range file.Imports {
		impPath, uErr := strconv.Unquote(imp.Path.Value)
		if uErr != nil {
			continue
		}
		for _, prefix := range forbidden {
			if impPath == prefix || strings.HasPrefix(impPath, prefix+"/") || (strings.HasSuffix(prefix, "/") && strings.HasPrefix(impPath, prefix)) {
				return fmt.Errorf("isolation violation in %s: forbidden neighbor import %q", rel, impPath)
			}
		}
	}
	return nil
}

func checkNoInlineStyleJSX(rel string, data []byte) error {
	if jsxInlineStyleRe.Match(data) {
		return fmt.Errorf("SEC-CKP-03 violation in %s: inline style={...} JSX prop is forbidden under style-src 'self'", rel)
	}
	return nil
}

func checkZeroCUGateScript(rel string, data []byte) error {
	low := strings.ToLower(string(data))
	for _, bad := range []string{
		"--yes-" + "spend-cu",
		"fibcolab_live_cu=1",
		"--yes-" + "spend-usd",
		"fibcolab_live_ssh=1",
		"fibcolab_live_ssh='1'",
		`fibcolab_live_ssh="1"`,
	} {
		if strings.Contains(low, bad) {
			return fmt.Errorf("ZeroCUAutomatedGates violation in %s: forbidden %q", rel, bad)
		}
	}
	return nil
}

var mdLineAnchorRe = regexp.MustCompile(`^L(\d+)(?:-L(\d+))?$`)

func checkMarkdownLinks(root, rel string, data []byte) error {
	baseDir := filepath.Dir(filepath.Join(root, rel))
	var errs []error
	for _, target := range extractMarkdownLinkTargets(string(data)) {
		if target == "" ||
			strings.HasPrefix(target, "#") ||
			strings.HasPrefix(target, "http://") ||
			strings.HasPrefix(target, "https://") ||
			strings.HasPrefix(target, "mailto:") ||
			strings.HasPrefix(target, "file://") {
			continue
		}
		filePart, fragPart, _ := strings.Cut(target, "#")
		if filePart == "" {
			continue
		}
		absTarget := filepath.Join(baseDir, filepath.FromSlash(filePart))
		info, err := os.Stat(absTarget)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s contains broken relative markdown link %q: %w", rel, target, err))
			continue
		}
		if fragPart == "" || info.IsDir() {
			continue
		}
		m := mdLineAnchorRe.FindStringSubmatch(fragPart)
		if m == nil {
			continue
		}
		startLine, _ := strconv.Atoi(m[1])
		endLine := startLine
		if m[2] != "" {
			endLine, _ = strconv.Atoi(m[2])
		}
		targetBytes, rErr := os.ReadFile(absTarget)
		if rErr != nil {
			errs = append(errs, fmt.Errorf("%s link target %q unreadable: %w", rel, target, rErr))
			continue
		}
		lineCount := bytes.Count(targetBytes, []byte{'\n'})
		if len(targetBytes) > 0 && targetBytes[len(targetBytes)-1] != '\n' {
			lineCount++
		}
		if startLine < 1 || endLine < startLine || endLine > lineCount {
			errs = append(errs, fmt.Errorf("%s link %q line anchor out of range (1..%d)", rel, target, lineCount))
		}
	}
	return errors.Join(errs...)
}

func extractMarkdownLinkTargets(text string) []string {
	var targets []string
	inFence := false
	for line := range strings.SplitSeq(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		inCode := false
		for i := 0; i < len(line); i++ {
			if line[i] == '`' {
				inCode = !inCode
				continue
			}
			if inCode {
				continue
			}
			if line[i] == ']' && i+1 < len(line) && line[i+1] == '(' {
				start := i + 2
				depth := 1
				j := start
				for j < len(line) && depth > 0 {
					switch line[j] {
					case '(':
						depth++
					case ')':
						depth--
					}
					if depth > 0 {
						j++
					}
				}
				if depth == 0 && j > start {
					raw := strings.TrimSpace(line[start:j])
					raw = strings.TrimPrefix(raw, "<")
					raw = strings.TrimSuffix(raw, ">")
					if sp := strings.IndexAny(raw, " \t"); sp > 0 {
						raw = raw[:sp]
					}
					if raw != "" {
						targets = append(targets, raw)
					}
					i = j
				}
			}
		}
	}
	return targets
}

func checkCoverageGateAndHygiene(lintData, ignoreData, shData, psData []byte) error {
	if !strings.Contains(string(lintData), `version: "2"`) {
		return errors.New(".golangci.yml must specify version: \"2\"")
	}
	ignoreText := string(ignoreData)
	for _, req := range []string{"/coverage.*", "coverage.out", "internal/webui/dist/", "*.key", "*.pem", "*.seed", "*.pub", "*.fibc", "*.lucc", "*.cert.json"} {
		if !strings.Contains(ignoreText, req) {
			return fmt.Errorf(".gitignore missing required hygiene entry %q", req)
		}
	}

	shText := string(shData)
	for _, req := range []string{
		"set -euo pipefail",
		"GOTOOLCHAIN=local",
		"ensure_go_toolchain",
		"--go-only",
		"/mnt/*",
		"trap ",
		"EXIT",
		"-covermode=atomic",
		"py_compile",
		"90.0",
		"95.0",
		"t+0 > f+0",
		"internal/domain",
		"internal/artifacts",
		"internal/scheduler",
	} {
		if !strings.Contains(shText, req) {
			return fmt.Errorf("scripts/check.sh missing required gate rule %q", req)
		}
	}

	psText := string(psData)
	for _, req := range []string{
		"GOTOOLCHAIN = 'local'",
		"-GoOnly",
		"try {",
		"finally {",
		"-covermode=atomic",
		"-coverprofile ",
		"90.0",
		"95.0",
		"-le $CoverageFloor",
		"internal/domain",
		"internal/artifacts",
		"internal/scheduler",
	} {
		if !strings.Contains(psText, req) {
			return fmt.Errorf("scripts/check.ps1 missing required gate rule %q", req)
		}
	}
	return nil
}
