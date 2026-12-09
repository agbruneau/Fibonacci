package internal_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

const expectedModule = "github.com/agbruneau/Fibonacci/FibGPU"

func fibGPURoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(root, "go.mod")); statErr != nil {
		t.Fatalf("go.mod missing at %s: %v", root, statErr)
	}
	return root
}

func TestRepoInvariants(t *testing.T) {
	t.Parallel()
	root := fibGPURoot(t)

	t.Run("EncodingAndLF", func(t *testing.T) {
		t.Parallel()
		files := walkFibGPUFiles(t, root)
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
			t.Fatal("expected at least scripts/check.ps1")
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

	t.Run("NoGoRunInContracts", func(t *testing.T) {
		t.Parallel()
		contractsDir := filepath.Join(root, "contracts")
		entries, err := os.ReadDir(contractsDir)
		if err != nil {
			t.Fatalf("read contracts dir: %v", err)
		}
		foundGo := false
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
				continue
			}
			foundGo = true
			rel := filepath.Join("contracts", entry.Name())
			data, rErr := os.ReadFile(filepath.Join(root, rel))
			if rErr != nil {
				t.Fatalf("read %s: %v", rel, rErr)
			}
			if vErr := checkContractsNoGoRun(rel, data); vErr != nil {
				t.Error(vErr)
			}
		}
		if !foundGo {
			t.Fatal("expected at least one Go test file in contracts/")
		}
	})

	t.Run("NoUnjustifiedNolint", func(t *testing.T) {
		t.Parallel()
		goFiles := findFilesWithExt(t, root, ".go")
		if len(goFiles) == 0 {
			t.Fatal("no Go files found")
		}
		for _, rel := range goFiles {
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
			if vErr := checkNonGoExcuseComments(rel, data); vErr != nil {
				t.Error(vErr)
			}
		}
	})

	t.Run("SkillsHygiene", func(t *testing.T) {
		t.Parallel()
		monoSkillsJSON := filepath.Join(root, "..", ".agents", "skills.json")
		if _, err := os.Stat(monoSkillsJSON); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s must not exist (stat err=%v)", monoSkillsJSON, err)
		}
		for _, skillName := range []string{"fibgpu-verify", "colab-operator"} {
			skillPath := filepath.Join(root, ".agents", "skills", skillName, "SKILL.md")
			if _, err := os.Stat(skillPath); err != nil {
				t.Fatalf("missing required skill %s: %v", skillPath, err)
			}
		}
		skills := findNamedFiles(t, filepath.Join(root, ".agents", "skills"), "SKILL.md")
		if len(skills) == 0 {
			t.Fatal("no SKILL.md files found")
		}
		for _, absPath := range skills {
			data, err := os.ReadFile(absPath)
			if err != nil {
				t.Fatalf("read %s: %v", absPath, err)
			}
			rel, _ := filepath.Rel(root, absPath)
			if vErr := checkSkillMD(filepath.ToSlash(rel), data); vErr != nil {
				t.Error(vErr)
			}
		}
	})

	t.Run("MonorepoIsolation", func(t *testing.T) {
		t.Parallel()
		if vErr := checkMonorepoIsolation(t, root); vErr != nil {
			t.Error(vErr)
		}
	})

	t.Run("GoldenVectorsAligned", func(t *testing.T) {
		t.Parallel()
		if vErr := checkGoldenVectors(filepath.Join(root, "contracts")); vErr != nil {
			t.Error(vErr)
		}
	})

	t.Run("NoLegacyFlintTypes", func(t *testing.T) {
		t.Parallel()
		srcDir := filepath.Join(root, "engines", "cpu-flint", "src")
		entries, err := os.ReadDir(srcDir)
		if err != nil {
			t.Fatalf("read %s: %v", srcDir, err)
		}
		foundC := false
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			if !strings.HasSuffix(name, ".c") && !strings.HasSuffix(name, ".h") {
				continue
			}
			foundC = true
			rel := filepath.ToSlash(filepath.Join("engines", "cpu-flint", "src", name))
			data, rErr := os.ReadFile(filepath.Join(srcDir, name))
			if rErr != nil {
				t.Fatalf("read %s: %v", rel, rErr)
			}
			if vErr := checkNoLegacyFlintTypes(rel, data); vErr != nil {
				t.Error(vErr)
			}
		}
		if !foundC {
			t.Fatal("expected C source files in engines/cpu-flint/src")
		}
	})

	t.Run("NoBase10Residuals", func(t *testing.T) {
		t.Parallel()
		for _, rel := range walkFibGPUFiles(t, root) {
			if !isBase10ScannedFile(rel) {
				continue
			}
			data, err := os.ReadFile(filepath.Join(root, rel))
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			if vErr := checkNoBase10Residuals(rel, data); vErr != nil {
				t.Error(vErr)
			}
		}
	})
}

func TestInvariantCheckersRejectViolations(t *testing.T) {
	t.Parallel()

	if err := checkEncodingAndLF("bad.txt", []byte{0xEF, 0xBB, 0xBF, 'a', '\n'}); err == nil {
		t.Error("expected UTF-8 BOM rejection")
	}
	if err := checkEncodingAndLF("bad.txt", []byte("a\r\nb\n")); err == nil {
		t.Error("expected CRLF rejection")
	}
	if err := checkEncodingAndLF("bad.txt", []byte{0xff, 0xfe, '\n'}); err == nil {
		t.Error("expected invalid UTF-8 rejection")
	}

	if err := checkPowerShell51("bad.ps1", []byte("# \xc3\xa9\n")); err == nil {
		t.Error("expected non-ASCII rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte("a "+string([]byte{'&', '&'})+" b\n")); err == nil {
		t.Error("expected && rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte("a "+string([]byte{'|', '|'})+" b\n")); err == nil {
		t.Error("expected || rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte("Set-"+"Content -Path a -Encoding UTF8\n")); err == nil {
		t.Error("expected Set-Content -Encoding UTF8 rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte("if ($Is"+"Windows) {}\n")); err == nil {
		t.Error("expected $IsWindows rejection in .ps1")
	}

	if err := checkGoMod([]byte("module " + expectedModule + "\ngo 1.26\nrequire foo v1.0.0\n")); err == nil {
		t.Error("expected require rejection in go.mod")
	}
	if err := checkGoMod([]byte("module " + expectedModule + "\ngo 1.26\ntoolchain go1.26.11\n")); err == nil {
		t.Error("expected toolchain rejection in go.mod")
	}
	if err := checkGoMod([]byte("module " + expectedModule + "\ngo 1.26\ntool example.com/x\n")); err == nil {
		t.Error("expected tool rejection in go.mod")
	}

	badContract := []byte("package contracts_test\nimport \"os/exec\"\nfunc f() { _ = exec.Command(\"go\", \"run\", \".\") }\n")
	if err := checkContractsNoGoRun("contracts/bad_test.go", badContract); err == nil {
		t.Error("expected go run rejection in contracts")
	}

	badNolint := []byte("package p\n//nolint" + "\nfunc f() {}\n")
	if err := checkGoComments("p/a.go", badNolint); err == nil {
		t.Error("expected bare nolint rejection")
	}
	badExcuse := []byte("package p\n// temporary " + "workaround for broken test\nfunc f() {}\n")
	if err := checkGoComments("p/a.go", badExcuse); err == nil {
		t.Error("expected excuse comment rejection")
	}

	if err := checkSkillMD("SKILL.md", []byte{0xEF, 0xBB, 0xBF, '-', '-', '-', '\n', 'n', 'a', 'm', 'e', ':', ' ', 'x', '\n', 'd', 'e', 's', 'c', 'r', 'i', 'p', 't', 'i', 'o', 'n', ':', ' ', 'y', '\n', '-', '-', '-', '\n'}); err == nil {
		t.Error("expected UTF-8 BOM rejection in SKILL.md")
	}
	if err := checkSkillMD("SKILL.md", []byte("\n---\nname: x\ndescription: y\n---\n")); err == nil {
		t.Error("expected leading newline before --- rejection")
	}
	if err := checkSkillMD("SKILL.md", []byte("---\nname: x\n---\n")); err == nil {
		t.Error("expected missing description rejection")
	}

	if err := checkGoldenVectors(t.TempDir()); err == nil {
		t.Error("expected missing vectors.json rejection")
	}

	if err := checkNoLegacyFlintTypes("bad.c", []byte("void f(void) { fmpz_fib_ui(x, 10); }\n")); err == nil {
		t.Error("expected fmpz_fib_ui rejection")
	}
	if err := checkNoLegacyFlintTypes("bad.c", []byte("mpz_t a;\n")); err == nil {
		t.Error("expected mpz_t rejection")
	}
	if err := checkNoLegacyFlintTypes("bad.c", []byte("fmpz_t a;\n")); err == nil {
		t.Error("expected fmpz_t rejection")
	}

	for _, bad := range []string{
		"#include <flint/ra" + "dix.h>\n",
		"flag := \"--export-" + "dec\"\n",
		"field := \"mod10" + "e18\"\n",
		"field := \"top18_" + "digits\"\n",
		"fn := CrossCheck" + "LastDigits18\n",
		"fn := parseDecimal" + "BigIntContext\n",
		"fn := fib_export_" + "decimal_file\n",
	} {
		if err := checkNoBase10Residuals("bad.go", []byte(bad)); err == nil {
			t.Errorf("expected base-10 residual rejection for %q", bad)
		}
	}
}

func walkFibGPUFiles(t *testing.T, root string) []string {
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
			if rel == ".git" || rel == "build" {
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
	for _, suffix := range []string{".exe", ".test", ".tmp", ".prof", ".out"} {
		if strings.HasSuffix(rel, suffix) {
			return true
		}
	}
	return false
}

func isBinaryPath(rel string) bool {
	for _, suffix := range []string{".fibc", ".zst", ".png", ".ico", ".tar.gz", ".zip"} {
		if strings.HasSuffix(rel, suffix) {
			return true
		}
	}
	return false
}

func findFilesWithExt(t *testing.T, root, ext string) []string {
	t.Helper()
	var out []string
	for _, rel := range walkFibGPUFiles(t, root) {
		if strings.HasSuffix(rel, ext) {
			out = append(out, rel)
		}
	}
	return out
}

func findScriptAndConfigFiles(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	for _, rel := range walkFibGPUFiles(t, root) {
		if rel == ".golangci.yml" || rel == "Makefile" || strings.HasSuffix(rel, ".sh") || strings.HasSuffix(rel, ".ps1") {
			out = append(out, rel)
		}
	}
	return out
}

func findNamedFiles(t *testing.T, dir, targetName string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, wErr error) error {
		if wErr != nil {
			return wErr
		}
		if !d.IsDir() && d.Name() == targetName {
			out = append(out, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", dir, err)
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
	ps1SetContentUTF8Re = regexp.MustCompile(`(?i)\bset-content\b[^\n]*-encoding\s+['"]?utf8\b`)
	ps1IsWindowsRe      = regexp.MustCompile(`(?i)\$IsWindows\b`)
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
	andAnd := string([]byte{'&', '&'})
	orOr := string([]byte{'|', '|'})
	if strings.Contains(text, andAnd) {
		return fmt.Errorf("%s uses forbidden %s operator", rel, andAnd)
	}
	if strings.Contains(text, orOr) {
		return fmt.Errorf("%s uses forbidden %s operator", rel, orOr)
	}
	if ps1SetContentUTF8Re.MatchString(text) {
		return fmt.Errorf("%s uses Set-Content with UTF8 encoding (writes BOM on PS 5.1)", rel)
	}
	if ps1IsWindowsRe.MatchString(text) {
		return fmt.Errorf("%s uses $IsWindows which is undefined under Set-StrictMode on PS 5.1", rel)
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
			if len(fields) != 2 || fields[1] != "1.26" {
				return fmt.Errorf("go.mod go directive = %q, want %q", trimmed, "go 1.26")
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

func checkContractsNoGoRun(rel string, data []byte) error {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, data, 0)
	if err != nil {
		return fmt.Errorf("parse %s: %w", rel, err)
	}
	var violation error
	ast.Inspect(file, func(n ast.Node) bool {
		if violation != nil {
			return false
		}
		switch node := n.(type) {
		case *ast.BasicLit:
			if node.Kind == token.STRING {
				s := strings.ToLower(node.Value)
				if strings.Contains(s, "go run") {
					violation = fmt.Errorf("%s contains forbidden %q literal", rel, "go run")
				}
			}
		case *ast.CallExpr:
			if hasGoAndRunArgs(node) {
				violation = fmt.Errorf("%s invokes %q", rel, "go run")
			}
		}
		return true
	})
	return violation
}

func hasGoAndRunArgs(call *ast.CallExpr) bool {
	if len(call.Args) < 2 {
		return false
	}
	for i := 0; i < len(call.Args)-1; i++ {
		lit0, ok0 := call.Args[i].(*ast.BasicLit)
		lit1, ok1 := call.Args[i+1].(*ast.BasicLit)
		if ok0 && ok1 && lit0.Value == `"go"` && lit1.Value == `"run"` {
			return true
		}
	}
	return false
}

var (
	justifiedNolintRe = regexp.MustCompile(`^//\s*nolint:[a-z0-9,-]+\s+//\s+\S.{8,}$`)
	justifiedNosecRe  = regexp.MustCompile(`^(?://|#)\s*nosec\s+G[0-9]{3}(?:,G[0-9]{3})*\s+(?://|--)\s+\S.{8,}$`)
	excusePatternRe   = regexp.MustCompile(`(?i)\b(` +
		strings.Join([]string{
			"temporary " + "workaround",
			"quick " + "hack",
			"hack to " + "make",
			"just to " + "pass",
			"skip for " + "now",
			"too hard " + "to",
			"not worth " + "fixing",
			"todo: fix " + "later",
			"applied " + "learnings",
			"silence " + "linter",
		}, "|") + `)\b`)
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

func checkNonGoExcuseComments(rel string, data []byte) error {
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
		return fmt.Errorf("%s contains banned excuse/rationalization comment: %q", rel, text)
	}
	lower := strings.ToLower(text)
	nolintWord := "nol" + "int"
	nosecWord := "nos" + "ec"
	if strings.Contains(lower, nolintWord) {
		if strings.Contains(lower, nolintWord+":all") || !justifiedNolintRe.MatchString(strings.TrimSpace(text)) {
			return fmt.Errorf("%s contains unjustified %s directive %q", rel, nolintWord, text)
		}
	}
	if strings.Contains(lower, nosecWord) {
		if !justifiedNosecRe.MatchString(strings.TrimSpace(text)) {
			return fmt.Errorf("%s contains unjustified %s directive %q", rel, nosecWord, text)
		}
	}
	return nil
}

func checkSkillMD(rel string, data []byte) error {
	if err := checkEncodingAndLF(rel, data); err != nil {
		return err
	}
	s := string(data)
	if !strings.HasPrefix(s, "---\n") {
		return fmt.Errorf("%s must begin at byte 0 with ---\\n", rel)
	}
	rest := s[len("---\n"):]
	endIdx := strings.Index(rest, "\n---\n")
	if endIdx < 0 {
		return fmt.Errorf("%s missing closing YAML frontmatter --- delimiter", rel)
	}
	frontmatter := rest[:endIdx]
	var hasName, hasDesc bool
	for line := range strings.SplitSeq(frontmatter, "\n") {
		if val, ok := strings.CutPrefix(line, "name:"); ok && strings.TrimSpace(val) != "" {
			hasName = true
		}
		if val, ok := strings.CutPrefix(line, "description:"); ok && strings.TrimSpace(val) != "" {
			hasDesc = true
		}
	}
	if !hasName || !hasDesc {
		return fmt.Errorf("%s YAML frontmatter must define non-empty name and description", rel)
	}
	return nil
}

func checkMonorepoIsolation(t *testing.T, root string) error {
	t.Helper()
	parent := filepath.Dir(root)
	for _, neighbor := range []string{"FibCPU", "FibPolyglotte"} {
		if _, err := os.Stat(filepath.Join(parent, neighbor)); err != nil {
			return fmt.Errorf("neighbor directory %s missing: %w", neighbor, err)
		}
	}
	cmd := exec.CommandContext(t.Context(), "git", "status", "--porcelain", "--", "../FibCPU", "../FibPolyglotte")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git status neighbor check failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	if strings.TrimSpace(string(out)) != "" {
		return fmt.Errorf("monorepo isolation violation in neighbor projects:\n%s", string(out))
	}
	return nil
}

func checkGoldenVectors(contractsDir string) error {
	expectedFiles := map[string]bool{
		"fib_0.fibc":  true,
		"fib_1.fibc":  true,
		"fib_2.fibc":  true,
		"fib_10.fibc": true,
		"fib_93.fibc": true,
		"fib_94.fibc": true,
	}

	entries, err := os.ReadDir(contractsDir)
	if err != nil {
		return fmt.Errorf("read %s: %w", contractsDir, err)
	}
	foundFiles := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".fibc") {
			continue
		}
		if !expectedFiles[entry.Name()] {
			return fmt.Errorf("unexpected golden vector %s in %s", entry.Name(), contractsDir)
		}
		foundFiles++
	}
	if foundFiles != len(expectedFiles) {
		return fmt.Errorf("expected %d .fibc files in %s, found %d", len(expectedFiles), contractsDir, foundFiles)
	}

	rawJSON, err := os.ReadFile(filepath.Join(contractsDir, "vectors.json"))
	if err != nil {
		return fmt.Errorf("read vectors.json: %w", err)
	}
	var vectors []struct {
		File    string `json:"file"`
		ByteLen int    `json:"byte_len"`
		SHA256  string `json:"sha256"`
	}
	if uErr := json.Unmarshal(rawJSON, &vectors); uErr != nil {
		return fmt.Errorf("parse vectors.json: %w", uErr)
	}
	if len(vectors) != len(expectedFiles) {
		return fmt.Errorf("vectors.json count = %d, want %d", len(vectors), len(expectedFiles))
	}

	seen := make(map[string]bool, len(expectedFiles))
	for _, vec := range vectors {
		if !expectedFiles[vec.File] || seen[vec.File] {
			return fmt.Errorf("vectors.json invalid or duplicate entry %q", vec.File)
		}
		seen[vec.File] = true
		data, rErr := os.ReadFile(filepath.Join(contractsDir, vec.File))
		if rErr != nil {
			return fmt.Errorf("read vector %s: %w", vec.File, rErr)
		}
		if len(data) != vec.ByteLen {
			return fmt.Errorf("vector %s byte_len = %d, want %d", vec.File, len(data), vec.ByteLen)
		}
		sum := sha256.Sum256(data)
		gotHex := hex.EncodeToString(sum[:])
		if gotHex != vec.SHA256 {
			return fmt.Errorf("vector %s sha256 = %s, want %s", vec.File, gotHex, vec.SHA256)
		}
	}
	return nil
}

var legacyFlintTypeRe = regexp.MustCompile(`\b(fmpz_fib_ui|mpz_t|fmpz_t)\b`)

func checkNoLegacyFlintTypes(rel string, data []byte) error {
	if m := legacyFlintTypeRe.Find(data); m != nil {
		return fmt.Errorf("%s uses forbidden legacy FLINT/GMP symbol %q (must use flint_mpn_* and mp_ptr)", rel, string(m))
	}
	return nil
}

var base10ResidualRe = regexp.MustCompile(strings.Join([]string{
	`flint/ra` + `dix\.h`,
	`--export-` + `dec`,
	`fib_export_` + `decimal_file`,
	`mod10` + `e18`,
	`top18_` + `digits`,
	`CrossCheck` + `LastDigits18`,
	`parseDecimal` + `BigInt`,
	`formatSmall` + `Top18`,
	`top18_exact_` + `division_fallback`,
	`mpz_get_` + `str`,
}, "|"))

func isBase10ScannedFile(rel string) bool {
	if rel == "internal/invariants_test.go" {
		return false
	}
	for _, ext := range []string{".go", ".c", ".h", ".cu", ".cuh", ".hpp", ".cpp", ".sh", ".ps1", ".json"} {
		if strings.HasSuffix(rel, ext) {
			return true
		}
	}
	return strings.HasSuffix(rel, "Makefile")
}

func checkNoBase10Residuals(rel string, data []byte) error {
	if m := base10ResidualRe.Find(data); m != nil {
		return fmt.Errorf("%s contains forbidden base-10 residual %q", rel, string(m))
	}
	return nil
}
