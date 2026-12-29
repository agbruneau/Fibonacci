package internal_test

import (
	"bytes"
	"errors"
	"fmt"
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

func fibCPURoot(t *testing.T) string {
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

// TestRepoInvariants enforces repository-wide hygiene, safety, and portability
// invariants across FibCPU/, aligned with FibGPU/ and FibCPUGPU/ (ARC-08).
func TestRepoInvariants(t *testing.T) {
	t.Parallel()
	root := fibCPURoot(t)

	t.Run("EncodingAndLF", func(t *testing.T) {
		t.Parallel()
		files := walkFibCPUFiles(t, root)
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

	t.Run("NoNeighborInternalImports", func(t *testing.T) {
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

	t.Run("NoBase10Residuals", func(t *testing.T) {
		t.Parallel()
		for _, rel := range walkFibCPUFiles(t, root) {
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

	t.Run("NoUnsafeImports", func(t *testing.T) {
		t.Parallel()
		for _, rel := range findFilesWithExt(t, root, ".go") {
			if strings.HasSuffix(rel, "_test.go") {
				continue
			}
			data, err := os.ReadFile(filepath.Join(root, rel))
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			if vErr := checkNoUnsafeImports(rel, data); vErr != nil {
				t.Error(vErr)
			}
		}
	})

	t.Run("NoUnjustifiedNolint", func(t *testing.T) {
		t.Parallel()
		for _, rel := range findFilesWithExt(t, root, ".go") {
			if rel == "internal/invariants_test.go" {
				continue
			}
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

	t.Run("ZeroCUAndNoColab", func(t *testing.T) {
		t.Parallel()
		for _, rel := range findFilesWithExt(t, root, ".go") {
			if strings.HasSuffix(rel, "_test.go") {
				continue
			}
			data, err := os.ReadFile(filepath.Join(root, rel))
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			if vErr := checkNoColabReferences(rel, data); vErr != nil {
				t.Error(vErr)
			}
		}
	})

	t.Run("MarkdownLinksValid", func(t *testing.T) {
		t.Parallel()
		for _, rel := range findFilesWithExt(t, root, ".md") {
			data, err := os.ReadFile(filepath.Join(root, rel))
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			if vErr := checkMarkdownLinks(root, rel, data); vErr != nil {
				t.Error(vErr)
			}
		}
	})

	t.Run("DockerfileMakefileLdflagsParity", func(t *testing.T) {
		t.Parallel()
		makefileData, err := os.ReadFile(filepath.Join(root, "Makefile"))
		if err != nil {
			t.Fatalf("read Makefile: %v", err)
		}
		dockerfileData, err := os.ReadFile(filepath.Join(root, "Dockerfile"))
		if err != nil {
			t.Fatalf("read Dockerfile: %v", err)
		}
		if vErr := checkDockerfileMakefileLdflagsParity(makefileData, dockerfileData); vErr != nil {
			t.Error(vErr)
		}
	})
}

// TestInvariantCheckersRejectViolations proves every invariant guard can fail
// on crafted violations (negative witness tests).
func TestInvariantCheckersRejectViolations(t *testing.T) {
	t.Parallel()

	if err := checkEncodingAndLF("bad.txt", []byte{0xEF, 0xBB, 0xBF, 'a', '\n'}); err == nil {
		t.Error("expected UTF-8 BOM rejection")
	}
	if err := checkEncodingAndLF("bad.txt", []byte{0xFF, 0xFE, 'a', '\n'}); err == nil {
		t.Error("expected UTF-16 BOM rejection")
	}
	if err := checkEncodingAndLF("bad.txt", []byte("a\r\nb\n")); err == nil {
		t.Error("expected CRLF rejection")
	}
	if err := checkEncodingAndLF("bad.txt", []byte{0xff, 0xfe, '\n'}); err == nil {
		t.Error("expected invalid UTF-8 rejection")
	}

	validPS1Header := "$ErrorActionPreference = 'Stop'\nSet-StrictMode -Version Latest\n"
	if err := checkPowerShell51("bad.ps1", []byte(validPS1Header+"# \xc3\xa9\n")); err == nil {
		t.Error("expected non-ASCII rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte("$ErrorActionPreference = 'Stop'\nWrite-Host ok\n")); err == nil {
		t.Error("expected missing Set-StrictMode rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte("Set-StrictMode -Version Latest\nWrite-Host ok\n")); err == nil {
		t.Error("expected missing ErrorActionPreference rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte(validPS1Header+"a "+string([]byte{'&', '&'})+" b\n")); err == nil {
		t.Error("expected && rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte(validPS1Header+"a "+string([]byte{'|', '|'})+" b\n")); err == nil {
		t.Error("expected || rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte(validPS1Header+"Set-"+"Content -Path a -Encoding UTF8\n")); err == nil {
		t.Error("expected Set-Content -Encoding UTF8 rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte(validPS1Header+"if ($Is"+"Windows) {}\n")); err == nil {
		t.Error("expected $IsWindows rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte(validPS1Header+"go test -coverprofile=coverage.out ./...\n")); err == nil {
		t.Error("expected -coverprofile= rejection in .ps1")
	}

	if err := checkNeighborImports("p/n.go", []byte("package p\nimport _ \"github.com/agbruneau/Fibonacci/FibGPU/internal/fibc\"\n")); err == nil {
		t.Error("expected neighbor import rejection")
	}
	if err := checkNeighborImports("p/n2.go", []byte("package p\nimport _ \"github.com/agbruneau/Fib/GPU/internal/fibc\"\n")); err == nil {
		t.Error("expected Fib/GPU neighbor import rejection")
	}
	if err := checkNeighborImports("p/n2b.go", []byte("package p\nimport _ \"github.com/agbruneau/Fib/Colab/internal/budget\"\n")); err == nil {
		t.Error("expected Fib/Colab neighbor import rejection")
	}
	if err := checkNeighborImports("p/n2c.go", []byte("package p\nimport _ \"github.com/agbruneau/Fib/Cockpit/internal/api\"\n")); err == nil {
		t.Error("expected Fib/Cockpit neighbor import rejection")
	}
	if err := checkNeighborImports("p/n3.go", []byte("package p\nimport _ \"github.com/agbruneau/Fibonacci/FibTitan/internal/fibc\"\n")); err == nil {
		t.Error("expected FibTitan neighbor import rejection")
	}
	if err := checkNeighborImports("p/n.go", []byte("package p\nimport _ \"github.com/agbruneau/Fibonacci/cockpit/internal/api\"\n")); err == nil {
		t.Error("expected cockpit import rejection")
	}

	if err := checkMarkdownLinks(t.TempDir(), "README.md", []byte("See [broken](missing-target.md).\n")); err == nil {
		t.Error("expected broken relative Markdown link rejection")
	}
	multiErr := checkMarkdownLinks(t.TempDir(), "README.md", []byte("First [a](broken1.md) and [b](broken2.md).\n"))
	if multiErr == nil || !strings.Contains(multiErr.Error(), "broken1.md") || !strings.Contains(multiErr.Error(), "broken2.md") {
		t.Errorf("expected aggregated errors mentioning both broken1.md and broken2.md, got: %v", multiErr)
	}

	for _, bad := range []string{
		"#include <flint/ra" + "dix.h>\n",
		"flag := \"--export-" + "dec\"\n",
		"field := \"mod10" + "e18\"\n",
		"field := \"top18_" + "digits\"\n",
		"fn := CrossCheck" + "LastDigits18\n",
		"fn := parseDecimal" + "BigIntContext\n",
		"fn := fib_export_" + "decimal_file\n",
		"\"mpz_get_" + "str\"\n",
		"\"fmpz_get_" + "str\"\n",
	} {
		if err := checkNoBase10Residuals("bad.go", []byte(bad)); err == nil {
			t.Errorf("expected base-10 residual rejection for %q", bad)
		}
	}

	if err := checkNoUnsafeImports("p/u.go", []byte("package p\nimport \"un"+"safe\"\nvar _ = unsafe.Sizeof(0)\n")); err == nil {
		t.Error("expected unsafe import rejection")
	}
	if err := checkNoUnsafeImports("p/u2.go", []byte("package p\nimport _ \"un"+"safe\"\n")); err == nil {
		t.Error("expected blank unsafe import rejection")
	}

	if err := checkGoComments("p/a.go", []byte("package p\n//nol"+"int\nfunc f() {}\n")); err == nil {
		t.Error("expected bare nolint rejection")
	}
	if err := checkGoComments("p/a2.go", []byte("package p\n//nol"+"int:all // reason here\nfunc f() {}\n")); err == nil {
		t.Error("expected nolint:all rejection")
	}
	if err := checkGoComments("p/b.go", []byte("package p\n//nos"+"ec\nfunc f() {}\n")); err == nil {
		t.Error("expected bare nosec rejection")
	}
	if err := checkGoComments("p/c.go", []byte("package p\n// temporary "+"workaround for broken test\nfunc f() {}\n")); err == nil {
		t.Error("expected excuse comment rejection")
	}
	if err := checkGoComments("p/d.go", []byte("package p\n// silence "+"unparam without dropping knob\nfunc f() {}\n")); err == nil {
		t.Error("expected silence unparam rejection")
	}
	if err := checkNonGoExcuseComments("scripts/bad.sh", []byte("# quick "+"hack\n")); err == nil {
		t.Error("expected script excuse comment rejection")
	}

	if err := checkNoColabReferences("p/c.go", []byte("package p\nvar x = \"--target hyb"+"rid\"\n")); err == nil {
		t.Error("expected --target hybrid rejection")
	}
	if err := checkNoColabReferences("p/c2.go", []byte("package p\nvar x = \"co"+"lab.research.google.com\"\n")); err == nil {
		t.Error("expected colab reference rejection")
	}

	sampleMakefile := []byte("LDFLAGS=-ldflags=\"-s -w \\\n" +
		"\t-X github.com/agbruneau/Fib/CPU/internal/app.Version=$(VERSION) \\\n" +
		"\t-X github.com/agbruneau/Fib/CPU/internal/app.Commit=$(COMMIT) \\\n" +
		"\t-X github.com/agbruneau/Fib/CPU/internal/app.BuildDate=$(BUILD_DATE)\"\n")
	validDockerfile := []byte("FROM --platform=$BUILDPLATFORM golang:1.26-bookworm AS builder\n" +
		"RUN go build -ldflags=\"-s -w -X github.com/agbruneau/Fib/CPU/internal/app.Version=${VERSION} " +
		"-X github.com/agbruneau/Fib/CPU/internal/app.Commit=${COMMIT} " +
		"-X github.com/agbruneau/Fib/CPU/internal/app.BuildDate=${BUILD_DATE}\" ./cmd/fibcalc\n")
	if err := checkDockerfileMakefileLdflagsParity(sampleMakefile, validDockerfile); err != nil {
		t.Errorf("expected valid Dockerfile/Makefile pair to pass STR-02 guard: %v", err)
	}
	missingSymDockerfile := []byte("FROM --platform=$BUILDPLATFORM golang:1.26-bookworm AS builder\n" +
		"RUN go build -ldflags=\"-s -w -X github.com/agbruneau/Fib/CPU/internal/app.Version=${VERSION} " +
		"-X github.com/agbruneau/Fib/CPU/internal/app.Commit=${COMMIT}\" ./cmd/fibcalc\n")
	if err := checkDockerfileMakefileLdflagsParity(sampleMakefile, missingSymDockerfile); err == nil {
		t.Error("expected missing -X symbol in Dockerfile to be rejected (STR-02)")
	}
	divergentSymDockerfile := []byte("FROM --platform=$BUILDPLATFORM golang:1.26-bookworm AS builder\n" +
		"RUN go build -ldflags=\"-s -w -X github.com/agbruneau/Fib/CPU/internal/app.Version=${VERSION} " +
		"-X github.com/agbruneau/Fib/CPU/internal/app.Commit=${COMMIT} " +
		"-X github.com/agbruneau/Fib/CPU/internal/app.BuiltAt=${BUILD_DATE}\" ./cmd/fibcalc\n")
	if err := checkDockerfileMakefileLdflagsParity(sampleMakefile, divergentSymDockerfile); err == nil {
		t.Error("expected divergent -X symbol in Dockerfile to be rejected (STR-02)")
	}
	aptGetDockerfile := append([]byte("RUN apt-get update && apt-get install -y make\n"), validDockerfile...)
	if err := checkDockerfileMakefileLdflagsParity(sampleMakefile, aptGetDockerfile); err == nil {
		t.Error("expected apt-get invocation in Dockerfile to be rejected (STR-02)")
	}
}

func walkFibCPUFiles(t *testing.T, root string) []string {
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
			if rel == ".git" || rel == "build" || rel == "dist" {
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
	if rel == "fibcalc" || strings.HasPrefix(rel, "dist/") || strings.HasPrefix(rel, "coverage.") {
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
	for _, suffix := range []string{".pgo", ".fibc", ".lucc", ".fibs", ".fibm", ".zst", ".pdf", ".png", ".ico", ".tar.gz", ".zip"} {
		if strings.HasSuffix(rel, suffix) {
			return true
		}
	}
	return false
}

func findFilesWithExt(t *testing.T, root, ext string) []string {
	t.Helper()
	var out []string
	for _, rel := range walkFibCPUFiles(t, root) {
		if strings.HasSuffix(rel, ext) {
			out = append(out, rel)
		}
	}
	return out
}

func findScriptAndConfigFiles(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	for _, rel := range walkFibCPUFiles(t, root) {
		if rel == ".golangci.yml" || rel == "Makefile" || strings.HasSuffix(rel, ".sh") || strings.HasSuffix(rel, ".ps1") || strings.HasSuffix(rel, ".env") {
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
	ps1StrictModeRe     = regexp.MustCompile(`(?m)^\s*Set-StrictMode\s+-Version\s+Latest\b`)
	ps1ErrorActionRe    = regexp.MustCompile(`(?m)^\s*\$ErrorActionPreference\s*=\s*['"]Stop['"]`)
	ps1SetContentUTF8Re = regexp.MustCompile(`(?i)\bset-content\b[^\n]*-encoding\s+['"]?utf8\b`)
	ps1IsWindowsRe      = regexp.MustCompile(`(?i)\$IsWindows\b`)
	ps1CoverProfileEqRe = regexp.MustCompile(`(?i)(?:^|\s)-coverprofile=`)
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
	if !ps1ErrorActionRe.MatchString(text) {
		return fmt.Errorf("%s missing $ErrorActionPreference = 'Stop'", rel)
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
		return fmt.Errorf("%s uses Set-Content with UTF8 encoding (writes BOM on PS 5.1)", rel)
	}
	if ps1IsWindowsRe.MatchString(text) {
		return fmt.Errorf("%s uses $IsWindows which is undefined under Set-StrictMode on PS 5.1", rel)
	}
	for line := range strings.SplitSeq(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		if ps1CoverProfileEqRe.MatchString(trimmed) {
			return fmt.Errorf("%s uses -coverprofile= (PS splits '=' arguments; use '-coverprofile <path>')", rel)
		}
	}
	return nil
}

var neighborModulePrefixes = []string{
	"github.com/agbruneau/Fib/GPU",
	"github.com/agbruneau/Fib/Colab",
	"github.com/agbruneau/Fib/Cockpit",
	"github.com/agbruneau/Fibonacci/FibTitan",
	"github.com/agbruneau/Fibonacci/FibGPU",
	"github.com/agbruneau/Fibonacci/FibCPUGPU",
	"github.com/agbruneau/Fibonacci/FibPolyglotte",
	"github.com/agbruneau/Fibonacci/cockpit",
	"github.com/agbruneau/Fibonacci/tests",
}

func checkNeighborImports(rel string, data []byte) error {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, data, parser.ImportsOnly)
	if err != nil {
		return fmt.Errorf("parse %s: %w", rel, err)
	}
	for _, imp := range file.Imports {
		pathVal, uErr := strconv.Unquote(imp.Path.Value)
		if uErr != nil {
			continue
		}
		for _, prefix := range neighborModulePrefixes {
			if pathVal == prefix || strings.HasPrefix(pathVal, prefix+"/") {
				return fmt.Errorf("%s imports neighbor module %q (violates black-box isolation)", rel, pathVal)
			}
		}
	}
	return nil
}

func checkNoUnsafeImports(rel string, data []byte) error {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, data, parser.ImportsOnly)
	if err != nil {
		return fmt.Errorf("parse %s: %w", rel, err)
	}
	for _, imp := range file.Imports {
		pathVal, uErr := strconv.Unquote(imp.Path.Value)
		if uErr != nil {
			continue
		}
		if pathVal == "unsafe" {
			return fmt.Errorf("%s imports forbidden package %q in production code", rel, "unsafe")
		}
	}
	return nil
}

var (
	nolintDirectiveRe = regexp.MustCompile(`(?i)^//\s*nol` + `int\b`)
	nosecDirectiveRe  = regexp.MustCompile(`(?i)^//\s*#?\s*nos` + `ec\b`)
	justifiedNolintRe = regexp.MustCompile(`^//\s*nol` + `int:[a-z0-9,-]+\s+//\s+\S.{8,}$`)
	justifiedNosecRe  = regexp.MustCompile(`^//\s*#?\s*nos` + `ec\s+G[0-9]{3}(?:,G[0-9]{3})*\s+(?://|--)\s+\S.{8,}$`)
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
			"silence " + "unparam",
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
			if err := validateGoCommentLine(rel, c.Text); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateGoCommentLine(rel, text string) error {
	if excusePatternRe.MatchString(text) {
		return fmt.Errorf("%s contains banned excuse/rationalization comment: %q", rel, text)
	}
	trimmed := strings.TrimSpace(text)
	lower := strings.ToLower(trimmed)
	nolintWord := "nol" + "int"
	if nolintDirectiveRe.MatchString(trimmed) {
		if strings.Contains(lower, nolintWord+":all") || !justifiedNolintRe.MatchString(trimmed) {
			return fmt.Errorf("%s contains unjustified %s directive %q", rel, nolintWord, text)
		}
	}
	if nosecDirectiveRe.MatchString(trimmed) {
		if !justifiedNosecRe.MatchString(trimmed) {
			return fmt.Errorf("%s contains unjustified %s directive %q", rel, "nos"+"ec", text)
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
		comment := line[idx:]
		if excusePatternRe.MatchString(comment) {
			return fmt.Errorf("%s contains banned excuse/rationalization comment: %q", rel, comment)
		}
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
	`fmpz_get_` + `str`,
	`decimal\.De` + `cimal`,
	`set_int_max_str_` + `digits`,
}, "|"))

func isBase10ScannedFile(rel string) bool {
	if rel == "internal/invariants_test.go" {
		return false
	}
	for _, ext := range []string{".go", ".sh", ".ps1", ".json"} {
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

var colabReferenceRe = regexp.MustCompile(`(?i)\bco` + `lab\b|--target[=\s]+hyb` + `rid\b`)

func checkNoColabReferences(rel string, data []byte) error {
	if m := colabReferenceRe.Find(data); m != nil {
		return fmt.Errorf("%s contains forbidden Colab/hybrid reference %q", rel, string(m))
	}
	return nil
}

var markdownLinkRe = regexp.MustCompile(`\]\(([^)#\s]+)(?:#[^)\s]*)?\)`)

func checkMarkdownLinks(root, rel string, data []byte) error {
	baseDir := filepath.Dir(filepath.Join(root, filepath.FromSlash(rel)))
	inFence := false
	lineNo := 0
	var errs []error
	for line := range strings.SplitSeq(string(data), "\n") {
		lineNo++
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		for _, m := range markdownLinkRe.FindAllStringSubmatch(line, -1) {
			target := m[1]
			if strings.HasPrefix(target, "http://") ||
				strings.HasPrefix(target, "https://") ||
				strings.HasPrefix(target, "mailto:") ||
				strings.HasPrefix(target, "#") {
				continue
			}
			resolved := filepath.Join(baseDir, filepath.FromSlash(target))
			if _, err := os.Stat(resolved); err != nil {
				errs = append(errs, fmt.Errorf("%s:%d broken relative Markdown link %q", rel, lineNo, target))
			}
		}
	}
	return errors.Join(errs...)
}

var (
	ldflagXSymbolRe = regexp.MustCompile(`-X\s+([A-Za-z0-9_./-]+)=`)
	dockerfileAptRe = regexp.MustCompile(`(?i)\bapt-get\b`)
)

func extractLdflagXSymbols(data []byte) []string {
	var syms []string
	for line := range strings.SplitSeq(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		for _, m := range ldflagXSymbolRe.FindAllStringSubmatch(line, -1) {
			syms = append(syms, m[1])
		}
	}
	slices.Sort(syms)
	return slices.Compact(syms)
}

// checkDockerfileMakefileLdflagsParity enforces STR-02: Dockerfile must never
// invoke apt-get and must inject the exact same -X version symbols as Makefile.
func checkDockerfileMakefileLdflagsParity(makefileData, dockerfileData []byte) error {
	for line := range strings.SplitSeq(string(dockerfileData), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		if dockerfileAptRe.MatchString(trimmed) {
			return fmt.Errorf("Dockerfile invokes apt-get in instruction %q (breaks reproducible build)", trimmed)
		}
	}

	makeSyms := extractLdflagXSymbols(makefileData)
	dockerSyms := extractLdflagXSymbols(dockerfileData)
	if len(makeSyms) < 3 {
		return fmt.Errorf("Makefile defines %d -X version symbol(s) (%v), want at least 3 (STR-02)", len(makeSyms), makeSyms)
	}
	if !slices.Equal(makeSyms, dockerSyms) {
		return fmt.Errorf("Dockerfile -X version symbols %v do not match Makefile symbols %v (STR-02)", dockerSyms, makeSyms)
	}
	return nil
}
