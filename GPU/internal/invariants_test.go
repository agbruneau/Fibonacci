package internal_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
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

const expectedModule = "github.com/agbruneau/Fib/GPU"

type goldenVector struct {
	File    string
	N       uint64
	Bitlen  uint64
	ByteLen int
	SHA256  string
}

var goldenVectors = []goldenVector{
	{File: "fib_0.fibc", N: 0, Bitlen: 0, ByteLen: 24, SHA256: "67b6ceb9a5c95142a44d46cb01c1612e663d0c463bbab021d66d2ee0cf24502a"},
	{File: "fib_1.fibc", N: 1, Bitlen: 1, ByteLen: 32, SHA256: "ecf68c7458b1ee81a6dc9e16bf8722e371cc2415349049f34167227be6bf19f9"},
	{File: "fib_2.fibc", N: 2, Bitlen: 1, ByteLen: 32, SHA256: "04430251295ec06997aa8e10ed1c5aea631f0721650b350a96ad9de0069a036e"},
	{File: "fib_10.fibc", N: 10, Bitlen: 6, ByteLen: 32, SHA256: "f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b"},
	{File: "fib_93.fibc", N: 93, Bitlen: 64, ByteLen: 32, SHA256: "09d4cd1a9ef5b7c8e0f422d89e80d9cff8edeb61b338d5a3d3e874b4e318a08c"},
	{File: "fib_94.fibc", N: 94, Bitlen: 65, ByteLen: 40, SHA256: "4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc"},
	{File: "lucas_0.lucc", N: 0, Bitlen: 2, ByteLen: 32, SHA256: "4235ada0e1c6eb91158c30e0d04e02d33943f13c5b8ec7b211b730e25976d156"},
	{File: "lucas_1.lucc", N: 1, Bitlen: 1, ByteLen: 32, SHA256: "7aec85ac944b7adcc4d325dbc74fdeb8a317d0ff3d9ab97ee33711cdcae39062"},
	{File: "lucas_2.lucc", N: 2, Bitlen: 2, ByteLen: 32, SHA256: "81fb8d68a670375be5f61ee84d23b771d1e4b597033fe7b20b93af6e2f1052b0"},
	{File: "lucas_10.lucc", N: 10, Bitlen: 7, ByteLen: 32, SHA256: "89576a3f1a41cc622573a869f251db827d9a797cd0f8eafb3dee7a9cb91d3e8b"},
	{File: "lucas_92.lucc", N: 92, Bitlen: 64, ByteLen: 32, SHA256: "e03abfd1e476281d84b2eba3a8e4379ae19199849b24164c62dfbb0a2dd0283f"},
	{File: "lucas_93.lucc", N: 93, Bitlen: 65, ByteLen: 40, SHA256: "d00efd1260458d98c87bdc99a476def29b79edaa61d093c953a0db741647660f"},
}

func fibTitanRoot(t *testing.T) string {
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
	root := fibTitanRoot(t)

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
			rel := filepath.ToSlash(filepath.Join("contracts", entry.Name()))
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
		for _, rel := range findNativeSourceFiles(t, root) {
			data, err := os.ReadFile(filepath.Join(root, rel))
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			if vErr := checkNativeSuppressionsAndExcuses(rel, data); vErr != nil {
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

	t.Run("ZeroCULocalPaths", TestZeroCULocalPaths)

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

	t.Run("MarkdownLinksValid", TestMarkdownLinksValid)

	t.Run("GoldenVectorsAligned", func(t *testing.T) {
		t.Parallel()
		if vErr := checkGoldenVectors(filepath.Join(root, "contracts"), ""); vErr != nil {
			t.Error(vErr)
		}
	})

	t.Run("NoBase10Residuals", func(t *testing.T) {
		t.Parallel()
		for _, rel := range walkRepoFiles(t, root) {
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

	t.Run("SkillsHygiene", func(t *testing.T) {
		t.Parallel()
		monoSkillsJSON := filepath.Join(root, "..", ".agents", "skills.json")
		if _, err := os.Stat(monoSkillsJSON); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s must not exist (stat err=%v)", monoSkillsJSON, err)
		}
		skillsDir := filepath.Join(root, ".agents", "skills")
		if _, err := os.Stat(skillsDir); errors.Is(err, os.ErrNotExist) {
			return
		}
		for _, absPath := range findNamedFiles(t, skillsDir, "SKILL.md") {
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
}

func TestInvariantCheckersRejectViolations(t *testing.T) {
	t.Parallel()

	// 1. EncodingAndLF negative cases.
	if err := checkEncodingAndLF("bad.txt", []byte{0xEF, 0xBB, 0xBF, 'a', '\n'}); err == nil {
		t.Error("expected UTF-8 BOM rejection")
	}
	if err := checkEncodingAndLF("bad.txt", []byte{0xFF, 0xFE, 'a', '\n'}); err == nil {
		t.Error("expected UTF-16 LE BOM rejection")
	}
	if err := checkEncodingAndLF("bad.txt", []byte{0xFE, 0xFF, 'a', '\n'}); err == nil {
		t.Error("expected UTF-16 BE BOM rejection")
	}
	if err := checkEncodingAndLF("bad.txt", []byte("a\r\nb\n")); err == nil {
		t.Error("expected CRLF rejection")
	}
	if err := checkEncodingAndLF("bad.txt", []byte("a\rb\n")); err == nil {
		t.Error("expected standalone CR rejection")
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
	if err := checkPowerShell51("bad.ps1", []byte(psHeader+"a "+string([]byte{'|', '|'})+" b\n")); err == nil {
		t.Error("expected || rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte(psHeader+"Set-"+"Content -Path a -Encoding UTF8\n")); err == nil {
		t.Error("expected Set-Content -Encoding UTF8 rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte(psHeader+"if ($Is"+"Windows) {}\n")); err == nil {
		t.Error("expected $IsWindows rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte("$ErrorActionPreference = 'Stop'\n# InvariantCulture\n")); err == nil {
		t.Error("expected missing Set-StrictMode rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte("Set-StrictMode -Version Latest\n# InvariantCulture\n")); err == nil {
		t.Error("expected missing $ErrorActionPreference = 'Stop' rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte("$ErrorActionPreference = 'Stop'\nSet-StrictMode -Version Latest\nWrite-Host ok\n")); err == nil {
		t.Error("expected missing InvariantCulture rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte(psHeader+"go test -cover"+"profile=coverage.out ./...\n")); err == nil {
		t.Error("expected -coverprofile= rejection in .ps1")
	}

	// 3. ZeroThirdPartyDeps negative cases.
	for _, directive := range []string{"require foo v1.0.0", "replace a => b", "exclude a v1.0.0", "retract v1.0.0", "toolchain go1.27.5", "tool example.com/x"} {
		if err := checkGoMod([]byte("module " + expectedModule + "\ngo 1.26.1\n" + directive + "\n")); err == nil {
			t.Errorf("expected %q rejection in go.mod", directive)
		}
	}
	if err := checkGoMod([]byte("module " + expectedModule + "\ngo 1.25\n")); err == nil {
		t.Error("expected mismatched go directive rejection in go.mod")
	}

	// 4. NoUnsafeImports negative cases (outside probe_windows.go and disallowed ops inside probe_windows.go).
	if err := checkNoUnsafeImports("internal/fibc/bad.go", []byte("package fibc\nimport \"unsafe\"\nvar _ = unsafe.Sizeof(0)\n")); err == nil {
		t.Error("expected import unsafe rejection in internal/fibc/bad.go")
	}
	badWinSlice := "//go:build windows\npackage sysinfo\nimport \"unsafe\"\nfunc f(p *byte) []byte { return unsafe.Slice(p, 1) }\n"
	if err := checkNoUnsafeImports("internal/sysinfo/probe_windows.go", []byte(badWinSlice)); err == nil {
		t.Error("expected unsafe.Slice rejection in internal/sysinfo/probe_windows.go")
	}
	badWinAdd := "//go:build windows\npackage sysinfo\nimport \"unsafe\"\nfunc f(p unsafe.Pointer) unsafe.Pointer { return unsafe.Add(p, 1) }\n"
	if err := checkNoUnsafeImports("internal/sysinfo/probe_windows.go", []byte(badWinAdd)); err == nil {
		t.Error("expected unsafe.Add rejection in internal/sysinfo/probe_windows.go")
	}
	badWinArith := "//go:build windows\npackage sysinfo\nimport \"unsafe\"\nfunc f(x *int) uintptr { return uintptr(unsafe.Pointer(x)) + 8 }\n"
	if err := checkNoUnsafeImports("internal/sysinfo/probe_windows.go", []byte(badWinArith)); err == nil {
		t.Error("expected pointer arithmetic rejection in internal/sysinfo/probe_windows.go")
	}
	badWinNoBuild := "package sysinfo\nimport \"unsafe\"\nvar _ = unsafe.Sizeof(0)\n"
	if err := checkNoUnsafeImports("internal/sysinfo/probe_windows.go", []byte(badWinNoBuild)); err == nil {
		t.Error("expected missing //go:build windows rejection in probe_windows.go")
	}

	// 5. NoGoRunInContracts negative cases.
	if err := checkContractsNoGoRun("contracts/bad_test.go", []byte("package contracts_test\nimport \"os/exec\"\nfunc f() { _ = exec.Command(\"go\", \"run\", \".\") }\n")); err == nil {
		t.Error("expected go run call rejection in contracts")
	}
	if err := checkContractsNoGoRun("contracts/bad2_test.go", []byte("package contracts_test\nvar s = \"go \" + \"run\"\n")); err == nil {
		t.Error("expected concatenated go run literal rejection in contracts")
	}

	// 6. Lint suppression / pragma / excuse comments negative cases.
	if err := checkGoComments("p/a.go", []byte("package p\n//nol"+"int\nfunc f() {}\n")); err == nil {
		t.Error("expected nolint rejection")
	}
	if err := checkGoComments("p/b.go", []byte("package p\n//nol"+"int:gosec // reason that is long enough\nfunc f() {}\n")); err == nil {
		t.Error("expected strict nolint rejection")
	}
	if err := checkGoComments("p/c.go", []byte("package p\n//nos"+"ec\nfunc f() {}\n")); err == nil {
		t.Error("expected nosec rejection")
	}
	if err := checkGoComments("p/d.go", []byte("package p\n// temporary "+"workaround for broken test\nfunc f() {}\n")); err == nil {
		t.Error("expected excuse comment rejection")
	}
	if err := checkNativeSuppressionsAndExcuses("engines/common/bad.hpp", []byte("#prag"+"ma GCC diagnostic ignored \"-Wunused\"\n")); err == nil {
		t.Error("expected #pragma GCC diagnostic ignored rejection")
	}
	if err := checkNonGoExcuseComments("scripts/bad.sh", []byte("# quick "+"hack\n")); err == nil {
		t.Error("expected script excuse comment rejection")
	}

	// 7. NoShellInjection negative cases (SEC-EXEC-01, E-07).
	for _, badShell := range []string{
		"package p\nimport ex \"os/exec\"\nfunc f() { _ = ex.Command(\"bash\", \"-\"+\"lc\", \"x\") }\n",
		"package p\nimport \"os/exec\"\nfunc f() { cmd := &exec.Cmd{Path: \"sh\"}; _ = cmd }\n",
		"package p\nimport \"os/exec\"\nfunc f(cmd *exec.Cmd) { cmd.Path = \"/bin/sh\" }\n",
		"package p\nimport \"os\"\nfunc f() { _, _ = os.StartProcess(\"/bin/sh\", nil, nil) }\n",
		"package p\nimport \"syscall\"\nfunc f() { _ = syscall.Exec(\"/bin/sh\", nil, nil) }\n",
		"package p\nimport \"os/exec\"\nfunc f() { _ = exec.Command(\"curl\", \"https://example.com\") }\n",
		"package p\nvar s = \"sh -\" + \"c\"\n",
	} {
		if err := checkNoShellInjection("p/shell.go", []byte(badShell)); err == nil {
			t.Errorf("expected shell injection rejection for %q", badShell)
		}
	}

	// 8. ZeroCULocalPaths & NoColabTPU negative cases.
	for _, badCU := range []string{
		"package p\nimport \"github.com/agbruneau/Fib/GPU/internal/co" + "lab\"\n",
		"package p\nvar args = []string{\"--target\", \"hyb\"+\"rid\"}\n",
		"package p\nvar s = \"--target=hyb\"+\"rid\"\n",
		"package p\nvar args = []string{\"--target\", \"co\"+\"lab\"}\n",
		"package p\nvar u = \"https://co" + "lab.research.google.com\"\n",
		"package p\nvar t = \"--t\"+\"pu\"\n",
	} {
		if err := checkZeroCULocalGo("p/cu.go", []byte(badCU)); err == nil {
			t.Errorf("expected ZeroCU/NoTPU rejection for %q", badCU)
		}
	}
	if err := checkZeroColabScript("Makefile", []byte("target:\n\techo --target hyb"+"rid\n")); err == nil {
		t.Error("expected --target hybrid rejection in Makefile")
	}
	if err := checkZeroColabScript("scripts/check.sh", []byte("echo --t"+"pu\n")); err == nil {
		t.Error("expected --tpu rejection in scripts/check.sh")
	}

	// 9. NoNeighborInternalImports negative cases (including Fib/CPU, Fib/Colab, Fib/Cockpit, FibCPUGPU and tests).
	if err := checkNeighborImports("p/n0.go", []byte("package p\nimport _ \"github.com/agbruneau/Fib/CPU/internal/fibc\"\n")); err == nil {
		t.Error("expected Fib/CPU neighbor import rejection")
	}
	if err := checkNeighborImports("p/n0b.go", []byte("package p\nimport _ \"github.com/agbruneau/Fib/Colab/internal/budget\"\n")); err == nil {
		t.Error("expected Fib/Colab neighbor import rejection")
	}
	if err := checkNeighborImports("p/n0c.go", []byte("package p\nimport _ \"github.com/agbruneau/Fib/Cockpit/internal/api\"\n")); err == nil {
		t.Error("expected Fib/Cockpit neighbor import rejection")
	}
	if err := checkNeighborImports("p/n1.go", []byte("package p\nimport _ \"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/fibc\"\n")); err == nil {
		t.Error("expected FibCPUGPU neighbor import rejection")
	}
	if err := checkNeighborImports("p/n2.go", []byte("package p\nimport _ \"github.com/agbruneau/Fibonacci/tests/runner\"\n")); err == nil {
		t.Error("expected tests neighbor import rejection")
	}

	// 10. MarkdownLinksValid negative cases (including reporting ALL broken links per file).
	tmpMD := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpMD, "target.md"), []byte("line1\nline2\n"), 0o600); err != nil {
		t.Fatalf("write temp target.md: %v", err)
	}
	if err := checkMarkdownLinks(tmpMD, "doc.md", []byte("[ok](target.md#L1-L2)\n")); err != nil {
		t.Errorf("expected valid markdown link to pass, got %v", err)
	}
	if err := checkMarkdownLinks(tmpMD, "doc.md", []byte("[b1](missing-1.md) and [b2](missing-2.md)\n")); err == nil {
		t.Error("expected broken relative markdown links rejection")
	} else if !strings.Contains(err.Error(), "missing-1.md") || !strings.Contains(err.Error(), "missing-2.md") {
		t.Errorf("expected checkMarkdownLinks to report all broken links, got: %v", err)
	}
	if err := checkMarkdownLinks(tmpMD, "doc.md", []byte("[oob](target.md#L1-L99999)\n")); err == nil {
		t.Error("expected out-of-range markdown line anchor rejection")
	}

	// 11. GoldenVectorsAligned negative cases (missing all vectors, and missing .lucc vectors).
	if err := checkGoldenVectors(t.TempDir(), ""); err == nil {
		t.Error("expected missing golden vectors rejection")
	}
	if !isBinaryPath("contracts/lucas_93.lucc") {
		t.Error("expected isBinaryPath to classify .lucc as binary")
	}
	fibOnlyDir := t.TempDir()
	for _, gv := range goldenVectors {
		if strings.HasSuffix(gv.File, ".fibc") {
			_ = os.WriteFile(filepath.Join(fibOnlyDir, gv.File), make([]byte, gv.ByteLen), 0o600)
		}
	}
	if err := checkGoldenVectors(fibOnlyDir, ""); err == nil {
		t.Error("expected missing .lucc golden vectors rejection")
	}

	// 12. NoBase10Residuals negative cases.
	for _, bad := range []string{
		"#include <flint/ra" + "dix.h>\n",
		"flag := \"--export-" + "dec\"\n",
		"field := \"mod10" + "e18\"\n",
		"field := \"top18_" + "digits\"\n",
		"fn := CrossCheck" + "LastDigits18\n",
		"fn := parseDecimal" + "BigInt\n",
		"fn := fib_export_" + "decimal_file\n",
		"\"mpz_get_" + "str\"\n",
		"\"fmpz_get_" + "str\"\n",
	} {
		if err := checkNoBase10Residuals("bad.go", []byte(bad)); err == nil {
			t.Errorf("expected base-10 residual rejection for %q", bad)
		}
	}

	// 13. CoverageGateAndHygieneRules negative cases.
	goodLint := []byte("version: \"2\"\n")
	goodIgnore := []byte("coverage.out\n*.gcda\n*.gcno\n*.gcov\n*.key\n*.pem\n")
	goodSH := []byte("set -euo pipefail\nexport GOTOOLCHAIN=local\nCOVERAGE_FLOOR=90.0\nFIBC_COVERAGE_FLOOR=95.0\nORACLE_COVERAGE_FLOOR=95.0\ntrap cleanup EXIT\ngo test -covermode=atomic -coverprofile coverage.out ./...\nawk 'BEGIN { exit !(t+0 > f+0) }'\ninternal/fibc\ninternal/oracle\n")
	goodPS := []byte("$env:GOTOOLCHAIN = 'local'\n$CoverageFloor = 90.0\n$FibcCoverageFloor = 95.0\n$OracleCoverageFloor = 95.0\ntry {\ngo test '-covermode=atomic' -coverprofile coverage.out ./...\nif ($total -le $CoverageFloor) { throw 'fail' }\ninternal/fibc\ninternal/oracle\n} finally {}\n")
	if err := checkCoverageGateAndHygiene(goodLint, goodIgnore, goodSH, goodPS); err != nil {
		t.Errorf("expected valid coverage gate fixture to pass, got %v", err)
	}
	badSHNoTrap := bytes.ReplaceAll(goodSH, []byte("trap cleanup EXIT"), []byte("# none"))
	if err := checkCoverageGateAndHygiene(goodLint, goodIgnore, badSHNoTrap, goodPS); err == nil {
		t.Error("expected check.sh without trap EXIT to be rejected")
	}
	badSHNoLocal := bytes.ReplaceAll(goodSH, []byte("GOTOOLCHAIN=local"), []byte("# none"))
	if err := checkCoverageGateAndHygiene(goodLint, goodIgnore, badSHNoLocal, goodPS); err == nil {
		t.Error("expected check.sh without GOTOOLCHAIN=local to be rejected")
	}
	badSHNonStrict := bytes.ReplaceAll(goodSH, []byte("t+0 > f+0"), []byte("t+0 >= f+0"))
	if err := checkCoverageGateAndHygiene(goodLint, goodIgnore, badSHNonStrict, goodPS); err == nil {
		t.Error("expected check.sh with non-strict >= 90.0 to be rejected")
	}
	badPSNonStrict := bytes.ReplaceAll(goodPS, []byte("$total -le $CoverageFloor"), []byte("$total -lt $CoverageFloor"))
	if err := checkCoverageGateAndHygiene(goodLint, goodIgnore, goodSH, badPSNonStrict); err == nil {
		t.Error("expected check.ps1 with non-strict -lt 90.0 to be rejected")
	}

	// 14. SkillsHygiene negative cases.
	if err := checkSkillMD("SKILL.md", []byte{0xEF, 0xBB, 0xBF, '-', '-', '-', '\n', 'n', 'a', 'm', 'e', ':', ' ', 'x', '\n', 'd', 'e', 's', 'c', 'r', 'i', 'p', 't', 'i', 'o', 'n', ':', ' ', 'y', '\n', '-', '-', '-', '\n'}); err == nil {
		t.Error("expected UTF-8 BOM rejection in SKILL.md")
	}
	if err := checkSkillMD("SKILL.md", []byte("\n---\nname: x\ndescription: y\n---\n")); err == nil {
		t.Error("expected leading newline before --- rejection in SKILL.md")
	}
	if err := checkSkillMD("SKILL.md", []byte("---\nname: x\n---\n")); err == nil {
		t.Error("expected missing description rejection in SKILL.md")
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
	for _, suffix := range []string{".exe", ".test", ".tmp", ".spill", ".prof", ".out", ".o", ".a", ".so", ".gcda", ".gcno", ".gcov"} {
		if strings.HasSuffix(rel, suffix) {
			return true
		}
	}
	return false
}

func isBinaryPath(rel string) bool {
	for _, suffix := range []string{".fibc", ".lucc", ".fibs", ".fibm", ".zst", ".png", ".ico", ".tar.gz", ".zip"} {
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

func findNativeSourceFiles(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	for _, rel := range walkRepoFiles(t, root) {
		for _, ext := range []string{".c", ".h", ".cpp", ".hpp", ".cu", ".cuh"} {
			if strings.HasSuffix(rel, ext) {
				out = append(out, rel)
				break
			}
		}
	}
	return out
}

func isScriptOrConfigFile(rel string) bool {
	return rel == ".golangci.yml" ||
		filepath.Base(rel) == "Makefile" ||
		strings.HasSuffix(rel, ".sh") ||
		strings.HasSuffix(rel, ".ps1") ||
		strings.HasSuffix(rel, ".env")
}

func findScriptAndConfigFiles(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	for _, rel := range walkRepoFiles(t, root) {
		if isScriptOrConfigFile(rel) {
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
	ps1StrictModeRe      = regexp.MustCompile(`(?m)^\s*Set-StrictMode\s+-Version\s+Latest\b`)
	ps1ErrorActionStopRe = regexp.MustCompile(`(?m)^\s*\$ErrorActionPreference\s*=\s*['"]Stop['"]\s*$`)
	ps1SetContentUTF8Re  = regexp.MustCompile(`(?i)\bset-content\b[^\n]*-encoding\s+['"]?utf8\b`)
	ps1IsWindowsRe       = regexp.MustCompile(`(?i)\$IsWindows\b`)
	ps1CoverProfileEqRe  = regexp.MustCompile(`(?i)-coverprofile=`)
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
		return fmt.Errorf("%s missing InvariantCulture numeric parsing (HYG-02)", rel)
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
	if ps1CoverProfileEqRe.MatchString(text) {
		return fmt.Errorf("%s uses -coverprofile= (must use space-separated -coverprofile on PS 5.1)", rel)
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
				return fmt.Errorf("go.mod go directive = %q, want %q", trimmed, "go 1.26.1")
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
	if rel != "internal/sysinfo/probe_windows.go" {
		return fmt.Errorf("NoUnsafeImports violation in %s: import \"unsafe\" is forbidden outside internal/sysinfo/probe_windows.go", rel)
	}
	if !hasWindowsBuildTag(file) {
		return fmt.Errorf("NoUnsafeImports violation in %s: missing //go:build windows constraint", rel)
	}
	if unsafeAlias == "." || unsafeAlias == "_" {
		return fmt.Errorf("NoUnsafeImports violation in %s: unsafe import alias %q is forbidden", rel, unsafeAlias)
	}

	allowedWin32Procs := []string{"procGlobalMemoryStatusEx", "procGetDiskFreeSpaceExW", "procGetVolumeInfoW"}
	allowedUnsafePtrArgs := map[ast.Node]bool{}
	var violation error

	ast.Inspect(file, func(n ast.Node) bool {
		if violation != nil {
			return false
		}
		switch node := n.(type) {
		case *ast.CallExpr:
			if sel, ok := node.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Call" {
				if id, okID := sel.X.(*ast.Ident); okID && slices.Contains(allowedWin32Procs, id.Name) {
					for _, arg := range node.Args {
						if ptrCall := extractUnsafePointerInUintptr(arg, unsafeAlias); ptrCall != nil {
							allowedUnsafePtrArgs[ptrCall] = true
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
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, okID := sel.X.(*ast.Ident)
		if !okID || id.Name != unsafeAlias {
			return true
		}
		switch sel.Sel.Name {
		case "Sizeof":
			return true
		case "Pointer":
			if !allowedUnsafePtrArgs[sel] {
				violation = fmt.Errorf("NoUnsafeImports violation in %s: unsafe.Pointer allowed only as direct Win32 Call argument", rel)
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
		for _, c := range cg.List {
			if strings.TrimSpace(c.Text) == "//go:build windows" {
				return true
			}
		}
	}
	return false
}

func extractUnsafePointerInUintptr(arg ast.Expr, unsafeAlias string) ast.Node {
	uCall, ok := arg.(*ast.CallExpr)
	if !ok || len(uCall.Args) != 1 {
		return nil
	}
	uFun, okID := uCall.Fun.(*ast.Ident)
	if !okID || uFun.Name != "uintptr" {
		return nil
	}
	pCall, okP := uCall.Args[0].(*ast.CallExpr)
	if !okP || len(pCall.Args) != 1 {
		return nil
	}
	sel, okSel := pCall.Fun.(*ast.SelectorExpr)
	if !okSel {
		return nil
	}
	id, okAlias := sel.X.(*ast.Ident)
	if !okAlias || id.Name != unsafeAlias || sel.Sel.Name != "Pointer" {
		return nil
	}
	return sel
}

func containsUnsafePointer(node ast.Node, unsafeAlias string) bool {
	found := false
	ast.Inspect(node, func(n ast.Node) bool {
		if found {
			return false
		}
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if id, okID := sel.X.(*ast.Ident); okID && id.Name == unsafeAlias && sel.Sel.Name == "Pointer" {
				found = true
				return false
			}
		}
		return true
	})
	return found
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
		case *ast.BasicLit, *ast.BinaryExpr:
			expr, ok := n.(ast.Expr)
			if !ok {
				return true
			}
			if val, okU := unquoteStringExpr(expr); okU {
				if strings.Contains(strings.ToLower(val), "go run") {
					violation = fmt.Errorf("%s contains forbidden %q literal", rel, "go run")
					return false
				}
			}
		case *ast.CallExpr:
			if hasGoAndRunArgs(node) {
				violation = fmt.Errorf("%s invokes %q", rel, "go run")
				return false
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
		a, okA := unquoteStringExpr(call.Args[i])
		b, okB := unquoteStringExpr(call.Args[i+1])
		if okA && okB && a == "go" && b == "run" {
			return true
		}
	}
	return false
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
			"todo: fix " + "later",
			"applied " + "learnings",
			"silence " + "linter",
		}, "|") + `)\b`)
	pragmaDiagIgnoredRe = regexp.MustCompile(`(?i)#\s*prag` + `ma\b[^\n]*diagnostic\s+ignored\b`)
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

func checkNativeSuppressionsAndExcuses(rel string, data []byte) error {
	text := string(data)
	if pragmaDiagIgnoredRe.MatchString(text) {
		return fmt.Errorf("%s contains forbidden diagnostic suppression pragma", rel)
	}
	if excusePatternRe.MatchString(text) {
		return fmt.Errorf("%s contains banned excuse/rationalization comment", rel)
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
		return fmt.Errorf("%s contains forbidden %s directive %q", rel, nolintWord, text)
	}
	if strings.Contains(lower, nosecWord) {
		return fmt.Errorf("%s contains forbidden %s directive %q", rel, nosecWord, text)
	}
	if pragmaDiagIgnoredRe.MatchString(text) {
		return fmt.Errorf("%s contains forbidden pragma diagnostic suppression %q", rel, text)
	}
	return nil
}

var allowedExecBinaries = []string{"fibtitan-cpu", "fibtitan-cuda", "nvidia-smi"}

func checkNoShellInjection(rel string, data []byte) error {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, data, 0)
	if err != nil {
		return fmt.Errorf("parse %s: %w", rel, err)
	}

	execAliases := map[string]bool{}
	osAliases := map[string]bool{}
	syscallAliases := map[string]bool{}
	execDotImport := false
	osDotImport := false
	syscallDotImport := false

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
			if alias == "." {
				execDotImport = true
			} else if alias != "_" {
				if alias == "" {
					alias = "exec"
				}
				execAliases[alias] = true
			}
		case "os":
			if alias == "." {
				osDotImport = true
			} else if alias != "_" {
				if alias == "" {
					alias = "os"
				}
				osAliases[alias] = true
			}
		case "syscall":
			if alias == "." {
				syscallDotImport = true
			} else if alias != "_" {
				if alias == "" {
					alias = "syscall"
				}
				syscallAliases[alias] = true
			}
		}
	}

	hasExecImport := len(execAliases) > 0 || execDotImport
	hasWorkerAllowlist := strings.Contains(string(data), "fibtitan-cpu") && strings.Contains(string(data), "fibtitan-cuda")

	bannedLits := []string{
		"cmd /c",
		"cmd.exe /c",
		"powershell -command",
		"powershell.exe -command",
		"pwsh -command",
		"pwsh.exe -command",
		"bash -lc",
		"bash -c",
		"sh -c",
	}

	var violation error
	ast.Inspect(file, func(n ast.Node) bool {
		if violation != nil {
			return false
		}
		switch node := n.(type) {
		case *ast.BasicLit, *ast.BinaryExpr:
			expr, ok := n.(ast.Expr)
			if !ok {
				return true
			}
			if val, okU := unquoteStringExpr(expr); okU {
				low := strings.ToLower(val)
				for _, banned := range bannedLits {
					if strings.Contains(low, banned) {
						violation = fmt.Errorf("SEC-EXEC-01 violation in %s: forbidden shell string %q", rel, banned)
						return false
					}
				}
			}
		case *ast.AssignStmt:
			if hasExecImport {
				for _, lhs := range node.Lhs {
					if sel, ok := lhs.(*ast.SelectorExpr); ok && sel.Sel.Name == "Path" {
						violation = fmt.Errorf("SEC-EXEC-01 violation in %s: direct assignment to *.Path is forbidden", rel)
						return false
					}
				}
			}
		case *ast.CompositeLit:
			if vErr := checkSliceForShell(rel, node.Elts); vErr != nil {
				violation = vErr
				return false
			}
			if hasExecImport && isExecCmdType(node.Type, execAliases, execDotImport) {
				violation = fmt.Errorf("SEC-EXEC-01 violation in %s: direct exec.Cmd{} literal is forbidden", rel)
				return false
			}
		case *ast.CallExpr:
			if vErr := checkSliceForShell(rel, node.Args); vErr != nil {
				violation = vErr
				return false
			}
			if vErr := checkProcessExecCall(rel, node, execAliases, osAliases, syscallAliases, execDotImport, osDotImport, syscallDotImport, hasWorkerAllowlist); vErr != nil {
				violation = vErr
				return false
			}
		}
		return true
	})
	return violation
}

func isExecCmdType(t ast.Expr, execAliases map[string]bool, dotImport bool) bool {
	if sel, ok := t.(*ast.SelectorExpr); ok {
		if id, okID := sel.X.(*ast.Ident); okID && execAliases[id.Name] && sel.Sel.Name == "Cmd" {
			return true
		}
	}
	if dotImport {
		if id, ok := t.(*ast.Ident); ok && id.Name == "Cmd" {
			return true
		}
	}
	return false
}

func checkProcessExecCall(
	rel string,
	call *ast.CallExpr,
	execAliases, osAliases, syscallAliases map[string]bool,
	execDot, osDot, syscallDot, hasWorkerAllowlist bool,
) error {
	pkgName, fnName := callPkgAndFunc(call.Fun)
	if pkgName == "" {
		if osDot && fnName == "StartProcess" {
			return fmt.Errorf("SEC-EXEC-01 violation in %s: os.StartProcess is forbidden", rel)
		}
		if syscallDot && (fnName == "Exec" || fnName == "ForkExec" || fnName == "StartProcess") {
			return fmt.Errorf("SEC-EXEC-01 violation in %s: syscall.%s is forbidden", rel, fnName)
		}
		if execDot && (fnName == "Command" || fnName == "CommandContext") {
			return checkExecCommandArgs(rel, fnName, call.Args, hasWorkerAllowlist)
		}
		return nil
	}
	if osAliases[pkgName] && fnName == "StartProcess" {
		return fmt.Errorf("SEC-EXEC-01 violation in %s: os.StartProcess is forbidden", rel)
	}
	if syscallAliases[pkgName] && (fnName == "Exec" || fnName == "ForkExec" || fnName == "StartProcess") {
		return fmt.Errorf("SEC-EXEC-01 violation in %s: syscall.%s is forbidden", rel, fnName)
	}
	if execAliases[pkgName] && (fnName == "Command" || fnName == "CommandContext") {
		return checkExecCommandArgs(rel, fnName, call.Args, hasWorkerAllowlist)
	}
	return nil
}

func callPkgAndFunc(fun ast.Expr) (pkg, fn string) {
	switch f := fun.(type) {
	case *ast.SelectorExpr:
		if id, ok := f.X.(*ast.Ident); ok {
			return id.Name, f.Sel.Name
		}
	case *ast.Ident:
		return "", f.Name
	}
	return "", ""
}

func checkExecCommandArgs(rel, fnName string, args []ast.Expr, hasWorkerAllowlist bool) error {
	binIdx := 0
	if fnName == "CommandContext" {
		binIdx = 1
	}
	if len(args) <= binIdx {
		return fmt.Errorf("SEC-EXEC-01 violation in %s: %s missing binary argument", rel, fnName)
	}
	if val, ok := unquoteStringExpr(args[binIdx]); ok {
		base := strings.ToLower(filepath.Base(strings.ReplaceAll(val, "\\", "/")))
		base = strings.TrimSuffix(base, ".exe")
		if !slices.Contains(allowedExecBinaries, base) {
			return fmt.Errorf("SEC-EXEC-01 violation in %s: non-allowlisted binary %q in %s", rel, val, fnName)
		}
		return nil
	}
	if strings.HasPrefix(rel, "internal/protocol/") && hasWorkerAllowlist {
		return nil
	}
	return fmt.Errorf("SEC-EXEC-01 violation in %s: unvalidated dynamic binary in %s", rel, fnName)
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
			return fmt.Errorf("SEC-EXEC-01 violation in %s: forbidden cmd /c invocation", rel)
		case (al == "powershell" || al == "powershell.exe" || al == "pwsh" || al == "pwsh.exe") &&
			(bl == "-command" || bl == "-encodedcommand" || bl == "-c"):
			return fmt.Errorf("SEC-EXEC-01 violation in %s: forbidden powershell %s invocation", rel, b)
		case (al == "bash" || al == "bash.exe") && (bl == "-lc" || bl == "-c"):
			return fmt.Errorf("SEC-EXEC-01 violation in %s: forbidden bash %s invocation", rel, b)
		case al == "sh" && bl == "-c":
			return fmt.Errorf("SEC-EXEC-01 violation in %s: forbidden sh -c invocation", rel)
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
		if err != nil {
			return "", false
		}
		return s, true
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return "", false
		}
		left, okL := unquoteStringExpr(e.X)
		right, okR := unquoteStringExpr(e.Y)
		if !okL || !okR {
			return "", false
		}
		return left + right, true
	}
	return "", false
}

// TestZeroCULocalPaths enforces SEC-CU-01 and NoColabTPU across all production Go files and scripts.
func TestZeroCULocalPaths(t *testing.T) {
	t.Parallel()
	root := fibTitanRoot(t)

	for _, rel := range findFilesWithExt(t, root, ".go") {
		if strings.HasSuffix(rel, "_test.go") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		if vErr := checkZeroCULocalGo(rel, data); vErr != nil {
			t.Error(vErr)
		}
	}
	for _, rel := range findScriptAndConfigFiles(t, root) {
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		if vErr := checkZeroColabScript(rel, data); vErr != nil {
			t.Error(vErr)
		}
	}
}

func checkZeroCULocalGo(rel string, data []byte) error {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, data, 0)
	if err != nil {
		return fmt.Errorf("parse %s: %w", rel, err)
	}
	colabWord := "co" + "lab"
	hybridWord := "hyb" + "rid"
	for _, imp := range file.Imports {
		impPath, uErr := strconv.Unquote(imp.Path.Value)
		if uErr != nil {
			continue
		}
		if strings.Contains(strings.ToLower(impPath), "/"+colabWord) {
			return fmt.Errorf("ZeroCULocalPaths violation in %s: forbidden import %q", rel, impPath)
		}
	}
	bannedProd := []string{
		colabWord + ".research.google.com",
		"google-" + colabWord + "-cli",
		colabWord + "-mcp",
		"--target=" + colabWord,
		"--target=" + hybridWord,
		"--target " + colabWord,
		"--target " + hybridWord,
		"--t" + "pu",
	}
	var violation error
	ast.Inspect(file, func(n ast.Node) bool {
		if violation != nil {
			return false
		}
		switch node := n.(type) {
		case *ast.BasicLit, *ast.BinaryExpr:
			expr, ok := n.(ast.Expr)
			if !ok {
				return true
			}
			if val, okU := unquoteStringExpr(expr); okU {
				low := strings.ToLower(val)
				for _, b := range bannedProd {
					if strings.Contains(low, b) {
						violation = fmt.Errorf("ZeroCULocalPaths violation in %s: forbidden literal %q", rel, val)
						return false
					}
				}
				if low == colabWord || low == colabWord+".exe" {
					violation = fmt.Errorf("ZeroCULocalPaths violation in %s: forbidden binary token %q", rel, val)
					return false
				}
			}
		case *ast.CallExpr:
			if vErr := checkSliceForTargetColab(rel, node.Args, colabWord, hybridWord); vErr != nil {
				violation = vErr
				return false
			}
		case *ast.CompositeLit:
			if vErr := checkSliceForTargetColab(rel, node.Elts, colabWord, hybridWord); vErr != nil {
				violation = vErr
				return false
			}
		}
		return true
	})
	return violation
}

func checkSliceForTargetColab(rel string, exprs []ast.Expr, colabWord, hybridWord string) error {
	for i := 0; i+1 < len(exprs); i++ {
		a, okA := unquoteStringExpr(exprs[i])
		b, okB := unquoteStringExpr(exprs[i+1])
		if !okA || !okB {
			continue
		}
		if strings.EqualFold(a, "--target") {
			lb := strings.ToLower(b)
			if lb == colabWord || lb == hybridWord {
				return fmt.Errorf("ZeroCULocalPaths violation in %s: forbidden --target %s", rel, lb)
			}
		}
	}
	return nil
}

func checkZeroColabScript(rel string, data []byte) error {
	low := strings.ToLower(string(data))
	colabWord := "co" + "lab"
	hybridWord := "hyb" + "rid"
	tpuFlag := "--t" + "pu"
	if strings.Contains(low, colabWord) {
		return fmt.Errorf("ZeroCULocalPaths violation in %s: forbidden %s reference", rel, colabWord)
	}
	if strings.Contains(low, "--target "+hybridWord) || strings.Contains(low, "--target="+hybridWord) {
		return fmt.Errorf("ZeroCULocalPaths violation in %s: forbidden --target %s flag", rel, hybridWord)
	}
	if strings.Contains(low, tpuFlag) {
		return fmt.Errorf("NoColabTPU violation in %s: forbidden %s flag", rel, tpuFlag)
	}
	return nil
}

func checkNeighborImports(rel string, data []byte) error {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, data, parser.ImportsOnly)
	if err != nil {
		return fmt.Errorf("parse imports of %s: %w", rel, err)
	}
	forbiddenPrefixes := []string{
		"github.com/agbruneau/Fib/CPU",
		"github.com/agbruneau/Fib/Colab",
		"github.com/agbruneau/Fib/Cockpit",
		"github.com/agbruneau/Fibonacci/FibCPU",
		"github.com/agbruneau/Fibonacci/FibGPU",
		"github.com/agbruneau/Fibonacci/FibCPUGPU",
		"github.com/agbruneau/Fibonacci/FibPolyglotte",
		"github.com/agbruneau/Fibonacci/cockpit",
		"github.com/agbruneau/Fibonacci/tests",
	}
	for _, imp := range file.Imports {
		impPath, uErr := strconv.Unquote(imp.Path.Value)
		if uErr != nil {
			continue
		}
		for _, prefix := range forbiddenPrefixes {
			if impPath == prefix || strings.HasPrefix(impPath, prefix+"/") {
				return fmt.Errorf("isolation violation in %s: forbidden neighbor import %q", rel, impPath)
			}
		}
	}
	return nil
}

// TestMarkdownLinksValid verifies that every relative Markdown link and #L line-range anchor
// in FibTitan/*.md resolves to an existing file and valid line range (PRE-16).
func TestMarkdownLinksValid(t *testing.T) {
	t.Parallel()
	root := fibTitanRoot(t)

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

func checkGoldenVectors(contractsDir, refContractsDir string) error {
	expectedFiles := make(map[string]goldenVector, len(goldenVectors))
	for _, gv := range goldenVectors {
		expectedFiles[gv.File] = gv
	}

	entries, err := os.ReadDir(contractsDir)
	if err != nil {
		return fmt.Errorf("read %s: %w", contractsDir, err)
	}
	foundFiles := 0
	for _, entry := range entries {
		if entry.IsDir() || (!strings.HasSuffix(entry.Name(), ".fibc") && !strings.HasSuffix(entry.Name(), ".lucc")) {
			continue
		}
		if _, ok := expectedFiles[entry.Name()]; !ok {
			return fmt.Errorf("unexpected golden vector %s in %s", entry.Name(), contractsDir)
		}
		foundFiles++
	}
	if foundFiles != len(expectedFiles) {
		return fmt.Errorf("expected %d .fibc/.lucc files in %s, found %d", len(expectedFiles), contractsDir, foundFiles)
	}

	for _, gv := range goldenVectors {
		data, rErr := os.ReadFile(filepath.Join(contractsDir, gv.File))
		if rErr != nil {
			return fmt.Errorf("read vector %s: %w", gv.File, rErr)
		}
		if len(data) != gv.ByteLen {
			return fmt.Errorf("vector %s byte_len = %d, want %d", gv.File, len(data), gv.ByteLen)
		}
		sum := sha256.Sum256(data)
		gotHex := hex.EncodeToString(sum[:])
		if gotHex != gv.SHA256 {
			return fmt.Errorf("vector %s sha256 = %s, want %s", gv.File, gotHex, gv.SHA256)
		}
		if refContractsDir != "" {
			refPath := filepath.Join(refContractsDir, gv.File)
			if refData, refErr := os.ReadFile(refPath); refErr == nil {
				if !bytes.Equal(data, refData) {
					return fmt.Errorf("vector %s diverges byte-for-byte from %s", gv.File, refPath)
				}
			}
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
	`mpz_get_` + `str`,
	`fmpz_get_` + `str`,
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
	return filepath.Base(rel) == "Makefile"
}

func checkNoBase10Residuals(rel string, data []byte) error {
	if m := base10ResidualRe.Find(data); m != nil {
		return fmt.Errorf("%s contains forbidden base-10 residual %q", rel, string(m))
	}
	return nil
}

func checkCoverageGateAndHygiene(lintData, ignoreData, shData, psData []byte) error {
	if !strings.Contains(string(lintData), `version: "2"`) {
		return errors.New(".golangci.yml must specify version: \"2\"")
	}
	ignoreText := string(ignoreData)
	for _, req := range []string{"*.key", "*.pem", "coverage.out", "*.gcda", "*.gcno", "*.gcov"} {
		if !strings.Contains(ignoreText, req) {
			return fmt.Errorf(".gitignore missing required hygiene entry %q", req)
		}
	}

	shText := string(shData)
	for _, req := range []string{
		"set -euo pipefail",
		"GOTOOLCHAIN=local",
		"trap ",
		"EXIT",
		"-covermode=atomic",
		"90.0",
		"95.0",
		"t+0 > f+0",
		"internal/fibc",
		"internal/oracle",
	} {
		if !strings.Contains(shText, req) {
			return fmt.Errorf("scripts/check.sh missing required gate rule %q", req)
		}
	}

	psText := string(psData)
	for _, req := range []string{
		"GOTOOLCHAIN = 'local'",
		"try {",
		"finally {",
		"-covermode=atomic",
		"-coverprofile ",
		"90.0",
		"95.0",
		"-le $CoverageFloor",
		"internal/fibc",
		"internal/oracle",
	} {
		if !strings.Contains(psText, req) {
			return fmt.Errorf("scripts/check.ps1 missing required gate rule %q", req)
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
