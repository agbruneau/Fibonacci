// verify_docs.go - Mechanical doc<->code coherence gate for the Fib monorepo.
//
// Zero third-party dependencies (Go standard library only), zero root go.mod,
// zero disk writes, cross-OS (Linux, WSL2, macOS, Windows 11).
//
// Usage:
//
//	go run scripts/verify_docs.go              # Verify all 7 normative rules
//	go run scripts/verify_docs.go --self-test  # PROTO-04 7/7 in-memory negative witnesses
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
	"go/printer"
	"go/token"
	"io/fs"
	"math"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	canonicalFIBCHeaderSize = 24
	sadRelPath              = "Docs/SAD.md"
)

type dagStats struct {
	Packages int
	Edges    int
	Leaves   int
}

type colabBudgetParams struct {
	RateL4          float64
	RateA100        float64
	RateVersion     string
	OverheadSeconds int64
}

type repoSnapshot struct {
	FIBCCPUFormat       []byte
	FIBCCPUBoundary     []byte
	FIBCCPULucc         []byte
	FIBCCPUMerkle       []byte
	FIBCCPUSci61        []byte
	FIBCGPUFormat       []byte
	FIBCGPULucc         []byte
	FIBCGPUMerkle       []byte
	FIBCGPUSci61        []byte
	CertCPUSchema       []byte
	CertCPUOracle       []byte
	CertCPUBinet        []byte
	CertCPUEd25519      []byte
	OracleGPUOracle     []byte
	OracleGPULucas      []byte
	OracleGPUEd25519    []byte
	ColabReportGo       []byte
	CockpitTypesGo      []byte
	CPUCLIErrorsGo      []byte
	GPUCLIRunGo         []byte
	ColabExitNormGo     []byte
	CockpitErrorsGo     []byte
	CockpitAPITypesTS   []byte
	CPUFibTypesGo       []byte
	ColabRemoteProbeGo  []byte
	FIBCCockpitGo       []byte
	FIBCCockpitTS       []byte
	ColabBudgetGo       []byte
	CockpitValidatorsTS []byte
	ColabReadmeMD       []byte
	CPUArchTest         []byte
	GPUArchTest         []byte
	ColabArchTest       []byte
	CockpitArchTest     []byte
	ReadmeMD            []byte
	SadMD               []byte
	CPUDocs             map[string][]byte
	GPUDocs             map[string][]byte
	ColabDocs           map[string][]byte
	CPUArithNatGo       []byte
	CPUInternalGo       map[string][]byte
	LinkDocs            map[string][]byte
	RootPS1             map[string][]byte
	Exists              func(relPath string) (isDir bool, data []byte, ok bool)
}

func main() {
	selfTest := flag.Bool("self-test", false, "run 7/7 in-memory PROTO-04 negative witness self-tests")
	rootFlag := flag.String("root", "", "repository root directory (auto-detected if empty)")
	flag.Parse()

	if *selfTest {
		if err := runSelfTest(); err != nil {
			fmt.Fprintf(os.Stderr, "FAIL: verify_docs --self-test: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("self-test (7/7 negative cases): PASS")
		return
	}

	root, err := resolveRepoRoot(*rootFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: %v\n", err)
		os.Exit(1)
	}

	snap, err := loadRepoSnapshot(root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: load repository snapshot: %v\n", err)
		os.Exit(1)
	}

	if err := runAllRules(snap, true); err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: verify_docs detected drift:\n%v\n", err)
		os.Exit(1)
	}
	fmt.Println("verify_docs: PASS")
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
		"README.md",
		filepath.Join("CPU", "internal", "arch_test.go"),
		filepath.Join("GPU", "internal", "arch_test.go"),
		filepath.Join("Colab", "internal", "arch_test.go"),
		filepath.Join("Cockpit", "internal", "arch_test.go"),
	} {
		if _, err := os.Stat(filepath.Join(dir, marker)); err != nil {
			return false
		}
	}
	return true
}

func loadRepoSnapshot(root string) (*repoSnapshot, error) {
	readRel := func(rel string) ([]byte, error) {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", rel, err)
		}
		return data, nil
	}

	snap := &repoSnapshot{
		CPUDocs:       make(map[string][]byte),
		GPUDocs:       make(map[string][]byte),
		ColabDocs:     make(map[string][]byte),
		CPUInternalGo: make(map[string][]byte),
		LinkDocs:      make(map[string][]byte),
		RootPS1:       make(map[string][]byte),
	}

	var err error
	if snap.FIBCCPUFormat, err = readRel("CPU/internal/fibc/format.go"); err != nil {
		return nil, err
	}
	if snap.FIBCCPUBoundary, err = readRel("CPU/internal/fibc/boundary.go"); err != nil {
		return nil, err
	}
	if snap.FIBCCPULucc, err = readRel("CPU/internal/fibc/lucc.go"); err != nil {
		return nil, err
	}
	if snap.FIBCCPUMerkle, err = readRel("CPU/internal/fibc/merkle.go"); err != nil {
		return nil, err
	}
	if snap.FIBCCPUSci61, err = readRel("CPU/internal/fibc/sci61.go"); err != nil {
		return nil, err
	}
	if snap.FIBCGPUFormat, err = readRel("GPU/internal/fibc/fibc.go"); err != nil {
		return nil, err
	}
	if snap.FIBCGPULucc, err = readRel("GPU/internal/fibc/lucc.go"); err != nil {
		return nil, err
	}
	if snap.FIBCGPUMerkle, err = readRel("GPU/internal/fibc/merkle.go"); err != nil {
		return nil, err
	}
	if snap.FIBCGPUSci61, err = readRel("GPU/internal/fibc/sci61.go"); err != nil {
		return nil, err
	}
	if snap.CertCPUSchema, err = readRel("CPU/internal/cert/schema.go"); err != nil {
		return nil, err
	}
	if snap.CertCPUOracle, err = readRel("CPU/internal/cert/oracle.go"); err != nil {
		return nil, err
	}
	if snap.CertCPUBinet, err = readRel("CPU/internal/cert/binet.go"); err != nil {
		return nil, err
	}
	if snap.CertCPUEd25519, err = readRel("CPU/internal/cert/ed25519.go"); err != nil {
		return nil, err
	}
	if snap.OracleGPUOracle, err = readRel("GPU/internal/oracle/oracle.go"); err != nil {
		return nil, err
	}
	if snap.OracleGPULucas, err = readRel("GPU/internal/oracle/lucas.go"); err != nil {
		return nil, err
	}
	if snap.OracleGPUEd25519, err = readRel("GPU/internal/oracle/ed25519.go"); err != nil {
		return nil, err
	}
	if snap.ColabReportGo, err = readRel("Colab/internal/report/report.go"); err != nil {
		return nil, err
	}
	if snap.CockpitTypesGo, err = readRel("Cockpit/internal/domain/types.go"); err != nil {
		return nil, err
	}
	if snap.CPUCLIErrorsGo, err = readRel("CPU/internal/cli/errors.go"); err != nil {
		return nil, err
	}
	if snap.GPUCLIRunGo, err = readRel("GPU/internal/cli/run.go"); err != nil {
		return nil, err
	}
	if snap.ColabExitNormGo, err = readRel("Colab/internal/orchestrator/exitnorm.go"); err != nil {
		return nil, err
	}
	if snap.CockpitErrorsGo, err = readRel("Cockpit/internal/domain/errors.go"); err != nil {
		return nil, err
	}
	if snap.CockpitAPITypesTS, err = readRel("Cockpit/web/src/types/api.ts"); err != nil {
		return nil, err
	}
	if snap.CPUFibTypesGo, err = readRel("CPU/internal/fib/types.go"); err != nil {
		return nil, err
	}
	if snap.ColabRemoteProbeGo, err = readRel("Colab/internal/remoteprobe/probe.go"); err != nil {
		return nil, err
	}
	if snap.FIBCCockpitGo, err = readRel("Cockpit/internal/domain/index.go"); err != nil {
		return nil, err
	}
	if snap.FIBCCockpitTS, err = readRel("Cockpit/web/src/lib/bigint.ts"); err != nil {
		return nil, err
	}
	if snap.ColabBudgetGo, err = readRel("Colab/internal/budget/budget.go"); err != nil {
		return nil, err
	}
	if snap.CockpitValidatorsTS, err = readRel("Cockpit/web/src/lib/validators.ts"); err != nil {
		return nil, err
	}
	if snap.ColabReadmeMD, err = readRel("Colab/README.md"); err != nil {
		return nil, err
	}
	if snap.CPUArchTest, err = readRel("CPU/internal/arch_test.go"); err != nil {
		return nil, err
	}
	if snap.GPUArchTest, err = readRel("GPU/internal/arch_test.go"); err != nil {
		return nil, err
	}
	if snap.ColabArchTest, err = readRel("Colab/internal/arch_test.go"); err != nil {
		return nil, err
	}
	if snap.CockpitArchTest, err = readRel("Cockpit/internal/arch_test.go"); err != nil {
		return nil, err
	}
	if snap.ReadmeMD, err = readRel("README.md"); err != nil {
		return nil, err
	}
	if snap.SadMD, err = readRel(sadRelPath); err != nil {
		return nil, err
	}
	if snap.CPUArithNatGo, err = readRel("CPU/internal/arith/nat.go"); err != nil {
		return nil, err
	}

	// Collect CPU/docs/**/*.md excluding CPU/docs/adr/.
	cpuDocsRoot := filepath.Join(root, "CPU", "docs")
	err = filepath.WalkDir(cpuDocsRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, rErr := filepath.Rel(root, p)
		if rErr != nil {
			return rErr
		}
		relSlash := filepath.ToSlash(rel)
		if d.IsDir() {
			if relSlash == "CPU/docs/adr" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
			data, fErr := os.ReadFile(p)
			if fErr != nil {
				return fmt.Errorf("read %s: %w", relSlash, fErr)
			}
			snap.CPUDocs[relSlash] = data
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Collect GPU/docs/**/*.md excluding GPU/docs/adr/.
	gpuDocsRoot := filepath.Join(root, "GPU", "docs")
	err = filepath.WalkDir(gpuDocsRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, rErr := filepath.Rel(root, p)
		if rErr != nil {
			return rErr
		}
		relSlash := filepath.ToSlash(rel)
		if d.IsDir() {
			if relSlash == "GPU/docs/adr" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
			data, fErr := os.ReadFile(p)
			if fErr != nil {
				return fmt.Errorf("read %s: %w", relSlash, fErr)
			}
			snap.GPUDocs[relSlash] = data
			snap.LinkDocs[relSlash] = data
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Collect Colab/docs/**/*.md excluding Colab/docs/adr/, plus Colab/README.md for Rule 5.
	colabDocsRoot := filepath.Join(root, "Colab", "docs")
	err = filepath.WalkDir(colabDocsRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, rErr := filepath.Rel(root, p)
		if rErr != nil {
			return rErr
		}
		relSlash := filepath.ToSlash(rel)
		if d.IsDir() {
			if relSlash == "Colab/docs/adr" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
			data, fErr := os.ReadFile(p)
			if fErr != nil {
				return fmt.Errorf("read %s: %w", relSlash, fErr)
			}
			snap.ColabDocs[relSlash] = data
			snap.LinkDocs[relSlash] = data
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	snap.LinkDocs["Colab/README.md"] = snap.ColabReadmeMD

	// Collect CPU/internal/**/*.go.
	cpuInternalRoot := filepath.Join(root, "CPU", "internal")
	err = filepath.WalkDir(cpuInternalRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		rel, rErr := filepath.Rel(root, p)
		if rErr != nil {
			return rErr
		}
		relSlash := filepath.ToSlash(rel)
		data, fErr := os.ReadFile(p)
		if fErr != nil {
			return fmt.Errorf("read %s: %w", relSlash, fErr)
		}
		snap.CPUInternalGo[relSlash] = data
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Collect root *.md + Docs/**/*.md (including SAD) for Rule 5.
	rootEntries, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("readdir %s: %w", root, err)
	}
	for _, e := range rootEntries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
			continue
		}
		data, fErr := readRel(e.Name())
		if fErr != nil {
			return nil, fErr
		}
		snap.LinkDocs[e.Name()] = data
	}
	docsRoot := filepath.Join(root, "Docs")
	err = filepath.WalkDir(docsRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
			return nil
		}
		rel, rErr := filepath.Rel(root, p)
		if rErr != nil {
			return rErr
		}
		relSlash := filepath.ToSlash(rel)
		data, fErr := os.ReadFile(p)
		if fErr != nil {
			return fmt.Errorf("read %s: %w", relSlash, fErr)
		}
		snap.LinkDocs[relSlash] = data
		return nil
	})
	if err != nil {
		return nil, err
	}
	snap.LinkDocs[sadRelPath] = snap.SadMD

	// Collect root scripts/*.ps1 for Rule 6.
	scriptsDir := filepath.Join(root, "scripts")
	scriptEntries, err := os.ReadDir(scriptsDir)
	if err != nil {
		return nil, fmt.Errorf("readdir scripts: %w", err)
	}
	for _, e := range scriptEntries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".ps1") {
			continue
		}
		rel := "scripts/" + e.Name()
		data, fErr := readRel(rel)
		if fErr != nil {
			return nil, fErr
		}
		snap.RootPS1[rel] = data
	}

	// File existence / lazy reader for Rule 5 relative links.
	fileCache := make(map[string][]byte)
	snap.Exists = func(relPath string) (bool, []byte, bool) {
		clean := path.Clean(relPath)
		if strings.HasPrefix(clean, "../") || clean == ".." {
			return false, nil, false
		}
		abs := filepath.Join(root, filepath.FromSlash(clean))
		info, sErr := os.Stat(abs)
		if sErr != nil {
			return false, nil, false
		}
		if info.IsDir() {
			return true, nil, true
		}
		if cached, hit := fileCache[clean]; hit {
			return false, cached, true
		}
		data, rErr := os.ReadFile(abs)
		if rErr != nil {
			return false, nil, true
		}
		fileCache[clean] = data
		return false, data, true
	}

	return snap, nil
}

func runAllRules(snap *repoSnapshot, verbose bool) error {
	var allErrs []error

	rules := []struct {
		index int
		label string
		fn    func(*repoSnapshot) (string, error)
	}{
		{1, "FIBC header size", checkRule1FIBCHeader},
		{2, "Colab CU/h rates & parameters", checkRule2ColabRates},
		{3, "DAG bijection counters", checkRule3DAGCounters},
		{4, "Recursive Fermat threshold", checkRule4FermatThreshold},
		{5, "Root *.md & SAD links and GFM anchors", checkRule5MarkdownLinksAndAnchors},
		{6, "Root scripts/*.ps1 PowerShell 5.1 & UTF-8 LF", checkRule6PowerShell51},
		{7, "CPU<->GPU protocol, TitanCert, error_code & AST SHA-256 parity", checkRule7ProtocolParity},
	}

	total := len(rules)
	for _, r := range rules {
		detail, err := r.fn(snap)
		if err != nil {
			allErrs = append(allErrs, fmt.Errorf("[%d/%d %s]\n%v", r.index, total, r.label, err))
			if verbose {
				fmt.Fprintf(os.Stderr, "[%d/%d] %s: FAIL\n", r.index, total, r.label)
			}
			continue
		}
		if verbose {
			fmt.Printf("[%d/%d] %s (%s): PASS\n", r.index, total, r.label, detail)
		}
	}

	return errors.Join(allErrs...)
}

// -----------------------------------------------------------------------------
// Rule 1: FIBC header size = 24 across CPU, GPU, Cockpit Go, Cockpit Web
// -----------------------------------------------------------------------------

var tsFIBCConstRe = regexp.MustCompile(`(?m)\b(?:export\s+)?const\s+FIBC_HEADER_BYTES(?:\s*:\s*bigint)?\s*=\s*([0-9_]+)n\b`)

func checkRule1FIBCHeader(snap *repoSnapshot) (string, error) {
	var errs []error

	cpuVal, err := extractGoConstInt("CPU/internal/fibc/format.go", snap.FIBCCPUFormat, "HeaderSize")
	if err != nil {
		errs = append(errs, err)
	}
	gpuVal, err := extractGoConstInt("GPU/internal/fibc/fibc.go", snap.FIBCGPUFormat, "HeaderSize")
	if err != nil {
		errs = append(errs, err)
	}
	cockpitGoVal, err := extractGoConstInt("Cockpit/internal/domain/index.go", snap.FIBCCockpitGo, "fibcHeaderBytes")
	if err != nil {
		errs = append(errs, err)
	}
	cockpitTSVal, err := extractTSBigIntConst("Cockpit/web/src/lib/bigint.ts", snap.FIBCCockpitTS, tsFIBCConstRe, "FIBC_HEADER_BYTES")
	if err != nil {
		errs = append(errs, err)
	}
	if len(errs) > 0 {
		return "", errors.Join(errs...)
	}

	sources := []struct {
		name string
		val  int64
	}{
		{"CPU/internal/fibc/format.go:HeaderSize", cpuVal},
		{"GPU/internal/fibc/fibc.go:HeaderSize", gpuVal},
		{"Cockpit/internal/domain/index.go:fibcHeaderBytes", cockpitGoVal},
		{"Cockpit/web/src/lib/bigint.ts:FIBC_HEADER_BYTES", cockpitTSVal},
	}
	for _, s := range sources {
		if s.val != canonicalFIBCHeaderSize {
			errs = append(errs, fmt.Errorf("  - %s = %d (want %d)", s.name, s.val, canonicalFIBCHeaderSize))
		}
	}
	if len(errs) > 0 {
		return "", errors.Join(errs...)
	}
	return fmt.Sprintf("%d B across CPU, GPU, Cockpit Go, Cockpit Web", canonicalFIBCHeaderSize), nil
}

func extractGoConstInt(filename string, src []byte, constName string) (int64, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, 0)
	if err != nil {
		return 0, fmt.Errorf("  - parse %s: %w", filename, err)
	}
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				if name.Name != constName {
					continue
				}
				if i >= len(vs.Values) {
					return 0, fmt.Errorf("  - %s:%s has no explicit literal value", filename, constName)
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok || lit.Kind != token.INT {
					return 0, fmt.Errorf("  - %s:%s is not an integer literal", filename, constName)
				}
				val, pErr := strconv.ParseInt(lit.Value, 0, 64)
				if pErr != nil {
					return 0, fmt.Errorf("  - parse %s:%s (%q): %w", filename, constName, lit.Value, pErr)
				}
				return val, nil
			}
		}
	}
	return 0, fmt.Errorf("  - %s missing const %s", filename, constName)
}

func extractTSBigIntConst(filename string, src []byte, re *regexp.Regexp, sym string) (int64, error) {
	m := re.FindSubmatch(src)
	if m == nil {
		return 0, fmt.Errorf("  - %s missing BigInt const %s", filename, sym)
	}
	clean := strings.ReplaceAll(string(m[1]), "_", "")
	val, err := strconv.ParseInt(clean, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("  - parse %s:%s (%q): %w", filename, sym, clean, err)
	}
	return val, nil
}

// -----------------------------------------------------------------------------
// Rule 2: Colab CU/h rates, RateVersion, DefaultProvisionOverhead
// -----------------------------------------------------------------------------

var (
	tsRateVersionRe    = regexp.MustCompile(`(?m)\bexport\s+const\s+RATE_VERSION\s*=\s*['"]([^'"]+)['"]`)
	tsProfileObjRe     = regexp.MustCompile(`\{[^{}]*\bid\s*:\s*['"]([^'"]+)['"][^{}]*\}`)
	tsSuggestedRateRe  = regexp.MustCompile(`\bsuggestedBurnRate\s*:\s*([0-9]+(?:\.[0-9]+)?)`)
	staleColabRateRe   = regexp.MustCompile(`\b(?:4[.,]82|11[.,]77)\b`)
	staleProvision1mRe = regexp.MustCompile(`(?i)ProvisionOverhead\s*=\s*1m\b`)
)

func checkRule2ColabRates(snap *repoSnapshot) (string, error) {
	params, err := extractColabBudgetParams("Colab/internal/budget/budget.go", snap.ColabBudgetGo)
	if err != nil {
		return "", err
	}

	var errs []error

	// Validate Cockpit/web/src/lib/validators.ts.
	valText := string(snap.CockpitValidatorsTS)
	rvMatch := tsRateVersionRe.FindStringSubmatch(valText)
	if rvMatch == nil {
		errs = append(errs, fmt.Errorf("  - Cockpit/web/src/lib/validators.ts missing exported RATE_VERSION (want %q)", params.RateVersion))
	} else if rvMatch[1] != params.RateVersion {
		errs = append(errs, fmt.Errorf("  - Cockpit/web/src/lib/validators.ts RATE_VERSION = %q (want %q from budget.go)", rvMatch[1], params.RateVersion))
	}

	rates := make(map[string]float64)
	for _, om := range tsProfileObjRe.FindAllStringSubmatch(valText, -1) {
		id := om[1]
		rm := tsSuggestedRateRe.FindStringSubmatch(om[0])
		if rm == nil {
			continue
		}
		v, pErr := strconv.ParseFloat(rm[1], 64)
		if pErr == nil {
			rates[id] = v
		}
	}

	wantProfiles := []struct {
		id   string
		want float64
	}{
		{"L4", params.RateL4},
		{"A100-40", params.RateA100},
		{"A100-80", params.RateA100},
	}
	for _, wp := range wantProfiles {
		got, ok := rates[wp.id]
		if !ok {
			errs = append(errs, fmt.Errorf("  - Cockpit/web/src/lib/validators.ts missing COLAB_PROFILES entry %q", wp.id))
			continue
		}
		if math.Abs(got-wp.want) > 1e-9 {
			errs = append(errs, fmt.Errorf("  - Cockpit/web/src/lib/validators.ts profile %s suggestedBurnRate = %.2f (want %.2f from budget.go)", wp.id, got, wp.want))
		}
	}

	// Validate Colab/README.md.
	readmeText := string(snap.ColabReadmeMD)
	l4Dot := strconv.FormatFloat(params.RateL4, 'f', 2, 64)
	l4Comma := strings.ReplaceAll(l4Dot, ".", ",")
	a100Dot := strconv.FormatFloat(params.RateA100, 'f', 2, 64)
	a100Comma := strings.ReplaceAll(a100Dot, ".", ",")
	overheadCompact := fmt.Sprintf("%ds", params.OverheadSeconds)
	overheadSpaced := fmt.Sprintf("%d s", params.OverheadSeconds)

	if !strings.Contains(readmeText, params.RateVersion) {
		errs = append(errs, fmt.Errorf("  - Colab/README.md missing RateVersion %q", params.RateVersion))
	}
	if !strings.Contains(readmeText, l4Dot) && !strings.Contains(readmeText, l4Comma) {
		errs = append(errs, fmt.Errorf("  - Colab/README.md missing L4 rate %s (from budget.go)", l4Dot))
	}
	if !strings.Contains(readmeText, a100Dot) && !strings.Contains(readmeText, a100Comma) {
		errs = append(errs, fmt.Errorf("  - Colab/README.md missing A100 rate %s (from budget.go)", a100Dot))
	}
	if !strings.Contains(readmeText, overheadCompact) && !strings.Contains(readmeText, overheadSpaced) {
		errs = append(errs, fmt.Errorf("  - Colab/README.md missing DefaultProvisionOverhead %s", overheadCompact))
	}
	if m := staleColabRateRe.FindString(readmeText); m != "" {
		errs = append(errs, fmt.Errorf("  - Colab/README.md contains stale CU/h rate %q", m))
	}
	if m := staleProvision1mRe.FindString(readmeText); m != "" {
		errs = append(errs, fmt.Errorf("  - Colab/README.md contains stale provision overhead %q", m))
	}

	if len(errs) > 0 {
		return "", errors.Join(errs...)
	}
	return fmt.Sprintf("L4=%.2f, A100=%.2f, version=%s, overhead=%ds", params.RateL4, params.RateA100, params.RateVersion, params.OverheadSeconds), nil
}

func extractColabBudgetParams(filename string, src []byte) (colabBudgetParams, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, 0)
	if err != nil {
		return colabBudgetParams{}, fmt.Errorf("  - parse %s: %w", filename, err)
	}

	var out colabBudgetParams
	var seenL4, seenA100, seenVer, seenOverhead bool

	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				if i >= len(vs.Values) {
					continue
				}
				valExpr := vs.Values[i]
				switch name.Name {
				case "RateL4CUHour":
					f, fErr := evalFloatLit(valExpr)
					if fErr != nil {
						return out, fmt.Errorf("  - %s:RateL4CUHour: %w", filename, fErr)
					}
					out.RateL4 = f
					seenL4 = true
				case "RateA100CUHour":
					f, fErr := evalFloatLit(valExpr)
					if fErr != nil {
						return out, fmt.Errorf("  - %s:RateA100CUHour: %w", filename, fErr)
					}
					out.RateA100 = f
					seenA100 = true
				case "RateVersion":
					lit, ok := valExpr.(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						return out, fmt.Errorf("  - %s:RateVersion is not a string literal", filename)
					}
					s, uErr := strconv.Unquote(lit.Value)
					if uErr != nil {
						return out, fmt.Errorf("  - %s:RateVersion unquote: %w", filename, uErr)
					}
					out.RateVersion = s
					seenVer = true
				case "DefaultProvisionOverhead":
					sec, dErr := evalDurationSeconds(valExpr)
					if dErr != nil {
						return out, fmt.Errorf("  - %s:DefaultProvisionOverhead: %w", filename, dErr)
					}
					out.OverheadSeconds = sec
					seenOverhead = true
				}
			}
		}
	}

	var errs []error
	if !seenL4 {
		errs = append(errs, fmt.Errorf("  - %s missing const RateL4CUHour", filename))
	}
	if !seenA100 {
		errs = append(errs, fmt.Errorf("  - %s missing const RateA100CUHour", filename))
	}
	if !seenVer {
		errs = append(errs, fmt.Errorf("  - %s missing const RateVersion", filename))
	}
	if !seenOverhead {
		errs = append(errs, fmt.Errorf("  - %s missing const DefaultProvisionOverhead", filename))
	}
	if len(errs) > 0 {
		return out, errors.Join(errs...)
	}
	return out, nil
}

func evalFloatLit(expr ast.Expr) (float64, error) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || (lit.Kind != token.FLOAT && lit.Kind != token.INT) {
		return 0, errors.New("expected numeric literal")
	}
	return strconv.ParseFloat(lit.Value, 64)
}

func evalDurationSeconds(expr ast.Expr) (int64, error) {
	bin, ok := expr.(*ast.BinaryExpr)
	if !ok || bin.Op != token.MUL {
		return 0, errors.New("expected <int> * time.<Unit> expression")
	}
	evalPair := func(numExpr, unitExpr ast.Expr) (int64, bool) {
		lit, okL := numExpr.(*ast.BasicLit)
		if !okL || lit.Kind != token.INT {
			return 0, false
		}
		n, err := strconv.ParseInt(lit.Value, 0, 64)
		if err != nil {
			return 0, false
		}
		sel, okS := unitExpr.(*ast.SelectorExpr)
		if !okS {
			return 0, false
		}
		pkg, okP := sel.X.(*ast.Ident)
		if !okP || pkg.Name != "time" {
			return 0, false
		}
		switch sel.Sel.Name {
		case "Second":
			return n, true
		case "Minute":
			return n * 60, true
		case "Hour":
			return n * 3600, true
		default:
			return 0, false
		}
	}
	if sec, ok := evalPair(bin.X, bin.Y); ok {
		return sec, nil
	}
	if sec, ok := evalPair(bin.Y, bin.X); ok {
		return sec, nil
	}
	return 0, errors.New("unsupported duration expression")
}

// -----------------------------------------------------------------------------
// Rule 3: DAG bijection counters from 4 arch_test.go vs README, SAD, CPU/docs
// -----------------------------------------------------------------------------

var (
	blockquotePrefixRe = regexp.MustCompile(`(?m)^\s*>\s*`)
	multiSpaceRe       = regexp.MustCompile(`\s+`)
	directImportsRe    = regexp.MustCompile(`(?i)\b(\d+)\s+direct\s+internal\s+imports?\b`)
	staleCPU23PkgRe    = regexp.MustCompile(`(?i)\b23[*` + "`" + `]*\s*(?:packages?|paquets?)\b`)
	staleCPU48EdgeRe   = regexp.MustCompile(`(?i)\b48[*` + "`" + `]*\s*(?:edges?|arêtes?|direct\s+internal\s+imports?)\b`)
	staleCPU2348Re     = regexp.MustCompile(`\b23\s*/\s*48\b`)
	staleCPU244950Re   = regexp.MustCompile(`\b24\s*/\s*(?:49|50)\b`)
	staleCPU24PkgRe    = regexp.MustCompile(`(?i)\b24[*` + "`" + `]*\s*(?:packages?|paquets?)(?:\s+Go)?[^.]{0,50}\b(?:49|50)[*` + "`" + `]*\s*(?:edges?|arêtes?|direct\s+internal\s+imports?)`)
	staleCPU4950EdgeRe = regexp.MustCompile(`(?i)\b(?:49|50)[*` + "`" + `]*\s*(?:edges?|arêtes?|direct\s+internal\s+imports?)[^.]{0,50}\b24[*` + "`" + `]*\s*(?:packages?|paquets?)`)
	staleGPU10114Re    = regexp.MustCompile(`\b10\s*/\s*11\s*/\s*4\b`)
	staleGPU1011Re     = regexp.MustCompile(`(?i)\b10[*` + "`" + `]*\s*(?:paquets?|packages?)(?:\s+Go)?[^.]{0,25}\b11[*` + "`" + `]*\s*(?:arêtes?|edges?)`)
)

func checkRule3DAGCounters(snap *repoSnapshot) (string, error) {
	cpuDAG, err := extractAllowedImportsStats("CPU/internal/arch_test.go", snap.CPUArchTest)
	if err != nil {
		return "", err
	}
	gpuDAG, err := extractAllowedImportsStats("GPU/internal/arch_test.go", snap.GPUArchTest)
	if err != nil {
		return "", err
	}
	colabDAG, err := extractAllowedImportsStats("Colab/internal/arch_test.go", snap.ColabArchTest)
	if err != nil {
		return "", err
	}
	cockpitDAG, err := extractAllowedImportsStats("Cockpit/internal/arch_test.go", snap.CockpitArchTest)
	if err != nil {
		return "", err
	}

	var errs []error

	// Check README.md for all 4 DAGs + absence of stale 23/48.
	readmeCollapsed := collapseDocText(string(snap.ReadmeMD))
	if !docContainsDAGPair(readmeCollapsed, cpuDAG.Packages, cpuDAG.Edges) {
		errs = append(errs, fmt.Errorf("  - README.md missing CPU DAG count %d/%d", cpuDAG.Packages, cpuDAG.Edges))
	}
	if !docContainsDAGTriplet(readmeCollapsed, gpuDAG.Packages, gpuDAG.Edges, gpuDAG.Leaves) {
		errs = append(errs, fmt.Errorf("  - README.md missing GPU DAG count %d/%d/%d", gpuDAG.Packages, gpuDAG.Edges, gpuDAG.Leaves))
	}
	if !docContainsDAGTriplet(readmeCollapsed, colabDAG.Packages, colabDAG.Edges, colabDAG.Leaves) {
		errs = append(errs, fmt.Errorf("  - README.md missing Colab DAG count %d/%d/%d", colabDAG.Packages, colabDAG.Edges, colabDAG.Leaves))
	}
	if !docContainsDAGTriplet(readmeCollapsed, cockpitDAG.Packages, cockpitDAG.Edges, cockpitDAG.Leaves) {
		errs = append(errs, fmt.Errorf("  - README.md missing Cockpit DAG count %d/%d/%d", cockpitDAG.Packages, cockpitDAG.Edges, cockpitDAG.Leaves))
	}
	if (cpuDAG.Packages != 23 || cpuDAG.Edges != 48) && (cpuDAG.Packages != 24 || (cpuDAG.Edges != 49 && cpuDAG.Edges != 50)) {
		if m := findStaleCPUDAG(readmeCollapsed); m != "" {
			errs = append(errs, fmt.Errorf("  - README.md contains stale CPU DAG reference %q (want %d/%d)", m, cpuDAG.Packages, cpuDAG.Edges))
		}
	}
	if gpuDAG.Packages != 10 || gpuDAG.Edges != 11 {
		if m := findStaleGPUDAG(readmeCollapsed); m != "" {
			errs = append(errs, fmt.Errorf("  - README.md contains stale GPU DAG reference %q (want %d/%d/%d)", m, gpuDAG.Packages, gpuDAG.Edges, gpuDAG.Leaves))
		}
	}

	// Check SAD for all 4 DAGs (SAD §7.1 retains historical audit notes, so verify positive current counts).
	sadCollapsed := collapseDocText(string(snap.SadMD))
	if !docContainsDAGPair(sadCollapsed, cpuDAG.Packages, cpuDAG.Edges) {
		errs = append(errs, fmt.Errorf("  - %s missing CPU DAG count %d/%d", sadRelPath, cpuDAG.Packages, cpuDAG.Edges))
	}
	if !docContainsDAGTriplet(sadCollapsed, gpuDAG.Packages, gpuDAG.Edges, gpuDAG.Leaves) {
		errs = append(errs, fmt.Errorf("  - %s missing GPU DAG count %d/%d/%d", sadRelPath, gpuDAG.Packages, gpuDAG.Edges, gpuDAG.Leaves))
	}
	if !docContainsDAGTriplet(sadCollapsed, colabDAG.Packages, colabDAG.Edges, colabDAG.Leaves) {
		errs = append(errs, fmt.Errorf("  - %s missing Colab DAG count %d/%d/%d", sadRelPath, colabDAG.Packages, colabDAG.Edges, colabDAG.Leaves))
	}
	if !docContainsDAGTriplet(sadCollapsed, cockpitDAG.Packages, cockpitDAG.Edges, cockpitDAG.Leaves) {
		errs = append(errs, fmt.Errorf("  - %s missing Cockpit DAG count %d/%d/%d", sadRelPath, cockpitDAG.Packages, cockpitDAG.Edges, cockpitDAG.Leaves))
	}

	// Check living CPU/docs/**/*.md (excluding CPU/docs/adr/).
	cpuDocKeys := sortedKeys(snap.CPUDocs)
	for _, rel := range cpuDocKeys {
		collapsed := collapseDocText(string(snap.CPUDocs[rel]))
		for _, m := range directImportsRe.FindAllStringSubmatch(collapsed, -1) {
			gotEdges, pErr := strconv.Atoi(m[1])
			if pErr == nil && gotEdges != cpuDAG.Edges {
				errs = append(errs, fmt.Errorf("  - %s claims %q (want %d direct internal imports from CPU/internal/arch_test.go)", rel, m[0], cpuDAG.Edges))
			}
		}
		if (cpuDAG.Packages != 23 || cpuDAG.Edges != 48) && (cpuDAG.Packages != 24 || (cpuDAG.Edges != 49 && cpuDAG.Edges != 50)) {
			if m := findStaleCPUDAG(collapsed); m != "" {
				errs = append(errs, fmt.Errorf("  - %s contains stale CPU DAG reference %q (want %d packages / %d edges)", rel, m, cpuDAG.Packages, cpuDAG.Edges))
			}
		}
	}

	// Positive assertion on authoritative CPU architecture docs.
	for _, mustDoc := range []string{"CPU/docs/ARCH.md", "CPU/docs/architecture/dependency-graph.md"} {
		data, ok := snap.CPUDocs[mustDoc]
		if !ok {
			errs = append(errs, fmt.Errorf("  - missing %s", mustDoc))
			continue
		}
		if !docContainsDAGPair(collapseDocText(string(data)), cpuDAG.Packages, cpuDAG.Edges) {
			errs = append(errs, fmt.Errorf("  - %s does not state current CPU DAG count (%d packages / %d edges)", mustDoc, cpuDAG.Packages, cpuDAG.Edges))
		}
	}

	// Check living GPU/docs/**/*.md (excluding GPU/docs/adr/).
	gpuDocKeys := sortedKeys(snap.GPUDocs)
	for _, rel := range gpuDocKeys {
		collapsed := collapseDocText(string(snap.GPUDocs[rel]))
		for _, m := range directImportsRe.FindAllStringSubmatch(collapsed, -1) {
			gotEdges, pErr := strconv.Atoi(m[1])
			if pErr == nil && gotEdges != gpuDAG.Edges {
				errs = append(errs, fmt.Errorf("  - %s claims %q (want %d direct internal imports from GPU/internal/arch_test.go)", rel, m[0], gpuDAG.Edges))
			}
		}
		if gpuDAG.Packages != 10 || gpuDAG.Edges != 11 {
			if m := findStaleGPUDAG(collapsed); m != "" {
				errs = append(errs, fmt.Errorf("  - %s contains stale GPU DAG reference %q (want %d/%d/%d)", rel, m, gpuDAG.Packages, gpuDAG.Edges, gpuDAG.Leaves))
			}
		}
	}

	// Positive assertion on authoritative GPU architecture docs.
	for _, mustDoc := range []string{"GPU/docs/ARCH.md", "GPU/docs/architecture/dependency-graph.md"} {
		data, ok := snap.GPUDocs[mustDoc]
		if !ok {
			errs = append(errs, fmt.Errorf("  - missing %s", mustDoc))
			continue
		}
		if !docContainsDAGTriplet(collapseDocText(string(data)), gpuDAG.Packages, gpuDAG.Edges, gpuDAG.Leaves) {
			errs = append(errs, fmt.Errorf("  - %s does not state current GPU DAG count (%d/%d/%d)", mustDoc, gpuDAG.Packages, gpuDAG.Edges, gpuDAG.Leaves))
		}
	}

	// Check living Colab/docs/**/*.md (excluding Colab/docs/adr/).
	colabDocKeys := sortedKeys(snap.ColabDocs)
	for _, rel := range colabDocKeys {
		collapsed := collapseDocText(string(snap.ColabDocs[rel]))
		for _, m := range directImportsRe.FindAllStringSubmatch(collapsed, -1) {
			gotEdges, pErr := strconv.Atoi(m[1])
			if pErr == nil && gotEdges != colabDAG.Edges {
				errs = append(errs, fmt.Errorf("  - %s claims %q (want %d direct internal imports from Colab/internal/arch_test.go)", rel, m[0], colabDAG.Edges))
			}
		}
	}

	// Positive assertion on authoritative Colab architecture doc.
	if data, ok := snap.ColabDocs["Colab/docs/ARCH.md"]; !ok {
		errs = append(errs, errors.New("  - missing Colab/docs/ARCH.md"))
	} else if !docContainsDAGTriplet(collapseDocText(string(data)), colabDAG.Packages, colabDAG.Edges, colabDAG.Leaves) {
		errs = append(errs, fmt.Errorf("  - Colab/docs/ARCH.md does not state current Colab DAG count (%d/%d/%d)", colabDAG.Packages, colabDAG.Edges, colabDAG.Leaves))
	}

	if len(errs) > 0 {
		return "", errors.Join(errs...)
	}
	return fmt.Sprintf("CPU %d/%d, GPU %d/%d/%d, Colab %d/%d/%d, Cockpit %d/%d/%d",
		cpuDAG.Packages, cpuDAG.Edges,
		gpuDAG.Packages, gpuDAG.Edges, gpuDAG.Leaves,
		colabDAG.Packages, colabDAG.Edges, colabDAG.Leaves,
		cockpitDAG.Packages, cockpitDAG.Edges, cockpitDAG.Leaves), nil
}

func extractAllowedImportsStats(filename string, src []byte) (dagStats, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, 0)
	if err != nil {
		return dagStats{}, fmt.Errorf("  - parse %s: %w", filename, err)
	}
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				if name.Name != "allowedImports" || i >= len(vs.Values) {
					continue
				}
				cl, ok := vs.Values[i].(*ast.CompositeLit)
				if !ok {
					return dagStats{}, fmt.Errorf("  - %s: allowedImports is not a map literal", filename)
				}
				var stats dagStats
				for _, elt := range cl.Elts {
					kv, ok := elt.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					keyLit, ok := kv.Key.(*ast.BasicLit)
					if !ok || keyLit.Kind != token.STRING {
						continue
					}
					pkg, uErr := strconv.Unquote(keyLit.Value)
					if uErr != nil {
						continue
					}
					stats.Packages++
					edgeCount := 0
					switch v := kv.Value.(type) {
					case *ast.Ident:
						if v.Name == "nil" {
							edgeCount = 0
						}
					case *ast.CompositeLit:
						edgeCount = len(v.Elts)
					}
					stats.Edges += edgeCount
					if strings.HasPrefix(pkg, "internal/") && edgeCount == 0 {
						stats.Leaves++
					}
				}
				return stats, nil
			}
		}
	}
	return dagStats{}, fmt.Errorf("  - %s missing var allowedImports", filename)
}

func collapseDocText(text string) string {
	noBQ := blockquotePrefixRe.ReplaceAllString(text, " ")
	return multiSpaceRe.ReplaceAllString(noBQ, " ")
}

func docContainsDAGPair(collapsed string, pkgs, edges int) bool {
	p := strconv.Itoa(pkgs)
	e := strconv.Itoa(edges)
	patterns := []string{
		`\b` + p + `\s*/\s*` + e + `\b`,
		`(?i)\b` + p + `[*` + "`" + `]*\s*(?:paquets?|packages?)(?:\s+Go)?[^.]{0,50}\b` + e + `[*` + "`" + `]*\s*(?:arêtes?|edges?|direct\s+internal\s+imports?)`,
		`(?i)\b` + e + `[*` + "`" + `]*\s*(?:direct\s+internal\s+imports?|edges?|arêtes?)[^.]{0,50}\b` + p + `[*` + "`" + `]*\s*(?:packages?|paquets?)`,
	}
	for _, pat := range patterns {
		if regexp.MustCompile(pat).MatchString(collapsed) {
			return true
		}
	}
	return false
}

func docContainsDAGTriplet(collapsed string, pkgs, edges, leaves int) bool {
	p := strconv.Itoa(pkgs)
	e := strconv.Itoa(edges)
	l := strconv.Itoa(leaves)
	patterns := []string{
		`\b` + p + `\s*/\s*` + e + `\s*/\s*` + l + `\b`,
		`(?i)\b` + p + `[*` + "`" + `]*\s*(?:paquets?|packages?)(?:\s+Go)?[^.]{0,35}\b` + e + `[*` + "`" + `]*\s*(?:arêtes?|edges?)[^.]{0,35}\b` + l + `[*` + "`" + `]*\s*(?:feuilles?|leaves?)`,
	}
	for _, pat := range patterns {
		if regexp.MustCompile(pat).MatchString(collapsed) {
			return true
		}
	}
	return false
}

func findStaleCPUDAG(collapsed string) string {
	if m := staleCPU2348Re.FindString(collapsed); m != "" {
		return m
	}
	if m := staleCPU23PkgRe.FindString(collapsed); m != "" {
		return m
	}
	if m := staleCPU48EdgeRe.FindString(collapsed); m != "" {
		return m
	}
	if m := staleCPU244950Re.FindString(collapsed); m != "" {
		return m
	}
	if m := staleCPU24PkgRe.FindString(collapsed); m != "" {
		return m
	}
	if m := staleCPU4950EdgeRe.FindString(collapsed); m != "" {
		return m
	}
	return ""
}

func findStaleGPUDAG(collapsed string) string {
	if m := staleGPU10114Re.FindString(collapsed); m != "" {
		return m
	}
	if m := staleGPU1011Re.FindString(collapsed); m != "" {
		return m
	}
	return ""
}

// -----------------------------------------------------------------------------
// Rule 4: Recursive Fermat threshold (704) & zero stale 1,152 / 1 152
// -----------------------------------------------------------------------------

var (
	staleFermatWordsRe  = regexp.MustCompile(`(?i)\b1[,\s\x{00a0}\x{202f}]?152[*` + "`" + `]*\s*(?:words?|mots?|limbs?)\b`)
	staleFermatAssignRe = regexp.MustCompile(`(?i)(?:DefaultFermatRecLimbs|defaultFermatRecursiveFFT(?:Sqr)?Threshold)[^.\n]{0,25}\b1[,\s\x{00a0}\x{202f}]?152\b`)
	staleFermatCtxRe    = regexp.MustCompile(`(?i)(?:fermat|negacyclic|recursive)[^.\n]{0,80}\b1[,\s\x{00a0}\x{202f}]?152\b`)
)

func checkRule4FermatThreshold(snap *repoSnapshot) (string, error) {
	thresh, err := extractGoConstInt("CPU/internal/arith/nat.go", snap.CPUArithNatGo, "DefaultFermatRecLimbs")
	if err != nil {
		return "", err
	}

	var errs []error
	if thresh <= 0 {
		errs = append(errs, fmt.Errorf("  - CPU/internal/arith/nat.go DefaultFermatRecLimbs = %d (want > 0)", thresh))
	}

	threshStr := strconv.FormatInt(thresh, 10)
	for _, mustDoc := range []string{"CPU/docs/ARCH.md", "CPU/docs/algorithms/FFT.md"} {
		data, ok := snap.CPUDocs[mustDoc]
		if !ok {
			errs = append(errs, fmt.Errorf("  - missing %s", mustDoc))
			continue
		}
		if !strings.Contains(string(data), threshStr) {
			errs = append(errs, fmt.Errorf("  - %s does not mention current Fermat recursive threshold %s", mustDoc, threshStr))
		}
	}

	if thresh != 1152 {
		// Scan CPU/docs/**/*.md (excluding CPU/docs/adr/).
		for _, rel := range sortedKeys(snap.CPUDocs) {
			text := string(snap.CPUDocs[rel])
			for lineNo, line := range strings.Split(text, "\n") {
				if m := matchStaleFermat(line); m != "" {
					errs = append(errs, fmt.Errorf("  - %s:%d stale Fermat recursive threshold %q (want %d limbs)", rel, lineNo+1, m, thresh))
				}
			}
		}

		// Scan Go comments only in CPU/internal/**/*.go via go/parser.ParseComments.
		for _, rel := range sortedKeys(snap.CPUInternalGo) {
			fset := token.NewFileSet()
			file, pErr := parser.ParseFile(fset, rel, snap.CPUInternalGo[rel], parser.ParseComments)
			if pErr != nil {
				errs = append(errs, fmt.Errorf("  - parse %s: %w", rel, pErr))
				continue
			}
			for _, cg := range file.Comments {
				for _, c := range cg.List {
					if m := matchStaleFermat(c.Text); m != "" {
						pos := fset.Position(c.Pos())
						errs = append(errs, fmt.Errorf("  - %s:%d stale Fermat recursive threshold in comment %q (want %d limbs)", rel, pos.Line, m, thresh))
					}
				}
			}
		}
	}

	if len(errs) > 0 {
		return "", errors.Join(errs...)
	}
	return fmt.Sprintf("%d limbs (DefaultFermatRecLimbs), 0 stale 1,152 in CPU/docs & CPU/internal", thresh), nil
}

func matchStaleFermat(s string) string {
	if m := staleFermatWordsRe.FindString(s); m != "" {
		return m
	}
	if m := staleFermatAssignRe.FindString(s); m != "" {
		return m
	}
	if m := staleFermatCtxRe.FindString(s); m != "" {
		return m
	}
	return ""
}

// -----------------------------------------------------------------------------
// Rule 5: Relative Markdown links (%20 decoded) & GFM anchors (root *.md & SAD)
// -----------------------------------------------------------------------------

var (
	mdHeadingRe    = regexp.MustCompile(`^(#{1,6})\s+(.+?)\s*#*\s*$`)
	mdHTMLAnchorRe = regexp.MustCompile(`<a\s+id=["']([^"']+)["']\s*>`)
	mdInlineLinkRe = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
	mdLineAnchorRe = regexp.MustCompile(`^L(\d+)(?:-L(\d+))?$`)
)

type extractedLink struct {
	line   int
	target string
}

func checkRule5MarkdownLinksAndAnchors(snap *repoSnapshot) (string, error) {
	if len(snap.LinkDocs) == 0 {
		return "", errors.New("  - no root *.md or SAD documents found")
	}

	slugCache := make(map[string]map[string]bool)
	getSlugs := func(rel string, data []byte) map[string]bool {
		if s, ok := slugCache[rel]; ok {
			return s
		}
		s := buildGFMSlugSet(string(data))
		slugCache[rel] = s
		return s
	}

	var errs []error
	totalRel := 0
	totalAnchors := 0

	for _, docRel := range sortedKeys(snap.LinkDocs) {
		docData := snap.LinkDocs[docRel]
		docSlugs := getSlugs(docRel, docData)
		docDir := path.Dir(docRel)
		links := extractMarkdownLinks(string(docData))

		for _, lk := range links {
			raw := lk.target
			low := strings.ToLower(raw)
			if raw == "" ||
				strings.HasPrefix(low, "http://") ||
				strings.HasPrefix(low, "https://") ||
				strings.HasPrefix(low, "mailto:") ||
				strings.HasPrefix(low, "file://") ||
				strings.HasPrefix(low, "data:") {
				continue
			}

			filePart, fragPart, hasFrag := strings.Cut(raw, "#")

			// Same-file GFM anchor.
			if filePart == "" {
				if !hasFrag || fragPart == "" {
					continue
				}
				totalAnchors++
				decodedFrag := unescapeBestEffort(fragPart)
				if !docSlugs[decodedFrag] && !docSlugs[strings.ToLower(decodedFrag)] {
					errs = append(errs, fmt.Errorf("  - %s:%d broken GFM anchor #%s", docRel, lk.line, fragPart))
				}
				continue
			}

			// Relative file path (decode %20 etc. via url.PathUnescape).
			totalRel++
			decodedPath, uErr := url.PathUnescape(filePart)
			if uErr != nil {
				errs = append(errs, fmt.Errorf("  - %s:%d invalid URL-escaped path %q: %w", docRel, lk.line, filePart, uErr))
				continue
			}
			var targetRel string
			if docDir == "." {
				targetRel = path.Clean(decodedPath)
			} else {
				targetRel = path.Clean(path.Join(docDir, decodedPath))
			}

			isDir, targetData, exists := snap.Exists(targetRel)
			if !exists {
				errs = append(errs, fmt.Errorf("  - %s:%d broken relative link %q (resolved: %q)", docRel, lk.line, raw, targetRel))
				continue
			}

			if !hasFrag || fragPart == "" || isDir || len(targetData) == 0 {
				continue
			}

			// Line anchor #L123 or #L10-L20.
			if lm := mdLineAnchorRe.FindStringSubmatch(fragPart); lm != nil {
				startLine, _ := strconv.Atoi(lm[1])
				endLine := startLine
				if lm[2] != "" {
					endLine, _ = strconv.Atoi(lm[2])
				}
				lineCount := bytes.Count(targetData, []byte{'\n'})
				if len(targetData) > 0 && targetData[len(targetData)-1] != '\n' {
					lineCount++
				}
				if startLine < 1 || endLine < startLine || endLine > lineCount {
					errs = append(errs, fmt.Errorf("  - %s:%d line anchor %q out of range (1..%d)", docRel, lk.line, raw, lineCount))
				}
				continue
			}

			// Cross-file Markdown GFM anchor.
			if strings.HasSuffix(strings.ToLower(targetRel), ".md") {
				totalAnchors++
				targetSlugs := getSlugs(targetRel, targetData)
				decodedFrag := unescapeBestEffort(fragPart)
				if !targetSlugs[decodedFrag] && !targetSlugs[strings.ToLower(decodedFrag)] {
					errs = append(errs, fmt.Errorf("  - %s:%d broken cross-file GFM anchor %q", docRel, lk.line, raw))
				}
			}
		}
	}

	if totalRel == 0 {
		errs = append(errs, errors.New("  - no relative Markdown links verified across root *.md & SAD"))
	}
	if len(errs) > 0 {
		return "", errors.Join(errs...)
	}
	return fmt.Sprintf("%d docs, %d relative links, %d GFM anchors", len(snap.LinkDocs), totalRel, totalAnchors), nil
}

func unescapeBestEffort(s string) string {
	if u, err := url.PathUnescape(s); err == nil {
		return u
	}
	return s
}

func gfmSlug(heading string) string {
	s := strings.TrimSpace(heading)
	s = mdInlineLinkRe.ReplaceAllString(s, "$1")
	s = strings.ToLower(s)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		}
	}
	return b.String()
}

func buildGFMSlugSet(markdown string) map[string]bool {
	slugs := make(map[string]bool)
	counts := make(map[string]int)
	inFence := false
	fenceChar := byte(0)
	fenceLen := 0

	for _, line := range strings.Split(markdown, "\n") {
		if ch, n, ok := parseFenceLine(line); ok {
			if !inFence {
				inFence = true
				fenceChar = ch
				fenceLen = n
			} else if ch == fenceChar && n >= fenceLen {
				inFence = false
			}
			continue
		}
		if inFence {
			continue
		}
		for _, am := range mdHTMLAnchorRe.FindAllStringSubmatch(line, -1) {
			if am[1] != "" {
				slugs[am[1]] = true
				slugs[strings.ToLower(am[1])] = true
			}
		}
		m := mdHeadingRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		base := gfmSlug(m[2])
		if c, exists := counts[base]; exists {
			counts[base] = c + 1
			slugs[fmt.Sprintf("%s-%d", base, c+1)] = true
		} else {
			counts[base] = 0
			slugs[base] = true
		}
	}
	return slugs
}

func parseFenceLine(line string) (byte, int, bool) {
	trimmed := strings.TrimLeft(line, " \t")
	if len(trimmed) < 3 {
		return 0, 0, false
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	return ch, n, true
}

func extractMarkdownLinks(text string) []extractedLink {
	var links []extractedLink
	inFence := false
	fenceChar := byte(0)
	fenceLen := 0

	for idx, line := range strings.Split(text, "\n") {
		if ch, n, ok := parseFenceLine(line); ok {
			if !inFence {
				inFence = true
				fenceChar = ch
				fenceLen = n
			} else if ch == fenceChar && n >= fenceLen {
				inFence = false
			}
			continue
		}
		if inFence {
			continue
		}

		// Scan line skipping inline backtick code spans of arbitrary length.
		inCode := false
		codeTicks := 0
		for i := 0; i < len(line); i++ {
			if line[i] == '`' {
				run := 0
				for i+run < len(line) && line[i+run] == '`' {
					run++
				}
				if !inCode {
					inCode = true
					codeTicks = run
				} else if run == codeTicks {
					inCode = false
					codeTicks = 0
				}
				i += run - 1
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
					if strings.HasPrefix(raw, "<") {
						if end := strings.IndexByte(raw, '>'); end > 1 {
							raw = strings.TrimSpace(raw[1:end])
						} else {
							raw = strings.TrimPrefix(raw, "<")
						}
					} else if sp := strings.IndexAny(raw, " \t"); sp > 0 {
						raw = raw[:sp]
					}
					if raw != "" {
						links = append(links, extractedLink{line: idx + 1, target: raw})
					}
					i = j
				}
			}
		}
	}
	return links
}

// -----------------------------------------------------------------------------
// Rule 6: PowerShell51Rules + UTF-8 sans BOM + LF strict on root scripts/*.ps1
// -----------------------------------------------------------------------------

var (
	ps1StrictModeRe      = regexp.MustCompile(`(?m)^\s*Set-StrictMode\s+-Version\s+Latest\b`)
	ps1ErrorActionStopRe = regexp.MustCompile(`(?m)^\s*\$ErrorActionPreference\s*=\s*['"]Stop['"]\s*$`)
	ps1SetContentUTF8Re  = regexp.MustCompile(`(?i)\bset-content\b[^\n]*-encoding\s+['"]?utf8\b`)
	ps1IsWindowsRe       = regexp.MustCompile(`(?i)\$IsWindows\b`)
	ps1CoverProfileEqRe  = regexp.MustCompile(`(?i)-coverprofile=`)
)

func checkRule6PowerShell51(snap *repoSnapshot) (string, error) {
	if len(snap.RootPS1) == 0 {
		return "", errors.New("  - no root scripts/*.ps1 files found")
	}

	var errs []error
	keys := sortedKeys(snap.RootPS1)
	for _, rel := range keys {
		if err := checkPowerShell51Bytes(rel, snap.RootPS1[rel]); err != nil {
			errs = append(errs, fmt.Errorf("  - %v", err))
		}
	}
	if len(errs) > 0 {
		return "", errors.Join(errs...)
	}
	return fmt.Sprintf("%d root .ps1 scripts verified (%s)", len(keys), strings.Join(keys, ", ")), nil
}

func checkPowerShell51Bytes(rel string, data []byte) error {
	if bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}) {
		return fmt.Errorf("%s has forbidden UTF-8 BOM", rel)
	}
	if !utf8.Valid(data) {
		return fmt.Errorf("%s is not valid UTF-8", rel)
	}
	if bytes.ContainsRune(data, '\r') {
		return fmt.Errorf("%s contains CR (must use strict LF line endings)", rel)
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

// -----------------------------------------------------------------------------
// Rule 7: CPU<->GPU protocol, TitanCert, error_code & normalized AST SHA-256 parity
// -----------------------------------------------------------------------------

type protoConstVal struct {
	isStr bool
	u64   uint64
	str   string
}

type structFieldTag struct {
	fieldName   string
	jsonTagFull string
	jsonKey     string
}

var (
	tsErrorCodeUnionRe = regexp.MustCompile(`(?s)\bexport\s+type\s+ErrorCode\s*=\s*([^;]+);`)
	tsStringLitRe      = regexp.MustCompile(`'([^']+)'|"([^"]+)"`)
)

func checkRule7ProtocolParity(snap *repoSnapshot) (string, error) {
	var errs []error

	fibcCount, oracleCount, err := checkRule7aProtocolConstants(snap)
	if err != nil {
		errs = append(errs, err)
	}
	certFields, err := checkRule7bTitanCertTags(snap)
	if err != nil {
		errs = append(errs, err)
	}
	errCodeCount, err := checkRule7cErrorCodesAndKnee(snap)
	if err != nil {
		errs = append(errs, err)
	}
	astFuncCount, err := checkRule7dNormalizedASTSHA(snap)
	if err != nil {
		errs = append(errs, err)
	}

	if len(errs) > 0 {
		return "", errors.Join(errs...)
	}
	return fmt.Sprintf("%d fibc + %d oracle consts, %d TitanCert fields x4, %d error_codes x5 + 1536 MiB x3, %d AST SHA-256 funcs",
		fibcCount, oracleCount, certFields, errCodeCount, astFuncCount), nil
}

func checkRule7aProtocolConstants(snap *repoSnapshot) (int, int, error) {
	cpuFIBCFiles := []namedGoSource{
		{"CPU/internal/fibc/format.go", snap.FIBCCPUFormat},
		{"CPU/internal/fibc/boundary.go", snap.FIBCCPUBoundary},
		{"CPU/internal/fibc/lucc.go", snap.FIBCCPULucc},
		{"CPU/internal/fibc/merkle.go", snap.FIBCCPUMerkle},
		{"CPU/internal/fibc/sci61.go", snap.FIBCCPUSci61},
	}
	gpuFIBCFiles := []namedGoSource{
		{"GPU/internal/fibc/fibc.go", snap.FIBCGPUFormat},
		{"GPU/internal/fibc/lucc.go", snap.FIBCGPULucc},
		{"GPU/internal/fibc/merkle.go", snap.FIBCGPUMerkle},
		{"GPU/internal/fibc/sci61.go", snap.FIBCGPUSci61},
	}
	cpuFIBCConsts, _, err := parsePackageConstsAndArrays(cpuFIBCFiles)
	if err != nil {
		return 0, 0, err
	}
	gpuFIBCConsts, _, err := parsePackageConstsAndArrays(gpuFIBCFiles)
	if err != nil {
		return 0, 0, err
	}

	fibcKeys := []string{
		"Magic", "Version", "HeaderSize", "MaxBitlen",
		"BoundaryLimbWindow", "BoundaryDomain", "StreamChunkLimbs",
		"LucasMagic", "LucasVersion", "LucasBoundaryDomain",
		"MinMerkleChunkBytes", "DefaultMerkleChunkBytes", "MaxMerkleChunkBytes",
		"MerkleLeafDomain", "MerkleNodeDomain",
		"MinSciPrecision", "MaxSciPrecision", "DefaultSciPrecision", "maxExactMidpointShift10",
	}
	var errs []error
	for _, k := range fibcKeys {
		cv, okC := cpuFIBCConsts[k]
		gv, okG := gpuFIBCConsts[k]
		if !okC {
			errs = append(errs, fmt.Errorf("  - CPU/internal/fibc missing const %s", k))
			continue
		}
		if !okG {
			errs = append(errs, fmt.Errorf("  - GPU/internal/fibc missing const %s", k))
			continue
		}
		if cv != gv {
			errs = append(errs, fmt.Errorf("  - fibc const %s mismatch: CPU=%v vs GPU=%v", k, cv, gv))
		}
	}

	cpuCertFiles := []namedGoSource{
		{"CPU/internal/cert/schema.go", snap.CertCPUSchema},
		{"CPU/internal/cert/oracle.go", snap.CertCPUOracle},
		{"CPU/internal/cert/binet.go", snap.CertCPUBinet},
		{"CPU/internal/cert/ed25519.go", snap.CertCPUEd25519},
	}
	gpuOracleFiles := []namedGoSource{
		{"GPU/internal/oracle/oracle.go", snap.OracleGPUOracle},
		{"GPU/internal/oracle/lucas.go", snap.OracleGPULucas},
		{"GPU/internal/oracle/ed25519.go", snap.OracleGPUEd25519},
	}
	cpuCertConsts, cpuCertArrays, err := parsePackageConstsAndArrays(cpuCertFiles)
	if err != nil {
		return 0, 0, err
	}
	gpuOracleConsts, gpuOracleArrays, err := parsePackageConstsAndArrays(gpuOracleFiles)
	if err != nil {
		return 0, 0, err
	}

	type crossConstPair struct {
		cpuFromFIBC bool
		cpuKey      string
		gpuKey      string
	}
	oraclePairs := []crossConstPair{
		{false, "VersionV1", "CertVersionV1"},
		{false, "VersionV11", "CertVersionV11"},
		{false, "VersionV12", "CertVersionV12"},
		{false, "DomainV1", "CertDomainV1"},
		{false, "DomainV11", "CertDomainV11"},
		{false, "DomainV12", "CertDomainV12"},
		{false, "SigDomainV1", "SigDomainV1"},
		{false, "MaxJSONBytes", "MaxCertJSONBytes"},
		{false, "MaxPairJSONBytes", "MaxCertPairJSONBytes"},
		{false, "ProtocolVersion", "ProtocolVersion"},
		{false, "SequenceFib", "SequenceFib"},
		{false, "SequenceLucas", "SequenceLucas"},
		{false, "SequencePair", "SequencePair"},
		{false, "MaxSupportedIndex", "MaxSupportedIndex"},
		{true, "MaxBitlen", "MaxBitlen"},
		{false, "MinChallengePrimes", "MinChallengePrimes"},
		{false, "MaxChallengePrimes", "MaxChallengePrimes"},
		{false, "DefaultChallengePrimes", "DefaultChallengePrimes"},
		{false, "MinChallengePrime", "MinChallengePrime"},
		{false, "MaxChallengePrimeExclusive", "MaxChallengePrimeExclusive"},
		{false, "StepWitnessPrimeM1", "StepWitnessPrimeM1"},
		{false, "StepWitnessPrimeM2", "StepWitnessPrimeM2"},
		{false, "log2PhiHi", "log2PhiHi"},
		{false, "log2PhiLo", "log2PhiLo"},
		{false, "fracHalfLog2FiveHi", "fracHalfLog2FiveHi"},
		{false, "fracHalfLog2FiveLo", "fracHalfLog2FiveLo"},
		{false, "ln2Hex", "ln2Hex"},
		{false, "log2PhiHex", "log2PhiHex"},
		{false, "halfLog2FiveHex", "halfLog2FiveHex"},
	}
	for _, cp := range oraclePairs {
		var (
			cv  protoConstVal
			okC bool
		)
		if cp.cpuFromFIBC {
			cv, okC = cpuFIBCConsts[cp.cpuKey]
		} else {
			cv, okC = cpuCertConsts[cp.cpuKey]
		}
		gv, okG := gpuOracleConsts[cp.gpuKey]
		if !okC {
			pkgLabel := "CPU/internal/cert"
			if cp.cpuFromFIBC {
				pkgLabel = "CPU/internal/fibc"
			}
			errs = append(errs, fmt.Errorf("  - %s missing const %s", pkgLabel, cp.cpuKey))
			continue
		}
		if !okG {
			errs = append(errs, fmt.Errorf("  - GPU/internal/oracle missing const %s", cp.gpuKey))
			continue
		}
		if cv != gv {
			errs = append(errs, fmt.Errorf("  - cert/oracle const %s/%s mismatch: CPU=%v vs GPU=%v", cp.cpuKey, cp.gpuKey, cv, gv))
		}
	}

	for _, arrSpec := range []struct {
		name    string
		wantLen int
	}{
		{"ForbiddenPrimes", 42},
		{"sinclair7Bases", 7},
	} {
		ca, okC := cpuCertArrays[arrSpec.name]
		ga, okG := gpuOracleArrays[arrSpec.name]
		if !okC {
			errs = append(errs, fmt.Errorf("  - CPU/internal/cert missing array %s", arrSpec.name))
			continue
		}
		if !okG {
			errs = append(errs, fmt.Errorf("  - GPU/internal/oracle missing array %s", arrSpec.name))
			continue
		}
		if len(ca) != arrSpec.wantLen {
			errs = append(errs, fmt.Errorf("  - CPU/internal/cert %s len = %d (want %d)", arrSpec.name, len(ca), arrSpec.wantLen))
		}
		if len(ga) != arrSpec.wantLen {
			errs = append(errs, fmt.Errorf("  - GPU/internal/oracle %s len = %d (want %d)", arrSpec.name, len(ga), arrSpec.wantLen))
		}
		if !slices.Equal(ca, ga) {
			for i := range min(len(ca), len(ga)) {
				if ca[i] != ga[i] {
					errs = append(errs, fmt.Errorf("  - cert/oracle array %s[%d] mismatch: CPU=%d vs GPU=%d", arrSpec.name, i, ca[i], ga[i]))
					break
				}
			}
		}
	}

	if len(errs) > 0 {
		return 0, 0, errors.Join(errs...)
	}
	return len(fibcKeys), len(oraclePairs), nil
}

func checkRule7bTitanCertTags(snap *repoSnapshot) (int, error) {
	cpuTags, err := extractStructJSONTags("CPU/internal/cert/schema.go", snap.CertCPUSchema, "TitanCertificate")
	if err != nil {
		return 0, err
	}
	gpuTags, err := extractStructJSONTags("GPU/internal/oracle/oracle.go", snap.OracleGPUOracle, "TitanCertificate")
	if err != nil {
		return 0, err
	}
	colabTags, err := extractStructJSONTags("Colab/internal/report/report.go", snap.ColabReportGo, "NativeTitanCertificate")
	if err != nil {
		return 0, err
	}
	cockpitTags, err := extractStructJSONTags("Cockpit/internal/domain/types.go", snap.CockpitTypesGo, "NativeTitanCertificate")
	if err != nil {
		return 0, err
	}

	var errs []error
	if len(cpuTags) != len(gpuTags) {
		errs = append(errs, fmt.Errorf("  - TitanCertificate field count mismatch: CPU=%d vs GPU=%d", len(cpuTags), len(gpuTags)))
	} else {
		for i := range cpuTags {
			if cpuTags[i].fieldName != gpuTags[i].fieldName || cpuTags[i].jsonTagFull != gpuTags[i].jsonTagFull {
				errs = append(errs, fmt.Errorf("  - TitanCertificate field[%d] mismatch: CPU=(%s,%q) vs GPU=(%s,%q)",
					i, cpuTags[i].fieldName, cpuTags[i].jsonTagFull, gpuTags[i].fieldName, gpuTags[i].jsonTagFull))
			}
		}
	}

	cpuMap := make(map[string]string, len(cpuTags))
	for _, ft := range cpuTags {
		cpuMap[ft.fieldName] = ft.jsonKey
	}

	checkWay := func(label string, tags []structFieldTag) {
		if len(tags) != len(cpuMap) {
			errs = append(errs, fmt.Errorf("  - %s field count = %d (want %d from CPU TitanCertificate)", label, len(tags), len(cpuMap)))
		}
		seenFields := make(map[string]bool, len(tags))
		seenKeys := make(map[string]string, len(tags))
		for _, ft := range tags {
			if seenFields[ft.fieldName] {
				errs = append(errs, fmt.Errorf("  - %s duplicate field %s", label, ft.fieldName))
			}
			seenFields[ft.fieldName] = true
			if prev, dup := seenKeys[ft.jsonKey]; dup {
				errs = append(errs, fmt.Errorf("  - %s duplicate JSON key %q on %s and %s", label, ft.jsonKey, prev, ft.fieldName))
			}
			seenKeys[ft.jsonKey] = ft.fieldName
			wantKey, ok := cpuMap[ft.fieldName]
			if !ok {
				errs = append(errs, fmt.Errorf("  - %s unexpected field %s (json:%q)", label, ft.fieldName, ft.jsonKey))
				continue
			}
			if ft.jsonKey != wantKey {
				errs = append(errs, fmt.Errorf("  - %s.%s json key = %q (want %q)", label, ft.fieldName, ft.jsonKey, wantKey))
			}
		}
		for fname, wantKey := range cpuMap {
			if !seenFields[fname] {
				errs = append(errs, fmt.Errorf("  - %s missing field %s (json:%q)", label, fname, wantKey))
			}
		}
	}

	checkWay("GPU/internal/oracle.TitanCertificate", gpuTags)
	checkWay("Colab/internal/report.NativeTitanCertificate", colabTags)
	checkWay("Cockpit/internal/domain.NativeTitanCertificate", cockpitTags)

	if len(errs) > 0 {
		return 0, errors.Join(errs...)
	}
	return len(cpuTags), nil
}

func checkRule7cErrorCodesAndKnee(snap *repoSnapshot) (int, error) {
	cpuCodes, err := extractErrCodeConsts("CPU/internal/cli/errors.go", snap.CPUCLIErrorsGo)
	if err != nil {
		return 0, err
	}
	gpuCodes, err := extractErrCodeConsts("GPU/internal/cli/run.go", snap.GPUCLIRunGo)
	if err != nil {
		return 0, err
	}
	colabCodes, err := extractErrCodeConsts("Colab/internal/orchestrator/exitnorm.go", snap.ColabExitNormGo)
	if err != nil {
		return 0, err
	}
	cockpitCodes, err := extractErrCodeConsts("Cockpit/internal/domain/errors.go", snap.CockpitErrorsGo)
	if err != nil {
		return 0, err
	}
	tsCodes, err := extractTSErrorCodes("Cockpit/web/src/types/api.ts", snap.CockpitAPITypesTS)
	if err != nil {
		return 0, err
	}

	var errs []error
	if len(gpuCodes) != 13 {
		errs = append(errs, fmt.Errorf("  - GPU/internal/cli/run.go ErrCode* count = %d (want 13)", len(gpuCodes)))
	}
	// Colab must match all 13 canonical engine error codes from GPU.
	if len(colabCodes) != len(gpuCodes) {
		errs = append(errs, fmt.Errorf("  - Colab/internal/orchestrator/exitnorm.go ErrCode* count = %d (want %d)", len(colabCodes), len(gpuCodes)))
	}
	for k, wantVal := range gpuCodes {
		if gv, ok := colabCodes[k]; !ok {
			errs = append(errs, fmt.Errorf("  - Colab/internal/orchestrator/exitnorm.go missing const %s (%q)", k, wantVal))
		} else if gv != wantVal {
			errs = append(errs, fmt.Errorf("  - Colab/internal/orchestrator/exitnorm.go.%s = %q (want %q)", k, gv, wantVal))
		}
	}
	for k, gv := range colabCodes {
		if _, ok := gpuCodes[k]; !ok {
			errs = append(errs, fmt.Errorf("  - Colab/internal/orchestrator/exitnorm.go unexpected ErrCode const %s=%q", k, gv))
		}
	}

	// CPU defines the exact 8-code local CPU subset of the 13 canonical engine codes.
	wantCPUCodes := []string{
		"ErrCodeOK",
		"ErrCodeUsage",
		"ErrCodeVerifyFailed",
		"ErrCodePreflightRAM",
		"ErrCodePreflightDisk",
		"ErrCodeRuntimeIO",
		"ErrCodeTimeout",
		"ErrCodeCanceled",
	}
	if len(cpuCodes) != len(wantCPUCodes) {
		errs = append(errs, fmt.Errorf("  - CPU/internal/cli/errors.go ErrCode* count = %d (want %d)", len(cpuCodes), len(wantCPUCodes)))
	}
	wantCPUSet := make(map[string]bool, len(wantCPUCodes))
	for _, k := range wantCPUCodes {
		wantCPUSet[k] = true
		wantVal, okG := gpuCodes[k]
		if !okG {
			errs = append(errs, fmt.Errorf("  - GPU/internal/cli/run.go missing CPU core const %s", k))
			continue
		}
		if cv, okC := cpuCodes[k]; !okC {
			errs = append(errs, fmt.Errorf("  - CPU/internal/cli/errors.go missing const %s (%q)", k, wantVal))
		} else if cv != wantVal {
			errs = append(errs, fmt.Errorf("  - CPU/internal/cli/errors.go.%s = %q (want %q)", k, cv, wantVal))
		}
	}
	for k, cv := range cpuCodes {
		if !wantCPUSet[k] {
			errs = append(errs, fmt.Errorf("  - CPU/internal/cli/errors.go unexpected ErrCode const %s=%q", k, cv))
		}
	}

	// Cockpit Go must expose all 13 engine codes + 3 Cockpit-only codes (16 total).
	for k, wantVal := range gpuCodes {
		if gv, ok := cockpitCodes[k]; !ok {
			errs = append(errs, fmt.Errorf("  - Cockpit/internal/domain/errors.go missing const %s (%q)", k, wantVal))
		} else if gv != wantVal {
			errs = append(errs, fmt.Errorf("  - Cockpit/internal/domain/errors.go.%s = %q (want %q)", k, gv, wantVal))
		}
	}
	cockpitOnly := map[string]string{
		"ErrCodeForbidden": "ERR_FORBIDDEN",
		"ErrCodeNotFound":  "ERR_NOT_FOUND",
		"ErrCodeQueueFull": "ERR_QUEUE_FULL",
	}
	for k, wantVal := range cockpitOnly {
		if gv, ok := cockpitCodes[k]; !ok {
			errs = append(errs, fmt.Errorf("  - Cockpit/internal/domain/errors.go missing const %s (%q)", k, wantVal))
		} else if gv != wantVal {
			errs = append(errs, fmt.Errorf("  - Cockpit/internal/domain/errors.go.%s = %q (want %q)", k, gv, wantVal))
		}
	}
	if len(cockpitCodes) != len(gpuCodes)+len(cockpitOnly) {
		errs = append(errs, fmt.Errorf("  - Cockpit/internal/domain/errors.go ErrCode* count = %d (want %d)", len(cockpitCodes), len(gpuCodes)+len(cockpitOnly)))
	}

	cockpitValSet := make(map[string]bool, len(cockpitCodes))
	for _, v := range cockpitCodes {
		cockpitValSet[v] = true
	}
	for v := range cockpitValSet {
		if !tsCodes[v] {
			errs = append(errs, fmt.Errorf("  - Cockpit/web/src/types/api.ts ErrorCode missing %q", v))
		}
	}
	for v := range tsCodes {
		if !cockpitValSet[v] {
			errs = append(errs, fmt.Errorf("  - Cockpit/web/src/types/api.ts ErrorCode has unexpected %q", v))
		}
	}

	// 3-way CPU memory knee = 1536 << 20.
	const wantKnee uint64 = 1536 << 20
	for _, ks := range []struct {
		file string
		src  []byte
		sym  string
	}{
		{"CPU/internal/fib/types.go", snap.CPUFibTypesGo, "NTTBudgetKneeBytes"},
		{"Colab/internal/remoteprobe/probe.go", snap.ColabRemoteProbeGo, "cpuNTTBudgetKneeBytes"},
		{"Cockpit/internal/domain/index.go", snap.FIBCCockpitGo, "cpuNTTBudgetKneeBytes"},
	} {
		consts, _, kErr := parsePackageConstsAndArrays([]namedGoSource{{ks.file, ks.src}})
		if kErr != nil {
			errs = append(errs, kErr)
			continue
		}
		v, ok := consts[ks.sym]
		if !ok || v.isStr {
			errs = append(errs, fmt.Errorf("  - %s missing integer const %s", ks.file, ks.sym))
			continue
		}
		if v.u64 != wantKnee {
			errs = append(errs, fmt.Errorf("  - %s:%s = %d (want %d = 1536 << 20)", ks.file, ks.sym, v.u64, wantKnee))
		}
	}

	if len(errs) > 0 {
		return 0, errors.Join(errs...)
	}
	return len(cockpitCodes), nil
}

type astRewriteSpec struct {
	identMap     map[string]string
	strPrefixOld string
	strPrefixNew string
}

func checkRule7dNormalizedASTSHA(snap *repoSnapshot) (int, error) {
	type funcPair struct {
		cpuName    string
		gpuName    string
		cpuFile    string
		cpuSrc     []byte
		gpuFile    string
		gpuSrc     []byte
		gpuRewrite *astRewriteSpec
	}
	pairs := []funcPair{
		{
			cpuName: "ExactBitlen", gpuName: "ExactBitlen",
			cpuFile: "CPU/internal/cert/oracle.go", cpuSrc: snap.CertCPUOracle,
			gpuFile: "GPU/internal/oracle/oracle.go", gpuSrc: snap.OracleGPUOracle,
		},
		{
			cpuName: "ExactBitlenLucas", gpuName: "ExactBitlenLucas",
			cpuFile: "CPU/internal/cert/oracle.go", cpuSrc: snap.CertCPUOracle,
			gpuFile: "GPU/internal/oracle/lucas.go", gpuSrc: snap.OracleGPULucas,
		},
		{
			cpuName: "IsPrime64", gpuName: "IsPrime64",
			cpuFile: "CPU/internal/cert/oracle.go", cpuSrc: snap.CertCPUOracle,
			gpuFile: "GPU/internal/oracle/oracle.go", gpuSrc: snap.OracleGPUOracle,
		},
		{
			cpuName: "ComputeSHA256", gpuName: "ComputeCertSHA256",
			cpuFile: "CPU/internal/cert/schema.go", cpuSrc: snap.CertCPUSchema,
			gpuFile: "GPU/internal/oracle/oracle.go", gpuSrc: snap.OracleGPUOracle,
			gpuRewrite: &astRewriteSpec{
				identMap: map[string]string{
					"ComputeCertSHA256":         "ComputeSHA256",
					"validateCertVersionFields": "validateVersionFields",
					"CertDomainV1":              "DomainV1",
					"CertDomainV11":             "DomainV11",
					"CertDomainV12":             "DomainV12",
					"CertVersionV11":            "VersionV11",
					"CertVersionV12":            "VersionV12",
					"writeV12CertTranscript":    "writeV12Transcript",
				},
				strPrefixOld: "oracle: ",
				strPrefixNew: "cert: ",
			},
		},
		{
			cpuName: "writeV12Transcript", gpuName: "writeV12CertTranscript",
			cpuFile: "CPU/internal/cert/schema.go", cpuSrc: snap.CertCPUSchema,
			gpuFile: "GPU/internal/oracle/oracle.go", gpuSrc: snap.OracleGPUOracle,
			gpuRewrite: &astRewriteSpec{
				identMap: map[string]string{
					"writeV12CertTranscript": "writeV12Transcript",
				},
			},
		},
		{
			cpuName: "VerifyMerkleProof", gpuName: "VerifyMerkleInclusion",
			cpuFile: "CPU/internal/fibc/merkle.go", cpuSrc: snap.FIBCCPUMerkle,
			gpuFile: "GPU/internal/fibc/merkle.go", gpuSrc: snap.FIBCGPUMerkle,
			gpuRewrite: &astRewriteSpec{
				identMap: map[string]string{
					"VerifyMerkleInclusion":          "VerifyMerkleProof",
					"verifyMerkleInclusionUnchecked": "verifyMerkleProofUnchecked",
				},
			},
		},
		{
			cpuName: "verifyMerkleProofUnchecked", gpuName: "verifyMerkleInclusionUnchecked",
			cpuFile: "CPU/internal/fibc/merkle.go", cpuSrc: snap.FIBCCPUMerkle,
			gpuFile: "GPU/internal/fibc/merkle.go", gpuSrc: snap.FIBCGPUMerkle,
			gpuRewrite: &astRewriteSpec{
				identMap: map[string]string{
					"verifyMerkleInclusionUnchecked": "verifyMerkleProofUnchecked",
				},
			},
		},
		{
			cpuName: "verifyMerklePath", gpuName: "verifyMerklePath",
			cpuFile: "CPU/internal/fibc/merkle.go", cpuSrc: snap.FIBCCPUMerkle,
			gpuFile: "GPU/internal/fibc/merkle.go", gpuSrc: snap.FIBCGPUMerkle,
		},
		{
			cpuName: "buildEd25519SigningMessage", gpuName: "buildEd25519SigningMessage",
			cpuFile: "CPU/internal/cert/ed25519.go", cpuSrc: snap.CertCPUEd25519,
			gpuFile: "GPU/internal/oracle/ed25519.go", gpuSrc: snap.OracleGPUEd25519,
		},
	}

	fileFuncsCache := make(map[string]map[string]string)
	getFileFuncs := func(filename string, src []byte) (map[string]string, error) {
		if m, ok := fileFuncsCache[filename]; ok {
			return m, nil
		}
		m, err := extractNormalizedFuncSHAs(filename, src, nil)
		if err != nil {
			return nil, err
		}
		fileFuncsCache[filename] = m
		return m, nil
	}

	var errs []error
	checked := 0
	for _, p := range pairs {
		cm, cErr := getFileFuncs(p.cpuFile, p.cpuSrc)
		if cErr != nil {
			errs = append(errs, cErr)
			continue
		}
		var (
			gm   map[string]string
			gErr error
		)
		if p.gpuRewrite == nil {
			gm, gErr = getFileFuncs(p.gpuFile, p.gpuSrc)
		} else {
			gm, gErr = extractNormalizedFuncSHAs(p.gpuFile, p.gpuSrc, p.gpuRewrite)
		}
		if gErr != nil {
			errs = append(errs, gErr)
			continue
		}
		cHash, okC := cm[p.cpuName]
		lookupG := p.gpuName
		if p.gpuRewrite != nil {
			if renamed, ok := p.gpuRewrite.identMap[p.gpuName]; ok {
				lookupG = renamed
			}
		}
		gHash, okG := gm[lookupG]
		if !okC {
			errs = append(errs, fmt.Errorf("  - %s missing func %s", p.cpuFile, p.cpuName))
			continue
		}
		if !okG {
			errs = append(errs, fmt.Errorf("  - %s missing func %s", p.gpuFile, p.gpuName))
			continue
		}
		checked++
		if cHash != gHash {
			errs = append(errs, fmt.Errorf("  - AST SHA-256 mismatch for %s/%s: CPU=%s vs GPU=%s", p.cpuName, p.gpuName, cHash[:16], gHash[:16]))
		}
	}

	cpuSci, cErr := getFileFuncs("CPU/internal/fibc/sci61.go", snap.FIBCCPUSci61)
	if cErr != nil {
		errs = append(errs, cErr)
	}
	gpuSci, gErr := getFileFuncs("GPU/internal/fibc/sci61.go", snap.FIBCGPUSci61)
	if gErr != nil {
		errs = append(errs, gErr)
	}
	if cErr == nil && gErr == nil {
		const wantCommonSciFuncs = 25
		if len(cpuSci) != wantCommonSciFuncs {
			errs = append(errs, fmt.Errorf("  - CPU/internal/fibc/sci61.go func count = %d (want %d)", len(cpuSci), wantCommonSciFuncs))
		}
		for _, fnName := range sortedKeysStrMap(cpuSci) {
			gHash, okG := gpuSci[fnName]
			if !okG {
				errs = append(errs, fmt.Errorf("  - GPU/internal/fibc/sci61.go missing bf768 func %s", fnName))
				continue
			}
			checked++
			if cpuSci[fnName] != gHash {
				errs = append(errs, fmt.Errorf("  - sci61.go AST SHA-256 mismatch for %s: CPU=%s vs GPU=%s", fnName, cpuSci[fnName][:16], gHash[:16]))
			}
		}
		for _, fnName := range sortedKeysStrMap(gpuSci) {
			if fnName == "FormatScientificFromLimbs" || fnName == "buildPow10U128" {
				continue
			}
			if _, okC := cpuSci[fnName]; !okC {
				errs = append(errs, fmt.Errorf("  - GPU/internal/fibc/sci61.go has unexpected extra func %s", fnName))
			}
		}
	}

	if len(errs) > 0 {
		return 0, errors.Join(errs...)
	}
	return checked, nil
}

type namedGoSource struct {
	name string
	src  []byte
}

func parsePackageConstsAndArrays(files []namedGoSource) (map[string]protoConstVal, map[string][]uint64, error) {
	consts := make(map[string]protoConstVal)
	type pendingArray struct {
		file string
		name string
		elts []ast.Expr
	}
	var pendingArrays []pendingArray
	type pendingConst struct {
		file string
		name string
		expr ast.Expr
	}
	var pendingConsts []pendingConst

	for _, nf := range files {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, nf.name, nf.src, 0)
		if err != nil {
			return nil, nil, fmt.Errorf("  - parse %s: %w", nf.name, err)
		}
		for _, decl := range file.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			switch gd.Tok {
			case token.CONST:
				for _, spec := range gd.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					for i, ident := range vs.Names {
						if i < len(vs.Values) {
							pendingConsts = append(pendingConsts, pendingConst{nf.name, ident.Name, vs.Values[i]})
						}
					}
				}
			case token.VAR:
				for _, spec := range gd.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					for i, ident := range vs.Names {
						if i >= len(vs.Values) {
							continue
						}
						if cl, ok := vs.Values[i].(*ast.CompositeLit); ok {
							if _, isArr := cl.Type.(*ast.ArrayType); isArr {
								pendingArrays = append(pendingArrays, pendingArray{nf.name, ident.Name, cl.Elts})
							}
						}
					}
				}
			}
		}
	}

	// Fixed-point evaluate constants so cross-file/cross-const references resolve.
	for pass := 0; pass <= len(pendingConsts); pass++ {
		progressed := false
		var remaining []pendingConst
		for _, pc := range pendingConsts {
			val, err := evalProtoConstExpr(pc.expr, consts)
			if err == nil {
				consts[pc.name] = val
				progressed = true
			} else {
				remaining = append(remaining, pc)
			}
		}
		pendingConsts = remaining
		if len(pendingConsts) == 0 || !progressed {
			break
		}
	}

	arrays := make(map[string][]uint64, len(pendingArrays))
	for _, pa := range pendingArrays {
		vals := make([]uint64, 0, len(pa.elts))
		okAll := true
		for _, elt := range pa.elts {
			v, err := evalProtoConstExpr(elt, consts)
			if err != nil || v.isStr {
				okAll = false
				break
			}
			vals = append(vals, v.u64)
		}
		if okAll {
			arrays[pa.name] = vals
		}
	}
	return consts, arrays, nil
}

func evalProtoConstExpr(expr ast.Expr, env map[string]protoConstVal) (protoConstVal, error) {
	switch e := expr.(type) {
	case *ast.BasicLit:
		switch e.Kind {
		case token.INT:
			v, err := strconv.ParseUint(e.Value, 0, 64)
			if err != nil {
				return protoConstVal{}, err
			}
			return protoConstVal{u64: v}, nil
		case token.STRING:
			s, err := strconv.Unquote(e.Value)
			if err != nil {
				return protoConstVal{}, err
			}
			return protoConstVal{isStr: true, str: s}, nil
		default:
			return protoConstVal{}, fmt.Errorf("unsupported literal kind %v", e.Kind)
		}
	case *ast.Ident:
		v, ok := env[e.Name]
		if !ok {
			return protoConstVal{}, fmt.Errorf("unresolved ident %s", e.Name)
		}
		return v, nil
	case *ast.ParenExpr:
		return evalProtoConstExpr(e.X, env)
	case *ast.CallExpr:
		if id, ok := e.Fun.(*ast.Ident); ok && len(e.Args) == 1 {
			switch id.Name {
			case "uint64", "uint32", "int", "int64":
				return evalProtoConstExpr(e.Args[0], env)
			}
		}
		return protoConstVal{}, errors.New("unsupported call expr")
	case *ast.BinaryExpr:
		lhs, err := evalProtoConstExpr(e.X, env)
		if err != nil || lhs.isStr {
			return protoConstVal{}, errors.New("invalid binary lhs")
		}
		rhs, err := evalProtoConstExpr(e.Y, env)
		if err != nil || rhs.isStr {
			return protoConstVal{}, errors.New("invalid binary rhs")
		}
		switch e.Op {
		case token.ADD:
			return protoConstVal{u64: lhs.u64 + rhs.u64}, nil
		case token.SUB:
			return protoConstVal{u64: lhs.u64 - rhs.u64}, nil
		case token.MUL:
			return protoConstVal{u64: lhs.u64 * rhs.u64}, nil
		case token.SHL:
			return protoConstVal{u64: lhs.u64 << rhs.u64}, nil
		case token.SHR:
			return protoConstVal{u64: lhs.u64 >> rhs.u64}, nil
		default:
			return protoConstVal{}, fmt.Errorf("unsupported binary op %v", e.Op)
		}
	default:
		return protoConstVal{}, fmt.Errorf("unsupported expr %T", expr)
	}
}

func extractStructJSONTags(filename string, src []byte, structName string) ([]structFieldTag, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, 0)
	if err != nil {
		return nil, fmt.Errorf("  - parse %s: %w", filename, err)
	}
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || ts.Name.Name != structName {
				continue
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				return nil, fmt.Errorf("  - %s:%s is not a struct", filename, structName)
			}
			var out []structFieldTag
			for _, f := range st.Fields.List {
				if len(f.Names) == 0 || f.Tag == nil {
					return nil, fmt.Errorf("  - %s:%s has unnamed or untagged field", filename, structName)
				}
				tagLit, uErr := strconv.Unquote(f.Tag.Value)
				if uErr != nil {
					return nil, fmt.Errorf("  - %s:%s bad tag %q: %w", filename, structName, f.Tag.Value, uErr)
				}
				jsonTag := reflect.StructTag(tagLit).Get("json")
				jsonKey, _, _ := strings.Cut(jsonTag, ",")
				if jsonKey == "" || jsonKey == "-" {
					return nil, fmt.Errorf("  - %s:%s.%s missing json tag", filename, structName, f.Names[0].Name)
				}
				for _, n := range f.Names {
					out = append(out, structFieldTag{
						fieldName:   n.Name,
						jsonTagFull: jsonTag,
						jsonKey:     jsonKey,
					})
				}
			}
			return out, nil
		}
	}
	return nil, fmt.Errorf("  - %s missing struct %s", filename, structName)
}

func extractErrCodeConsts(filename string, src []byte) (map[string]string, error) {
	consts, _, err := parsePackageConstsAndArrays([]namedGoSource{{filename, src}})
	if err != nil {
		return nil, err
	}
	out := make(map[string]string)
	for k, v := range consts {
		if strings.HasPrefix(k, "ErrCode") && v.isStr {
			out[k] = v.str
		}
	}
	return out, nil
}

func extractTSErrorCodes(filename string, src []byte) (map[string]bool, error) {
	m := tsErrorCodeUnionRe.FindSubmatch(src)
	if m == nil {
		return nil, fmt.Errorf("  - %s missing exported ErrorCode union type", filename)
	}
	out := make(map[string]bool)
	for _, sm := range tsStringLitRe.FindAllSubmatch(m[1], -1) {
		val := string(sm[1])
		if val == "" {
			val = string(sm[2])
		}
		if val != "" {
			out[val] = true
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("  - %s ErrorCode union has no string literals", filename)
	}
	return out, nil
}

func extractNormalizedFuncSHAs(filename string, src []byte, rewrite *astRewriteSpec) (map[string]string, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, 0)
	if err != nil {
		return nil, fmt.Errorf("  - parse %s: %w", filename, err)
	}
	out := make(map[string]string)
	emptyFset := token.NewFileSet()
	cfg := printer.Config{Mode: printer.UseSpaces | printer.TabIndent, Tabwidth: 8}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil {
			continue
		}
		if rewrite != nil {
			ast.Inspect(fn, func(n ast.Node) bool {
				switch node := n.(type) {
				case *ast.Ident:
					if repl, hit := rewrite.identMap[node.Name]; hit {
						node.Name = repl
					}
				case *ast.BasicLit:
					if node.Kind == token.STRING && rewrite.strPrefixOld != "" {
						if unq, uErr := strconv.Unquote(node.Value); uErr == nil && strings.HasPrefix(unq, rewrite.strPrefixOld) {
							node.Value = strconv.Quote(rewrite.strPrefixNew + strings.TrimPrefix(unq, rewrite.strPrefixOld))
						}
					}
				}
				return true
			})
		}
		var buf bytes.Buffer
		if pErr := cfg.Fprint(&buf, emptyFset, fn); pErr != nil {
			return nil, fmt.Errorf("  - print %s:%s: %w", filename, fn.Name.Name, pErr)
		}
		sum := sha256.Sum256(buf.Bytes())
		out[fn.Name.Name] = hex.EncodeToString(sum[:])
	}
	return out, nil
}

func sortedKeysStrMap(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortedKeys(m map[string][]byte) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// -----------------------------------------------------------------------------
// Normative PROTO-04 --self-test (7/7 negative witnesses in memory, 0 disk I/O)
// -----------------------------------------------------------------------------

func runSelfTest() error {
	// 0. Clean in-memory baseline must pass all 7 rules with 0 errors.
	clean := makeCleanSyntheticSnapshot()
	if err := runAllRules(clean, false); err != nil {
		return fmt.Errorf("clean synthetic baseline unexpectedly failed:\n%v", err)
	}

	// 1. Negative case (a): FIBC_HEADER_BYTES = 64n.
	s1 := makeCleanSyntheticSnapshot()
	s1.FIBCCockpitTS = []byte("const FIBC_HEADER_BYTES = 64n;\n")
	if _, err := checkRule1FIBCHeader(s1); err == nil {
		return errors.New("self-test 1/7 FAILED: expected FIBC_HEADER_BYTES = 64n to be rejected")
	}
	fmt.Println("[self-test 1/7] FIBC_HEADER_BYTES = 64n rejected: PASS")

	// 2. Negative case (b): L4: 4.82 in validators.ts (and stale rate in Colab/README.md).
	s2a := makeCleanSyntheticSnapshot()
	s2a.CockpitValidatorsTS = bytes.ReplaceAll(s2a.CockpitValidatorsTS, []byte("suggestedBurnRate: 3.09"), []byte("suggestedBurnRate: 4.82"))
	if _, err := checkRule2ColabRates(s2a); err == nil {
		return errors.New("self-test 2/7 FAILED: expected validators.ts L4: 4.82 to be rejected")
	}
	s2b := makeCleanSyntheticSnapshot()
	s2b.ColabReadmeMD = []byte("# Colab\nRates L4 = 4.82, A100 = 11.77, ProvisionOverhead = 1m\n")
	if _, err := checkRule2ColabRates(s2b); err == nil {
		return errors.New("self-test 2/7 FAILED: expected stale Colab/README.md rates to be rejected")
	}
	fmt.Println("[self-test 2/7] L4: 4.82 rate drift rejected: PASS")

	// 3. Negative case (c): stale 23/48 and 24/50 in README.md and CPU/docs/ARCH.md, plus stale GPU 10/11/4.
	s3a := makeCleanSyntheticSnapshot()
	s3a.ReadmeMD = bytes.ReplaceAll(s3a.ReadmeMD, []byte("9 paquets / 7 arêtes"), []byte("23 paquets / 48 arêtes"))
	if _, err := checkRule3DAGCounters(s3a); err == nil {
		return errors.New("self-test 3/7 FAILED: expected README.md 23 paquets / 48 arêtes to be rejected")
	}
	s3a2 := makeCleanSyntheticSnapshot()
	s3a2.ReadmeMD = bytes.ReplaceAll(s3a2.ReadmeMD, []byte("9 paquets / 7 arêtes"), []byte("24 paquets / 50 arêtes"))
	if _, err := checkRule3DAGCounters(s3a2); err == nil {
		return errors.New("self-test 3/7 FAILED: expected README.md 24 paquets / 50 arêtes to be rejected")
	}
	s3b := makeCleanSyntheticSnapshot()
	s3b.CPUDocs["CPU/docs/ARCH.md"] = []byte("# ARCH\nThe module has **48 direct\n> internal imports** across **23 packages**.\n")
	if _, err := checkRule3DAGCounters(s3b); err == nil {
		return errors.New("self-test 3/7 FAILED: expected CPU/docs/ARCH.md 23 packages / 48 direct internal imports to be rejected")
	}
	s3c := makeCleanSyntheticSnapshot()
	s3c.ReadmeMD = bytes.ReplaceAll(s3c.ReadmeMD, []byte("11 paquets / 13 arêtes / 4 feuilles"), []byte("10 paquets / 11 arêtes / 4 feuilles"))
	if _, err := checkRule3DAGCounters(s3c); err == nil {
		return errors.New("self-test 3/7 FAILED: expected README.md stale GPU 10 paquets / 11 arêtes / 4 feuilles to be rejected")
	}
	s3d := makeCleanSyntheticSnapshot()
	s3d.GPUDocs["GPU/docs/ARCH.md"] = []byte("# ARCH\nDAG 10 paquets / 11 arêtes / 4 feuilles.\n")
	if _, err := checkRule3DAGCounters(s3d); err == nil {
		return errors.New("self-test 3/7 FAILED: expected GPU/docs/ARCH.md stale GPU 10/11/4 to be rejected")
	}
	s3e := makeCleanSyntheticSnapshot()
	s3e.ColabDocs["Colab/docs/ARCH.md"] = []byte("# ARCH\nDAG 8 paquets / 9 arêtes / 4 feuilles.\n")
	if _, err := checkRule3DAGCounters(s3e); err == nil {
		return errors.New("self-test 3/7 FAILED: expected Colab/docs/ARCH.md stale Colab 8/9/4 to be rejected")
	}
	fmt.Println("[self-test 3/7] 23/48 & 24/50 CPU, 10/11/4 GPU and 8/9/4 Colab DAG drift rejected: PASS")

	// 4. Negative case (d): 1 152 mots/limbs Fermat in doc AND 1,152 words in .go comment.
	s4a := makeCleanSyntheticSnapshot()
	s4a.CPUDocs["CPU/docs/algorithms/FFT.md"] = []byte("# FFT\nSeuil récursif Fermat : 704 limbs (autrefois 1 152 mots).\n")
	if _, err := checkRule4FermatThreshold(s4a); err == nil {
		return errors.New("self-test 4/7 FAILED: expected 1 152 mots in CPU/docs to be rejected")
	}
	s4b := makeCleanSyntheticSnapshot()
	s4b.CPUInternalGo["CPU/internal/arith/fermat.go"] = []byte("package arith\n// recursive negacyclic FFT above 1,152 words\nconst x = 1\n")
	if _, err := checkRule4FermatThreshold(s4b); err == nil {
		return errors.New("self-test 4/7 FAILED: expected 1,152 words in Go comment to be rejected")
	}
	fmt.Println("[self-test 4/7] 1 152 mots Fermat (doc & Go comment) rejected: PASS")

	// 5. Negative case (e): broken relative link AND nonexistent GFM TOC anchor.
	s5a := makeCleanSyntheticSnapshot()
	s5a.LinkDocs["README.md"] = append(slices.Clone(s5a.LinkDocs["README.md"]), []byte("\nSee [dead](missing/file.md).\n")...)
	if _, err := checkRule5MarkdownLinksAndAnchors(s5a); err == nil {
		return errors.New("self-test 5/7 FAILED: expected broken relative link to be rejected")
	}
	s5b := makeCleanSyntheticSnapshot()
	s5b.LinkDocs["README.md"] = append(slices.Clone(s5b.LinkDocs["README.md"]), []byte("\nSee [bad](#ancre-inexistante).\n")...)
	if _, err := checkRule5MarkdownLinksAndAnchors(s5b); err == nil {
		return errors.New("self-test 5/7 FAILED: expected nonexistent GFM TOC anchor to be rejected")
	}
	fmt.Println("[self-test 5/7] broken relative link & nonexistent GFM anchor rejected: PASS")

	// 6. Negative case (f): root .ps1 non-ASCII AND && operator (plus missing InvariantCulture / CRLF / BOM).
	psValidHeader := "$ErrorActionPreference = 'Stop'\nSet-StrictMode -Version Latest\n$n = [int]::Parse('1', [System.Globalization.CultureInfo]::InvariantCulture)\n"
	s6a := makeCleanSyntheticSnapshot()
	s6a.RootPS1["scripts/bad_nonascii.ps1"] = []byte(psValidHeader + "# accent: \xc3\xa9\n")
	if _, err := checkRule6PowerShell51(s6a); err == nil {
		return errors.New("self-test 6/7 FAILED: expected non-ASCII byte in root .ps1 to be rejected")
	}
	s6b := makeCleanSyntheticSnapshot()
	s6b.RootPS1["scripts/bad_andand.ps1"] = []byte(psValidHeader + "Write-Host a " + string([]byte{'&', '&'}) + " Write-Host b\n")
	if _, err := checkRule6PowerShell51(s6b); err == nil {
		return errors.New("self-test 6/7 FAILED: expected && operator in root .ps1 to be rejected")
	}
	s6c := makeCleanSyntheticSnapshot()
	s6c.RootPS1["scripts/bad_culture.ps1"] = []byte("$ErrorActionPreference = 'Stop'\nSet-StrictMode -Version Latest\nWrite-Host ok\n")
	if _, err := checkRule6PowerShell51(s6c); err == nil {
		return errors.New("self-test 6/7 FAILED: expected missing InvariantCulture in root .ps1 to be rejected")
	}
	fmt.Println("[self-test 6/7] root .ps1 non-ASCII, && operator & missing InvariantCulture rejected: PASS")

	// 7. Negative case (g): 4 protocol parity witnesses (ForbiddenPrimes, TitanCertificate tag, ERR_* const, ComputeSHA256/ComputeCertSHA256 AST).
	s7a := makeCleanSyntheticSnapshot()
	s7a.OracleGPUOracle = bytes.Replace(s7a.OracleGPUOracle, []byte("1000000007,"), []byte("1000000009,"), 1)
	if _, err := checkRule7ProtocolParity(s7a); err == nil {
		return errors.New("self-test 7/7 FAILED: expected altered ForbiddenPrimes element on GPU to be rejected")
	}
	s7b := makeCleanSyntheticSnapshot()
	s7b.CockpitTypesGo = bytes.Replace(s7b.CockpitTypesGo, []byte(`json:"cert_sha256"`), []byte(`json:"cert_hash"`), 1)
	if _, err := checkRule7ProtocolParity(s7b); err == nil {
		return errors.New("self-test 7/7 FAILED: expected diverged TitanCertificate JSON tag to be rejected")
	}
	s7c := makeCleanSyntheticSnapshot()
	s7c.ColabExitNormGo = bytes.Replace(s7c.ColabExitNormGo, []byte(`ErrCodeUsage            = "ERR_USAGE"`), []byte(`ErrCodeUsage            = "ERR_BAD_USAGE"`), 1)
	if _, err := checkRule7ProtocolParity(s7c); err == nil {
		return errors.New("self-test 7/7 FAILED: expected diverged ERR_* constant to be rejected")
	}
	s7c2 := makeCleanSyntheticSnapshot()
	s7c2.CPUCLIErrorsGo = bytes.Replace(s7c2.CPUCLIErrorsGo, []byte(`ErrCodeUsage         = "ERR_USAGE"`), []byte(`ErrCodeUsage         = "ERR_BAD_USAGE"`), 1)
	if _, err := checkRule7ProtocolParity(s7c2); err == nil {
		return errors.New("self-test 7/7 FAILED: expected diverged CPU ERR_* constant to be rejected")
	}
	s7d := makeCleanSyntheticSnapshot()
	s7d.OracleGPUOracle = bytes.Replace(s7d.OracleGPUOracle, []byte("writeTranscriptU64(h, &scratch, c.N)"), []byte("writeTranscriptU64(h, &scratch, c.N+1)"), 1)
	if _, err := checkRule7ProtocolParity(s7d); err == nil {
		return errors.New("self-test 7/7 FAILED: expected ComputeCertSHA256 GPU AST mutation to be rejected")
	}
	fmt.Println("[self-test 7/7] ForbiddenPrimes, TitanCert tag, ERR_* const & ComputeSHA256/ComputeCertSHA256 AST drift rejected: PASS")

	return nil
}

func makeCleanSyntheticSnapshot() *repoSnapshot {
	readme := []byte(`# Fib
## Vue d'ensemble — Docs
- Voir [Docs](#vue-densemble--docs) et [SAD](Docs/SAD.md).
- CPU: 9 paquets / 7 arêtes; GPU: 11 paquets / 13 arêtes / 4 feuilles; Colab: 9 paquets / 10 arêtes / 5 feuilles; Cockpit: 10 paquets / 22 arêtes / 2 feuilles.
`)
	sad := []byte(`# SAD
## 1. Contrats
- Voir [README](../README.md#vue-densemble--docs).
- DAGs: 9/7, 11/13/4, 9/10/5, 10/22/2.
`)
	files := map[string][]byte{
		"README.md": readme,
		sadRelPath:  sad,
	}

	cpuFIBCFormat := []byte(`package fibc
const (
	Magic = "FIBC"
	Version uint32 = 1
	HeaderSize = 24
	MaxBitlen uint64 = 1 << 61
)
`)
	cpuFIBCBoundary := []byte(`package fibc
const (
	BoundaryLimbWindow = 8
	BoundaryDomain = "FIBTITAN-BOUNDARY-V1"
	StreamChunkLimbs = 16384
)
`)
	fibcLucc := []byte(`package fibc
const (
	LucasMagic = "LUCC"
	LucasVersion uint32 = 1
	LucasBoundaryDomain = "FIBTITAN-LUCAS-BOUNDARY-V1"
)
`)
	cpuFIBCMerkle := []byte(`package fibc
const (
	MinMerkleChunkBytes uint64 = 1 << 20
	DefaultMerkleChunkBytes uint64 = 16 << 20
	MaxMerkleChunkBytes uint64 = 64 << 20
	MerkleLeafDomain = "FIBTITAN-MERKLE-LEAF-V1"
	MerkleNodeDomain = "FIBTITAN-MERKLE-NODE-V1"
)
func VerifyMerkleProof(b []byte) error { return verifyMerkleProofUnchecked(b) }
func verifyMerkleProofUnchecked(b []byte) error { return nil }
func verifyMerklePath(m uint64) error { return nil }
`)
	gpuFIBCMerkle := []byte(`package fibc
const (
	MinMerkleChunkBytes uint64 = 1 << 20
	DefaultMerkleChunkBytes uint64 = 16 << 20
	MaxMerkleChunkBytes uint64 = 64 << 20
	MerkleLeafDomain = "FIBTITAN-MERKLE-LEAF-V1"
	MerkleNodeDomain = "FIBTITAN-MERKLE-NODE-V1"
)
func VerifyMerkleInclusion(b []byte) error { return verifyMerkleInclusionUnchecked(b) }
func verifyMerkleInclusionUnchecked(b []byte) error { return nil }
func verifyMerklePath(m uint64) error { return nil }
`)
	gpuFIBCFormat := []byte(`package fibc
const (
	Magic = "FIBC"
	Version uint32 = 1
	HeaderSize = 24
	MaxBitlen uint64 = 1 << 61
	BoundaryLimbWindow = 8
	BoundaryDomain = "FIBTITAN-BOUNDARY-V1"
	StreamChunkLimbs = 16384
)
`)
	cpuSci61 := []byte(`package fibc
const (
	MinSciPrecision = 1
	MaxSciPrecision = 34
	DefaultSciPrecision = 7
	maxExactMidpointShift10 uint64 = 512
)
func FormatScientific61() {}
func normalizeSci61Inputs() {}
func formatDecadeStraddle() {}
func resolveRoundedMantissa() {}
func resolveExactMidpointInterval() {}
func cmpBF768ToHalfInt() {}
func compareExactMidpoint() {}
func buildScaledCandidate2X() {}
func buildMidpointRHS() {}
func cmpLimbSlices() {}
func buildInputInterval() {}
func boundedBitlenInt64() {}
func setBitRange() {}
func addBitBF768() {}
func applyInvPow10() {}
func bf768FromU128() {}
func cmpBF768() {}
func mulBF768Lo() {}
func mulBF768Hi() {}
func mulBF768() {}
func roundBF768ToU128() {}
func addU128One() {}
func subU128() {}
func anyNonZero() {}
func formatSciString() {}
`)
	gpuSci61 := append(slices.Clone(cpuSci61), []byte("func buildPow10U128() {}\nfunc FormatScientificFromLimbs() {}\n")...)

	certCPUSchemaSrc := []byte(`package cert
const (
	VersionV1 = "titancert-v1"
	VersionV11 = "titancert-v1.1"
	VersionV12 = "titancert-v1.2"
	DomainV1 = "FIBTITAN-CERT-V1"
	DomainV11 = "FIBTITAN-CERT-V1.1"
	DomainV12 = "FIBTITAN-CERT-V1.2"
	MaxJSONBytes = 4096
	MaxPairJSONBytes = 6144
	ProtocolVersion = 4
	SequenceFib = "fib"
	SequenceLucas = "lucas"
	SequencePair = "pair"
)
type TitanCertificate struct {
	CertVersion string ` + "`json:\"cert_version\"`" + `
	CertSHA256 string ` + "`json:\"cert_sha256\"`" + `
	Ed25519Sig string ` + "`json:\"ed25519_sig,omitempty\"`" + `
}
func ComputeSHA256(c *TitanCertificate) (string, error) {
	if c == nil {
		return "", errors.New("cert: nil certificate")
	}
	if err := validateVersionFields(c); err != nil {
		return "", err
	}
	_ = DomainV1
	_ = DomainV11
	_ = DomainV12
	_ = VersionV11
	_ = VersionV12
	writeTranscriptU64(h, &scratch, c.N)
	writeV12Transcript()
	return "", nil
}
func writeV12Transcript() {}
`)
	certCPUOracleSrc := []byte(`package cert
const (
	MaxSupportedIndex uint64 = 2_500_000_000_000_000_000
	MinChallengePrimes = 16
	MaxChallengePrimes = 32
	DefaultChallengePrimes = 16
	MinChallengePrime uint64 = 1 << 62
	MaxChallengePrimeExclusive uint64 = 1 << 63
	StepWitnessPrimeM1 uint64 = (1 << 63) - 25
	StepWitnessPrimeM2 uint64 = (1 << 62) - 57
	log2PhiHi uint64 = 0xb1b9d68a8e53425d
	log2PhiLo uint64 = 0xe48fc7426f0c4428
	fracHalfLog2FiveHi uint64 = 0x2934f0979a3715fc
	fracHalfLog2FiveLo uint64 = 0x9257edfe9b5fb69a
)
var (
	sinclair7Bases = [7]uint64{2, 325, 9375, 28178, 450775, 9780504, 1795265022}
	ForbiddenPrimes = [42]uint64{
		1, 2, 3, 4, 5, 6, 7, 8, 9, 10,
		11, 12, 13, 14, 15, 16, 17, 18, 19, 20,
		21, 22, 23, 24, 25, 26, 27, 28, 29, 30,
		31, 32, 33, 34, 35, 36, 37, 38, 1000000007,
		StepWitnessPrimeM1, StepWitnessPrimeM2, 42,
	}
)
func ExactBitlen(n uint64) uint64 { return n }
func ExactBitlenLucas(n uint64) uint64 { return n + 1 }
func IsPrime64(n uint64) bool { return n == 2 }
`)
	certCPUBinetSrc := []byte(`package cert
const (
	ln2Hex = "0x1"
	log2PhiHex = "0x2"
	halfLog2FiveHex = "0x3"
)
`)
	certCPUEdSrc := []byte(`package cert
const SigDomainV1 = "FIBTITAN-SIG-V1"
func buildEd25519SigningMessage(a, b []byte) []byte { return a }
`)

	oracleGPUCoreSrc := []byte(`package oracle
const (
	CertVersionV1 = "titancert-v1"
	CertVersionV11 = "titancert-v1.1"
	CertVersionV12 = "titancert-v1.2"
	CertDomainV1 = "FIBTITAN-CERT-V1"
	CertDomainV11 = "FIBTITAN-CERT-V1.1"
	CertDomainV12 = "FIBTITAN-CERT-V1.2"
	SigDomainV1 = "FIBTITAN-SIG-V1"
	MaxCertJSONBytes = 4096
	MaxCertPairJSONBytes = 6144
	ProtocolVersion = 4
	SequenceFib = "fib"
	SequenceLucas = "lucas"
	SequencePair = "pair"
	MaxSupportedIndex uint64 = 2_500_000_000_000_000_000
	MaxBitlen uint64 = 1 << 61
	MinChallengePrimes = 16
	MaxChallengePrimes = 32
	DefaultChallengePrimes = 16
	MinChallengePrime uint64 = 1 << 62
	MaxChallengePrimeExclusive uint64 = 1 << 63
	StepWitnessPrimeM1 uint64 = (1 << 63) - 25
	StepWitnessPrimeM2 uint64 = (1 << 62) - 57
	log2PhiHi uint64 = 0xb1b9d68a8e53425d
	log2PhiLo uint64 = 0xe48fc7426f0c4428
	fracHalfLog2FiveHi uint64 = 0x2934f0979a3715fc
	fracHalfLog2FiveLo uint64 = 0x9257edfe9b5fb69a
	ln2Hex = "0x1"
	log2PhiHex = "0x2"
	halfLog2FiveHex = "0x3"
)
var (
	sinclair7Bases = [7]uint64{2, 325, 9375, 28178, 450775, 9780504, 1795265022}
	ForbiddenPrimes = [42]uint64{
		1, 2, 3, 4, 5, 6, 7, 8, 9, 10,
		11, 12, 13, 14, 15, 16, 17, 18, 19, 20,
		21, 22, 23, 24, 25, 26, 27, 28, 29, 30,
		31, 32, 33, 34, 35, 36, 37, 38, 1000000007,
		StepWitnessPrimeM1, StepWitnessPrimeM2, 42,
	}
)
type TitanCertificate struct {
	CertVersion string ` + "`json:\"cert_version\"`" + `
	CertSHA256 string ` + "`json:\"cert_sha256\"`" + `
	Ed25519Sig string ` + "`json:\"ed25519_sig,omitempty\"`" + `
}
func ExactBitlen(n uint64) uint64 { return n }
func IsPrime64(n uint64) bool { return n == 2 }
func ComputeCertSHA256(c *TitanCertificate) (string, error) {
	if c == nil {
		return "", errors.New("oracle: nil certificate")
	}
	if err := validateCertVersionFields(c); err != nil {
		return "", err
	}
	_ = CertDomainV1
	_ = CertDomainV11
	_ = CertDomainV12
	_ = CertVersionV11
	_ = CertVersionV12
	writeTranscriptU64(h, &scratch, c.N)
	writeV12CertTranscript()
	return "", nil
}
func writeV12CertTranscript() {}
`)
	oracleGPULucasSrc := []byte(`package oracle
func ExactBitlenLucas(n uint64) uint64 { return n + 1 }
`)
	oracleGPUEdSrc := []byte(`package oracle
func buildEd25519SigningMessage(a, b []byte) []byte { return a }
`)
	nativeCertSrc := []byte(`package domain
type NativeTitanCertificate struct {
	CertVersion string ` + "`json:\"cert_version\"`" + `
	CertSHA256 string ` + "`json:\"cert_sha256\"`" + `
	Ed25519Sig string ` + "`json:\"ed25519_sig,omitempty\"`" + `
}
`)
	cpuErrCodes := []byte(`package cli
const (
	ErrCodeOK            = "OK"
	ErrCodeUsage         = "ERR_USAGE"
	ErrCodeVerifyFailed  = "ERR_VERIFY_FAILED"
	ErrCodePreflightRAM  = "ERR_PREFLIGHT_RAM"
	ErrCodePreflightDisk = "ERR_PREFLIGHT_DISK"
	ErrCodeRuntimeIO     = "ERR_RUNTIME_IO"
	ErrCodeTimeout       = "ERR_TIMEOUT"
	ErrCodeCanceled      = "ERR_CANCELED"
)
`)
	engineErrCodes := []byte(`package errpkg
const (
	ErrCodeOK               = "OK"
	ErrCodeUsage            = "ERR_USAGE"
	ErrCodeVerifyFailed     = "ERR_VERIFY_FAILED"
	ErrCodeBinaryMissing    = "ERR_BINARY_MISSING"
	ErrCodePreflightRAM     = "ERR_PREFLIGHT_RAM"
	ErrCodePreflightDisk    = "ERR_PREFLIGHT_DISK"
	ErrCodeAuthColab        = "ERR_AUTH_COLAB"
	ErrCodeQuotaColab       = "ERR_QUOTA_COLAB"
	ErrCodeUnmeasuredRange  = "ERR_UNMEASURED_RANGE"
	ErrCodeToolchainMissing = "ERR_TOOLCHAIN_MISSING"
	ErrCodeRuntimeIO        = "ERR_RUNTIME_IO"
	ErrCodeTimeout          = "ERR_TIMEOUT"
	ErrCodeCanceled         = "ERR_CANCELED"
)
`)
	cockpitErrCodes := append(slices.Clone(engineErrCodes), []byte(`const (
	ErrCodeForbidden = "ERR_FORBIDDEN"
	ErrCodeNotFound  = "ERR_NOT_FOUND"
	ErrCodeQueueFull = "ERR_QUEUE_FULL"
)
`)...)
	cockpitAPITS := []byte(`export type ErrorCode =
  | 'OK'
  | 'ERR_USAGE'
  | 'ERR_VERIFY_FAILED'
  | 'ERR_BINARY_MISSING'
  | 'ERR_PREFLIGHT_RAM'
  | 'ERR_PREFLIGHT_DISK'
  | 'ERR_AUTH_COLAB'
  | 'ERR_QUOTA_COLAB'
  | 'ERR_UNMEASURED_RANGE'
  | 'ERR_TOOLCHAIN_MISSING'
  | 'ERR_RUNTIME_IO'
  | 'ERR_TIMEOUT'
  | 'ERR_CANCELED'
  | 'ERR_FORBIDDEN'
  | 'ERR_NOT_FOUND'
  | 'ERR_QUEUE_FULL';
`)

	return &repoSnapshot{
		FIBCCPUFormat:      cpuFIBCFormat,
		FIBCCPUBoundary:    cpuFIBCBoundary,
		FIBCCPULucc:        fibcLucc,
		FIBCCPUMerkle:      cpuFIBCMerkle,
		FIBCCPUSci61:       cpuSci61,
		FIBCGPUFormat:      gpuFIBCFormat,
		FIBCGPULucc:        fibcLucc,
		FIBCGPUMerkle:      gpuFIBCMerkle,
		FIBCGPUSci61:       gpuSci61,
		CertCPUSchema:      certCPUSchemaSrc,
		CertCPUOracle:      certCPUOracleSrc,
		CertCPUBinet:       certCPUBinetSrc,
		CertCPUEd25519:     certCPUEdSrc,
		OracleGPUOracle:    slices.Clone(oracleGPUCoreSrc),
		OracleGPULucas:     oracleGPULucasSrc,
		OracleGPUEd25519:   oracleGPUEdSrc,
		ColabReportGo:      nativeCertSrc,
		CockpitTypesGo:     slices.Clone(nativeCertSrc),
		CPUCLIErrorsGo:     cpuErrCodes,
		GPUCLIRunGo:        engineErrCodes,
		ColabExitNormGo:    slices.Clone(engineErrCodes),
		CockpitErrorsGo:    cockpitErrCodes,
		CockpitAPITypesTS:  cockpitAPITS,
		CPUFibTypesGo:      []byte("package fib\nconst NTTBudgetKneeBytes = uint64(1536) << 20\n"),
		ColabRemoteProbeGo: []byte("package remoteprobe\nconst cpuNTTBudgetKneeBytes uint64 = 1536 << 20\n"),
		FIBCCockpitGo:      []byte("package domain\nconst (\n\tfibcHeaderBytes uint64 = 24\n\tcpuNTTBudgetKneeBytes uint64 = 1536 << 20\n)\n"),
		FIBCCockpitTS:      []byte("const FIBC_HEADER_BYTES = 24n;\n"),
		ColabBudgetGo: []byte(`package budget
import "time"
const (
	RateVersion = "2026-12-23"
	DefaultProvisionOverhead = 45 * time.Second
	RateL4CUHour = 3.09
	RateA100CUHour = 13.10
)
`),
		CockpitValidatorsTS: []byte(`export const RATE_VERSION = '2026-12-23' as const;
export const COLAB_PROFILES = [
  { id: 'L4', suggestedBurnRate: 3.09 },
  { id: 'A100-40', suggestedBurnRate: 13.10 },
  { id: 'A100-80', suggestedBurnRate: 13.10 },
];
`),
		ColabReadmeMD: []byte("# FibColab\nRates (2026-12-23): L4 = 3.09, A100 = 13.10, DefaultProvisionOverhead = 45s.\n"),
		CPUArchTest:   makeSyntheticArchTest(9, 7, 2),
		GPUArchTest:   makeSyntheticArchTest(11, 13, 4),
		ColabArchTest: makeSyntheticArchTest(9, 10, 5),
		CockpitArchTest: makeSyntheticArchTest(
			10, 22, 2,
		),
		ReadmeMD: readme,
		SadMD:    sad,
		CPUDocs: map[string][]byte{
			"CPU/docs/ARCH.md":                          []byte("# ARCH\nThe module has **7 direct internal imports** across **9 packages**; recursive Fermat FFT above 704 limbs.\n"),
			"CPU/docs/architecture/dependency-graph.md": []byte("# Graph\n**7 direct internal imports** across **9 packages**.\n"),
			"CPU/docs/algorithms/FFT.md":                []byte("# FFT\nRecursive negacyclic FFT above 704 limbs (DefaultFermatRecLimbs).\n"),
		},
		GPUDocs: map[string][]byte{
			"GPU/docs/ARCH.md":                          []byte("# ARCH\nLe module compte **11 paquets / 13 arêtes / 4 feuilles** (**13 direct internal imports**).\n"),
			"GPU/docs/architecture/dependency-graph.md": []byte("# Graph\n**11 paquets / 13 arêtes / 4 feuilles** (**13 direct internal imports**).\n"),
		},
		ColabDocs: map[string][]byte{
			"Colab/docs/ARCH.md": []byte("# ARCH\nLe module compte **9 paquets / 10 arêtes / 5 feuilles** (**10 direct internal imports**).\n"),
		},
		CPUArithNatGo: []byte("package arith\nconst DefaultFermatRecLimbs = 704\n"),
		CPUInternalGo: map[string][]byte{
			"CPU/internal/arith/fermat.go": []byte("package arith\n// recursive negacyclic FFT above 704 limbs\nconst c = 1\n"),
		},
		LinkDocs: map[string][]byte{
			"README.md":          readme,
			sadRelPath:           sad,
			"Colab/README.md":    []byte("# FibColab\nRates (2026-12-23): L4 = 3.09, A100 = 13.10, DefaultProvisionOverhead = 45s.\n"),
			"Colab/docs/ARCH.md": []byte("# ARCH\nLe module compte **9 paquets / 10 arêtes / 5 feuilles** (**10 direct internal imports**).\n"),
		},
		RootPS1: map[string][]byte{
			"scripts/check.ps1": []byte("$ErrorActionPreference = 'Stop'\nSet-StrictMode -Version Latest\n$v = [int]::Parse('1', [System.Globalization.CultureInfo]::InvariantCulture)\n"),
		},
		Exists: func(relPath string) (bool, []byte, bool) {
			clean := path.Clean(relPath)
			data, ok := files[clean]
			return false, data, ok
		},
	}
}

func makeSyntheticArchTest(pkgs, edges, internalLeaves int) []byte {
	var b strings.Builder
	b.WriteString("package internal_test\nvar allowedImports = map[string][]string{\n")
	// Add internalLeaves leaf packages under internal/leaf_i with nil imports.
	for i := range internalLeaves {
		fmt.Fprintf(&b, "\t\"internal/leaf_%d\": nil,\n", i)
	}
	// Remaining packages: one hub holding all edges, others empty outside internal/.
	remaining := pkgs - internalLeaves
	if remaining > 0 {
		b.WriteString("\t\"cmd/app\": {")
		for e := range edges {
			if e > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "\"internal/e_%d\"", e)
		}
		b.WriteString("},\n")
		for r := 1; r < remaining; r++ {
			fmt.Fprintf(&b, "\t\"pkg_%d\": nil,\n", r)
		}
	}
	b.WriteString("}\n")
	return []byte(b.String())
}
