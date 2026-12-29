// gen_smt.go - Extracts exact Go constants into SMT-LIB2 proofs and verifies
// canonical normalized AST SHA-256 locks (zero third-party dependencies).
//
// Usage:
//
//	go run formal/smt/gen_smt.go --generate
//	go run formal/smt/gen_smt.go --check
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type astLockFile struct {
	SchemaVersion int               `json:"schema_version"`
	SourceFiles   []string          `json:"source_files"`
	Constants     map[string]string `json:"constants"`
	Functions     map[string]string `json:"functions"`
}

type targetSpec struct {
	File       string
	Consts     []string
	Funcs      []string
	Receivered bool
}

var trackedFiles = []targetSpec{
	{
		File: "CPU/internal/bigfft/ntt_primes.go",
		Consts: []string{
			"nttP1", "nttEps1",
			"nttP2", "nttEps2", "nttP2NInv", "r1P2", "r2P2",
			"nttP3", "nttEps3", "nttP3NInv", "r1P3", "r2P3",
			"p1InvP2", "p1ModP3", "p12InvP3", "p12Lo", "p12Hi", "p1ModP3Mont", "p12InvP3Mont",
		},
		Funcs: []string{
			"nttAddMod", "nttSubMod", "nttReduceWord",
			"mulModP1Goldilocks", "mulModP2Solinas",
			"mulMontP2", "mulMontP3", "toMontP3", "fromMontP3",
		},
	},
	{
		File:  "CPU/internal/bigfft/ntt_kernels_ref.go",
		Funcs: []string{"garnerStage1X2Ref", "garnerCarryPass1ChunkWithCarryRef"},
	},
	{
		File:  "CPU/internal/bigfft/ntt_words_64.go",
		Funcs: []string{"nttResidueBuf.propagateCarryRange"},
	},
	{
		File:   "CPU/internal/oracle/oracle.go",
		Consts: []string{"MaxSupportedIndex", "MaxBitlen", "log2PhiHi", "log2PhiLo", "fracHalfLog2FiveHi", "fracHalfLog2FiveLo"},
		Funcs:  []string{"ExactBitlen"},
	},
	{
		File:  "CPU/internal/oracle/lucas.go",
		Funcs: []string{"ExactBitlenLucas"},
	},
	{
		File:   "CPU/internal/fibonacci/memory/gc_control.go",
		Consts: []string{"DefaultMemoryLimitMultiplier"},
		Funcs:  []string{"computeSafeMemoryLimit", "saturatingScaleSysBytes", "saturatingDouble"},
	},
	{
		File: "CPU/internal/fibonacci/memory/budget.go",
		Consts: []string{
			"NTTBudgetKneeBytes", "stateMultiplier", "fftBufferMultiplier",
			"cacheMultiplier", "cacheMaxBytes", "overheadLinearMultiplier",
			"overheadPoolWarmMultiplier", "overheadPoolWarmMaxBytes",
			"nttStateMultiplier", "nttFFTMultiplier", "baselineBytes", "baselineMinN",
		},
		Funcs: []string{"EstimateMemoryUsage", "satMul", "satAdd"},
	},
}

type constVal struct {
	IsFloat bool
	Int     *big.Int
	Float   float64
}

type overlayConfig struct {
	Replace map[string]string `json:"Replace"`
}

func main() {
	genFlag := flag.Bool("generate", false, "regenerate constant blocks in .smt2 files and formal/smt/ast_lock.json")
	checkFlag := flag.Bool("check", false, "verify .smt2 constant blocks and AST lock against Go source files")
	rootFlag := flag.String("root", "", "monorepo root directory (auto-detected if empty)")
	overlayFlag := flag.String("overlay", "", "optional Go-style JSON overlay mapping source paths to temporary files")
	flag.Parse()

	if *genFlag == *checkFlag {
		fmt.Fprintln(os.Stderr, "FAIL: specify exactly one of --generate or --check")
		os.Exit(2)
	}

	root, err := resolveRepoRoot(*rootFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: %v\n", err)
		os.Exit(1)
	}

	var overlay map[string]string
	if *overlayFlag != "" {
		overlay, err = loadOverlay(*overlayFlag, root)
		if err != nil {
			fmt.Fprintf(os.Stderr, "FAIL: load --overlay: %v\n", err)
			os.Exit(1)
		}
	}

	lockData, constVals, err := analyzeSources(root, overlay)
	if err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: analyze Go sources: %v\n", err)
		os.Exit(1)
	}

	smtTargets := []struct {
		RelPath string
		Tag     string
		Render  func(map[string]constVal) (string, error)
	}{
		{"formal/smt/ntt_arith.smt2", "ntt_arith", renderNTTArithConsts},
		{"formal/smt/garner_192.smt2", "garner_192", renderGarnerConsts},
		{"formal/smt/oracle_bitlen.smt2", "oracle_bitlen", renderOracleBitlenConsts},
		{"formal/smt/memory_sat.smt2", "memory_sat", renderMemorySatConsts},
	}

	lockPath := filepath.Join(root, "formal", "smt", "ast_lock.json")

	if *genFlag {
		for _, t := range smtTargets {
			block, rErr := t.Render(constVals)
			if rErr != nil {
				fmt.Fprintf(os.Stderr, "FAIL: render %s: %v\n", t.RelPath, rErr)
				os.Exit(1)
			}
			abs := filepath.Join(root, filepath.FromSlash(t.RelPath))
			if wErr := injectSMTBlock(abs, t.Tag, block); wErr != nil {
				fmt.Fprintf(os.Stderr, "FAIL: update %s: %v\n", t.RelPath, wErr)
				os.Exit(1)
			}
		}
		rawLock, mErr := json.MarshalIndent(lockData, "", "  ")
		if mErr != nil {
			fmt.Fprintf(os.Stderr, "FAIL: marshal ast_lock.json: %v\n", mErr)
			os.Exit(1)
		}
		rawLock = append(rawLock, '\n')
		if wErr := os.WriteFile(lockPath, rawLock, 0o644); wErr != nil {
			fmt.Fprintf(os.Stderr, "FAIL: write ast_lock.json: %v\n", wErr)
			os.Exit(1)
		}
		fmt.Printf("gen_smt --generate: PASS (%d constants, %d functions locked)\n", len(lockData.Constants), len(lockData.Functions))
		return
	}

	// --check mode
	var errs []error
	existingRaw, err := os.ReadFile(lockPath)
	if err != nil {
		errs = append(errs, fmt.Errorf("read ast_lock.json: %w", err))
	} else {
		var diskLock astLockFile
		if uErr := json.Unmarshal(existingRaw, &diskLock); uErr != nil {
			errs = append(errs, fmt.Errorf("parse ast_lock.json: %w", uErr))
		} else {
			if diffErr := compareLocks(lockData, diskLock); diffErr != nil {
				errs = append(errs, diffErr)
			}
		}
	}

	for _, t := range smtTargets {
		wantBlock, rErr := t.Render(constVals)
		if rErr != nil {
			errs = append(errs, fmt.Errorf("render %s: %w", t.RelPath, rErr))
			continue
		}
		abs := filepath.Join(root, filepath.FromSlash(t.RelPath))
		if cErr := verifySMTBlock(abs, t.Tag, wantBlock); cErr != nil {
			errs = append(errs, fmt.Errorf("%s: %w", t.RelPath, cErr))
		}
	}

	if len(errs) > 0 {
		fmt.Fprintf(os.Stderr, "FAIL: gen_smt --check detected drift:\n%v\n", errors.Join(errs...))
		os.Exit(1)
	}
	fmt.Printf("gen_smt --check: PASS (%d constants, %d functions verified)\n", len(lockData.Constants), len(lockData.Functions))
}

func resolveRepoRoot(explicit string) (string, error) {
	if explicit != "" {
		abs, err := filepath.Abs(explicit)
		if err != nil {
			return "", err
		}
		if isRepoRoot(abs) {
			return abs, nil
		}
		return "", fmt.Errorf("%q is not a valid Fib repository root", abs)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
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
	for _, m := range []string{
		filepath.Join("formal", "smt", "gen_smt.go"),
		filepath.Join("CPU", "go.mod"),
	} {
		if _, err := os.Stat(filepath.Join(dir, m)); err != nil {
			return false
		}
	}
	return true
}

func loadOverlay(path, root string) (map[string]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg overlayConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, err
	}
	out := make(map[string]string, len(cfg.Replace))
	for k, v := range cfg.Replace {
		rel := k
		if filepath.IsAbs(k) {
			if r, rErr := filepath.Rel(root, k); rErr == nil {
				rel = r
			}
		}
		out[filepath.ToSlash(filepath.Clean(rel))] = v
	}
	return out, nil
}

func analyzeSources(root string, overlay map[string]string) (astLockFile, map[string]constVal, error) {
	lock := astLockFile{
		SchemaVersion: 1,
		Constants:     make(map[string]string),
		Functions:     make(map[string]string),
	}
	env := map[string]constVal{
		"math.MaxInt64":        {Int: big.NewInt(math.MaxInt64)},
		"fibmath.MaxUint64Index": {Int: big.NewInt(93)},
	}
	if fmData, err := os.ReadFile(filepath.Join(root, "CPU", "internal", "fibonacci", "fibmath", "fibmath.go")); err == nil {
		fset := token.NewFileSet()
		if fmFile, pErr := parser.ParseFile(fset, "fibmath.go", fmData, 0); pErr == nil {
			localEnv := map[string]constVal{}
			collectFileConsts(fmFile, localEnv)
			if v, ok := localEnv["MaxUint64Index"]; ok {
				env["fibmath.MaxUint64Index"] = v
			}
		}
	}

	for _, spec := range trackedFiles {
		lock.SourceFiles = append(lock.SourceFiles, spec.File)
		readPath := filepath.Join(root, filepath.FromSlash(spec.File))
		if overlay != nil {
			if repl, ok := overlay[spec.File]; ok {
				readPath = repl
			}
		}
		src, err := os.ReadFile(readPath)
		if err != nil {
			return lock, nil, fmt.Errorf("read %s: %w", spec.File, err)
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, spec.File, src, 0)
		if err != nil {
			return lock, nil, fmt.Errorf("parse %s: %w", spec.File, err)
		}

		// Extract AST hashes for requested constants.
		constNodes := collectConstNodes(file)
		for _, cname := range spec.Consts {
			nodeStr, ok := constNodes[cname]
			if !ok {
				return lock, nil, fmt.Errorf("%s: missing const %s", spec.File, cname)
			}
			key := spec.File + "::" + cname
			lock.Constants[key] = sha256Hex([]byte(nodeStr))
		}
		collectFileConsts(file, env)

		// Extract canonical normalized AST hashes for requested functions.
		funcNodes, err := collectFuncNodes(fset, file)
		if err != nil {
			return lock, nil, fmt.Errorf("%s: %w", spec.File, err)
		}
		for _, fname := range spec.Funcs {
			printed, ok := funcNodes[fname]
			if !ok {
				return lock, nil, fmt.Errorf("%s: missing func %s", spec.File, fname)
			}
			key := spec.File + "::" + fname
			lock.Functions[key] = sha256Hex(printed)
		}
	}
	slices.Sort(lock.SourceFiles)
	return lock, env, nil
}

func collectConstNodes(file *ast.File) map[string]string {
	out := make(map[string]string)
	fset := token.NewFileSet()
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, s := range gd.Specs {
			vs, ok := s.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, ident := range vs.Names {
				if i >= len(vs.Values) {
					continue
				}
				var buf bytes.Buffer
				_ = printer.Fprint(&buf, fset, vs.Values[i])
				typeStr := ""
				if vs.Type != nil {
					var tb bytes.Buffer
					_ = printer.Fprint(&tb, fset, vs.Type)
					typeStr = tb.String()
				}
				out[ident.Name] = ident.Name + ":" + typeStr + "=" + buf.String()
			}
		}
	}
	return out
}

func collectFuncNodes(fset *token.FileSet, file *ast.File) (map[string][]byte, error) {
	out := make(map[string][]byte)
	cfg := printer.Config{Mode: printer.TabIndent, Tabwidth: 8}
	for _, decl := range file.Decls {
		fd, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		name := fd.Name.Name
		if fd.Recv != nil && len(fd.Recv.List) > 0 {
			recvName := receiverTypeName(fd.Recv.List[0].Type)
			if recvName != "" {
				name = recvName + "." + name
			}
		}
		var buf bytes.Buffer
		if err := cfg.Fprint(&buf, fset, fd); err != nil {
			return nil, err
		}
		out[name] = buf.Bytes()
	}
	return out, nil
}

func receiverTypeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return receiverTypeName(t.X)
	case *ast.Ident:
		return t.Name
	default:
		return ""
	}
}

func collectFileConsts(file *ast.File, env map[string]constVal) {
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, s := range gd.Specs {
			vs, ok := s.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, ident := range vs.Names {
				if i >= len(vs.Values) {
					continue
				}
				if v, okE := evalConstExpr(vs.Values[i], env); okE {
					env[ident.Name] = v
				}
			}
		}
	}
}

func evalConstExpr(expr ast.Expr, env map[string]constVal) (constVal, bool) {
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return evalConstExpr(e.X, env)
	case *ast.BasicLit:
		switch e.Kind {
		case token.INT:
			clean := strings.ReplaceAll(e.Value, "_", "")
			n, ok := new(big.Int).SetString(clean, 0)
			if !ok {
				return constVal{}, false
			}
			return constVal{Int: n}, true
		case token.FLOAT:
			f, err := strconv.ParseFloat(strings.ReplaceAll(e.Value, "_", ""), 64)
			if err != nil {
				return constVal{}, false
			}
			return constVal{IsFloat: true, Float: f}, true
		}
	case *ast.Ident:
		v, ok := env[e.Name]
		return v, ok
	case *ast.SelectorExpr:
		if pkg, ok := e.X.(*ast.Ident); ok {
			if v, okEnv := env[pkg.Name+"."+e.Sel.Name]; okEnv {
				return v, true
			}
		}
	case *ast.CallExpr:
		if id, ok := e.Fun.(*ast.Ident); ok && (id.Name == "uint64" || id.Name == "int64") && len(e.Args) == 1 {
			return evalConstExpr(e.Args[0], env)
		}
	case *ast.UnaryExpr:
		v, ok := evalConstExpr(e.X, env)
		if !ok || v.IsFloat {
			return constVal{}, false
		}
		if e.Op == token.SUB {
			return constVal{Int: new(big.Int).Neg(v.Int)}, true
		}
	case *ast.BinaryExpr:
		x, okX := evalConstExpr(e.X, env)
		y, okY := evalConstExpr(e.Y, env)
		if !okX || !okY || x.IsFloat || y.IsFloat {
			return constVal{}, false
		}
		res := new(big.Int)
		switch e.Op {
		case token.ADD:
			res.Add(x.Int, y.Int)
		case token.SUB:
			res.Sub(x.Int, y.Int)
		case token.MUL:
			res.Mul(x.Int, y.Int)
		case token.QUO:
			if y.Int.Sign() == 0 {
				return constVal{}, false
			}
			res.Quo(x.Int, y.Int)
		case token.SHL:
			res.Lsh(x.Int, uint(y.Int.Uint64()))
		case token.SHR:
			res.Rsh(x.Int, uint(y.Int.Uint64()))
		default:
			return constVal{}, false
		}
		return constVal{Int: res}, true
	}
	return constVal{}, false
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func compareLocks(want, got astLockFile) error {
	var errs []error
	if got.SchemaVersion != want.SchemaVersion {
		errs = append(errs, fmt.Errorf("ast_lock.json schema_version = %d, want %d", got.SchemaVersion, want.SchemaVersion))
	}
	if !slices.Equal(got.SourceFiles, want.SourceFiles) {
		errs = append(errs, fmt.Errorf("ast_lock.json source_files mismatch: got %v, want %v", got.SourceFiles, want.SourceFiles))
	}
	compareMap := func(label string, w, g map[string]string) {
		for k, wv := range w {
			gv, ok := g[k]
			if !ok {
				errs = append(errs, fmt.Errorf("ast_lock.json missing %s %q", label, k))
			} else if gv != wv {
				errs = append(errs, fmt.Errorf("AST drift on %s %q: got %s, locked %s", label, k, wv, gv))
			}
		}
		for k := range g {
			if _, ok := w[k]; !ok {
				errs = append(errs, fmt.Errorf("ast_lock.json has unexpected %s %q", label, k))
			}
		}
	}
	compareMap("constant", want.Constants, got.Constants)
	compareMap("function", want.Functions, got.Functions)
	return errors.Join(errs...)
}

func bv64Hex(env map[string]constVal, name string) (string, error) {
	v, ok := env[name]
	if !ok || v.IsFloat || v.Int == nil {
		return "", fmt.Errorf("missing integer constant %s", name)
	}
	if v.Int.Sign() < 0 || v.Int.BitLen() > 64 {
		return "", fmt.Errorf("constant %s = %s out of uint64 range", name, v.Int.String())
	}
	return fmt.Sprintf("#x%016x", v.Int.Uint64()), nil
}

func smtDefineU64(env map[string]constVal, goName, smtName string) (string, error) {
	h, err := bv64Hex(env, goName)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("(define-fun %s () (_ BitVec 64) %s)", smtName, h), nil
}

func renderConsts(env map[string]constVal, pairs [][2]string) (string, error) {
	var lines []string
	for _, p := range pairs {
		line, err := smtDefineU64(env, p[0], p[1])
		if err != nil {
			return "", err
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n"), nil
}

func renderNTTArithConsts(env map[string]constVal) (string, error) {
	return renderConsts(env, [][2]string{
		{"nttP1", "GO_nttP1"},
		{"nttEps1", "GO_nttEps1"},
		{"nttP2", "GO_nttP2"},
		{"nttEps2", "GO_nttEps2"},
		{"nttP2NInv", "GO_nttP2NInv"},
		{"r1P2", "GO_r1P2"},
		{"r2P2", "GO_r2P2"},
		{"nttP3", "GO_nttP3"},
		{"nttEps3", "GO_nttEps3"},
		{"nttP3NInv", "GO_nttP3NInv"},
		{"r1P3", "GO_r1P3"},
		{"r2P3", "GO_r2P3"},
		{"p1InvP2", "GO_p1InvP2"},
		{"p1ModP3", "GO_p1ModP3"},
		{"p12InvP3", "GO_p12InvP3"},
		{"p12Lo", "GO_p12Lo"},
		{"p12Hi", "GO_p12Hi"},
		{"p1ModP3Mont", "GO_p1ModP3Mont"},
		{"p12InvP3Mont", "GO_p12InvP3Mont"},
	})
}

func renderGarnerConsts(env map[string]constVal) (string, error) {
	return renderConsts(env, [][2]string{
		{"nttP1", "GO_nttP1"},
		{"nttEps1", "GO_nttEps1"},
		{"nttP2", "GO_nttP2"},
		{"nttEps2", "GO_nttEps2"},
		{"nttP2NInv", "GO_nttP2NInv"},
		{"nttP3", "GO_nttP3"},
		{"nttEps3", "GO_nttEps3"},
		{"nttP3NInv", "GO_nttP3NInv"},
		{"p1InvP2", "GO_p1InvP2"},
		{"p12Lo", "GO_p12Lo"},
		{"p12Hi", "GO_p12Hi"},
		{"p1ModP3Mont", "GO_p1ModP3Mont"},
		{"p12InvP3Mont", "GO_p12InvP3Mont"},
	})
}

func renderOracleBitlenConsts(env map[string]constVal) (string, error) {
	return renderConsts(env, [][2]string{
		{"MaxSupportedIndex", "GO_MaxSupportedIndex"},
		{"MaxBitlen", "GO_MaxBitlen"},
		{"log2PhiHi", "GO_log2PhiHi"},
		{"log2PhiLo", "GO_log2PhiLo"},
		{"fracHalfLog2FiveHi", "GO_fracHalfLog2FiveHi"},
		{"fracHalfLog2FiveLo", "GO_fracHalfLog2FiveLo"},
	})
}

func renderMemorySatConsts(env map[string]constVal) (string, error) {
	base, err := renderConsts(env, [][2]string{
		{"NTTBudgetKneeBytes", "GO_NTTBudgetKneeBytes"},
		{"stateMultiplier", "GO_stateMultiplier"},
		{"fftBufferMultiplier", "GO_fftBufferMultiplier"},
		{"cacheMultiplier", "GO_cacheMultiplier"},
		{"cacheMaxBytes", "GO_cacheMaxBytes"},
		{"overheadLinearMultiplier", "GO_overheadLinearMultiplier"},
		{"overheadPoolWarmMultiplier", "GO_overheadPoolWarmMultiplier"},
		{"overheadPoolWarmMaxBytes", "GO_overheadPoolWarmMaxBytes"},
		{"nttStateMultiplier", "GO_nttStateMultiplier"},
		{"nttFFTMultiplier", "GO_nttFFTMultiplier"},
		{"baselineBytes", "GO_baselineBytes"},
		{"baselineMinN", "GO_baselineMinN"},
	})
	if err != nil {
		return "", err
	}
	mult, ok := env["DefaultMemoryLimitMultiplier"]
	if !ok || !mult.IsFloat {
		return "", errors.New("missing float constant DefaultMemoryLimitMultiplier")
	}
	bits64 := math.Float64bits(mult.Float)
	sign := (bits64 >> 63) & 1
	exp := (bits64 >> 52) & 0x7ff
	sig := bits64 & ((uint64(1) << 52) - 1)
	fpLine := fmt.Sprintf("(define-fun GO_DefaultMemoryLimitMultiplier () (_ FloatingPoint 11 53) (fp #b%d #b%011b #x%013x))", sign, exp, sig)
	return base + "\n" + fpLine, nil
}

func markerPair(tag string) (string, string) {
	return fmt.Sprintf("; BEGIN GEN_SMT CONSTANTS (%s)", tag),
		fmt.Sprintf("; END GEN_SMT CONSTANTS (%s)", tag)
}

func injectSMTBlock(path, tag, block string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := string(raw)
	beginMark, endMark := markerPair(tag)
	startIdx := strings.Index(text, beginMark)
	endIdx := strings.Index(text, endMark)
	if startIdx < 0 || endIdx < 0 || endIdx <= startIdx {
		return fmt.Errorf("missing or malformed constant marker block (%s)", tag)
	}
	updated := text[:startIdx+len(beginMark)] + "\n" + block + "\n" + text[endIdx:]
	updated = strings.ReplaceAll(updated, "\r\n", "\n")
	return os.WriteFile(path, []byte(updated), 0o644)
}

func verifySMTBlock(path, tag, wantBlock string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := string(raw)
	beginMark, endMark := markerPair(tag)
	startIdx := strings.Index(text, beginMark)
	endIdx := strings.Index(text, endMark)
	if startIdx < 0 || endIdx < 0 || endIdx <= startIdx {
		return fmt.Errorf("missing or malformed constant marker block (%s)", tag)
	}
	gotBlock := strings.Trim(text[startIdx+len(beginMark):endIdx], "\n")
	if gotBlock != wantBlock {
		return fmt.Errorf("SMT constant block (%s) drifted from Go source; run gen_smt.go --generate", tag)
	}
	return nil
}
