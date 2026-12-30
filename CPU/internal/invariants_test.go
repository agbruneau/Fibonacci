package internal_test

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

const minModuleSymbols = 20

func TestRepoInvariants(t *testing.T) {
	root := findRepoRoot(t)

	t.Run("EncodingAndLF", func(t *testing.T) {
		assertNoViolations(t, checkEncodingAndLF(root))
	})
	t.Run("PowerShell51Rules", func(t *testing.T) {
		assertNoViolations(t, checkPowerShell51Rules(root))
	})
	t.Run("NoUnsafeImports", func(t *testing.T) {
		assertNoViolations(t, checkNoUnsafeImports(root))
	})
	t.Run("NoLinkname", func(t *testing.T) {
		assertNoViolations(t, checkNoLinkname(root))
	})
	t.Run("NoNolintOrNosec", func(t *testing.T) {
		assertNoViolations(t, checkNoNolintOrNosec(root))
	})
	t.Run("NoBusinessInitAndGlobalSync", func(t *testing.T) {
		assertNoViolations(t, checkNoBusinessInitAndGlobalSync(root))
	})
	t.Run("NoReadMemStats", func(t *testing.T) {
		assertNoViolations(t, checkNoReadMemStats(root))
	})
	t.Run("NoBase10OnBigResults", func(t *testing.T) {
		assertNoViolations(t, checkNoBase10OnBigResults(root))
	})
	t.Run("DockerfileMakefileLdflagsParity", func(t *testing.T) {
		assertNoViolations(t, checkDockerfileMakefileLdflagsParity(root))
	})
	t.Run("ZeroAVX512ZMM", func(t *testing.T) {
		assertNoViolations(t, checkZeroAVX512ZMM(t, root))
	})
	t.Run("DependencyCeiling", func(t *testing.T) {
		assertNoViolations(t, checkDependencyCeiling(root))
	})
}

func assertNoViolations(t *testing.T, violations []string) {
	t.Helper()
	if len(violations) > 0 {
		t.Fatalf("invariant violations:\n%s", strings.Join(violations, "\n"))
	}
}

func TestInvariantCheckersRejectViolations(t *testing.T) {
	t.Run("EncodingAndLF", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, dir, "ok.go", []byte("package ok\n"))
		if got := checkEncodingAndLF(dir); len(got) != 0 {
			t.Fatalf("expected clean UTF-8 LF file to pass, got %v", got)
		}

		writeTestFile(t, dir, "crlf.go", []byte("package bad\r\n"))
		if got := checkEncodingAndLF(dir); len(got) == 0 {
			t.Fatal("expected CRLF violation")
		}

		bomDir := t.TempDir()
		writeTestFile(t, bomDir, "bom.go", append([]byte{0xEF, 0xBB, 0xBF}, []byte("package bad\n")...))
		if got := checkEncodingAndLF(bomDir); len(got) == 0 {
			t.Fatal("expected UTF-8 BOM violation")
		}
	})

	t.Run("PowerShell51Rules", func(t *testing.T) {
		dir := t.TempDir()
		cleanPS := strings.Join([]string{
			"# comment with ?? && || ?. -Parallel",
			"<# block ?? && || ?. -Parallel #>",
			"$a = 'literal ?? && || ?. -Parallel'",
			"$b = \"double ?? && || ?. -Parallel\"",
			"Write-Host $a $b",
			"",
		}, "\n")
		writeTestFile(t, dir, "scripts/clean.ps1", []byte(cleanPS))
		if got := checkPowerShell51Rules(dir); len(got) != 0 {
			t.Fatalf("expected clean PS 5.1 script to pass, got %v", got)
		}

		for _, snippet := range []string{
			"$x = $y ?? 'z'\n",
			"$x ??= 'z'\n",
			"$x = $y?.Prop\n",
			"cmd1 && cmd2\n",
			"cmd1 || cmd2\n",
			"ForEach-Object -Parallel {}\n",
		} {
			badDir := t.TempDir()
			writeTestFile(t, badDir, "scripts/bad.ps1", []byte(snippet))
			if got := checkPowerShell51Rules(badDir); len(got) == 0 {
				t.Fatalf("expected PS 5.1 violation for %q", snippet)
			}
		}
	})

	t.Run("NoUnsafeImports", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, dir, "bad_test.go", []byte("package p\nimport \"unsafe\"\nvar _ = unsafe.Sizeof(0)\n"))
		if got := checkNoUnsafeImports(dir); len(got) == 0 {
			t.Fatal("expected unsafe import violation")
		}
	})

	t.Run("NoLinkname", func(t *testing.T) {
		dir := t.TempDir()
		linkDir := "//go:" + "linkname foo bar"
		writeTestFile(t, dir, "bad.go", []byte("package p\n"+linkDir+"\n"))
		if got := checkNoLinkname(dir); len(got) == 0 {
			t.Fatal("expected go:linkname violation in .go")
		}

		asmDir := t.TempDir()
		writeTestFile(t, asmDir, "bad.s", []byte("  "+linkDir+"\n"))
		if got := checkNoLinkname(asmDir); len(got) == 0 {
			t.Fatal("expected go:linkname violation in .s")
		}
	})

	t.Run("NoNolintOrNosec", func(t *testing.T) {
		nolintWord := "nol" + "int"
		nosecWord := "nos" + "ec"

		cleanDir := t.TempDir()
		cleanSrc := "package p\nvar s1 = \"//" + nolintWord + ":gocyclo\"\nvar s2 = \"#" + nosecWord + " G115\"\n"
		writeTestFile(t, cleanDir, "lit.go", []byte(cleanSrc))
		if got := checkNoNolintOrNosec(cleanDir); len(got) != 0 {
			t.Fatalf("expected string literals to be ignored by AST comment check, got %v", got)
		}

		nolintDir := t.TempDir()
		writeTestFile(t, nolintDir, "bad.go", []byte("package p\n//"+nolintWord+":gocyclo\nfunc f() {}\n"))
		if got := checkNoNolintOrNosec(nolintDir); len(got) == 0 {
			t.Fatal("expected nolint comment violation in .go")
		}

		nosecDir := t.TempDir()
		writeTestFile(t, nosecDir, "bad_test.go", []byte("package p\n// #"+nosecWord+" G115\nfunc f() {}\n"))
		if got := checkNoNolintOrNosec(nosecDir); len(got) == 0 {
			t.Fatal("expected nosec comment violation in _test.go")
		}

		asmDir := t.TempDir()
		writeTestFile(t, asmDir, "bad.s", []byte("// #"+nosecWord+" G115\n"))
		if got := checkNoNolintOrNosec(asmDir); len(got) == 0 {
			t.Fatal("expected nosec comment violation in .s")
		}
	})

	t.Run("NoBusinessInitAndGlobalSync", func(t *testing.T) {
		allowDir := t.TempDir()
		writeTestFile(t, allowDir, "internal/fib/gc.go", []byte("package fib\nimport \"sync\"\nvar gcGlobalMu sync.Mutex\n"))
		writeTestFile(t, allowDir, "internal/cert/binet.go", []byte("package cert\nimport \"sync\"\nvar getBinetConstants = sync.OnceValue(func() int { return 1 })\n"))
		if got := checkNoBusinessInitAndGlobalSync(allowDir); len(got) != 0 {
			t.Fatalf("expected allowlisted globals to pass, got %v", got)
		}

		for _, tc := range []struct {
			rel string
			src string
		}{
			{"internal/arith/init.go", "package arith\nfunc init() {}\n"},
			{"internal/arith/mu.go", "package arith\nimport s \"sync\"\nvar badMu s.Mutex\n"},
			{"internal/arith/atom.go", "package arith\nimport a \"sync/atomic\"\nvar badCnt a.Int64\n"},
			{"internal/arith/ch.go", "package arith\nvar badCh = make(chan int)\n"},
			{"internal/fib/other.go", "package fib\nimport \"sync\"\nvar otherMu sync.Mutex\n"},
		} {
			badDir := t.TempDir()
			writeTestFile(t, badDir, tc.rel, []byte(tc.src))
			if got := checkNoBusinessInitAndGlobalSync(badDir); len(got) == 0 {
				t.Fatalf("expected init/global-sync violation for %s", tc.rel)
			}
		}
	})

	t.Run("NoReadMemStats", func(t *testing.T) {
		cleanDir := t.TempDir()
		writeTestFile(t, cleanDir, "ok.go", []byte("package p\nimport \"runtime/metrics\"\nvar _ = metrics.All\n"))
		if got := checkNoReadMemStats(cleanDir); len(got) != 0 {
			t.Fatalf("expected runtime/metrics to pass, got %v", got)
		}

		badDir := t.TempDir()
		writeTestFile(t, badDir, "bad.go", []byte("package p\nimport rt \"runtime\"\nfunc f() { var m rt.MemStats; rt.ReadMemStats(&m) }\n"))
		if got := checkNoReadMemStats(badDir); len(got) == 0 {
			t.Fatal("expected ReadMemStats violation")
		}
	})

	t.Run("NoBase10OnBigResults", func(t *testing.T) {
		cleanDir := t.TempDir()
		writeTestFile(t, cleanDir, "internal/fibc/sci_fallback.go", []byte("package fibc\nimport \"math/big\"\nfunc fmtFallback(x *big.Int) string { return x.Text(10) }\n"))
		writeTestFile(t, cleanDir, "cmd/generate-golden/main.go", []byte("package main\nimport \"math/big\"\nfunc main() { _ = big.NewInt(1).Text(10) }\n"))
		if got := checkNoBase10OnBigResults(cleanDir); len(got) != 0 {
			t.Fatalf("expected allowed math/big locations to pass, got %v", got)
		}

		for _, tc := range []struct {
			rel string
			src string
		}{
			{"internal/arith/bad.go", "package arith\nimport \"math/big\"\nvar _ = big.NewInt(1)\n"},
			{"internal/fib/bad.go", "package fib\nimport \"math/big\"\nvar _ = big.NewInt(1)\n"},
			{"internal/cli/bad.go", "package cli\nimport \"math/big\"\nvar _ = big.NewInt(1)\n"},
			{"cmd/fibcalc/bad.go", "package main\nimport \"math/big\"\nvar _ = big.NewInt(1)\n"},
			{"internal/fibc/other.go", "package fibc\nimport \"math/big\"\nvar _ = big.NewInt(1)\n"},
			{"internal/fibc/sci_fallback.go", "package fibc\nimport \"math/big\"\nfunc Exported(x *big.Int) {}\n"},
			{"internal/cert/bad.go", "package cert\nimport \"math/big\"\nfunc f(x *big.Int) string { return x.Text(10) }\n"},
			{"internal/cert/bad2.go", "package cert\nimport \"math/big\"\nfunc f(x *big.Int) []byte { return x.Append(nil, 10) }\n"},
		} {
			badDir := t.TempDir()
			writeTestFile(t, badDir, tc.rel, []byte(tc.src))
			if got := checkNoBase10OnBigResults(badDir); len(got) == 0 {
				t.Fatalf("expected math/big or base-10 violation for %s", tc.rel)
			}
		}
	})

	t.Run("DockerfileMakefileLdflagsParity", func(t *testing.T) {
		mkGood := "BUILD_FLAGS=-ldflags=\"-s -w -X main.Version=1 -X main.Commit=2 -X main.BuildDate=3\"\nbuild:\n\tgo build $(BUILD_FLAGS) -pgo=auto -trimpath ./cmd/fibcalc\n"
		dkGood := "RUN go build -pgo=auto -trimpath -ldflags=\"-s -w -X main.Version=${V} -X main.Commit=${C} -X main.BuildDate=${D}\" ./cmd/fibcalc\n"

		dir := t.TempDir()
		writeTestFile(t, dir, "Makefile", []byte(mkGood))
		writeTestFile(t, dir, "Dockerfile", []byte(dkGood))
		if got := checkDockerfileMakefileLdflagsParity(dir); len(got) != 0 {
			t.Fatalf("expected matching ldflags to pass, got %v", got)
		}

		badDir := t.TempDir()
		writeTestFile(t, badDir, "Makefile", []byte(mkGood))
		writeTestFile(t, badDir, "Dockerfile", []byte("RUN go build -pgo=auto -trimpath -ldflags=\"-X main.Version=1 -X main.Extra=x\" ./cmd/fibcalc\n"))
		if got := checkDockerfileMakefileLdflagsParity(badDir); len(got) == 0 {
			t.Fatal("expected ldflags parity violation")
		}
	})

	t.Run("ZeroAVX512ZMM", func(t *testing.T) {
		synthetic := []string{
			"TEXT github.com/agbruneau/Fib/CPU/internal/arith.proto04Witness(SB) C:/synthetic.go",
			"  synthetic.go:1\t0x1000\t62f1fd4858c1\tVADDPD Z1, Z0, Z0 // vaddpd %zmm1,%zmm0,%zmm0",
			"  synthetic.go:2\t0x1006\t62f1fe486f08\tVMOVDQU64 0(AX), Z1 // vmovdqu64 (%rax),%zmm1",
			"  synthetic.go:3\t0x100c\t4801c3\tADDQ AX, BX // add %rax,%rbx",
			"  synthetic.go:4\t0x100f\tc5f877\tVZEROUPPER // vzeroupper",
			"  synthetic.go:5\t0x1012\tc5fd58c1\tVADDPD Y1, Y0, Y0 // vaddpd %ymm1,%ymm0,%ymm0",
			"  synthetic.go:6\t0x1016\t660f58c1\tADDPD X1, X0 // addpd %xmm1,%xmm0",
		}
		syms, hits := scanObjdumpForZMM(synthetic)
		if syms != 1 || len(hits) != 2 {
			t.Fatalf("PROTO-04 GNU+Plan9 witness failed: syms=%d hits=%d (%v)", syms, len(hits), hits)
		}

		plan9Only := []string{
			"TEXT github.com/agbruneau/Fib/CPU/internal/arith.proto04Plan9(SB) C:/synthetic.go",
			"  synthetic.go:1\t0x1000\t62f1fe486f08\tVMOVDQU64 0(AX), Z31",
			"  synthetic.go:2\t0x1006\t62f1fd4858c1\tZero // non-register",
		}
		pSyms, pHits := scanObjdumpForZMM(plan9Only)
		if pSyms != 1 || len(pHits) != 1 {
			t.Fatalf("PROTO-04 Plan9-only witness failed: syms=%d hits=%d (%v)", pSyms, len(pHits), pHits)
		}

		if runtime.GOARCH == "amd64" {
			root := findRepoRoot(t)
			binPath := filepath.Join(t.TempDir(), "fibcalc-witness")
			if runtime.GOOS == "windows" {
				binPath += ".exe"
			}
			buildCmd := exec.CommandContext(t.Context(), "go", "build", "-o", binPath, "./cmd/fibcalc")
			buildCmd.Dir = root
			if out, err := buildCmd.CombinedOutput(); err != nil {
				t.Fatalf("build witness binary: %v\n%s", err, out)
			}
			objCmd := exec.CommandContext(t.Context(), "go", "tool", "objdump", "-gnu", "-s", "AVX512|avx512|ieeeCLMUL", binPath)
			objOut, err := objCmd.CombinedOutput()
			if err != nil {
				t.Fatalf("objdump stdlib witness: %v\n%s", err, objOut)
			}
			wSyms, wHits := scanObjdumpForZMM(strings.Split(string(objOut), "\n"))
			if wSyms < 1 || len(wHits) < 1 {
				t.Fatalf("stdlib AVX512 real binary witness failed: syms=%d hits=%d", wSyms, len(wHits))
			}
		}
	})

	t.Run("DependencyCeiling", func(t *testing.T) {
		goodMod := "module github.com/agbruneau/Fib/CPU\n\ngo 1.26.1\n\nrequire (\n\tgolang.org/x/sync v0.22.0\n\tgolang.org/x/sys v0.47.0\n\tpgregory.net/rapid v1.3.0\n)\n"
		dir := t.TempDir()
		writeTestFile(t, dir, "go.mod", []byte(goodMod))
		if got := checkDependencyCeiling(dir); len(got) != 0 {
			t.Fatalf("expected valid go.mod to pass, got %v", got)
		}

		for _, badMod := range []string{
			goodMod + "toolchain go1.26.1\n",
			goodMod + "require github.com/charmbracelet/bubbletea v1.0.0\n",
			goodMod + "require github.com/shirou/gopsutil/v4 v4.0.0 // indirect\n",
			goodMod + "require github.com/ncw/gmp v1.0.0\n",
			goodMod + "require github.com/example/extra v1.0.0\n",
		} {
			badDir := t.TempDir()
			writeTestFile(t, badDir, "go.mod", []byte(badMod))
			if got := checkDependencyCeiling(badDir); len(got) == 0 {
				t.Fatalf("expected go.mod violation for:\n%s", badMod)
			}
		}
	})

	t.Run("MarkdownLinksValid", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, dir, "README.md", []byte("# Overview\n\nSee [self](#overview) and [arch](docs/ARCH.md#design-notes).\n\n```md\n[ignored](does-not-exist.md)\n```\n"))
		writeTestFile(t, dir, "docs/ARCH.md", []byte("# Architecture\n\n## Design Notes\n"))
		writeTestFile(t, dir, "docs/adr/0015-perf-audit-2026-12-decisions.md", []byte("See [audit](../../internal/audit_ids_test.go).\n"))
		if got := checkMarkdownLinksValid(dir); len(got) != 0 {
			t.Fatalf("expected valid markdown links + allowlisted ADR link to pass, got %v", got)
		}

		missingFileDir := t.TempDir()
		writeTestFile(t, missingFileDir, "broken.md", []byte("See [missing](missing_target.md).\n"))
		if got := checkMarkdownLinksValid(missingFileDir); len(got) == 0 {
			t.Fatal("expected missing markdown link target violation")
		}

		missingAnchorDir := t.TempDir()
		writeTestFile(t, missingAnchorDir, "README.md", []byte("# Overview\n"))
		writeTestFile(t, missingAnchorDir, "broken.md", []byte("See [bad](README.md#missing-anchor).\n"))
		if got := checkMarkdownLinksValid(missingAnchorDir); len(got) == 0 {
			t.Fatal("expected missing markdown anchor violation")
		}

		otherAdrDir := t.TempDir()
		writeTestFile(t, otherAdrDir, "docs/adr/0099-other.md", []byte("See [missing](../../internal/audit_ids_test.go).\n"))
		if got := checkMarkdownLinksValid(otherAdrDir); len(got) == 0 {
			t.Fatal("expected non-allowlisted ADR broken link violation")
		}
	})
}

func writeTestFile(t *testing.T, root, rel string, data []byte) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, data, 0o600); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func walkRepoFiles(rootDir string, fn func(rel string, path string) error) error {
	return filepath.WalkDir(rootDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		name := d.Name()
		if d.IsDir() {
			if name == ".git" || name == "build" || name == "dist" || name == ".understand-anything" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(rootDir, path)
		if err != nil {
			return err
		}
		return fn(filepath.ToSlash(rel), path)
	})
}

func isTextCheckTarget(rel string) bool {
	base := filepath.Base(rel)
	switch filepath.Ext(base) {
	case ".pgo", ".png", ".ico":
		return false
	case ".go", ".s", ".md", ".yml", ".yaml", ".sh", ".ps1":
		return true
	}
	switch base {
	case "Makefile", "Dockerfile", "tools.env", ".gitattributes", ".gitignore", ".dockerignore", "LICENSE", "NOTICE", "go.mod", "go.sum":
		return true
	}
	return false
}

func checkEncodingAndLF(rootDir string) []string {
	var violations []string
	utf8BOM := []byte{0xEF, 0xBB, 0xBF}
	err := walkRepoFiles(rootDir, func(rel, path string) error {
		if !isTextCheckTarget(rel) {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		if bytes.HasPrefix(data, utf8BOM) {
			violations = append(violations, fmt.Sprintf("%s: UTF-8 BOM is forbidden", rel))
		}
		if !utf8.Valid(data) {
			violations = append(violations, fmt.Sprintf("%s: invalid UTF-8", rel))
		}
		if idx := bytes.IndexByte(data, '\r'); idx >= 0 {
			line := 1 + bytes.Count(data[:idx], []byte{'\n'})
			violations = append(violations, fmt.Sprintf("%s:%d: CR (\\r) line ending is forbidden", rel, line))
		}
		return nil
	})
	if err != nil {
		violations = append(violations, fmt.Sprintf("walk error: %v", err))
	}
	return violations
}

var (
	rePS7Ops      = regexp.MustCompile(`\?\?=|\?\?|\?\.|&&|\|\|`)
	rePS7Parallel = regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9_])-parallel\b`)
)

func checkPowerShell51Rules(rootDir string) []string {
	var violations []string
	err := walkRepoFiles(rootDir, func(rel, path string) error {
		if filepath.Ext(rel) != ".ps1" {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		codeOnly := stripPSCommentsAndStrings(string(data))
		for _, loc := range rePS7Ops.FindAllStringIndex(codeOnly, -1) {
			line := 1 + strings.Count(codeOnly[:loc[0]], "\n")
			violations = append(violations, fmt.Sprintf("%s:%d: PowerShell 7+ operator %q forbidden under PS 5.1", rel, line, codeOnly[loc[0]:loc[1]]))
		}
		for _, loc := range rePS7Parallel.FindAllStringIndex(codeOnly, -1) {
			line := 1 + strings.Count(codeOnly[:loc[0]], "\n")
			violations = append(violations, fmt.Sprintf("%s:%d: PowerShell 7+ -Parallel forbidden under PS 5.1", rel, line))
		}
		return nil
	})
	if err != nil {
		violations = append(violations, fmt.Sprintf("walk error: %v", err))
	}
	return violations
}

func stripPSCommentsAndStrings(src string) string {
	var b strings.Builder
	b.Grow(len(src))
	const (
		stateCode = iota
		stateLineComment
		stateBlockComment
		stateSingleQuote
		stateDoubleQuote
	)
	state := stateCode
	for i := 0; i < len(src); i++ {
		ch := src[i]
		switch state {
		case stateCode:
			switch {
			case ch == '<' && i+1 < len(src) && src[i+1] == '#':
				state = stateBlockComment
				b.WriteString("  ")
				i++
			case ch == '#':
				state = stateLineComment
				b.WriteByte(' ')
			case ch == '\'':
				state = stateSingleQuote
				b.WriteByte(' ')
			case ch == '"':
				state = stateDoubleQuote
				b.WriteByte(' ')
			default:
				b.WriteByte(ch)
			}
		case stateLineComment:
			if ch == '\n' {
				state = stateCode
				b.WriteByte('\n')
			} else {
				b.WriteByte(' ')
			}
		case stateBlockComment:
			switch {
			case ch == '#' && i+1 < len(src) && src[i+1] == '>':
				state = stateCode
				b.WriteString("  ")
				i++
			case ch == '\n':
				b.WriteByte('\n')
			default:
				b.WriteByte(' ')
			}
		case stateSingleQuote:
			switch ch {
			case '\'':
				if i+1 < len(src) && src[i+1] == '\'' {
					b.WriteString("  ")
					i++
				} else {
					state = stateCode
					b.WriteByte(' ')
				}
			case '\n':
				b.WriteByte('\n')
			default:
				b.WriteByte(' ')
			}
		case stateDoubleQuote:
			switch {
			case ch == '`' && i+1 < len(src):
				if src[i+1] == '\n' {
					b.WriteString(" \n")
				} else {
					b.WriteString("  ")
				}
				i++
			case ch == '"':
				state = stateCode
				b.WriteByte(' ')
			case ch == '\n':
				b.WriteByte('\n')
			default:
				b.WriteByte(' ')
			}
		}
	}
	return b.String()
}

func checkNoUnsafeImports(rootDir string) []string {
	var violations []string
	fset := token.NewFileSet()
	err := walkRepoFiles(rootDir, func(rel, path string) error {
		if filepath.Ext(rel) != ".go" {
			return nil
		}
		f, parseErr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if parseErr != nil {
			return parseErr
		}
		for _, imp := range f.Imports {
			if strings.Trim(imp.Path.Value, `"`) == "unsafe" {
				pos := fset.Position(imp.Pos())
				violations = append(violations, fmt.Sprintf("%s:%d: unsafe import is forbidden", rel, pos.Line))
			}
		}
		return nil
	})
	if err != nil {
		violations = append(violations, fmt.Sprintf("walk error: %v", err))
	}
	return violations
}

var reLinkname = regexp.MustCompile("(?m)^[ \\t]*//go:" + "linkname\\b")

func checkNoLinkname(rootDir string) []string {
	var violations []string
	err := walkRepoFiles(rootDir, func(rel, path string) error {
		ext := filepath.Ext(rel)
		if ext != ".go" && ext != ".s" {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		for _, loc := range reLinkname.FindAllIndex(data, -1) {
			line := 1 + bytes.Count(data[:loc[0]], []byte{'\n'})
			violations = append(violations, fmt.Sprintf("%s:%d: go:linkname directive is forbidden", rel, line))
		}
		return nil
	})
	if err != nil {
		violations = append(violations, fmt.Sprintf("walk error: %v", err))
	}
	return violations
}

var (
	reNolint = regexp.MustCompile("(?i)(?://|/\\*)\\s*nol" + "int\\b")
	reNosec  = regexp.MustCompile("(?i)#\\s*nos" + "ec\\b")
)

func checkNoNolintOrNosec(rootDir string) []string {
	var violations []string
	fset := token.NewFileSet()
	err := walkRepoFiles(rootDir, func(rel, path string) error {
		switch filepath.Ext(rel) {
		case ".go":
			f, parseErr := parser.ParseFile(fset, path, nil, parser.ParseComments)
			if parseErr != nil {
				return parseErr
			}
			for _, cg := range f.Comments {
				for _, c := range cg.List {
					if reNolint.MatchString(c.Text) || reNosec.MatchString(c.Text) {
						pos := fset.Position(c.Pos())
						violations = append(violations, fmt.Sprintf("%s:%d: linter suppression comment is forbidden", rel, pos.Line))
					}
				}
			}
		case ".s":
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}
			for i, line := range strings.Split(string(data), "\n") {
				if idx := strings.Index(line, "//"); idx >= 0 {
					comment := line[idx:]
					if reNolint.MatchString(comment) || reNosec.MatchString(comment) {
						violations = append(violations, fmt.Sprintf("%s:%d: linter suppression comment is forbidden", rel, i+1))
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		violations = append(violations, fmt.Sprintf("walk error: %v", err))
	}
	return violations
}

var forbiddenSyncSelectors = map[string]struct{}{
	"Pool":      {},
	"Mutex":     {},
	"RWMutex":   {},
	"Once":      {},
	"OnceValue": {},
	"OnceFunc":  {},
	"Map":       {},
	"Cond":      {},
	"WaitGroup": {},
}

func checkNoBusinessInitAndGlobalSync(rootDir string) []string {
	var violations []string
	fset := token.NewFileSet()
	err := walkRepoFiles(rootDir, func(rel, path string) error {
		if filepath.Ext(rel) != ".go" || strings.HasSuffix(rel, "_test.go") {
			return nil
		}
		f, parseErr := parser.ParseFile(fset, path, nil, 0)
		if parseErr != nil {
			return parseErr
		}
		pkgRel := filepath.ToSlash(filepath.Dir(rel))
		syncAliases, atomicAliases := collectSyncAliases(f)

		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil && d.Name.Name == "init" {
					pos := fset.Position(d.Pos())
					violations = append(violations, fmt.Sprintf("%s:%d: func init() is forbidden in production code", rel, pos.Line))
				}
			case *ast.GenDecl:
				if d.Tok != token.VAR {
					continue
				}
				for _, spec := range d.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					if !valueSpecHasGlobalSync(vs, syncAliases, atomicAliases) {
						continue
					}
					for _, ident := range vs.Names {
						if isAllowlistedGlobalSync(pkgRel, ident.Name) {
							continue
						}
						pos := fset.Position(ident.Pos())
						violations = append(violations, fmt.Sprintf("%s:%d: global sync/atomic/chan variable %q is forbidden in %s", rel, pos.Line, ident.Name, pkgRel))
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		violations = append(violations, fmt.Sprintf("walk error: %v", err))
	}
	return violations
}

func collectSyncAliases(f *ast.File) (syncAliases, atomicAliases map[string]struct{}) {
	syncAliases = make(map[string]struct{})
	atomicAliases = make(map[string]struct{})
	for _, imp := range f.Imports {
		pathVal := strings.Trim(imp.Path.Value, `"`)
		switch pathVal {
		case "sync":
			syncAliases[importAliasName(imp, "sync")] = struct{}{}
		case "sync/atomic":
			atomicAliases[importAliasName(imp, "atomic")] = struct{}{}
		}
	}
	return syncAliases, atomicAliases
}

func importAliasName(imp *ast.ImportSpec, def string) string {
	if imp.Name != nil {
		return imp.Name.Name
	}
	return def
}

func valueSpecHasGlobalSync(vs *ast.ValueSpec, syncAliases, atomicAliases map[string]struct{}) bool {
	if exprHasGlobalSync(vs.Type, syncAliases, atomicAliases) {
		return true
	}
	for _, val := range vs.Values {
		if exprHasGlobalSync(val, syncAliases, atomicAliases) {
			return true
		}
	}
	return false
}

func exprHasGlobalSync(expr ast.Expr, syncAliases, atomicAliases map[string]struct{}) bool {
	if expr == nil {
		return false
	}
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		if found || n == nil {
			return false
		}
		switch node := n.(type) {
		case *ast.ChanType:
			found = true
			return false
		case *ast.SelectorExpr:
			id, ok := node.X.(*ast.Ident)
			if !ok {
				return true
			}
			if _, isSync := syncAliases[id.Name]; isSync {
				if _, forbidden := forbiddenSyncSelectors[node.Sel.Name]; forbidden {
					found = true
					return false
				}
			}
			if _, isAtomic := atomicAliases[id.Name]; isAtomic {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func isAllowlistedGlobalSync(pkgRel, name string) bool {
	if pkgRel == "internal/fib" && name == "gcGlobalMu" {
		return true
	}
	return pkgRel == "internal/cert" && name == "getBinetConstants"
}

func checkNoReadMemStats(rootDir string) []string {
	var violations []string
	fset := token.NewFileSet()
	err := walkRepoFiles(rootDir, func(rel, path string) error {
		if filepath.Ext(rel) != ".go" || strings.HasSuffix(rel, "_test.go") {
			return nil
		}
		f, parseErr := parser.ParseFile(fset, path, nil, 0)
		if parseErr != nil {
			return parseErr
		}
		runtimeAliases := make(map[string]struct{})
		dotRuntime := false
		for _, imp := range f.Imports {
			if strings.Trim(imp.Path.Value, `"`) == "runtime" {
				alias := importAliasName(imp, "runtime")
				if alias == "." {
					dotRuntime = true
				} else {
					runtimeAliases[alias] = struct{}{}
				}
			}
		}
		if len(runtimeAliases) == 0 && !dotRuntime {
			return nil
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.SelectorExpr:
				if id, ok := node.X.(*ast.Ident); ok {
					if _, isRT := runtimeAliases[id.Name]; isRT && node.Sel.Name == "ReadMemStats" {
						pos := fset.Position(node.Pos())
						violations = append(violations, fmt.Sprintf("%s:%d: runtime.ReadMemStats is forbidden in production code", rel, pos.Line))
					}
				}
			case *ast.Ident:
				if dotRuntime && node.Name == "ReadMemStats" {
					pos := fset.Position(node.Pos())
					violations = append(violations, fmt.Sprintf("%s:%d: ReadMemStats is forbidden in production code", rel, pos.Line))
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		violations = append(violations, fmt.Sprintf("walk error: %v", err))
	}
	return violations
}

func checkNoBase10OnBigResults(rootDir string) []string {
	var violations []string
	fset := token.NewFileSet()
	err := walkRepoFiles(rootDir, func(rel, path string) error {
		if filepath.Ext(rel) != ".go" || strings.HasSuffix(rel, "_test.go") {
			return nil
		}
		f, parseErr := parser.ParseFile(fset, path, nil, 0)
		if parseErr != nil {
			return parseErr
		}
		pkgRel := filepath.ToSlash(filepath.Dir(rel))
		bigAliases := make(map[string]struct{})
		for _, imp := range f.Imports {
			if strings.Trim(imp.Path.Value, `"`) == "math/big" {
				bigAliases[importAliasName(imp, "big")] = struct{}{}
			}
		}

		if len(bigAliases) > 0 {
			switch {
			case pkgRel == "internal/arith",
				strings.HasPrefix(pkgRel, "internal/arith/"),
				pkgRel == "internal/fib",
				strings.HasPrefix(pkgRel, "internal/fib/"),
				pkgRel == "internal/cli",
				strings.HasPrefix(pkgRel, "internal/cli/"),
				pkgRel == "cmd/fibcalc",
				strings.HasPrefix(pkgRel, "cmd/fibcalc/"):
				violations = append(violations, fmt.Sprintf("%s: math/big import is forbidden in %s", rel, pkgRel))
			case pkgRel == "internal/fibc" || strings.HasPrefix(pkgRel, "internal/fibc/"):
				if rel != "internal/fibc/sci_fallback.go" {
					violations = append(violations, fmt.Sprintf("%s: math/big import in internal/fibc is allowed only in sci_fallback.go", rel))
				}
				violations = append(violations, checkNoExportedBigRefs(fset, f, rel, bigAliases)...)
			}
		}

		allowBase10 := rel == "internal/fibc/sci_fallback.go" || pkgRel == "cmd/generate-golden"
		if !allowBase10 {
			ast.Inspect(f, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if sel.Sel.Name == "Text" && len(call.Args) == 1 && isIntLit10(call.Args[0]) {
					pos := fset.Position(call.Pos())
					violations = append(violations, fmt.Sprintf("%s:%d: .Text(10) forbidden outside generate-golden and sci_fallback.go", rel, pos.Line))
				}
				if sel.Sel.Name == "Append" && len(call.Args) == 2 && isIntLit10(call.Args[1]) {
					pos := fset.Position(call.Pos())
					violations = append(violations, fmt.Sprintf("%s:%d: .Append(..., 10) forbidden outside generate-golden and sci_fallback.go", rel, pos.Line))
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		violations = append(violations, fmt.Sprintf("walk error: %v", err))
	}
	return violations
}

func checkNoExportedBigRefs(fset *token.FileSet, f *ast.File, rel string, bigAliases map[string]struct{}) []string {
	var violations []string
	checkNode := func(node ast.Node) bool {
		if node == nil {
			return false
		}
		hasBig := false
		ast.Inspect(node, func(n ast.Node) bool {
			if hasBig {
				return false
			}
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if id, ok := sel.X.(*ast.Ident); ok {
				if _, isBig := bigAliases[id.Name]; isBig {
					hasBig = true
					return false
				}
			}
			return true
		})
		return hasBig
	}

	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Name.IsExported() && checkNode(d.Type) {
				pos := fset.Position(d.Pos())
				violations = append(violations, fmt.Sprintf("%s:%d: exported function %s must not expose math/big", rel, pos.Line, d.Name.Name))
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					if s.Name.IsExported() && checkNode(s.Type) {
						pos := fset.Position(s.Pos())
						violations = append(violations, fmt.Sprintf("%s:%d: exported type %s must not expose math/big", rel, pos.Line, s.Name.Name))
					}
				case *ast.ValueSpec:
					for _, name := range s.Names {
						if name.IsExported() && checkNode(s.Type) {
							pos := fset.Position(name.Pos())
							violations = append(violations, fmt.Sprintf("%s:%d: exported value %s must not expose math/big", rel, pos.Line, name.Name))
						}
					}
				}
			}
		}
	}
	return violations
}

func isIntLit10(expr ast.Expr) bool {
	lit, ok := expr.(*ast.BasicLit)
	return ok && lit.Kind == token.INT && lit.Value == "10"
}

var reXFlag = regexp.MustCompile(`-X\s+([A-Za-z0-9_./-]+)=`)

func checkDockerfileMakefileLdflagsParity(rootDir string) []string {
	var violations []string
	expected := []string{"main.BuildDate", "main.Commit", "main.Version"}

	for _, name := range []string{"Makefile", "Dockerfile"} {
		data, err := os.ReadFile(filepath.Join(rootDir, name))
		if err != nil {
			violations = append(violations, fmt.Sprintf("read %s: %v", name, err))
			continue
		}
		text := string(data)
		if !strings.Contains(text, "-pgo=auto") {
			violations = append(violations, fmt.Sprintf("%s: missing -pgo=auto", name))
		}
		if !strings.Contains(text, "-trimpath") {
			violations = append(violations, fmt.Sprintf("%s: missing -trimpath", name))
		}
		matches := reXFlag.FindAllStringSubmatch(text, -1)
		seen := make(map[string]struct{}, len(matches))
		got := make([]string, 0, len(matches))
		for _, m := range matches {
			if _, ok := seen[m[1]]; !ok {
				seen[m[1]] = struct{}{}
				got = append(got, m[1])
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, expected) {
			violations = append(violations, fmt.Sprintf("%s: -X flags %v != expected %v", name, got, expected))
		}
	}
	return violations
}

var (
	reObjdumpPrefix = regexp.MustCompile(`^\s*\S+:\d+\s+0x[0-9a-fA-F]+\s+[0-9a-fA-F]+\s+`)
	reZMMRegister   = regexp.MustCompile(`\b(?:zmm|Z)(?:\d|[12]\d|3[01])\b`)
)

func scanObjdumpForZMM(lines []string) (symCount int, hits []string) {
	for _, line := range lines {
		if strings.HasPrefix(line, "TEXT ") || strings.HasPrefix(line, "TEXT\t") {
			symCount++
			continue
		}
		inst := reObjdumpPrefix.ReplaceAllString(line, "")
		if reZMMRegister.MatchString(inst) {
			hits = append(hits, line)
		}
	}
	return symCount, hits
}

func checkZeroAVX512ZMM(t *testing.T, rootDir string) []string {
	t.Helper()
	if runtime.GOARCH != "amd64" {
		return nil
	}
	binPath := filepath.Join(t.TempDir(), "fibcalc-zmm-check")
	if runtime.GOOS == "windows" {
		binPath += ".exe"
	}
	buildCmd := exec.CommandContext(t.Context(), "go", "build", "-o", binPath, "./cmd/fibcalc")
	buildCmd.Dir = rootDir
	if out, err := buildCmd.CombinedOutput(); err != nil {
		return []string{fmt.Sprintf("go build ./cmd/fibcalc failed: %v\n%s", err, out)}
	}
	objCmd := exec.CommandContext(t.Context(), "go", "tool", "objdump", "-gnu", "-s", `^(github\.com/agbruneau/Fib/CPU/|main\.)`, binPath)
	out, err := objCmd.CombinedOutput()
	if err != nil {
		return []string{fmt.Sprintf("go tool objdump failed: %v\n%s", err, out)}
	}
	symCount, hits := scanObjdumpForZMM(strings.Split(string(out), "\n"))
	var violations []string
	if symCount < minModuleSymbols {
		violations = append(violations, fmt.Sprintf("expected >= %d module symbols in fibcalc disassembly, got %d", minModuleSymbols, symCount))
	}
	for _, h := range hits {
		violations = append(violations, fmt.Sprintf("AVX-512 zmm instruction forbidden: %s", strings.TrimSpace(h)))
	}
	return violations
}

var (
	reGoModToolchain     = regexp.MustCompile(`(?m)^\s*toolchain\b`)
	forbiddenModPrefixes = []string{
		"github.com/charmbracelet/",
		"github.com/shirou/gopsutil",
		"github.com/ncw/gmp",
	}
	allowedDirectDeps = map[string]struct{}{
		"golang.org/x/sync":  {},
		"golang.org/x/sys":   {},
		"pgregory.net/rapid": {},
	}
)

func checkDependencyCeiling(rootDir string) []string {
	data, err := os.ReadFile(filepath.Join(rootDir, "go.mod"))
	if err != nil {
		return []string{fmt.Sprintf("read go.mod: %v", err)}
	}
	text := string(data)
	var violations []string

	if reGoModToolchain.MatchString(text) {
		violations = append(violations, "go.mod: toolchain directive is forbidden")
	}
	for _, prefix := range forbiddenModPrefixes {
		if strings.Contains(text, prefix) {
			violations = append(violations, fmt.Sprintf("go.mod: forbidden dependency prefix %q", prefix))
		}
	}

	hasModule := false
	hasGoVersion := false
	inRequireBlock := false
	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		if line == ")" {
			inRequireBlock = false
			continue
		}
		if strings.HasPrefix(line, "module ") {
			mod := strings.TrimSpace(strings.TrimPrefix(line, "module "))
			if mod != "github.com/agbruneau/Fib/CPU" {
				violations = append(violations, fmt.Sprintf("go.mod: module %q != github.com/agbruneau/Fib/CPU", mod))
			}
			hasModule = true
			continue
		}
		if strings.HasPrefix(line, "go ") {
			ver := strings.TrimSpace(strings.TrimPrefix(line, "go "))
			if ver != "1.26.1" {
				violations = append(violations, fmt.Sprintf("go.mod: go version %q != 1.26.1", ver))
			}
			hasGoVersion = true
			continue
		}
		if strings.HasPrefix(line, "require (") || line == "require(" {
			inRequireBlock = true
			continue
		}
		var reqLine string
		switch {
		case strings.HasPrefix(line, "require "):
			reqLine = strings.TrimSpace(strings.TrimPrefix(line, "require "))
		case inRequireBlock:
			reqLine = line
		default:
			continue
		}
		if strings.Contains(reqLine, "// indirect") {
			continue
		}
		codePart, _, _ := strings.Cut(reqLine, "//")
		fields := strings.Fields(codePart)
		if len(fields) == 0 {
			continue
		}
		if _, ok := allowedDirectDeps[fields[0]]; !ok {
			violations = append(violations, fmt.Sprintf("go.mod: direct dependency %q exceeds dependency ceiling", fields[0]))
		}
	}

	if !hasModule {
		violations = append(violations, "go.mod: missing module directive")
	}
	if !hasGoVersion {
		violations = append(violations, "go.mod: missing go directive")
	}
	return violations
}

func TestMarkdownLinksValid(t *testing.T) {
	assertNoViolations(t, checkMarkdownLinksValid(findRepoRoot(t)))
}

var (
	reMDLink       = regexp.MustCompile(`\[[^\]]*\]\(([^)]+)\)`)
	reMDInline     = regexp.MustCompile("`[^`]*`")
	reMDHeading    = regexp.MustCompile(`^(#{1,6})\s+(.+?)\s*#*\s*$`)
	reMDHTMLAnchor = regexp.MustCompile(`(?i)<a\s+[^>]*(?:id|name)=["']([^"']+)["']`)
)

func checkMarkdownLinksValid(rootDir string) []string {
	var violations []string
	headingCache := make(map[string]map[string]struct{})

	err := walkRepoFiles(rootDir, func(rel, path string) error {
		if filepath.Ext(rel) != ".md" {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		inFence := false
		for idx, rawLine := range strings.Split(string(data), "\n") {
			trimmed := strings.TrimSpace(rawLine)
			if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
				inFence = !inFence
				continue
			}
			if inFence {
				continue
			}
			scrubbed := reMDInline.ReplaceAllString(rawLine, "")
			for _, m := range reMDLink.FindAllStringSubmatch(scrubbed, -1) {
				target := parseMarkdownLinkTarget(m[1])
				if target == "" || isExternalMarkdownURL(target) {
					continue
				}
				if isAllowlistedLegacyMarkdownLink(rel, target) {
					continue
				}
				if v := verifyMarkdownTarget(rootDir, rel, path, idx+1, target, headingCache); v != "" {
					violations = append(violations, v)
				}
			}
		}
		return nil
	})
	if err != nil {
		violations = append(violations, fmt.Sprintf("walk error: %v", err))
	}
	return violations
}

func parseMarkdownLinkTarget(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "<") {
		if end := strings.IndexByte(s, '>'); end > 1 {
			return strings.TrimSpace(s[1:end])
		}
	}
	if spaceIdx := strings.IndexAny(s, " \t"); spaceIdx >= 0 {
		s = s[:spaceIdx]
	}
	return strings.TrimSpace(s)
}

func isExternalMarkdownURL(target string) bool {
	lower := strings.ToLower(target)
	return strings.HasPrefix(lower, "http://") ||
		strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "mailto:") ||
		strings.HasPrefix(lower, "tel:") ||
		strings.HasPrefix(lower, "data:")
}

func isAllowlistedLegacyMarkdownLink(rel, target string) bool {
	return rel == "docs/adr/0015-perf-audit-2026-12-decisions.md" &&
		target == "../../internal/audit_ids_test.go"
}

func verifyMarkdownTarget(
	rootDir, rel, srcPath string,
	line int,
	target string,
	headingCache map[string]map[string]struct{},
) string {
	filePart, anchorPart, hasAnchor := strings.Cut(target, "#")
	if qIdx := strings.IndexByte(filePart, '?'); qIdx >= 0 {
		filePart = filePart[:qIdx]
	}

	var targetPath string
	if filePart == "" {
		targetPath = srcPath
	} else {
		baseDir := filepath.Dir(srcPath)
		targetPath = filepath.Clean(filepath.Join(baseDir, filepath.FromSlash(filePart)))
		relFromRoot, relErr := filepath.Rel(rootDir, targetPath)
		if relErr != nil || strings.HasPrefix(relFromRoot, "..") {
			return fmt.Sprintf("%s:%d: markdown link %q escapes repository root", rel, line, target)
		}
	}

	info, statErr := os.Stat(targetPath)
	if statErr != nil {
		return fmt.Sprintf("%s:%d: broken markdown link %q (%v)", rel, line, target, statErr)
	}
	if !hasAnchor || anchorPart == "" || info.IsDir() || filepath.Ext(targetPath) != ".md" {
		return ""
	}

	slugs, ok := headingCache[targetPath]
	if !ok {
		var slugErr error
		slugs, slugErr = collectMarkdownHeadingSlugs(targetPath)
		if slugErr != nil {
			return fmt.Sprintf("%s:%d: read target %q for anchor #%s: %v", rel, line, target, anchorPart, slugErr)
		}
		headingCache[targetPath] = slugs
	}
	if _, found := slugs[strings.ToLower(anchorPart)]; !found {
		return fmt.Sprintf("%s:%d: broken markdown anchor %q in %s", rel, line, target, filepath.ToSlash(targetPath))
	}
	return ""
}

func collectMarkdownHeadingSlugs(path string) (map[string]struct{}, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	slugs := make(map[string]struct{})
	counts := make(map[string]int)
	inFence := false
	for _, rawLine := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		for _, am := range reMDHTMLAnchor.FindAllStringSubmatch(rawLine, -1) {
			slugs[strings.ToLower(am[1])] = struct{}{}
		}
		m := reMDHeading.FindStringSubmatch(rawLine)
		if m == nil {
			continue
		}
		base := githubHeadingSlug(m[2])
		if base == "" {
			continue
		}
		idx := counts[base]
		counts[base] = idx + 1
		slug := base
		if idx > 0 {
			slug = fmt.Sprintf("%s-%d", base, idx)
		}
		slugs[slug] = struct{}{}
	}
	return slugs, nil
}

func githubHeadingSlug(heading string) string {
	clean := reMDInline.ReplaceAllStringFunc(heading, func(s string) string {
		return strings.Trim(s, "`")
	})
	var b strings.Builder
	b.Grow(len(clean))
	for _, r := range strings.ToLower(clean) {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		}
	}
	return b.String()
}
