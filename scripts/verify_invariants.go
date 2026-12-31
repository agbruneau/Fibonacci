// verify_invariants.go - Unified repository invariant checker for the Fib monorepo.
//
// Zero third-party dependencies (Go standard library only), zero root go.mod,
// zero disk writes in --self-test mode, cross-OS (Linux, WSL2, macOS, Windows 11).
//
// Usage:
//
//	go run scripts/verify_invariants.go --module <cpu|gpu|colab|cockpit|all>
//	go run scripts/verify_invariants.go --module <cpu|gpu|colab|cockpit|all> --check <subtest>
//	go run scripts/verify_invariants.go --module <cpu|gpu|colab|cockpit|all> --self-test
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

type goldenVector struct {
	File    string
	N       uint64
	Bitlen  uint64
	ByteLen int
	SHA256  string
}

var gpuGoldenVectors = []goldenVector{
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

type walkConfig struct {
	skipDirs        []string
	ignoredExact    []string
	ignoredPrefixes []string
	ignoredSuffixes []string
	binarySuffixes  []string
	includePyInCfg  bool
}

type unsafeConfig struct {
	skipTestFiles bool
	allowedRel    string
	allowedProcs  []string
}

type commentConfig struct {
	allowJustified bool
	forbidTodo     bool
	checkNative    bool
	skipSelfPath   string
}

type shellConfig struct {
	strictAllowlist     bool
	allowedExecBinaries []string
	allowDynamicPrefix  string
}

type coverageHygieneConfig struct {
	gitignoreRequired []string
	shRequired        []string
	psRequired        []string
}

type moduleProfile struct {
	name                  string
	dir                   string
	expectedModule        string
	neighborCheck         string // "NoNeighborInternalImports" or "NoNeighborModuleImports"
	commentCheck          string // "NoUnjustifiedNolint" or "NoNolintOrTodoComments"
	walk                  walkConfig
	zeroThirdParty        bool
	unsafe                unsafeConfig
	comments              commentConfig
	neighborBanned        []string
	shell                 *shellConfig
	coverageHygiene       *coverageHygieneConfig
	markdownLinkAllowlist map[string][]string
	base10Mode            string // "", "cpu", or "gpu"
	checks                []string
}

var allModuleNames = []string{"cpu", "gpu", "colab", "cockpit"}

var moduleProfiles = map[string]moduleProfile{
	"cpu": {
		name:           "cpu",
		dir:            "CPU",
		expectedModule: "github.com/agbruneau/Fib/CPU",
		neighborCheck:  "NoNeighborInternalImports",
		commentCheck:   "NoUnjustifiedNolint",
		walk: walkConfig{
			skipDirs:        []string{".git", "build", "dist"},
			ignoredExact:    []string{"fibcalc"},
			ignoredPrefixes: []string{"dist/", "coverage."},
			ignoredSuffixes: []string{".exe", ".test", ".tmp", ".prof", ".out"},
			binarySuffixes:  []string{".pgo", ".fibc", ".lucc", ".fibs", ".fibm", ".zst", ".pdf", ".png", ".ico", ".tar.gz", ".zip"},
		},
		unsafe: unsafeConfig{},
		comments: commentConfig{
			allowJustified: false,
			skipSelfPath:   "internal/invariants_test.go",
		},
		markdownLinkAllowlist: map[string][]string{
			"docs/adr/0015-perf-audit-2026-12-decisions.md": {"../../internal/audit_ids_test.go"},
		},
		neighborBanned: []string{
			"github.com/agbruneau/Fib/GPU",
			"github.com/agbruneau/Fib/Colab",
			"github.com/agbruneau/Fib/Cockpit",
			"github.com/agbruneau/Fibonacci/",
		},
		base10Mode: "cpu",
		checks: []string{
			"EncodingAndLF",
			"PowerShell51Rules",
			"NoNeighborInternalImports",
			"NoBase10Residuals",
			"NoUnsafeImports",
			"NoUnjustifiedNolint",
			"ZeroCUAndNoColab",
			"MarkdownLinksValid",
			"DockerfileMakefileLdflagsParity",
		},
	},
	"gpu": {
		name:           "gpu",
		dir:            "GPU",
		expectedModule: "github.com/agbruneau/Fib/GPU",
		neighborCheck:  "NoNeighborInternalImports",
		commentCheck:   "NoUnjustifiedNolint",
		walk: walkConfig{
			skipDirs:        []string{".git", "build"},
			ignoredPrefixes: []string{"coverage."},
			ignoredSuffixes: []string{".exe", ".test", ".tmp", ".spill", ".prof", ".out", ".o", ".a", ".so", ".gcda", ".gcno", ".gcov"},
			binarySuffixes:  []string{".fibc", ".lucc", ".fibs", ".fibm", ".zst", ".png", ".ico", ".tar.gz", ".zip"},
		},
		zeroThirdParty: true,
		unsafe: unsafeConfig{
			allowedRel:   "internal/sysinfo/probe_windows.go",
			allowedProcs: []string{"procGlobalMemoryStatusEx", "procGetDiskFreeSpaceExW", "procGetVolumeInfoW"},
		},
		comments: commentConfig{
			checkNative: true,
		},
		neighborBanned: []string{
			"github.com/agbruneau/Fib/CPU",
			"github.com/agbruneau/Fib/Colab",
			"github.com/agbruneau/Fib/Cockpit",
			"github.com/agbruneau/Fibonacci/",
		},
		shell: &shellConfig{
			strictAllowlist:     true,
			allowedExecBinaries: []string{"fibtitan-cpu", "fibtitan-cuda", "nvidia-smi"},
			allowDynamicPrefix:  "internal/protocol/",
		},
		coverageHygiene: &coverageHygieneConfig{
			gitignoreRequired: []string{"*.key", "*.pem", "coverage.out", "*.gcda", "*.gcno", "*.gcov"},
			shRequired: []string{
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
			},
			psRequired: []string{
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
			},
		},
		base10Mode: "gpu",
		checks: []string{
			"EncodingAndLF",
			"PowerShell51Rules",
			"ZeroThirdPartyDeps",
			"NoUnsafeImports",
			"NoGoRunInContracts",
			"NoUnjustifiedNolint",
			"NoShellInjection",
			"ZeroCULocalPaths",
			"NoNeighborInternalImports",
			"MarkdownLinksValid",
			"GoldenVectorsAligned",
			"NoBase10Residuals",
			"CoverageGateAndHygieneRules",
			"SkillsHygiene",
		},
	},
	"colab": {
		name:           "colab",
		dir:            "Colab",
		expectedModule: "github.com/agbruneau/Fib/Colab",
		neighborCheck:  "NoNeighborModuleImports",
		commentCheck:   "NoNolintOrTodoComments",
		walk: walkConfig{
			skipDirs:        []string{".git", "build", "__pycache__"},
			ignoredPrefixes: []string{"coverage."},
			ignoredSuffixes: []string{".exe", ".test", ".tmp", ".out", ".pyc"},
			binarySuffixes:  []string{".fibc", ".lucc", ".png", ".ico", ".tar.gz", ".zip"},
			includePyInCfg:  true,
		},
		zeroThirdParty: true,
		comments: commentConfig{
			forbidTodo: true,
		},
		neighborBanned: []string{
			"github.com/agbruneau/Fib/CPU",
			"github.com/agbruneau/Fib/GPU",
			"github.com/agbruneau/Fib/Cockpit",
			"github.com/agbruneau/Fibonacci/",
		},
		shell: &shellConfig{},
		coverageHygiene: &coverageHygieneConfig{
			gitignoreRequired: []string{"/coverage.*", "coverage.out", "*.key", "*.pem", "*.seed", "*.pub", "*.fibc", "*.lucc", "*.cert.json"},
			shRequired: []string{
				"set -euo pipefail",
				"GOTOOLCHAIN=local",
				"ensure_go_toolchain",
				"trap ",
				"EXIT",
				"-covermode=atomic",
				"py_compile",
				"90.0",
				"95.0",
				"t+0 > f+0",
				"internal/budget",
				"internal/remoteprobe",
				"internal/report",
			},
			psRequired: []string{
				"GOTOOLCHAIN = 'local'",
				"Initialize-GoToolchain",
				"try {",
				"finally {",
				"-covermode=atomic",
				"-coverprofile ",
				"py_compile",
				"90.0",
				"95.0",
				"-le $CoverageFloor",
				"internal/budget",
				"internal/remoteprobe",
				"internal/report",
			},
		},
		checks: []string{
			"EncodingAndLF",
			"PowerShell51Rules",
			"ZeroThirdPartyDeps",
			"NoUnsafeImports",
			"NoNolintOrTodoComments",
			"NoShellInjection",
			"NoNeighborModuleImports",
			"ZeroCUAutomatedGates",
			"MarkdownLinksValid",
			"CoverageGateAndHygieneRules",
		},
	},
	"cockpit": {
		name:           "cockpit",
		dir:            "Cockpit",
		expectedModule: "github.com/agbruneau/Fib/Cockpit",
		neighborCheck:  "NoNeighborModuleImports",
		commentCheck:   "NoNolintOrTodoComments",
		walk: walkConfig{
			skipDirs: []string{
				".git", "build", "internal/webui/dist",
				"web/node_modules", "web/coverage", "web/test-results",
				"web/playwright-report", "web/.vite", "__pycache__",
			},
			ignoredPrefixes: []string{"coverage."},
			ignoredSuffixes: []string{".exe", ".test", ".tmp", ".out", ".pyc"},
			binarySuffixes:  []string{".fibc", ".lucc", ".png", ".ico", ".tar.gz", ".zip", ".woff2"},
			includePyInCfg:  true,
		},
		zeroThirdParty: true,
		unsafe: unsafeConfig{
			allowedRel:   "internal/adapters/proc_windows.go",
			allowedProcs: []string{"procSetInformationJobObject"},
		},
		comments: commentConfig{
			forbidTodo: true,
		},
		neighborBanned: []string{
			"github.com/agbruneau/Fib/CPU",
			"github.com/agbruneau/Fib/GPU",
			"github.com/agbruneau/Fib/Colab",
			"github.com/agbruneau/Fibonacci/",
		},
		shell: &shellConfig{},
		coverageHygiene: &coverageHygieneConfig{
			gitignoreRequired: []string{"/coverage.*", "coverage.out", "internal/webui/dist/", "*.key", "*.pem", "*.seed", "*.pub", "*.fibc", "*.lucc", "*.cert.json"},
			shRequired: []string{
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
			},
			psRequired: []string{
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
			},
		},
		checks: []string{
			"EncodingAndLF",
			"PowerShell51Rules",
			"ZeroThirdPartyDeps",
			"NoUnsafeImports",
			"NoNolintOrTodoComments",
			"NoShellInjection",
			"NoNeighborModuleImports",
			"NoInlineStyleJSX",
			"ZeroCUAutomatedGates",
			"MarkdownLinksValid",
			"CoverageGateAndHygieneRules",
		},
	},
}

func main() {
	moduleFlag := flag.String("module", "all", "target module: cpu, gpu, colab, cockpit, or all")
	checkFlag := flag.String("check", "", "optional single check name to execute")
	selfTestFlag := flag.Bool("self-test", false, "run in-memory negative witness self-tests")
	rootFlag := flag.String("root", "", "monorepo root directory (auto-detected if empty)")
	flag.Parse()

	modKey := strings.ToLower(strings.TrimSpace(*moduleFlag))
	var targets []string
	if modKey == "all" {
		targets = slices.Clone(allModuleNames)
	} else if _, ok := moduleProfiles[modKey]; ok {
		targets = []string{modKey}
	} else {
		fmt.Fprintf(os.Stderr, "FAIL: unknown --module %q (want cpu, gpu, colab, cockpit, or all)\n", *moduleFlag)
		os.Exit(2)
	}

	if *selfTestFlag {
		for _, m := range targets {
			if err := runModuleSelfTest(moduleProfiles[m]); err != nil {
				fmt.Fprintf(os.Stderr, "FAIL: verify_invariants --self-test --module %s:\n%v\n", m, err)
				os.Exit(1)
			}
		}
		fmt.Printf("verify_invariants --self-test (%s): PASS\n", modKey)
		return
	}

	repoRoot, err := resolveRepoRoot(*rootFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: %v\n", err)
		os.Exit(1)
	}

	var allErrs []error
	matchedCheck := false
	for _, m := range targets {
		prof := moduleProfiles[m]
		checksToRun := prof.checks
		if *checkFlag != "" {
			if !slices.Contains(prof.checks, *checkFlag) {
				if modKey != "all" {
					fmt.Fprintf(os.Stderr, "FAIL: module %s does not define check %q\n", m, *checkFlag)
					os.Exit(2)
				}
				continue
			}
			checksToRun = []string{*checkFlag}
			matchedCheck = true
		}
		modRoot := filepath.Join(repoRoot, prof.dir)
		for _, chk := range checksToRun {
			if err := runSingleCheck(repoRoot, modRoot, prof, chk); err != nil {
				allErrs = append(allErrs, fmt.Errorf("[%s/%s] %w", prof.dir, chk, err))
			}
		}
	}

	if *checkFlag != "" && modKey == "all" && !matchedCheck {
		fmt.Fprintf(os.Stderr, "FAIL: no module defines check %q\n", *checkFlag)
		os.Exit(2)
	}

	if modKey == "all" && *checkFlag == "" {
		if err := runMonorepoExtraChecks(repoRoot); err != nil {
			allErrs = append(allErrs, fmt.Errorf("[root] %w", err))
		}
	}

	if len(allErrs) > 0 {
		fmt.Fprintf(os.Stderr, "FAIL: verify_invariants detected violations:\n%v\n", errors.Join(allErrs...))
		os.Exit(1)
	}

	if *checkFlag != "" {
		fmt.Printf("verify_invariants (%s/%s): PASS\n", modKey, *checkFlag)
	} else {
		fmt.Printf("verify_invariants (%s): PASS\n", modKey)
	}
}

func resolveRepoRoot(explicit string) (string, error) {
	if explicit != "" {
		abs, err := filepath.Abs(explicit)
		if err != nil {
			return "", fmt.Errorf("resolve --root %q: %w", explicit, err)
		}
		if isRepoRoot(abs) {
			return abs, nil
		}
		return "", fmt.Errorf("%q is not a valid Fib repository root", abs)
	}

	cwd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("getwd: %w", err)
	}
	dir := cwd
	for {
		if isRepoRoot(dir) {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", fmt.Errorf("could not locate Fib repository root from %q", cwd)
}

func isRepoRoot(dir string) bool {
	for _, marker := range []string{
		filepath.Join("scripts", "verify_invariants.go"),
		filepath.Join("CPU", "go.mod"),
		filepath.Join("GPU", "go.mod"),
		filepath.Join("Colab", "go.mod"),
		filepath.Join("Cockpit", "go.mod"),
	} {
		if _, err := os.Stat(filepath.Join(dir, marker)); err != nil {
			return false
		}
	}
	return true
}

// -----------------------------------------------------------------------------
// Virtual/Real FS abstraction for zero-disk-write self-testing
// -----------------------------------------------------------------------------

type vfsEntry struct {
	data  []byte
	isDir bool
}

type fsView interface {
	Stat(absPath string) (isDir bool, err error)
	ReadFile(absPath string) ([]byte, error)
	ReadDirNames(absDir string) ([]string, error)
}

type realFS struct{}

func (realFS) Stat(absPath string) (bool, error) {
	info, err := os.Stat(absPath)
	if err != nil {
		return false, err
	}
	return info.IsDir(), nil
}

func (realFS) ReadFile(absPath string) ([]byte, error) {
	return os.ReadFile(absPath)
}

func (realFS) ReadDirNames(absDir string) ([]string, error) {
	entries, err := os.ReadDir(absDir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		out = append(out, e.Name())
	}
	return out, nil
}

type memFS map[string]vfsEntry

func normMemKey(p string) string {
	return filepath.ToSlash(filepath.Clean(p))
}

func (m memFS) Stat(absPath string) (bool, error) {
	key := normMemKey(absPath)
	if ent, ok := m[key]; ok {
		return ent.isDir, nil
	}
	prefix := key
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	for k := range m {
		if strings.HasPrefix(k, prefix) {
			return true, nil
		}
	}
	return false, os.ErrNotExist
}

func (m memFS) ReadFile(absPath string) ([]byte, error) {
	key := normMemKey(absPath)
	ent, ok := m[key]
	if !ok {
		return nil, os.ErrNotExist
	}
	if ent.isDir {
		return nil, errors.New("is a directory")
	}
	return ent.data, nil
}

func (m memFS) ReadDirNames(absDir string) ([]string, error) {
	prefix := normMemKey(absDir)
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	var names []string
	foundDir := false
	for k, ent := range m {
		if k == strings.TrimSuffix(prefix, "/") && ent.isDir {
			foundDir = true
			continue
		}
		if strings.HasPrefix(k, prefix) {
			foundDir = true
			rest := strings.TrimPrefix(k, prefix)
			if !strings.Contains(rest, "/") && !ent.isDir {
				names = append(names, rest)
			}
		}
	}
	if !foundDir {
		return nil, os.ErrNotExist
	}
	slices.Sort(names)
	return names, nil
}

// -----------------------------------------------------------------------------
// Dispatch & monorepo extras
// -----------------------------------------------------------------------------

func runSingleCheck(repoRoot, modRoot string, prof moduleProfile, checkName string) error {
	switch checkName {
	case "EncodingAndLF":
		files, err := walkFiles(modRoot, prof.walk)
		if err != nil {
			return err
		}
		if len(files) == 0 {
			return errors.New("no repository files found")
		}
		var errs []error
		for _, rel := range files {
			if hasAnySuffix(rel, prof.walk.binarySuffixes) {
				continue
			}
			data, rErr := os.ReadFile(filepath.Join(modRoot, filepath.FromSlash(rel)))
			if rErr != nil {
				return fmt.Errorf("read %s: %w", rel, rErr)
			}
			if vErr := checkEncodingAndLF(rel, data); vErr != nil {
				errs = append(errs, vErr)
			}
		}
		return errors.Join(errs...)

	case "PowerShell51Rules":
		ps1Files, err := findFilesWithExt(modRoot, prof.walk, ".ps1")
		if err != nil {
			return err
		}
		if len(ps1Files) == 0 {
			return errors.New("expected at least scripts/check.ps1")
		}
		var errs []error
		for _, rel := range ps1Files {
			data, rErr := os.ReadFile(filepath.Join(modRoot, filepath.FromSlash(rel)))
			if rErr != nil {
				return fmt.Errorf("read %s: %w", rel, rErr)
			}
			if vErr := checkPowerShell51(rel, data); vErr != nil {
				errs = append(errs, vErr)
			}
		}
		return errors.Join(errs...)

	case "ZeroThirdPartyDeps":
		data, err := os.ReadFile(filepath.Join(modRoot, "go.mod"))
		if err != nil {
			return fmt.Errorf("read go.mod: %w", err)
		}
		var errs []error
		if vErr := checkGoMod(prof.expectedModule, data); vErr != nil {
			errs = append(errs, vErr)
		}
		if _, sumErr := os.Stat(filepath.Join(modRoot, "go.sum")); !errors.Is(sumErr, os.ErrNotExist) {
			errs = append(errs, fmt.Errorf("go.sum must not exist in zero-dependency module (stat err=%v)", sumErr))
		}
		return errors.Join(errs...)

	case "NoUnsafeImports":
		goFiles, err := findFilesWithExt(modRoot, prof.walk, ".go")
		if err != nil {
			return err
		}
		var errs []error
		for _, rel := range goFiles {
			if prof.unsafe.skipTestFiles && strings.HasSuffix(rel, "_test.go") {
				continue
			}
			data, rErr := os.ReadFile(filepath.Join(modRoot, filepath.FromSlash(rel)))
			if rErr != nil {
				return fmt.Errorf("read %s: %w", rel, rErr)
			}
			if vErr := checkNoUnsafeImports(rel, data, prof.unsafe); vErr != nil {
				errs = append(errs, vErr)
			}
		}
		return errors.Join(errs...)

	case "NoGoRunInContracts":
		contractsDir := filepath.Join(modRoot, "contracts")
		entries, err := os.ReadDir(contractsDir)
		if err != nil {
			return fmt.Errorf("read contracts dir: %w", err)
		}
		foundGo := false
		var errs []error
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
				continue
			}
			foundGo = true
			rel := filepath.ToSlash(filepath.Join("contracts", entry.Name()))
			data, rErr := os.ReadFile(filepath.Join(modRoot, filepath.FromSlash(rel)))
			if rErr != nil {
				return fmt.Errorf("read %s: %w", rel, rErr)
			}
			if vErr := checkContractsNoGoRun(rel, data); vErr != nil {
				errs = append(errs, vErr)
			}
		}
		if !foundGo {
			return errors.New("expected at least one Go test file in contracts/")
		}
		return errors.Join(errs...)

	case "NoUnjustifiedNolint", "NoNolintOrTodoComments":
		goFiles, err := findFilesWithExt(modRoot, prof.walk, ".go")
		if err != nil {
			return err
		}
		if len(goFiles) == 0 {
			return errors.New("no Go files found")
		}
		var errs []error
		for _, rel := range goFiles {
			if prof.comments.skipSelfPath != "" && rel == prof.comments.skipSelfPath {
				continue
			}
			data, rErr := os.ReadFile(filepath.Join(modRoot, filepath.FromSlash(rel)))
			if rErr != nil {
				return fmt.Errorf("read %s: %w", rel, rErr)
			}
			if vErr := checkGoComments(rel, data, prof.comments); vErr != nil {
				errs = append(errs, vErr)
			}
		}
		if prof.comments.checkNative {
			nativeFiles, nErr := findNativeSourceFiles(modRoot, prof.walk)
			if nErr != nil {
				return nErr
			}
			for _, rel := range nativeFiles {
				data, rErr := os.ReadFile(filepath.Join(modRoot, filepath.FromSlash(rel)))
				if rErr != nil {
					return fmt.Errorf("read %s: %w", rel, rErr)
				}
				if vErr := checkNativeSuppressionsAndExcuses(rel, data); vErr != nil {
					errs = append(errs, vErr)
				}
			}
		}
		cfgFiles, cErr := findScriptAndConfigFiles(modRoot, prof.walk)
		if cErr != nil {
			return cErr
		}
		for _, rel := range cfgFiles {
			data, rErr := os.ReadFile(filepath.Join(modRoot, filepath.FromSlash(rel)))
			if rErr != nil {
				return fmt.Errorf("read %s: %w", rel, rErr)
			}
			if vErr := checkHashComments(rel, data, prof.comments); vErr != nil {
				errs = append(errs, vErr)
			}
		}
		return errors.Join(errs...)

	case "NoShellInjection":
		goFiles, err := findFilesWithExt(modRoot, prof.walk, ".go")
		if err != nil {
			return err
		}
		var errs []error
		for _, rel := range goFiles {
			if strings.HasSuffix(rel, "_test.go") {
				continue
			}
			data, rErr := os.ReadFile(filepath.Join(modRoot, filepath.FromSlash(rel)))
			if rErr != nil {
				return fmt.Errorf("read %s: %w", rel, rErr)
			}
			if vErr := checkNoShellInjection(rel, data, *prof.shell); vErr != nil {
				errs = append(errs, vErr)
			}
		}
		return errors.Join(errs...)

	case "NoNeighborInternalImports", "NoNeighborModuleImports":
		goFiles, err := findFilesWithExt(modRoot, prof.walk, ".go")
		if err != nil {
			return err
		}
		var errs []error
		for _, rel := range goFiles {
			data, rErr := os.ReadFile(filepath.Join(modRoot, filepath.FromSlash(rel)))
			if rErr != nil {
				return fmt.Errorf("read %s: %w", rel, rErr)
			}
			if vErr := checkNeighborImports(rel, data, prof.neighborBanned); vErr != nil {
				errs = append(errs, vErr)
			}
		}
		return errors.Join(errs...)

	case "NoInlineStyleJSX":
		tsxFiles, err := findFilesWithExt(modRoot, prof.walk, ".tsx")
		if err != nil {
			return err
		}
		var errs []error
		for _, rel := range tsxFiles {
			if !strings.HasPrefix(rel, "web/src/") {
				continue
			}
			data, rErr := os.ReadFile(filepath.Join(modRoot, filepath.FromSlash(rel)))
			if rErr != nil {
				return fmt.Errorf("read %s: %w", rel, rErr)
			}
			if vErr := checkNoInlineStyleJSX(rel, data); vErr != nil {
				errs = append(errs, vErr)
			}
		}
		return errors.Join(errs...)

	case "ZeroCUAndNoColab":
		goFiles, err := findFilesWithExt(modRoot, prof.walk, ".go")
		if err != nil {
			return err
		}
		var errs []error
		for _, rel := range goFiles {
			if strings.HasSuffix(rel, "_test.go") {
				continue
			}
			data, rErr := os.ReadFile(filepath.Join(modRoot, filepath.FromSlash(rel)))
			if rErr != nil {
				return fmt.Errorf("read %s: %w", rel, rErr)
			}
			if vErr := checkNoColabReferences(rel, data); vErr != nil {
				errs = append(errs, vErr)
			}
		}
		return errors.Join(errs...)

	case "ZeroCULocalPaths":
		goFiles, err := findFilesWithExt(modRoot, prof.walk, ".go")
		if err != nil {
			return err
		}
		var errs []error
		for _, rel := range goFiles {
			if strings.HasSuffix(rel, "_test.go") {
				continue
			}
			data, rErr := os.ReadFile(filepath.Join(modRoot, filepath.FromSlash(rel)))
			if rErr != nil {
				return fmt.Errorf("read %s: %w", rel, rErr)
			}
			if vErr := checkZeroCULocalGo(rel, data); vErr != nil {
				errs = append(errs, vErr)
			}
		}
		cfgFiles, cErr := findScriptAndConfigFiles(modRoot, prof.walk)
		if cErr != nil {
			return cErr
		}
		for _, rel := range cfgFiles {
			data, rErr := os.ReadFile(filepath.Join(modRoot, filepath.FromSlash(rel)))
			if rErr != nil {
				return fmt.Errorf("read %s: %w", rel, rErr)
			}
			if vErr := checkZeroColabScript(rel, data); vErr != nil {
				errs = append(errs, vErr)
			}
		}
		return errors.Join(errs...)

	case "ZeroCUAutomatedGates":
		var errs []error
		for _, rel := range []string{"Makefile", "scripts/check.sh", "scripts/check.ps1"} {
			data, rErr := os.ReadFile(filepath.Join(modRoot, filepath.FromSlash(rel)))
			if rErr != nil {
				return fmt.Errorf("read %s: %w", rel, rErr)
			}
			if vErr := checkZeroCUGateScript(rel, data); vErr != nil {
				errs = append(errs, vErr)
			}
		}
		if prof.name == "colab" {
			smokeData, sErr := os.ReadFile(filepath.Join(modRoot, "scripts", "remote_smoke_optin.sh"))
			if sErr != nil {
				return fmt.Errorf("read scripts/remote_smoke_optin.sh: %w", sErr)
			}
			if vErr := checkOptInSmokeGuard(smokeData); vErr != nil {
				errs = append(errs, vErr)
			}
			sshData, shErr := os.ReadFile(filepath.Join(modRoot, "scripts", "ssh_smoke_optin.sh"))
			if shErr != nil {
				return fmt.Errorf("read scripts/ssh_smoke_optin.sh: %w", shErr)
			}
			if vErr := checkOptInSSHSmokeGuard(sshData); vErr != nil {
				errs = append(errs, vErr)
			}
		}
		return errors.Join(errs...)

	case "MarkdownLinksValid":
		mdFiles, err := findFilesWithExt(modRoot, prof.walk, ".md")
		if err != nil {
			return err
		}
		if len(mdFiles) == 0 {
			return errors.New("no markdown files found")
		}
		var errs []error
		for _, rel := range mdFiles {
			data, rErr := os.ReadFile(filepath.Join(modRoot, filepath.FromSlash(rel)))
			if rErr != nil {
				return fmt.Errorf("read %s: %w", rel, rErr)
			}
			if vErr := checkMarkdownLinks(realFS{}, modRoot, rel, data, prof.markdownLinkAllowlist); vErr != nil {
				errs = append(errs, vErr)
			}
		}
		return errors.Join(errs...)

	case "GoldenVectorsAligned":
		return checkGoldenVectors(realFS{}, filepath.Join(modRoot, "contracts"), "")

	case "NoBase10Residuals":
		files, err := walkFiles(modRoot, prof.walk)
		if err != nil {
			return err
		}
		var errs []error
		for _, rel := range files {
			if !isBase10ScannedFile(rel, prof.base10Mode) {
				continue
			}
			data, rErr := os.ReadFile(filepath.Join(modRoot, filepath.FromSlash(rel)))
			if rErr != nil {
				return fmt.Errorf("read %s: %w", rel, rErr)
			}
			if vErr := checkNoBase10Residuals(rel, data, prof.base10Mode); vErr != nil {
				errs = append(errs, vErr)
			}
		}
		return errors.Join(errs...)

	case "CoverageGateAndHygieneRules":
		lintData, err := os.ReadFile(filepath.Join(modRoot, ".golangci.yml"))
		if err != nil {
			return fmt.Errorf("read .golangci.yml: %w", err)
		}
		ignoreData, err := os.ReadFile(filepath.Join(modRoot, ".gitignore"))
		if err != nil {
			return fmt.Errorf("read .gitignore: %w", err)
		}
		shData, err := os.ReadFile(filepath.Join(modRoot, "scripts", "check.sh"))
		if err != nil {
			return fmt.Errorf("read scripts/check.sh: %w", err)
		}
		psData, err := os.ReadFile(filepath.Join(modRoot, "scripts", "check.ps1"))
		if err != nil {
			return fmt.Errorf("read scripts/check.ps1: %w", err)
		}
		return checkCoverageGateAndHygiene(*prof.coverageHygiene, lintData, ignoreData, shData, psData)

	case "SkillsHygiene":
		var errs []error
		monoSkillsJSON := filepath.Join(repoRoot, ".agents", "skills.json")
		if _, err := os.Stat(monoSkillsJSON); !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, fmt.Errorf("%s must not exist (stat err=%v)", monoSkillsJSON, err))
		}
		skillsDir := filepath.Join(modRoot, ".agents", "skills")
		if err := checkSkillsDir(modRoot, skillsDir); err != nil {
			errs = append(errs, err)
		}
		return errors.Join(errs...)

	case "DockerfileMakefileLdflagsParity":
		makefileData, err := os.ReadFile(filepath.Join(modRoot, "Makefile"))
		if err != nil {
			return fmt.Errorf("read Makefile: %w", err)
		}
		dockerfileData, err := os.ReadFile(filepath.Join(modRoot, "Dockerfile"))
		if err != nil {
			return fmt.Errorf("read Dockerfile: %w", err)
		}
		return checkDockerfileMakefileLdflagsParity(makefileData, dockerfileData)

	default:
		return fmt.Errorf("unknown check %q", checkName)
	}
}

func runMonorepoExtraChecks(repoRoot string) error {
	var errs []error

	// Always forbid .agents/skills.json and legacy Architecture/ at monorepo root.
	monoSkillsJSON := filepath.Join(repoRoot, ".agents", "skills.json")
	if _, err := os.Stat(monoSkillsJSON); !errors.Is(err, os.ErrNotExist) {
		errs = append(errs, fmt.Errorf("%s must not exist (stat err=%v)", monoSkillsJSON, err))
	}
	legacyArchDir := filepath.Join(repoRoot, "Architecture")
	if _, err := os.Stat(legacyArchDir); !errors.Is(err, os.ErrNotExist) {
		errs = append(errs, fmt.Errorf("%s must not exist (superseded by Docs/; stat err=%v)", legacyArchDir, err))
	}

	// Scan Docs/** whenever Docs/ exists (EncodingAndLF + MarkdownLinksValid).
	docsRoot := filepath.Join(repoRoot, "Docs")
	if info, err := os.Stat(docsRoot); err == nil && info.IsDir() {
		docsWalk := walkConfig{
			skipDirs:       []string{".git"},
			binarySuffixes: []string{".png", ".ico", ".pdf", ".zip", ".tar.gz"},
		}
		files, wErr := walkFiles(docsRoot, docsWalk)
		if wErr != nil {
			errs = append(errs, wErr)
		} else {
			for _, rel := range files {
				if hasAnySuffix(rel, docsWalk.binarySuffixes) {
					continue
				}
				data, rErr := os.ReadFile(filepath.Join(docsRoot, filepath.FromSlash(rel)))
				if rErr != nil {
					errs = append(errs, fmt.Errorf("read Docs/%s: %w", rel, rErr))
					continue
				}
				if vErr := checkEncodingAndLF("Docs/"+rel, data); vErr != nil {
					errs = append(errs, vErr)
				}
				if strings.HasSuffix(rel, ".md") {
					if vErr := checkMarkdownLinks(realFS{}, docsRoot, rel, data, nil); vErr != nil {
						errs = append(errs, vErr)
					}
				}
			}
		}
	}

	// Scan formal/** whenever formal/ exists (EncodingAndLF + PowerShell51Rules on formal/scripts/*.ps1).
	formalRoot := filepath.Join(repoRoot, "formal")
	if info, err := os.Stat(formalRoot); err == nil && info.IsDir() {
		formalWalk := walkConfig{
			skipDirs:        []string{".git", "build", "__pycache__", ".tools", "tools"},
			ignoredPrefixes: []string{"coverage."},
			ignoredSuffixes: []string{".exe", ".test", ".tmp", ".out", ".pyc"},
			binarySuffixes:  []string{".jar", ".zip", ".tar.gz", ".png", ".ico"},
		}
		files, wErr := walkFiles(formalRoot, formalWalk)
		if wErr != nil {
			errs = append(errs, wErr)
		} else {
			for _, rel := range files {
				if hasAnySuffix(rel, formalWalk.binarySuffixes) {
					continue
				}
				data, rErr := os.ReadFile(filepath.Join(formalRoot, filepath.FromSlash(rel)))
				if rErr != nil {
					errs = append(errs, fmt.Errorf("read formal/%s: %w", rel, rErr))
					continue
				}
				if vErr := checkEncodingAndLF("formal/"+rel, data); vErr != nil {
					errs = append(errs, vErr)
				}
				if strings.HasPrefix(rel, "scripts/") && strings.HasSuffix(rel, ".ps1") {
					if vErr := checkPowerShell51("formal/"+rel, data); vErr != nil {
						errs = append(errs, vErr)
					}
				}
			}
		}
	}

	// Scan <repoRoot>/.agents/skills whenever it exists (SkillsHygiene + MarkdownLinksValid).
	rootSkillsDir := filepath.Join(repoRoot, ".agents", "skills")
	if info, err := os.Stat(rootSkillsDir); err == nil && info.IsDir() {
		if vErr := checkSkillsDir(repoRoot, rootSkillsDir); vErr != nil {
			errs = append(errs, vErr)
		}
		mdFiles, mErr := findFilesWithExt(rootSkillsDir, walkConfig{skipDirs: []string{".git"}}, ".md")
		if mErr != nil {
			errs = append(errs, mErr)
		} else {
			for _, rel := range mdFiles {
				data, rErr := os.ReadFile(filepath.Join(rootSkillsDir, filepath.FromSlash(rel)))
				if rErr != nil {
					errs = append(errs, fmt.Errorf("read .agents/skills/%s: %w", rel, rErr))
					continue
				}
				if vErr := checkMarkdownLinks(realFS{}, rootSkillsDir, rel, data, nil); vErr != nil {
					errs = append(errs, vErr)
				}
			}
		}
	}

	return errors.Join(errs...)
}

func checkSkillsDir(relBase, skillsDir string) error {
	if _, err := os.Stat(skillsDir); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	skillMDs, err := findNamedFiles(skillsDir, "SKILL.md")
	if err != nil {
		return err
	}
	var errs []error
	for _, absPath := range skillMDs {
		data, rErr := os.ReadFile(absPath)
		if rErr != nil {
			errs = append(errs, fmt.Errorf("read %s: %w", absPath, rErr))
			continue
		}
		rel, _ := filepath.Rel(relBase, absPath)
		if vErr := checkSkillMD(filepath.ToSlash(rel), data); vErr != nil {
			errs = append(errs, vErr)
		}
	}
	return errors.Join(errs...)
}

// -----------------------------------------------------------------------------
// File walking & filtering helpers
// -----------------------------------------------------------------------------

func walkFiles(root string, cfg walkConfig) ([]string, error) {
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
			if slices.Contains(cfg.skipDirs, rel) || strings.HasSuffix(rel, "/__pycache__") {
				return filepath.SkipDir
			}
			return nil
		}
		if slices.Contains(cfg.ignoredExact, rel) ||
			hasAnyPrefix(rel, cfg.ignoredPrefixes) ||
			hasAnySuffix(rel, cfg.ignoredSuffixes) {
			return nil
		}
		out = append(out, rel)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk %s: %w", root, err)
	}
	return out, nil
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func hasAnySuffix(s string, suffixes []string) bool {
	for _, suf := range suffixes {
		if strings.HasSuffix(s, suf) {
			return true
		}
	}
	return false
}

func findFilesWithExt(root string, cfg walkConfig, ext string) ([]string, error) {
	files, err := walkFiles(root, cfg)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, rel := range files {
		if strings.HasSuffix(rel, ext) {
			out = append(out, rel)
		}
	}
	return out, nil
}

func findNativeSourceFiles(root string, cfg walkConfig) ([]string, error) {
	files, err := walkFiles(root, cfg)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, rel := range files {
		if hasAnySuffix(rel, []string{".c", ".h", ".cpp", ".hpp", ".cu", ".cuh"}) {
			out = append(out, rel)
		}
	}
	return out, nil
}

func findScriptAndConfigFiles(root string, cfg walkConfig) ([]string, error) {
	files, err := walkFiles(root, cfg)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, rel := range files {
		if rel == ".golangci.yml" ||
			filepath.Base(rel) == "Makefile" ||
			strings.HasSuffix(rel, ".sh") ||
			strings.HasSuffix(rel, ".ps1") ||
			strings.HasSuffix(rel, ".env") ||
			(cfg.includePyInCfg && strings.HasSuffix(rel, ".py")) {
			out = append(out, rel)
		}
	}
	return out, nil
}

func findNamedFiles(dir, targetName string) ([]string, error) {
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
		return nil, fmt.Errorf("walk %s: %w", dir, err)
	}
	return out, nil
}

// -----------------------------------------------------------------------------
// Individual invariant checkers
// -----------------------------------------------------------------------------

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
	ps1ErrorActionStopRe = regexp.MustCompile(`(?m)^\s*\$ErrorActionPreference\s*=\s*['"]Stop['"]`)
	ps1SetContentUTF8Re  = regexp.MustCompile(`(?i)\bset-content\b[^\n]*-encoding\s+['"]?utf8\b`)
	ps1IsWindowsRe       = regexp.MustCompile(`(?i)\$IsWindows\b`)
	ps1CoverProfileEqRe  = regexp.MustCompile(`(?i)(?:^|\s)-coverprofile=`)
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

func checkGoMod(expectedModule string, data []byte) error {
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

func checkNoUnsafeImports(rel string, data []byte, cfg unsafeConfig) error {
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
	if cfg.allowedRel == "" {
		return fmt.Errorf("NoUnsafeImports violation in %s: import %q is forbidden", rel, "unsafe")
	}
	if rel != cfg.allowedRel {
		return fmt.Errorf("NoUnsafeImports violation in %s: import %q is strictly confined to %s", rel, "unsafe", cfg.allowedRel)
	}
	if !hasWindowsBuildTag(file) {
		return fmt.Errorf("NoUnsafeImports violation in %s: missing //go:build windows constraint", rel)
	}
	if unsafeAlias == "." || unsafeAlias == "_" {
		return fmt.Errorf("NoUnsafeImports violation in %s: unsafe import alias %q is forbidden", rel, unsafeAlias)
	}

	allowedPtrArgs := map[ast.Node]bool{}
	var violation error

	ast.Inspect(file, func(n ast.Node) bool {
		if violation != nil {
			return false
		}
		switch node := n.(type) {
		case *ast.CallExpr:
			if sel, ok := node.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Call" {
				if id, okID := sel.X.(*ast.Ident); okID && slices.Contains(cfg.allowedProcs, id.Name) {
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
	if !ok || len(inner.Args) != 1 {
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
	nolintDirectiveRe   = regexp.MustCompile(`(?i)^//\s*nol` + `int\b`)
	nosecDirectiveRe    = regexp.MustCompile(`(?i)^//\s*#?\s*nos` + `ec\b`)
	justifiedNolintRe   = regexp.MustCompile(`^//\s*nol` + `int:[a-z0-9,-]+\s+//\s+\S.{8,}$`)
	justifiedNosecRe    = regexp.MustCompile(`^//\s*#?\s*nos` + `ec\s+G[0-9]{3}(?:,G[0-9]{3})*\s+(?://|--)\s+\S.{8,}$`)
	pragmaDiagIgnoredRe = regexp.MustCompile(`(?i)#\s*prag` + `ma\b[^\n]*diagnostic\s+ignored\b`)
	todoFixmeRe         = regexp.MustCompile(`(?i)\b(` + "TO" + "DO" + `|` + "FIX" + "ME" + `)\b`)
	excusePatternRe     = regexp.MustCompile(`(?i)\b(` +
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

func checkGoComments(rel string, data []byte, cfg commentConfig) error {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, data, parser.ParseComments)
	if err != nil {
		return fmt.Errorf("parse %s: %w", rel, err)
	}
	for _, cg := range file.Comments {
		for _, c := range cg.List {
			if err := validateCommentLine(rel, c.Text, cfg); err != nil {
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

func checkHashComments(rel string, data []byte, cfg commentConfig) error {
	for line := range strings.SplitSeq(string(data), "\n") {
		idx := strings.IndexByte(line, '#')
		if idx < 0 {
			continue
		}
		if err := validateCommentLine(rel, line[idx:], cfg); err != nil {
			return err
		}
	}
	return nil
}

func validateCommentLine(rel, text string, cfg commentConfig) error {
	if excusePatternRe.MatchString(text) {
		return fmt.Errorf("%s contains banned excuse/rationalization comment: %q", rel, text)
	}
	if cfg.forbidTodo && todoFixmeRe.MatchString(text) {
		return fmt.Errorf("%s contains forbidden marker in comment: %q", rel, text)
	}
	trimmed := strings.TrimSpace(text)
	lower := strings.ToLower(trimmed)
	nolintWord := "nol" + "int"
	nosecWord := "nos" + "ec"
	if cfg.allowJustified {
		if nolintDirectiveRe.MatchString(trimmed) {
			if strings.Contains(lower, nolintWord+":all") || !justifiedNolintRe.MatchString(trimmed) {
				return fmt.Errorf("%s contains unjustified %s directive %q", rel, nolintWord, text)
			}
		}
		if nosecDirectiveRe.MatchString(trimmed) {
			if !justifiedNosecRe.MatchString(trimmed) {
				return fmt.Errorf("%s contains unjustified %s directive %q", rel, nosecWord, text)
			}
		}
		return nil
	}
	if strings.Contains(lower, nolintWord) {
		return fmt.Errorf("%s contains forbidden %s directive %q", rel, nolintWord, text)
	}
	if strings.Contains(lower, nosecWord) {
		return fmt.Errorf("%s contains forbidden %s directive %q", rel, nosecWord, text)
	}
	if cfg.checkNative && pragmaDiagIgnoredRe.MatchString(text) {
		return fmt.Errorf("%s contains forbidden pragma diagnostic suppression %q", rel, text)
	}
	return nil
}

func checkNoShellInjection(rel string, data []byte, cfg shellConfig) error {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, data, 0)
	if err != nil {
		return fmt.Errorf("parse %s: %w", rel, err)
	}

	execAliases := map[string]bool{}
	osAliases := map[string]bool{}
	syscallAliases := map[string]bool{}
	var execDotImport, osDotImport, syscallDotImport bool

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
		"cmd " + "/c",
		"cmd.exe " + "/c",
		"powershell " + "-command",
		"powershell.exe " + "-command",
		"pwsh " + "-command",
		"pwsh.exe " + "-command",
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
			if vErr := checkProcessExecCall(rel, node, execAliases, osAliases, syscallAliases, execDotImport, osDotImport, syscallDotImport, hasWorkerAllowlist, cfg); vErr != nil {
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
	cfg shellConfig,
) error {
	pkgName, fnName := callPkgAndFunc(call.Fun)
	if pkgName == "" {
		if osDot && fnName == "StartProcess" {
			return fmt.Errorf("SEC-EXEC-01 violation in %s: os.StartProcess is forbidden", rel)
		}
		if syscallDot && (fnName == "Exec" || fnName == "ForkExec" || fnName == "StartProcess") {
			return fmt.Errorf("SEC-EXEC-01 violation in %s: syscall.%s is forbidden", rel, fnName)
		}
		if cfg.strictAllowlist && execDot && (fnName == "Command" || fnName == "CommandContext") {
			return checkExecCommandArgs(rel, fnName, call.Args, hasWorkerAllowlist, cfg)
		}
		return nil
	}
	if osAliases[pkgName] && fnName == "StartProcess" {
		return fmt.Errorf("SEC-EXEC-01 violation in %s: os.StartProcess is forbidden", rel)
	}
	if syscallAliases[pkgName] && (fnName == "Exec" || fnName == "ForkExec" || fnName == "StartProcess") {
		return fmt.Errorf("SEC-EXEC-01 violation in %s: syscall.%s is forbidden", rel, fnName)
	}
	if cfg.strictAllowlist && execAliases[pkgName] && (fnName == "Command" || fnName == "CommandContext") {
		return checkExecCommandArgs(rel, fnName, call.Args, hasWorkerAllowlist, cfg)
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

func checkExecCommandArgs(rel, fnName string, args []ast.Expr, hasWorkerAllowlist bool, cfg shellConfig) error {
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
		if !slices.Contains(cfg.allowedExecBinaries, base) {
			return fmt.Errorf("SEC-EXEC-01 violation in %s: non-allowlisted binary %q in %s", rel, val, fnName)
		}
		return nil
	}
	if cfg.allowDynamicPrefix != "" && strings.HasPrefix(rel, cfg.allowDynamicPrefix) && hasWorkerAllowlist {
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

func checkNeighborImports(rel string, data []byte, forbiddenPrefixes []string) error {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, data, parser.ImportsOnly)
	if err != nil {
		return fmt.Errorf("parse imports of %s: %w", rel, err)
	}
	for _, imp := range file.Imports {
		impPath, uErr := strconv.Unquote(imp.Path.Value)
		if uErr != nil {
			continue
		}
		for _, prefix := range forbiddenPrefixes {
			if impPath == prefix || strings.HasPrefix(impPath, prefix+"/") || (strings.HasSuffix(prefix, "/") && strings.HasPrefix(impPath, prefix)) {
				return fmt.Errorf("isolation violation in %s: forbidden neighbor import %q", rel, impPath)
			}
		}
	}
	return nil
}

var jsxInlineStyleRe = regexp.MustCompile(`\bstyle\s*=\s*\{`)

func checkNoInlineStyleJSX(rel string, data []byte) error {
	if jsxInlineStyleRe.Match(data) {
		return fmt.Errorf("SEC-CKP-03 violation in %s: inline style={...} JSX prop is forbidden under style-src 'self'", rel)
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

func checkOptInSmokeGuard(data []byte) error {
	text := string(data)
	if !strings.Contains(text, "FIBCOLAB_LIVE_CU") {
		return errors.New("remote_smoke_optin.sh must be locked behind FIBCOLAB_LIVE_CU=1")
	}
	if !strings.Contains(text, "cross-verify 1M") {
		return errors.New("remote_smoke_optin.sh must run L4 cross-verify 1M smoke check")
	}
	if !strings.Contains(text, "--max-cu 0.35") {
		return errors.New("remote_smoke_optin.sh must enforce the --max-cu 0.35 cap")
	}
	if !strings.Contains(text, "--yes-"+"spend-cu") {
		return errors.New("remote_smoke_optin.sh must pass explicit --yes-spend-cu after FIBCOLAB_LIVE_CU=1 check")
	}
	if !strings.Contains(text, "REMOTE_DUAL_ENGINE_AGREEMENT") {
		return errors.New("remote_smoke_optin.sh must verify REMOTE_DUAL_ENGINE_AGREEMENT")
	}
	if !strings.Contains(text, "remote_purged") {
		return errors.New("remote_smoke_optin.sh must verify D-08 remote_purged=true")
	}
	if !strings.Contains(text, "session_stopped") {
		return errors.New("remote_smoke_optin.sh must verify session_stopped=true")
	}
	return nil
}

func checkOptInSSHSmokeGuard(data []byte) error {
	text := string(data)
	if !strings.Contains(text, "FIBCOLAB_LIVE_SSH") {
		return errors.New("ssh_smoke_optin.sh must be locked behind FIBCOLAB_LIVE_SSH=1")
	}
	if !strings.Contains(text, "cross-verify 1M") {
		return errors.New("ssh_smoke_optin.sh must run cross-verify 1M smoke check")
	}
	if !strings.Contains(text, "--provider ssh") {
		return errors.New("ssh_smoke_optin.sh must explicitly pass --provider ssh")
	}
	if !strings.Contains(text, "--max-usd 0.50") {
		return errors.New("ssh_smoke_optin.sh must enforce the --max-usd 0.50 cap")
	}
	if !strings.Contains(text, "--yes-"+"spend-usd") {
		return errors.New("ssh_smoke_optin.sh must pass explicit --yes-spend-usd after FIBCOLAB_LIVE_SSH=1 check")
	}
	if !strings.Contains(text, "REMOTE_DUAL_ENGINE_AGREEMENT") {
		return errors.New("ssh_smoke_optin.sh must verify REMOTE_DUAL_ENGINE_AGREEMENT")
	}
	if !strings.Contains(text, "remote_purged") {
		return errors.New("ssh_smoke_optin.sh must verify D-08 remote_purged=true")
	}
	return nil
}

var mdLineAnchorRe = regexp.MustCompile(`^L(\d+)(?:-L(\d+))?$`)

func checkMarkdownLinks(fsys fsView, root, rel string, data []byte, allowlist map[string][]string) error {
	baseDir := filepath.Dir(filepath.Join(root, filepath.FromSlash(rel)))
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
		if allowlist != nil && slices.Contains(allowlist[rel], target) {
			continue
		}
		filePart, fragPart, _ := strings.Cut(target, "#")
		if filePart == "" {
			continue
		}
		if decoded, uErr := url.PathUnescape(filePart); uErr == nil {
			filePart = decoded
		}
		absTarget := filepath.Join(baseDir, filepath.FromSlash(filePart))
		isDir, err := fsys.Stat(absTarget)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s contains broken relative markdown link %q: %w", rel, target, err))
			continue
		}
		if fragPart == "" || isDir {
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
		targetBytes, rErr := fsys.ReadFile(absTarget)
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
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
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

func checkGoldenVectors(fsys fsView, contractsDir, refContractsDir string) error {
	expectedFiles := make(map[string]goldenVector, len(gpuGoldenVectors))
	for _, gv := range gpuGoldenVectors {
		expectedFiles[gv.File] = gv
	}

	names, err := fsys.ReadDirNames(contractsDir)
	if err != nil {
		return fmt.Errorf("read %s: %w", contractsDir, err)
	}
	foundFiles := 0
	for _, name := range names {
		if !strings.HasSuffix(name, ".fibc") && !strings.HasSuffix(name, ".lucc") {
			continue
		}
		if _, ok := expectedFiles[name]; !ok {
			return fmt.Errorf("unexpected golden vector %s in %s", name, contractsDir)
		}
		foundFiles++
	}
	if foundFiles != len(expectedFiles) {
		return fmt.Errorf("expected %d .fibc/.lucc files in %s, found %d", len(expectedFiles), contractsDir, foundFiles)
	}

	for _, gv := range gpuGoldenVectors {
		data, rErr := fsys.ReadFile(filepath.Join(contractsDir, gv.File))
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
			if refData, refErr := fsys.ReadFile(refPath); refErr == nil {
				if !bytes.Equal(data, refData) {
					return fmt.Errorf("vector %s diverges byte-for-byte from %s", gv.File, refPath)
				}
			}
		}
	}
	return nil
}

var (
	base10ResidualCPURe = regexp.MustCompile(strings.Join([]string{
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
	base10ResidualGPURe = regexp.MustCompile(strings.Join([]string{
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
)

func isBase10ScannedFile(rel, mode string) bool {
	if rel == "internal/invariants_test.go" {
		return false
	}
	var exts []string
	if mode == "gpu" {
		exts = []string{".go", ".c", ".h", ".cu", ".cuh", ".hpp", ".cpp", ".sh", ".ps1", ".json"}
	} else {
		exts = []string{".go", ".sh", ".ps1", ".json"}
	}
	if hasAnySuffix(rel, exts) {
		return true
	}
	return filepath.Base(rel) == "Makefile"
}

func checkNoBase10Residuals(rel string, data []byte, mode string) error {
	re := base10ResidualCPURe
	if mode == "gpu" {
		re = base10ResidualGPURe
	}
	if m := re.Find(data); m != nil {
		return fmt.Errorf("%s contains forbidden base-10 residual %q", rel, string(m))
	}
	return nil
}

func checkCoverageGateAndHygiene(cfg coverageHygieneConfig, lintData, ignoreData, shData, psData []byte) error {
	if !strings.Contains(string(lintData), `version: "2"`) {
		return errors.New(".golangci.yml must specify version: \"2\"")
	}
	ignoreText := string(ignoreData)
	for _, req := range cfg.gitignoreRequired {
		if !strings.Contains(ignoreText, req) {
			return fmt.Errorf(".gitignore missing required hygiene entry %q", req)
		}
	}
	shText := string(shData)
	for _, req := range cfg.shRequired {
		if !strings.Contains(shText, req) {
			return fmt.Errorf("scripts/check.sh missing required gate rule %q", req)
		}
	}
	psText := string(psData)
	for _, req := range cfg.psRequired {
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

// -----------------------------------------------------------------------------
// In-memory negative witness self-tests (--self-test, 0 disk writes)
// -----------------------------------------------------------------------------

func runModuleSelfTest(prof moduleProfile) error {
	var errs []error
	fail := func(msg string) {
		errs = append(errs, errors.New(msg))
	}

	// 1. EncodingAndLF negative cases (all modules).
	if checkEncodingAndLF("bad.txt", []byte{0xEF, 0xBB, 0xBF, 'a', '\n'}) == nil {
		fail("expected UTF-8 BOM rejection")
	}
	if checkEncodingAndLF("bad.txt", []byte{0xFF, 0xFE, 'a', '\n'}) == nil {
		fail("expected UTF-16 LE BOM rejection")
	}
	if checkEncodingAndLF("bad.txt", []byte{0xFE, 0xFF, 'a', '\n'}) == nil {
		fail("expected UTF-16 BE BOM rejection")
	}
	if checkEncodingAndLF("bad.txt", []byte("a\r\nb\n")) == nil {
		fail("expected CRLF rejection")
	}
	if checkEncodingAndLF("bad.txt", []byte("a\rb\n")) == nil {
		fail("expected standalone CR rejection")
	}
	if checkEncodingAndLF("bad.txt", []byte{0xff, 0xfe, '\n'}) == nil {
		fail("expected invalid UTF-8 rejection")
	}

	// 2. PowerShell51Rules negative cases (all modules, requiring InvariantCulture).
	psHeader := "$ErrorActionPreference = 'Stop'\nSet-StrictMode -Version Latest\n# InvariantCulture\n"
	if checkPowerShell51("bad.ps1", []byte(psHeader+"# \xc3\xa9\n")) == nil {
		fail("expected non-ASCII rejection in .ps1")
	}
	if checkPowerShell51("bad.ps1", []byte("$ErrorActionPreference = 'Stop'\n# InvariantCulture\nWrite-Host ok\n")) == nil {
		fail("expected missing Set-StrictMode rejection in .ps1")
	}
	if checkPowerShell51("bad.ps1", []byte("Set-StrictMode -Version Latest\n# InvariantCulture\nWrite-Host ok\n")) == nil {
		fail("expected missing ErrorActionPreference rejection in .ps1")
	}
	if checkPowerShell51("bad.ps1", []byte("$ErrorActionPreference = 'Stop'\nSet-StrictMode -Version Latest\nWrite-Host ok\n")) == nil {
		fail("expected missing InvariantCulture rejection in .ps1")
	}
	if checkPowerShell51("bad.ps1", []byte(psHeader+"a "+string([]byte{'&', '&'})+" b\n")) == nil {
		fail("expected && rejection in .ps1")
	}
	if checkPowerShell51("bad.ps1", []byte(psHeader+"a "+string([]byte{'|', '|'})+" b\n")) == nil {
		fail("expected || rejection in .ps1")
	}
	if checkPowerShell51("bad.ps1", []byte(psHeader+"Set-"+"Content -Path a -Encoding UTF8\n")) == nil {
		fail("expected Set-Content -Encoding UTF8 rejection in .ps1")
	}
	if checkPowerShell51("bad.ps1", []byte(psHeader+"if ($Is"+"Windows) {}\n")) == nil {
		fail("expected $IsWindows rejection in .ps1")
	}
	if checkPowerShell51("bad.ps1", []byte(psHeader+"go test -cover"+"profile=coverage.out ./...\n")) == nil {
		fail("expected -coverprofile= rejection in .ps1")
	}

	// 3. ZeroThirdPartyDeps negative cases.
	if prof.zeroThirdParty {
		for _, directive := range []string{"require foo v1.0.0", "replace a => b", "exclude a v1.0.0", "retract v1.0.0", "toolchain go1.27.5", "tool example.com/x"} {
			if checkGoMod(prof.expectedModule, []byte("module "+prof.expectedModule+"\ngo 1.26.1\n"+directive+"\n")) == nil {
				fail(fmt.Sprintf("expected %q rejection in go.mod", directive))
			}
		}
		if checkGoMod(prof.expectedModule, []byte("module "+prof.expectedModule+"\ngo 1.25\n")) == nil {
			fail("expected mismatched go directive rejection in go.mod")
		}
	}

	// 4. NoUnsafeImports negative cases.
	switch prof.name {
	case "cpu", "colab":
		if checkNoUnsafeImports("p/u.go", []byte("package p\nimport \"un"+"safe\"\nvar _ = unsafe.Sizeof(0)\n"), prof.unsafe) == nil {
			fail("expected unsafe import rejection")
		}
		if checkNoUnsafeImports("p/u2.go", []byte("package p\nimport _ \"un"+"safe\"\n"), prof.unsafe) == nil {
			fail("expected blank unsafe import rejection")
		}
	case "gpu":
		if checkNoUnsafeImports("internal/fibc/bad.go", []byte("package fibc\nimport \"un"+"safe\"\nvar _ = unsafe.Sizeof(0)\n"), prof.unsafe) == nil {
			fail("expected import unsafe rejection outside probe_windows.go")
		}
		if checkNoUnsafeImports(prof.unsafe.allowedRel, []byte("//go:build windows\npackage sysinfo\nimport \"un"+"safe\"\nfunc f(p *byte) []byte { return unsafe.Slice(p, 1) }\n"), prof.unsafe) == nil {
			fail("expected unsafe.Slice rejection in probe_windows.go")
		}
		if checkNoUnsafeImports(prof.unsafe.allowedRel, []byte("//go:build windows\npackage sysinfo\nimport \"un"+"safe\"\nfunc f(p unsafe.Pointer) unsafe.Pointer { return unsafe.Add(p, 1) }\n"), prof.unsafe) == nil {
			fail("expected unsafe.Add rejection in probe_windows.go")
		}
		if checkNoUnsafeImports(prof.unsafe.allowedRel, []byte("//go:build windows\npackage sysinfo\nimport \"un"+"safe\"\nfunc f(x *int) uintptr { return uintptr(unsafe.Pointer(x)) + 8 }\n"), prof.unsafe) == nil {
			fail("expected pointer arithmetic rejection in probe_windows.go")
		}
		if checkNoUnsafeImports(prof.unsafe.allowedRel, []byte("package sysinfo\nimport \"un"+"safe\"\nvar _ = unsafe.Sizeof(0)\n"), prof.unsafe) == nil {
			fail("expected missing //go:build windows rejection in probe_windows.go")
		}
	case "cockpit":
		if checkNoUnsafeImports("internal/domain/bad.go", []byte("package domain\nimport \"un"+"safe\"\nvar _ = unsafe.Sizeof(0)\n"), prof.unsafe) == nil {
			fail("expected import unsafe rejection outside proc_windows.go")
		}
		if checkNoUnsafeImports(prof.unsafe.allowedRel, []byte("package adapters\nimport \"un"+"safe\"\nvar _ = unsafe.Sizeof(0)\n"), prof.unsafe) == nil {
			fail("expected missing //go:build windows rejection in proc_windows.go")
		}
		if checkNoUnsafeImports(prof.unsafe.allowedRel, []byte("//go:build windows\npackage adapters\nimport \"un"+"safe\"\nfunc f(p *byte) []byte { return unsafe.Slice(p, 1) }\n"), prof.unsafe) == nil {
			fail("expected unsafe.Slice rejection in proc_windows.go")
		}
		if checkNoUnsafeImports(prof.unsafe.allowedRel, []byte("//go:build windows\npackage adapters\nimport \"un"+"safe\"\nfunc f(x *int) uintptr { return uintptr(unsafe.Pointer(x)) + 8 }\n"), prof.unsafe) == nil {
			fail("expected pointer arithmetic rejection in proc_windows.go")
		}
	}

	// 5. Neighbor imports negative cases.
	for _, prefix := range prof.neighborBanned {
		target := prefix
		if strings.HasSuffix(target, "/") {
			target += "FibTitan/internal/fibc"
		} else {
			target += "/internal/x"
		}
		src := "package p\nimport _ \"" + target + "\"\n"
		if checkNeighborImports("p/n.go", []byte(src), prof.neighborBanned) == nil {
			fail(fmt.Sprintf("expected neighbor import rejection for %q", target))
		}
	}

	// 6. Comment hygiene negative cases.
	if checkGoComments("p/a.go", []byte("package p\n//nol"+"int\nfunc f() {}\n"), prof.comments) == nil {
		fail("expected bare nolint rejection")
	}
	if checkGoComments("p/b.go", []byte("package p\n//nos"+"ec\nfunc f() {}\n"), prof.comments) == nil {
		fail("expected bare nosec rejection")
	}
	if checkGoComments("p/c.go", []byte("package p\n// temporary "+"workaround for broken test\nfunc f() {}\n"), prof.comments) == nil {
		fail("expected excuse comment rejection")
	}
	if checkHashComments("scripts/bad.sh", []byte("# quick "+"hack\n"), prof.comments) == nil {
		fail("expected script excuse comment rejection")
	}
	if prof.comments.allowJustified {
		if checkGoComments("p/a2.go", []byte("package p\n//nol"+"int:all // reason here\nfunc f() {}\n"), prof.comments) == nil {
			fail("expected nolint:all rejection")
		}
		if checkGoComments("p/d.go", []byte("package p\n// silence "+"unparam without dropping knob\nfunc f() {}\n"), prof.comments) == nil {
			fail("expected silence unparam rejection")
		}
	} else {
		if checkGoComments("p/a3.go", []byte("package p\n//nol"+"int:gosec // reason that is long enough\nfunc f() {}\n"), prof.comments) == nil {
			fail("expected strict nolint rejection")
		}
	}
	if prof.comments.forbidTodo {
		if checkGoComments("p/todo.go", []byte("package p\n// "+"TO"+"DO: finish later\nfunc f() {}\n"), prof.comments) == nil {
			fail("expected TODO rejection")
		}
		if checkGoComments("p/fixme.go", []byte("package p\n// "+"FIX"+"ME broken\nfunc f() {}\n"), prof.comments) == nil {
			fail("expected FIXME rejection")
		}
	}
	if prof.comments.checkNative {
		if checkNativeSuppressionsAndExcuses("engines/common/bad.hpp", []byte("#prag"+"ma GCC diagnostic ignored \"-Wunused\"\n")) == nil {
			fail("expected #pragma GCC diagnostic ignored rejection")
		}
	}

	// 7. MarkdownLinksValid negative cases (100% in-memory via memFS).
	mfs := memFS{
		normMemKey("/mem/target.md"): {data: []byte("line1\nline2\n")},
	}
	if err := checkMarkdownLinks(mfs, "/mem", "doc.md", []byte("[ok](target.md#L1-L2)\n"), nil); err != nil {
		fail(fmt.Sprintf("expected valid markdown link to pass, got %v", err))
	}
	if checkMarkdownLinks(mfs, "/mem", "doc.md", []byte("[broken](missing.md)\n"), nil) == nil {
		fail("expected broken relative markdown link rejection")
	}
	multiErr := checkMarkdownLinks(mfs, "/mem", "doc.md", []byte("First [a](broken1.md) and [b](broken2.md).\n"), nil)
	if multiErr == nil || !strings.Contains(multiErr.Error(), "broken1.md") || !strings.Contains(multiErr.Error(), "broken2.md") {
		fail(fmt.Sprintf("expected aggregated errors mentioning both broken1.md and broken2.md, got: %v", multiErr))
	}
	if checkMarkdownLinks(mfs, "/mem", "doc.md", []byte("[oob](target.md#L1-L99999)\n"), nil) == nil {
		fail("expected out-of-range markdown line anchor rejection")
	}

	// 8. Shell injection negative cases.
	if prof.shell != nil {
		badShells := []string{
			"package p\nimport \"os/exec\"\nfunc f() { _ = exec.Command(\"sh\", \"-\"+\"c\", \"x\") }\n",
			"package p\nimport \"os/exec\"\nfunc f() { _ = exec.Command(\"bash\", \"-\"+\"lc\", \"x\") }\n",
			"package p\nimport \"os/exec\"\nfunc f() { _ = exec.Command(\"cmd\", \"/\"+\"c\", \"dir\") }\n",
			"package p\nimport \"os/exec\"\nfunc f() { _ = exec.Command(\"powershell\", \"-\"+\"command\", \"x\") }\n",
			"package p\nimport \"os/exec\"\nfunc f() { cmd := &exec.Cmd{Path: \"sh\"}; _ = cmd }\n",
			"package p\nimport \"os/exec\"\nfunc f(cmd *exec.Cmd) { cmd.Path = \"/bin/sh\" }\n",
			"package p\nimport \"os\"\nfunc f() { _, _ = os.StartProcess(\"/bin/sh\", nil, nil) }\n",
			"package p\nimport \"syscall\"\nfunc f() { _ = syscall.Exec(\"/bin/sh\", nil, nil) }\n",
			"package p\nvar s = \"Invoke-\" + \"Expression\"\n",
		}
		if prof.shell.strictAllowlist {
			badShells = append(badShells, "package p\nimport \"os/exec\"\nfunc f() { _ = exec.Command(\"curl\", \"https://example.com\") }\n")
		}
		for _, badShell := range badShells {
			if checkNoShellInjection("p/shell.go", []byte(badShell), *prof.shell) == nil {
				fail(fmt.Sprintf("expected SEC-EXEC-01 rejection for %q", badShell))
			}
		}
	}

	// 9. NoBase10Residuals negative cases.
	if prof.base10Mode != "" {
		b10Cases := []string{
			"#include <flint/ra" + "dix.h>\n",
			"flag := \"--export-" + "dec\"\n",
			"field := \"mod10" + "e18\"\n",
			"field := \"top18_" + "digits\"\n",
			"fn := CrossCheck" + "LastDigits18\n",
			"fn := parseDecimal" + "BigIntContext\n",
			"fn := fib_export_" + "decimal_file\n",
			"\"mpz_get_" + "str\"\n",
			"\"fmpz_get_" + "str\"\n",
		}
		for _, bad := range b10Cases {
			if checkNoBase10Residuals("bad.go", []byte(bad), prof.base10Mode) == nil {
				fail(fmt.Sprintf("expected base-10 residual rejection for %q", bad))
			}
		}
	}

	// 10. Module-specific negative cases.
	switch prof.name {
	case "cpu":
		if checkNoColabReferences("p/c.go", []byte("package p\nvar x = \"--target hyb"+"rid\"\n")) == nil {
			fail("expected --target hybrid rejection")
		}
		if checkNoColabReferences("p/c2.go", []byte("package p\nvar x = \"co"+"lab.research.google.com\"\n")) == nil {
			fail("expected colab reference rejection")
		}
		sampleMakefile := []byte("LDFLAGS=-ldflags=\"-s -w \\\n" +
			"\t-X main.Version=$(VERSION) \\\n" +
			"\t-X main.Commit=$(COMMIT) \\\n" +
			"\t-X main.BuildDate=$(BUILD_DATE)\"\n")
		validDockerfile := []byte("FROM --platform=$BUILDPLATFORM golang:1.26-bookworm AS builder\n" +
			"RUN go build -pgo=auto -trimpath -ldflags=\"-s -w -X main.Version=${VERSION} " +
			"-X main.Commit=${COMMIT} " +
			"-X main.BuildDate=${BUILD_DATE}\" ./cmd/fibcalc\n")
		if err := checkDockerfileMakefileLdflagsParity(sampleMakefile, validDockerfile); err != nil {
			fail(fmt.Sprintf("expected valid Dockerfile/Makefile pair to pass STR-02 guard: %v", err))
		}
		missingSymDockerfile := []byte("FROM --platform=$BUILDPLATFORM golang:1.26-bookworm AS builder\n" +
			"RUN go build -ldflags=\"-s -w -X main.Version=${VERSION} " +
			"-X main.Commit=${COMMIT}\" ./cmd/fibcalc\n")
		if checkDockerfileMakefileLdflagsParity(sampleMakefile, missingSymDockerfile) == nil {
			fail("expected missing -X symbol in Dockerfile to be rejected (STR-02)")
		}
		divergentSymDockerfile := []byte("FROM --platform=$BUILDPLATFORM golang:1.26-bookworm AS builder\n" +
			"RUN go build -ldflags=\"-s -w -X main.Version=${VERSION} " +
			"-X main.Commit=${COMMIT} " +
			"-X main.BuiltAt=${BUILD_DATE}\" ./cmd/fibcalc\n")
		if checkDockerfileMakefileLdflagsParity(sampleMakefile, divergentSymDockerfile) == nil {
			fail("expected divergent -X symbol in Dockerfile to be rejected (STR-02)")
		}
		aptGetDockerfile := append([]byte("RUN apt-get update && apt-get install -y make\n"), validDockerfile...)
		if checkDockerfileMakefileLdflagsParity(sampleMakefile, aptGetDockerfile) == nil {
			fail("expected apt-get invocation in Dockerfile to be rejected (STR-02)")
		}

	case "gpu":
		if checkContractsNoGoRun("contracts/bad_test.go", []byte("package contracts_test\nimport \"os/exec\"\nfunc f() { _ = exec.Command(\"go\", \"run\", \".\") }\n")) == nil {
			fail("expected go run call rejection in contracts")
		}
		if checkContractsNoGoRun("contracts/bad2_test.go", []byte("package contracts_test\nvar s = \"go \" + \"run\"\n")) == nil {
			fail("expected concatenated go run literal rejection in contracts")
		}
		for _, badCU := range []string{
			"package p\nimport \"github.com/agbruneau/Fib/GPU/internal/co" + "lab\"\n",
			"package p\nvar args = []string{\"--target\", \"hyb\"+\"rid\"}\n",
			"package p\nvar s = \"--target=hyb\"+\"rid\"\n",
			"package p\nvar args = []string{\"--target\", \"co\"+\"lab\"}\n",
			"package p\nvar u = \"https://co" + "lab.research.google.com\"\n",
			"package p\nvar t = \"--t\"+\"pu\"\n",
		} {
			if checkZeroCULocalGo("p/cu.go", []byte(badCU)) == nil {
				fail(fmt.Sprintf("expected ZeroCU/NoTPU rejection for %q", badCU))
			}
		}
		if checkZeroColabScript("Makefile", []byte("target:\n\techo --target hyb"+"rid\n")) == nil {
			fail("expected --target hybrid rejection in Makefile")
		}
		if checkZeroColabScript("scripts/check.sh", []byte("echo --t"+"pu\n")) == nil {
			fail("expected --tpu rejection in scripts/check.sh")
		}

		// GoldenVectorsAligned in-memory self-tests.
		emptyContracts := memFS{normMemKey("/empty"): {isDir: true}}
		if checkGoldenVectors(emptyContracts, "/empty", "") == nil {
			fail("expected missing golden vectors rejection")
		}
		if !hasAnySuffix("contracts/lucas_93.lucc", prof.walk.binarySuffixes) {
			fail("expected binary suffix classification for .lucc")
		}
		fibOnlyContracts := memFS{normMemKey("/fibonly"): {isDir: true}}
		for _, gv := range gpuGoldenVectors {
			if strings.HasSuffix(gv.File, ".fibc") {
				fibOnlyContracts[normMemKey("/fibonly/"+gv.File)] = vfsEntry{data: make([]byte, gv.ByteLen)}
			}
		}
		if checkGoldenVectors(fibOnlyContracts, "/fibonly", "") == nil {
			fail("expected missing .lucc golden vectors rejection")
		}

		// CoverageGateAndHygieneRules negative cases.
		goodLint := []byte("version: \"2\"\n")
		goodIgnore := []byte("coverage.out\n*.gcda\n*.gcno\n*.gcov\n*.key\n*.pem\n")
		goodSH := []byte("set -euo pipefail\nexport GOTOOLCHAIN=local\nCOVERAGE_FLOOR=90.0\nFIBC_COVERAGE_FLOOR=95.0\nORACLE_COVERAGE_FLOOR=95.0\ntrap cleanup EXIT\ngo test -covermode=atomic -coverprofile coverage.out ./...\nawk 'BEGIN { exit !(t+0 > f+0) }'\ninternal/fibc\ninternal/oracle\n")
		goodPS := []byte("$env:GOTOOLCHAIN = 'local'\n$CoverageFloor = 90.0\n$FibcCoverageFloor = 95.0\n$OracleCoverageFloor = 95.0\ntry {\ngo test '-covermode=atomic' -coverprofile coverage.out ./...\nif ($total -le $CoverageFloor) { throw 'fail' }\ninternal/fibc\ninternal/oracle\n} finally {}\n")
		if err := checkCoverageGateAndHygiene(*prof.coverageHygiene, goodLint, goodIgnore, goodSH, goodPS); err != nil {
			fail(fmt.Sprintf("expected valid coverage gate fixture to pass, got %v", err))
		}
		if checkCoverageGateAndHygiene(*prof.coverageHygiene, goodLint, goodIgnore, bytes.ReplaceAll(goodSH, []byte("trap cleanup EXIT"), []byte("# none")), goodPS) == nil {
			fail("expected check.sh without trap EXIT to be rejected")
		}
		if checkCoverageGateAndHygiene(*prof.coverageHygiene, goodLint, goodIgnore, bytes.ReplaceAll(goodSH, []byte("GOTOOLCHAIN=local"), []byte("# none")), goodPS) == nil {
			fail("expected check.sh without GOTOOLCHAIN=local to be rejected")
		}
		if checkCoverageGateAndHygiene(*prof.coverageHygiene, goodLint, goodIgnore, bytes.ReplaceAll(goodSH, []byte("t+0 > f+0"), []byte("t+0 >= f+0")), goodPS) == nil {
			fail("expected check.sh with non-strict >= 90.0 to be rejected")
		}
		if checkCoverageGateAndHygiene(*prof.coverageHygiene, goodLint, goodIgnore, goodSH, bytes.ReplaceAll(goodPS, []byte("$total -le $CoverageFloor"), []byte("$total -lt $CoverageFloor"))) == nil {
			fail("expected check.ps1 with non-strict -lt 90.0 to be rejected")
		}

		// SkillsHygiene negative cases.
		if checkSkillMD("SKILL.md", []byte{0xEF, 0xBB, 0xBF, '-', '-', '-', '\n', 'n', 'a', 'm', 'e', ':', ' ', 'x', '\n', 'd', 'e', 's', 'c', 'r', 'i', 'p', 't', 'i', 'o', 'n', ':', ' ', 'y', '\n', '-', '-', '-', '\n'}) == nil {
			fail("expected UTF-8 BOM rejection in SKILL.md")
		}
		if checkSkillMD("SKILL.md", []byte("\n---\nname: x\ndescription: y\n---\n")) == nil {
			fail("expected leading newline before --- rejection in SKILL.md")
		}
		if checkSkillMD("SKILL.md", []byte("---\nname: x\n---\n")) == nil {
			fail("expected missing description rejection in SKILL.md")
		}

	case "colab":
		if checkZeroCUGateScript("scripts/check.sh", []byte("fibcolab run 1M --yes-"+"spend-cu\n")) == nil {
			fail("expected --yes-spend-cu rejection in automated gate")
		}
		if checkZeroCUGateScript("scripts/check.sh", []byte("fibcolab run 1M --yes-"+"spend-usd\n")) == nil {
			fail("expected --yes-spend-usd rejection in automated gate")
		}
		if checkZeroCUGateScript("Makefile", []byte("FIBCOLAB_LIVE_"+"SSH=1 bash scripts/ssh_smoke_optin.sh\n")) == nil {
			fail("expected FIBCOLAB_LIVE_SSH=1 rejection in automated gate")
		}
		if checkOptInSmokeGuard([]byte("#!/usr/bin/env bash\nfibcolab run 1M\n")) == nil {
			fail("expected missing FIBCOLAB_LIVE_CU guard rejection")
		}
		if checkOptInSmokeGuard([]byte("#!/usr/bin/env bash\n# FIBCOLAB_LIVE_CU\nfibcolab cross-verify 1M --max-cu 5.00\n")) == nil {
			fail("expected missing --max-cu 0.35 cap rejection in remote_smoke_optin.sh")
		}
		if checkOptInSmokeGuard([]byte("#!/usr/bin/env bash\n# FIBCOLAB_LIVE_CU\nfibcolab cross-verify 1M --max-cu 0.35 --yes-"+"spend-cu\n")) == nil {
			fail("expected missing REMOTE_DUAL_ENGINE_AGREEMENT rejection in remote_smoke_optin.sh")
		}
		if checkOptInSmokeGuard([]byte("#!/usr/bin/env bash\n# FIBCOLAB_LIVE_CU\nfibcolab cross-verify 1M --max-cu 0.35 --yes-"+"spend-cu\n# REMOTE_DUAL_ENGINE_AGREEMENT remote_purged\n")) == nil {
			fail("expected missing session_stopped rejection in remote_smoke_optin.sh")
		}
		if checkOptInSSHSmokeGuard([]byte("#!/usr/bin/env bash\nfibcolab cross-verify 1M --provider ssh --max-usd 0.50\n")) == nil {
			fail("expected missing FIBCOLAB_LIVE_SSH guard rejection")
		}
		if checkOptInSSHSmokeGuard([]byte("#!/usr/bin/env bash\n# FIBCOLAB_LIVE_SSH\nfibcolab cross-verify 1M --provider ssh --max-usd 5.00\n")) == nil {
			fail("expected missing --max-usd 0.50 cap rejection in ssh_smoke_optin.sh")
		}
		if checkCoverageGateAndHygiene(*prof.coverageHygiene, []byte("version: \"1\"\n"), nil, nil, nil) == nil {
			fail("expected non-v2 golangci-lint config rejection")
		}
		missingLUCCIgnore := "/coverage.*\ncoverage.out\n*.key\n*.pem\n*.seed\n*.pub\n*.fibc\n*.cert.json\n"
		if checkCoverageGateAndHygiene(*prof.coverageHygiene, []byte("version: \"2\"\n"), []byte(missingLUCCIgnore), nil, nil) == nil {
			fail("expected .gitignore missing *.lucc rejection")
		}

	case "cockpit":
		if checkNoInlineStyleJSX("web/src/Bad.tsx", []byte(`export const X = () => <div style={{ color: "red" }} />;`+"\n")) == nil {
			fail("expected inline style JSX rejection")
		}
		if checkZeroCUGateScript("scripts/check.sh", []byte("fibcolab run 1M --yes-"+"spend-cu\n")) == nil {
			fail("expected --yes-spend-cu rejection in automated gate")
		}
		if checkZeroCUGateScript("scripts/check.sh", []byte("fibcolab run 1M --yes-"+"spend-usd\n")) == nil {
			fail("expected --yes-spend-usd rejection in automated gate")
		}
		if checkZeroCUGateScript("scripts/check.ps1", []byte("$env:FIBCOLAB_"+"LIVE_SSH='1'\n")) == nil {
			fail("expected fibcolab_live_ssh=1 rejection in automated gate")
		}
		if checkCoverageGateAndHygiene(*prof.coverageHygiene, []byte("version: \"1\"\n"), nil, nil, nil) == nil {
			fail("expected non-v2 golangci-lint config rejection")
		}
		missingLUCCIgnore := "/coverage.*\ncoverage.out\ninternal/webui/dist/\n*.key\n*.pem\n*.seed\n*.pub\n*.fibc\n*.cert.json\n"
		if checkCoverageGateAndHygiene(*prof.coverageHygiene, []byte("version: \"2\"\n"), []byte(missingLUCCIgnore), nil, nil) == nil {
			fail("expected missing *.lucc .gitignore hygiene entry rejection")
		}
	}

	return errors.Join(errs...)
}
