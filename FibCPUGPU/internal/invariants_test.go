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
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

const expectedModule = "github.com/agbruneau/Fibonacci/FibCPUGPU"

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
}

func fibCPUGPURoot(t *testing.T) string {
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
	root := fibCPUGPURoot(t)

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

	t.Run("NoColabTPU", TestNoColabTPU)

	t.Run("SkillsHygiene", func(t *testing.T) {
		t.Parallel()
		monoSkillsJSON := filepath.Join(root, "..", ".agents", "skills.json")
		if _, err := os.Stat(monoSkillsJSON); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s must not exist (stat err=%v)", monoSkillsJSON, err)
		}
		reqSkill := filepath.Join(root, ".agents", "skills", "fibcpugpu-verify", "SKILL.md")
		if _, err := os.Stat(reqSkill); err != nil {
			t.Fatalf("missing required skill %s: %v", reqSkill, err)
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
		if vErr := checkGoldenVectors(filepath.Join(root, "contracts"), filepath.Join(root, "..", "FibGPU", "contracts")); vErr != nil {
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
}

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

	if err := checkPowerShell51("bad.ps1", []byte("# \xc3\xa9\n")); err == nil {
		t.Error("expected non-ASCII rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte("$ErrorActionPreference = 'Stop'\nSet-StrictMode -Version Latest\na "+string([]byte{'&', '&'})+" b\n")); err == nil {
		t.Error("expected && rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte("$ErrorActionPreference = 'Stop'\nSet-StrictMode -Version Latest\na "+string([]byte{'|', '|'})+" b\n")); err == nil {
		t.Error("expected || rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte("$ErrorActionPreference = 'Stop'\nSet-StrictMode -Version Latest\nSet-"+"Content -Path a -Encoding UTF8\n")); err == nil {
		t.Error("expected Set-Content -Encoding UTF8 rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte("$ErrorActionPreference = 'Stop'\nSet-StrictMode -Version Latest\nif ($Is"+"Windows) {}\n")); err == nil {
		t.Error("expected $IsWindows rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte("$ErrorActionPreference = 'Stop'\nWrite-Host ok\n")); err == nil {
		t.Error("expected missing Set-StrictMode rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte("Set-StrictMode -Version Latest\nWrite-Host ok\n")); err == nil {
		t.Error("expected missing $ErrorActionPreference = 'Stop' rejection in .ps1")
	}
	if err := checkPowerShell51("bad.ps1", []byte("$ErrorActionPreference = 'Stop'\nSet-StrictMode -Version Latest\ngo test -cover"+"profile=coverage.out ./...\n")); err == nil {
		t.Error("expected -coverprofile= rejection in .ps1")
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
	badContractLit := []byte("package contracts_test\nvar s = \"go \" + \"run\"\nvar s2 = \"go run ./cmd/fibcpugpu\"\n")
	if err := checkContractsNoGoRun("contracts/bad2_test.go", badContractLit); err == nil {
		t.Error("expected go run literal rejection in contracts")
	}

	badNolint := []byte("package p\n//nol" + "int\nfunc f() {}\n")
	if err := checkGoComments("p/a.go", badNolint); err == nil {
		t.Error("expected bare nolint rejection")
	}
	badNosec := []byte("package p\n//nos" + "ec\nfunc f() {}\n")
	if err := checkGoComments("p/b.go", badNosec); err == nil {
		t.Error("expected bare nosec rejection")
	}
	badExcuse := []byte("package p\n// temporary " + "workaround for broken test\nfunc f() {}\n")
	if err := checkGoComments("p/c.go", badExcuse); err == nil {
		t.Error("expected excuse comment rejection")
	}
	if err := checkNonGoExcuseComments("scripts/bad.sh", []byte("# quick "+"hack\n")); err == nil {
		t.Error("expected script excuse comment rejection")
	}

	for _, badShell := range []string{
		"package p\nimport \"os/exec\"\nfunc f() { _ = exec.Command(\"bash\", \"-lc\", \"echo hi\") }\n",
		"package p\nimport \"os/exec\"\nfunc f() { _ = exec.Command(\"sh\", \"-c\", \"echo hi\") }\n",
		"package p\nimport \"os/exec\"\nfunc f() { _ = exec.Command(\"cmd\", \"/c\", \"dir\") }\n",
		"package p\nimport \"os/exec\"\nfunc f() { _ = exec.Command(\"powershell\", \"-Command\", \"Get-Date\") }\n",
		"package p\nvar s = \"bash -\" + \"lc\"\nvar s2 = \"bash -lc echo\"\n",
	} {
		if err := checkNoShellInjection("p/shell.go", []byte(badShell)); err == nil {
			t.Errorf("expected shell injection rejection for %q", badShell)
		}
	}

	if err := checkZeroCULocalGo("p/c.go", []byte("package p\nimport \"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/co"+"lab\"\n")); err == nil {
		t.Error("expected internal/colab import rejection")
	}
	if err := checkZeroCULocalGo("p/c2.go", []byte("package p\nimport \"os/exec\"\nfunc f() { _ = exec.Command(\"co"+"lab\", \"status\") }\n")); err == nil {
		t.Error("expected colab binary invocation rejection")
	}
	if err := checkZeroCULocalGo("p/c3.go", []byte("package p\nvar u = \"https://co"+"lab.research.google.com\"\n")); err == nil {
		t.Error("expected colab URL rejection")
	}
	if err := checkZeroCULocalGo("p/c4.go", []byte("package p\nvar args = []string{\"--target\", \"hyb\"+\"rid\"}\nvar s = \"--target=hyb\"+\"rid\"\n")); err == nil {
		t.Error("expected --target hybrid rejection in local paths")
	}
	if err := checkZeroCULocalGo("p/c5.go", []byte("package p\nvar args = []string{\"--target\", \"co\"+\"lab\"}\n")); err == nil {
		t.Error("expected --target colab slice rejection in local paths")
	}
	if err := checkNoColabTPU("p/tpu.go", []byte("package p\nvar f = \"--t\"+\"pu\"\n")); err == nil {
		t.Error("expected --tpu literal rejection")
	}
	if err := checkZeroColabScript("Makefile", []byte("check-co"+"lab-smoke:\n\techo hi\n")); err == nil {
		t.Error("expected colab script target rejection")
	}
	if !isScriptOrConfigFile("engines/cpu/Makefile") || !isScriptOrConfigFile("engines/cuda/Makefile") {
		t.Error("expected nested engines/*/Makefile to be scanned by script/config invariants")
	}
	if err := checkZeroColabScript("engines/cpu/Makefile", []byte("# --target co"+"lab\n")); err == nil {
		t.Error("expected nested Makefile colab violation rejection")
	}
	if err := checkNoColabTPUScript("engines/cpu/Makefile", []byte("# --t"+"pu\n")); err == nil {
		t.Error("expected nested Makefile --tpu violation rejection")
	}
	if err := checkNonGoExcuseComments("engines/cpu/Makefile", []byte("# quick "+"hack\n")); err == nil {
		t.Error("expected nested Makefile excuse comment rejection")
	}
	root := fibCPUGPURoot(t)
	scanned := findScriptAndConfigFiles(t, root)
	for _, mustScan := range []string{"Makefile", "engines/cpu/Makefile", "engines/cuda/Makefile"} {
		found := false
		for _, s := range scanned {
			if s == mustScan {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("findScriptAndConfigFiles missing %s", mustScan)
		}
	}

	tmpMD := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpMD, "target.md"), []byte("line1\nline2\n"), 0o600); err != nil {
		t.Fatalf("write temp target.md: %v", err)
	}
	if err := checkMarkdownLinks(tmpMD, "doc.md", []byte("[ok](target.md#L1-L2)\n")); err != nil {
		t.Errorf("expected valid markdown link to pass, got %v", err)
	}
	if err := checkMarkdownLinks(tmpMD, "doc.md", []byte("[broken](missing-target.md)\n")); err == nil {
		t.Error("expected broken relative markdown link rejection")
	}
	if err := checkMarkdownLinks(tmpMD, "doc.md", []byte("[oob](target.md#L1-L99)\n")); err == nil {
		t.Error("expected out-of-range markdown line anchor rejection")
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

	if err := checkNeighborImports("p/n.go", []byte("package p\nimport _ \"github.com/agbruneau/Fibonacci/FibGPU/internal/fibc\"\n")); err == nil {
		t.Error("expected neighbor internal import rejection")
	}

	if err := checkGoldenVectors(t.TempDir(), ""); err == nil {
		t.Error("expected missing golden vectors rejection")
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
	} {
		if err := checkNoBase10Residuals("bad.go", []byte(bad)); err == nil {
			t.Errorf("expected base-10 residual rejection for %q", bad)
		}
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
	for _, suffix := range []string{".exe", ".test", ".tmp", ".spill", ".prof", ".out", ".o", ".a", ".so"} {
		if strings.HasSuffix(rel, suffix) {
			return true
		}
	}
	return false
}

func isBinaryPath(rel string) bool {
	for _, suffix := range []string{".fibc", ".fibs", ".fibm", ".zst", ".png", ".ico", ".tar.gz", ".zip"} {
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
	justifiedNolintRe = regexp.MustCompile(`^//\s*nol` + `int:[a-z0-9,-]+\s+//\s+\S.{8,}$`)
	justifiedNosecRe  = regexp.MustCompile(`^(?://|#)\s*nos` + `ec\s+G[0-9]{3}(?:,G[0-9]{3})*\s+(?://|--)\s+\S.{8,}$`)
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

func checkNoShellInjection(rel string, data []byte) error {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, data, 0)
	if err != nil {
		return fmt.Errorf("parse %s: %w", rel, err)
	}
	bannedLits := []string{
		"cmd /c",
		"cmd.exe /c",
		"powershell -command",
		"powershell.exe -command",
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
		case *ast.BasicLit:
			if node.Kind == token.STRING {
				if val, uErr := strconv.Unquote(node.Value); uErr == nil {
					low := strings.ToLower(val)
					for _, banned := range bannedLits {
						if strings.Contains(low, banned) {
							violation = fmt.Errorf("SEC-EXEC-01 violation in %s: forbidden shell string %q", rel, banned)
							return false
						}
					}
				}
			}
		case *ast.CallExpr:
			if vErr := checkSliceForShell(rel, node.Args); vErr != nil {
				violation = vErr
				return false
			}
		case *ast.CompositeLit:
			if vErr := checkSliceForShell(rel, node.Elts); vErr != nil {
				violation = vErr
				return false
			}
		}
		return true
	})
	return violation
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

// TestZeroCULocalPaths enforces SEC-CU-01 / GM-COLAB-01: non-Colab local packages and local
// quality gates must never import internal/colab, invoke colab, or reference --target colab/hybrid.
func TestZeroCULocalPaths(t *testing.T) {
	t.Parallel()
	root := fibCPUGPURoot(t)

	for _, rel := range findFilesWithExt(t, root, ".go") {
		if strings.HasSuffix(rel, "_test.go") ||
			strings.HasPrefix(rel, "internal/colab/") ||
			strings.HasPrefix(rel, "internal/cli/") {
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
		if strings.HasPrefix(rel, "scripts/check-colab-") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		if vErr := checkZeroColabScript(rel, data); vErr != nil {
			t.Error(vErr)
		}
	}
}

// TestNoColabTPU enforces NoColabTPU across all production Go files and scripts.
func TestNoColabTPU(t *testing.T) {
	t.Parallel()
	root := fibCPUGPURoot(t)

	for _, rel := range findFilesWithExt(t, root, ".go") {
		if strings.HasSuffix(rel, "_test.go") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		if vErr := checkNoColabTPU(rel, data); vErr != nil {
			t.Error(vErr)
		}
	}
	for _, rel := range findScriptAndConfigFiles(t, root) {
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		if vErr := checkNoColabTPUScript(rel, data); vErr != nil {
			t.Error(vErr)
		}
	}
}

func checkNoColabTPUScript(rel string, data []byte) error {
	low := strings.ToLower(string(data))
	if strings.Contains(low, "--tpu") {
		return fmt.Errorf("NoColabTPU violation in %s: forbidden --tpu flag", rel)
	}
	return nil
}

func checkZeroCULocalGo(rel string, data []byte) error {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, data, 0)
	if err != nil {
		return fmt.Errorf("parse %s: %w", rel, err)
	}
	for _, imp := range file.Imports {
		impPath, uErr := strconv.Unquote(imp.Path.Value)
		if uErr != nil {
			continue
		}
		if strings.HasSuffix(impPath, "/internal/colab") || strings.Contains(strings.ToLower(impPath), "/colab") {
			return fmt.Errorf("ZeroCULocalPaths violation in %s: forbidden import %q", rel, impPath)
		}
	}
	bannedProd := []string{
		"colab.research.google.com",
		"google-colab-cli",
		"colab-mcp",
		"actioncolab",
		"--accelerator",
		"--colab-gpu",
		"--colab-cpu-workers",
		"--max-cu",
		"--allow-wan-export",
		"--target=colab",
		"--target=hybrid",
		"--target colab",
		"--target hybrid",
	}
	var violation error
	ast.Inspect(file, func(n ast.Node) bool {
		if violation != nil {
			return false
		}
		switch node := n.(type) {
		case *ast.Ident:
			if strings.EqualFold(node.Name, "ActionColab") {
				violation = fmt.Errorf("ZeroCULocalPaths violation in %s: forbidden identifier %q", rel, node.Name)
				return false
			}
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
				if low == "colab" || low == "colab.exe" {
					violation = fmt.Errorf("ZeroCULocalPaths violation in %s: forbidden colab token %q", rel, val)
					return false
				}
			}
		case *ast.CallExpr:
			if vErr := checkSliceForTargetColab(rel, node.Args); vErr != nil {
				violation = vErr
				return false
			}
		case *ast.CompositeLit:
			if vErr := checkSliceForTargetColab(rel, node.Elts); vErr != nil {
				violation = vErr
				return false
			}
		}
		return true
	})
	return violation
}

func checkSliceForTargetColab(rel string, exprs []ast.Expr) error {
	for i := 0; i+1 < len(exprs); i++ {
		a, okA := unquoteStringExpr(exprs[i])
		b, okB := unquoteStringExpr(exprs[i+1])
		if !okA || !okB {
			continue
		}
		if strings.EqualFold(a, "--target") {
			lb := strings.ToLower(b)
			if lb == "colab" || lb == "hybrid" {
				return fmt.Errorf("ZeroCULocalPaths violation in %s: forbidden --target %s", rel, lb)
			}
		}
	}
	return nil
}

func checkNoColabTPU(rel string, data []byte) error {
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
		expr, ok := n.(ast.Expr)
		if !ok {
			return true
		}
		if val, okU := unquoteStringExpr(expr); okU {
			low := strings.ToLower(val)
			if strings.Contains(low, "--tpu") {
				violation = fmt.Errorf("NoColabTPU violation in %s: forbidden --tpu literal %q", rel, val)
				return false
			}
		}
		return true
	})
	return violation
}

func checkZeroColabScript(rel string, data []byte) error {
	low := strings.ToLower(string(data))
	if strings.Contains(low, "colab") {
		return fmt.Errorf("ZeroCULocalPaths violation in %s: forbidden colab reference", rel)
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

func checkNeighborImports(rel string, data []byte) error {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, data, parser.ImportsOnly)
	if err != nil {
		return fmt.Errorf("parse imports of %s: %w", rel, err)
	}
	forbiddenPrefixes := []string{
		"github.com/agbruneau/Fibonacci/FibCPU",
		"github.com/agbruneau/Fibonacci/FibGPU",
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
// in FibCPUGPU/*.md resolves to an existing file and valid line range (DOC-05 / PRE-16).
func TestMarkdownLinksValid(t *testing.T) {
	t.Parallel()
	root := fibCPUGPURoot(t)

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
			return fmt.Errorf("%s contains broken relative markdown link %q: %w", rel, target, err)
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
			return fmt.Errorf("%s link target %q unreadable: %w", rel, target, rErr)
		}
		lineCount := bytes.Count(targetBytes, []byte{'\n'})
		if len(targetBytes) > 0 && targetBytes[len(targetBytes)-1] != '\n' {
			lineCount++
		}
		if startLine < 1 || endLine < startLine || endLine > lineCount {
			return fmt.Errorf("%s link %q line anchor out of range (1..%d)", rel, target, lineCount)
		}
	}
	return nil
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

func checkGoldenVectors(contractsDir, fibGPUContractsDir string) error {
	if _, err := os.Stat(filepath.Join(contractsDir, "vectors.json")); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("contracts/vectors.json must not exist in FibCPUGPU (stat err=%v)", err)
	}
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
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".fibc") {
			continue
		}
		if _, ok := expectedFiles[entry.Name()]; !ok {
			return fmt.Errorf("unexpected golden vector %s in %s", entry.Name(), contractsDir)
		}
		foundFiles++
	}
	if foundFiles != len(expectedFiles) {
		return fmt.Errorf("expected %d .fibc files in %s, found %d", len(expectedFiles), contractsDir, foundFiles)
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
		if fibGPUContractsDir != "" {
			refPath := filepath.Join(fibGPUContractsDir, gv.File)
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
