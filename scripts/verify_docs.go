// verify_docs.go - Mechanical doc<->code coherence gate for the Fib monorepo.
//
// Zero third-party dependencies (Go standard library only), zero root go.mod,
// zero disk writes, cross-OS (Linux, WSL2, macOS, Windows 11).
//
// Usage:
//
//	go run scripts/verify_docs.go              # Verify all 6 normative rules
//	go run scripts/verify_docs.go --self-test  # PROTO-04 6/6 in-memory negative witnesses
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"math"
	"net/url"
	"os"
	"path"
	"path/filepath"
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
	sadRelPath              = "Architecture/Solution Architecture Document - SAD.md"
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
	FIBCGPUFormat       []byte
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
	CPUBigFFTFermatGo   []byte
	CPUInternalGo       map[string][]byte
	LinkDocs            map[string][]byte
	RootPS1             map[string][]byte
	Exists              func(relPath string) (isDir bool, data []byte, ok bool)
}

func main() {
	selfTest := flag.Bool("self-test", false, "run 6/6 in-memory PROTO-04 negative witness self-tests")
	rootFlag := flag.String("root", "", "repository root directory (auto-detected if empty)")
	flag.Parse()

	if *selfTest {
		if err := runSelfTest(); err != nil {
			fmt.Fprintf(os.Stderr, "FAIL: verify_docs --self-test: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("self-test (6/6 negative cases): PASS")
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
		CPUInternalGo: make(map[string][]byte),
		LinkDocs:      make(map[string][]byte),
		RootPS1:       make(map[string][]byte),
	}

	var err error
	if snap.FIBCCPUFormat, err = readRel("CPU/internal/fibc/format.go"); err != nil {
		return nil, err
	}
	if snap.FIBCGPUFormat, err = readRel("GPU/internal/fibc/fibc.go"); err != nil {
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
	if snap.CPUBigFFTFermatGo, err = readRel("CPU/internal/bigfft/fermat.go"); err != nil {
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

	// Collect root *.md + SAD for Rule 5.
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
	}

	for _, r := range rules {
		detail, err := r.fn(snap)
		if err != nil {
			allErrs = append(allErrs, fmt.Errorf("[%d/6 %s]\n%v", r.index, r.label, err))
			if verbose {
				fmt.Fprintf(os.Stderr, "[%d/6] %s: FAIL\n", r.index, r.label)
			}
			continue
		}
		if verbose {
			fmt.Printf("[%d/6] %s (%s): PASS\n", r.index, r.label, detail)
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
	if cpuDAG.Packages != 23 || cpuDAG.Edges != 48 {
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
		if cpuDAG.Packages != 23 || cpuDAG.Edges != 48 {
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
	staleFermatWordsRe  = regexp.MustCompile(`(?i)\b1[,\s\x{00a0}\x{202f}]?152[*` + "`" + `]*\s*(?:words?|mots?)\b`)
	staleFermatAssignRe = regexp.MustCompile(`(?i)defaultFermatRecursiveFFT(?:Sqr)?Threshold[^.\n]{0,25}\b1[,\s\x{00a0}\x{202f}]?152\b`)
	staleFermatCtxRe    = regexp.MustCompile(`(?i)(?:fermat|negacyclic|recursive)[^.\n]{0,80}\b1[,\s\x{00a0}\x{202f}]?152\b`)
)

func checkRule4FermatThreshold(snap *repoSnapshot) (string, error) {
	mulThresh, err := extractGoConstInt("CPU/internal/bigfft/fermat.go", snap.CPUBigFFTFermatGo, "defaultFermatRecursiveFFTThreshold")
	if err != nil {
		return "", err
	}
	sqrThresh, err := extractGoConstInt("CPU/internal/bigfft/fermat.go", snap.CPUBigFFTFermatGo, "defaultFermatRecursiveFFTSqrThreshold")
	if err != nil {
		return "", err
	}

	var errs []error
	if mulThresh <= 0 || sqrThresh <= 0 || mulThresh != sqrThresh {
		errs = append(errs, fmt.Errorf("  - CPU/internal/bigfft/fermat.go thresholds inconsistent: mul=%d sqr=%d", mulThresh, sqrThresh))
	}

	threshStr := strconv.FormatInt(mulThresh, 10)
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

	if mulThresh != 1152 {
		// Scan CPU/docs/**/*.md (excluding CPU/docs/adr/).
		for _, rel := range sortedKeys(snap.CPUDocs) {
			text := string(snap.CPUDocs[rel])
			for lineNo, line := range strings.Split(text, "\n") {
				if m := matchStaleFermat(line); m != "" {
					errs = append(errs, fmt.Errorf("  - %s:%d stale Fermat recursive threshold %q (want %d words)", rel, lineNo+1, m, mulThresh))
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
						errs = append(errs, fmt.Errorf("  - %s:%d stale Fermat recursive threshold in comment %q (want %d words)", rel, pos.Line, m, mulThresh))
					}
				}
			}
		}
	}

	if len(errs) > 0 {
		return "", errors.Join(errs...)
	}
	return fmt.Sprintf("%d words (mul=%d, sqr=%d), 0 stale 1,152 in CPU/docs & CPU/internal", mulThresh, mulThresh, sqrThresh), nil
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

func sortedKeys(m map[string][]byte) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// -----------------------------------------------------------------------------
// Normative PROTO-04 --self-test (6/6 negative witnesses in memory, 0 disk I/O)
// -----------------------------------------------------------------------------

func runSelfTest() error {
	// 0. Clean in-memory baseline must pass all 6 rules with 0 errors.
	clean := makeCleanSyntheticSnapshot()
	if err := runAllRules(clean, false); err != nil {
		return fmt.Errorf("clean synthetic baseline unexpectedly failed:\n%v", err)
	}

	// 1. Negative case (a): FIBC_HEADER_BYTES = 64n.
	s1 := makeCleanSyntheticSnapshot()
	s1.FIBCCockpitTS = []byte("const FIBC_HEADER_BYTES = 64n;\n")
	if _, err := checkRule1FIBCHeader(s1); err == nil {
		return errors.New("self-test 1/6 FAILED: expected FIBC_HEADER_BYTES = 64n to be rejected")
	}
	fmt.Println("[self-test 1/6] FIBC_HEADER_BYTES = 64n rejected: PASS")

	// 2. Negative case (b): L4: 4.82 in validators.ts (and stale rate in Colab/README.md).
	s2a := makeCleanSyntheticSnapshot()
	s2a.CockpitValidatorsTS = bytes.ReplaceAll(s2a.CockpitValidatorsTS, []byte("suggestedBurnRate: 3.09"), []byte("suggestedBurnRate: 4.82"))
	if _, err := checkRule2ColabRates(s2a); err == nil {
		return errors.New("self-test 2/6 FAILED: expected validators.ts L4: 4.82 to be rejected")
	}
	s2b := makeCleanSyntheticSnapshot()
	s2b.ColabReadmeMD = []byte("# Colab\nRates L4 = 4.82, A100 = 11.77, ProvisionOverhead = 1m\n")
	if _, err := checkRule2ColabRates(s2b); err == nil {
		return errors.New("self-test 2/6 FAILED: expected stale Colab/README.md rates to be rejected")
	}
	fmt.Println("[self-test 2/6] L4: 4.82 rate drift rejected: PASS")

	// 3. Negative case (c): 23 paquets / 48 arêtes in README.md and CPU/docs/ARCH.md.
	s3a := makeCleanSyntheticSnapshot()
	s3a.ReadmeMD = bytes.ReplaceAll(s3a.ReadmeMD, []byte("24 paquets / 49 arêtes"), []byte("23 paquets / 48 arêtes"))
	if _, err := checkRule3DAGCounters(s3a); err == nil {
		return errors.New("self-test 3/6 FAILED: expected README.md 23 paquets / 48 arêtes to be rejected")
	}
	s3b := makeCleanSyntheticSnapshot()
	s3b.CPUDocs["CPU/docs/ARCH.md"] = []byte("# ARCH\nThe module has **48 direct\n> internal imports** across **23 packages**.\n")
	if _, err := checkRule3DAGCounters(s3b); err == nil {
		return errors.New("self-test 3/6 FAILED: expected CPU/docs/ARCH.md 23 packages / 48 direct internal imports to be rejected")
	}
	s3c := makeCleanSyntheticSnapshot()
	s3c.ReadmeMD = bytes.ReplaceAll(s3c.ReadmeMD, []byte("11 paquets / 13 arêtes / 4 feuilles"), []byte("10 paquets / 11 arêtes / 4 feuilles"))
	if _, err := checkRule3DAGCounters(s3c); err == nil {
		return errors.New("self-test 3/6 FAILED: expected README.md stale GPU 10 paquets / 11 arêtes / 4 feuilles to be rejected")
	}
	fmt.Println("[self-test 3/6] 23/48 CPU & 10/11/4 GPU DAG drift rejected: PASS")

	// 4. Negative case (d): 1 152 mots Fermat in doc AND 1,152 words in .go comment.
	s4a := makeCleanSyntheticSnapshot()
	s4a.CPUDocs["CPU/docs/algorithms/FFT.md"] = []byte("# FFT\nSeuil récursif Fermat : 704 mots (autrefois 1 152 mots).\n")
	if _, err := checkRule4FermatThreshold(s4a); err == nil {
		return errors.New("self-test 4/6 FAILED: expected 1 152 mots in CPU/docs to be rejected")
	}
	s4b := makeCleanSyntheticSnapshot()
	s4b.CPUInternalGo["CPU/internal/fibonacci/constants.go"] = []byte("package fibonacci\n// recursive negacyclic FFT above 1,152 words\nconst x = 1\n")
	if _, err := checkRule4FermatThreshold(s4b); err == nil {
		return errors.New("self-test 4/6 FAILED: expected 1,152 words in Go comment to be rejected")
	}
	fmt.Println("[self-test 4/6] 1 152 mots Fermat (doc & Go comment) rejected: PASS")

	// 5. Negative case (e): broken relative link AND nonexistent GFM TOC anchor.
	s5a := makeCleanSyntheticSnapshot()
	s5a.LinkDocs["README.md"] = append(slices.Clone(s5a.LinkDocs["README.md"]), []byte("\nSee [dead](missing/file.md).\n")...)
	if _, err := checkRule5MarkdownLinksAndAnchors(s5a); err == nil {
		return errors.New("self-test 5/6 FAILED: expected broken relative link to be rejected")
	}
	s5b := makeCleanSyntheticSnapshot()
	s5b.LinkDocs["README.md"] = append(slices.Clone(s5b.LinkDocs["README.md"]), []byte("\nSee [bad](#ancre-inexistante).\n")...)
	if _, err := checkRule5MarkdownLinksAndAnchors(s5b); err == nil {
		return errors.New("self-test 5/6 FAILED: expected nonexistent GFM TOC anchor to be rejected")
	}
	fmt.Println("[self-test 5/6] broken relative link & nonexistent GFM anchor rejected: PASS")

	// 6. Negative case (f): root .ps1 non-ASCII AND && operator (plus missing InvariantCulture / CRLF / BOM).
	psValidHeader := "$ErrorActionPreference = 'Stop'\nSet-StrictMode -Version Latest\n$n = [int]::Parse('1', [System.Globalization.CultureInfo]::InvariantCulture)\n"
	s6a := makeCleanSyntheticSnapshot()
	s6a.RootPS1["scripts/bad_nonascii.ps1"] = []byte(psValidHeader + "# accent: \xc3\xa9\n")
	if _, err := checkRule6PowerShell51(s6a); err == nil {
		return errors.New("self-test 6/6 FAILED: expected non-ASCII byte in root .ps1 to be rejected")
	}
	s6b := makeCleanSyntheticSnapshot()
	s6b.RootPS1["scripts/bad_andand.ps1"] = []byte(psValidHeader + "Write-Host a " + string([]byte{'&', '&'}) + " Write-Host b\n")
	if _, err := checkRule6PowerShell51(s6b); err == nil {
		return errors.New("self-test 6/6 FAILED: expected && operator in root .ps1 to be rejected")
	}
	s6c := makeCleanSyntheticSnapshot()
	s6c.RootPS1["scripts/bad_culture.ps1"] = []byte("$ErrorActionPreference = 'Stop'\nSet-StrictMode -Version Latest\nWrite-Host ok\n")
	if _, err := checkRule6PowerShell51(s6c); err == nil {
		return errors.New("self-test 6/6 FAILED: expected missing InvariantCulture in root .ps1 to be rejected")
	}
	fmt.Println("[self-test 6/6] root .ps1 non-ASCII, && operator & missing InvariantCulture rejected: PASS")

	return nil
}

func makeCleanSyntheticSnapshot() *repoSnapshot {
	readme := []byte(`# Fib
## Vue d'ensemble — Architecture
- Voir [Architecture](#vue-densemble--architecture) et [SAD](Architecture/Solution%20Architecture%20Document%20-%20SAD.md).
- CPU: 24 paquets / 49 arêtes; GPU: 11 paquets / 13 arêtes / 4 feuilles; Colab: 9 paquets / 10 arêtes / 5 feuilles; Cockpit: 10 paquets / 22 arêtes / 2 feuilles.
`)
	sad := []byte(`# SAD
## 1. Contrats
- Voir [README](../README.md#vue-densemble--architecture).
- DAGs: 24/49, 11/13/4, 9/10/5, 10/22/2.
`)
	files := map[string][]byte{
		"README.md": readme,
		sadRelPath:  sad,
	}

	return &repoSnapshot{
		FIBCCPUFormat: []byte("package fibc\nconst HeaderSize = 24\n"),
		FIBCGPUFormat: []byte("package fibc\nconst HeaderSize = 24\n"),
		FIBCCockpitGo: []byte("package domain\nconst fibcHeaderBytes uint64 = 24\n"),
		FIBCCockpitTS: []byte("const FIBC_HEADER_BYTES = 24n;\n"),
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
		CPUArchTest:   makeSyntheticArchTest(24, 49, 13),
		GPUArchTest:   makeSyntheticArchTest(11, 13, 4),
		ColabArchTest: makeSyntheticArchTest(9, 10, 5),
		CockpitArchTest: makeSyntheticArchTest(
			10, 22, 2,
		),
		ReadmeMD: readme,
		SadMD:    sad,
		CPUDocs: map[string][]byte{
			"CPU/docs/ARCH.md":                          []byte("# ARCH\nThe module has **49 direct internal imports** across **24 packages**; recursive Fermat FFT above 704 words.\n"),
			"CPU/docs/architecture/dependency-graph.md": []byte("# Graph\n**49 direct internal imports** across **24 packages**.\n"),
			"CPU/docs/algorithms/FFT.md":                []byte("# FFT\nRecursive negacyclic FFT above 704 words (115200 bits outer gate).\n"),
		},
		CPUBigFFTFermatGo: []byte("package bigfft\nconst (\n\tdefaultFermatRecursiveFFTThreshold = 704\n\tdefaultFermatRecursiveFFTSqrThreshold = 704\n)\n"),
		CPUInternalGo: map[string][]byte{
			"CPU/internal/fibonacci/constants.go": []byte("package fibonacci\n// recursive negacyclic FFT above 704 words (outer 115200 bits)\nconst c = 1\n"),
		},
		LinkDocs: map[string][]byte{
			"README.md": readme,
			sadRelPath:  sad,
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
