// Tests de garde qui visent des fonctions non exportées (ADR-0004) : hors seams, hors catalogue.
package fib

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"math/big"
	"math/bits"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// PERF-GO-5 : garde de l'additionneur binaire en place (base 2^64) utilisé par StreamFibRange et FibList.
func TestPERFGO5_AdditionBinaireSurPlacePropageSaRetenue(t *testing.T) {
	t.Run("PERF-GO-5 : [MaxUint64, 3, 0] + [1, 4] vaut [0, 8, 0], sans retenue finale", func(t *testing.T) {
		a := []uint64{^uint64(0), 3, 0}
		carry := addBinaryLimbs(a, []uint64{1, 4})
		if want := []uint64{0, 8, 0}; !slices.Equal(a, want) || carry != 0 {
			t.Errorf("somme = %v (carry=%d), attendu %v (carry=0)", a, carry, want)
		}
	})
	t.Run("PERF-GO-5 : [MaxUint64, MaxUint64, 0] + [1, 0] vaut [0, 0, 1], avec retenue finale 1", func(t *testing.T) {
		a := []uint64{^uint64(0), ^uint64(0), 0}
		carry := addBinaryLimbs(a, []uint64{1, 0})
		if want := []uint64{0, 0, 1}; !slices.Equal(a, want) || carry != 1 {
			t.Errorf("somme = %v (carry=%d), attendu %v (carry=1)", a, carry, want)
		}
	})
}

const identityRuns = 20

var identitySink *big.Int

// PERF-GO-11 : chaque nom d'algorithme aiguille vers sa propre fonction (empreinte d'allocations à n = 1023).
func TestPERFGO11_ChaqueNomAiguilleVersSaFonction(t *testing.T) {
	const n = 1023
	algos := []struct {
		name   string
		direct func(int) *big.Int
	}{{"iterative", iterative}, {"matrix", matrix}, {"fast", fast}}
	own := make([]float64, len(algos))
	for i, a := range algos {
		own[i] = testing.AllocsPerRun(identityRuns, func() { identitySink = a.direct(n) })
	}
	for i := range algos {
		for j := i + 1; j < len(algos); j++ {
			if own[i] == own[j] {
				t.Fatalf("%s(%d) et %s(%d) allouent tous deux %v fois : identité perdue", algos[i].name, n, algos[j].name, n, own[i])
			}
		}
	}
	for i, a := range algos {
		t.Run(fmt.Sprintf("PERF-GO-11 : Fib(%d, %q) exécute %s", n, a.name, a.name), func(t *testing.T) {
			got := testing.AllocsPerRun(identityRuns, func() {
				var err error
				if identitySink, err = Fib(n, a.name); err != nil {
					t.Fatalf("Fib(%d, %q) : %v", n, a.name, err)
				}
			})
			if got == own[i] {
				return
			}
			t.Errorf("Fib(%d, %q) alloue %v fois, attendu %v (%s)", n, a.name, got, own[i], a.name)
		})
	}
}

// PERF-GO-11, volet statique : garde AST de l'aiguillage et de l'indépendance des corps dans fib.go.
func TestPERFGO11_LAiguillageEtLesCorpsSeLisentDansLeTexte(t *testing.T) {
	algos := []string{"iterative", "matrix", "fast"}
	fset, funcs := fibFuncs(t)
	for _, name := range append([]string{"Fib", "FibList"}, algos...) {
		if funcs[name] == nil {
			t.Fatalf("fib.go ne déclare pas la fonction %s", name)
		}
	}

	t.Run("PERF-GO-11 : le switch algo de Fib a les cas iterative, matrix et fast, chacun réduit à return <nom>(n), nil", func(t *testing.T) {
		var switches []*ast.SwitchStmt
		ast.Inspect(funcs["Fib"].Body, func(node ast.Node) bool {
			if sw, ok := node.(*ast.SwitchStmt); ok && isIdent(sw.Tag, "algo") {
				switches = append(switches, sw)
			}
			return true
		})
		if len(switches) != 1 {
			t.Fatalf("Fib compte %d switch algo, attendu un seul", len(switches))
		}
		var cases []string
		for _, stmt := range switches[0].Body.List {
			clause := stmt.(*ast.CaseClause)
			where := fset.Position(clause.Pos())
			if clause.List == nil {
				for _, body := range clause.Body {
					ast.Inspect(body, func(node ast.Node) bool {
						if id, ok := node.(*ast.Ident); ok && slices.Contains(algos, id.Name) {
							t.Errorf("%s : la clause default nomme %s", fset.Position(id.Pos()), id.Name)
						}
						return true
					})
				}
				continue
			}
			lit, ok := clauseLiteral(clause)
			if !ok {
				t.Errorf("%s : clause invalide", where)
				continue
			}
			name, _ := strconv.Unquote(lit.Value)
			cases = append(cases, name)
			if !returnsOwnCall(clause.Body, name) {
				t.Errorf("%s : le cas %q n'est pas l'unique instruction `return %s(n), nil`", where, name, name)
			}
		}
		slices.Sort(cases)
		if want := []string{"fast", "iterative", "matrix"}; !slices.Equal(cases, want) {
			t.Errorf("cas du switch algo = %q, attendu %q", cases, want)
		}
	})

	t.Run("PERF-GO-11 : le corps de Fib nomme chaque algorithme une fois, ni Fib ni FibList, et ne masque ni ne réaffecte algo/n", func(t *testing.T) {
		watched := append([]string{"Fib", "FibList"}, algos...)
		params := map[string]*ast.Object{}
		for _, field := range funcs["Fib"].Type.Params.List {
			for _, id := range field.Names {
				if id.Name == "algo" || id.Name == "n" {
					params[id.Name] = id.Obj
				}
			}
		}
		for _, name := range []string{"algo", "n"} {
			if params[name] == nil {
				t.Fatalf("Fib n'a pas de paramètre %s résolu", name)
			}
		}
		flag := func(verb string, exprs ...ast.Expr) {
			for _, e := range exprs {
				if id, ok := ast.Unparen(e).(*ast.Ident); ok && params[id.Name] != nil {
					t.Errorf("%s : Fib %s %s", fset.Position(id.Pos()), verb, id.Name)
				}
			}
		}
		named := map[string][]string{}
		ast.Inspect(funcs["Fib"].Body, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.Ident:
				if slices.Contains(watched, node.Name) {
					named[node.Name] = append(named[node.Name], fset.Position(node.Pos()).String())
				}
				if obj, ok := params[node.Name]; ok && node.Obj != obj {
					t.Errorf("%s : %s masqué dans Fib", fset.Position(node.Pos()), node.Name)
				}
			case *ast.AssignStmt:
				flag("affecte", node.Lhs...)
			case *ast.IncDecStmt:
				flag("affecte", node.X)
			case *ast.RangeStmt:
				flag("affecte", node.Key, node.Value)
			case *ast.UnaryExpr:
				if node.Op == token.AND {
					flag("prend l'adresse de", node.X)
				}
			}
			return true
		})
		for _, name := range []string{"Fib", "FibList"} {
			if where := named[name]; len(where) > 0 {
				t.Errorf("Fib nomme %s : %s", name, strings.Join(where, ", "))
			}
		}
		for _, name := range algos {
			if where := named[name]; len(where) != 1 {
				t.Errorf("Fib nomme %s %d fois, attendu 1 : %s", name, len(where), strings.Join(where, ", "))
			}
		}
	})

	for _, name := range algos {
		t.Run(fmt.Sprintf("PERF-GO-11 : le corps de %s ne nomme ni les deux autres algorithmes, ni Fib, ni FibList", name), func(t *testing.T) {
			var forbidden []string
			for _, other := range append([]string{"Fib", "FibList"}, algos...) {
				if other != name {
					forbidden = append(forbidden, other)
				}
			}
			ast.Inspect(funcs[name].Body, func(node ast.Node) bool {
				if id, ok := node.(*ast.Ident); ok && slices.Contains(forbidden, id.Name) {
					t.Errorf("%s : %s nomme %s", fset.Position(id.Pos()), name, id.Name)
				}
				return true
			})
		})
	}
}

// PERF-GO-13 : la dernière étape de fast appelle Mul exactement une fois par parité.
func TestPERFGO13_LaDerniereEtapeDeFastCompteUnProduitParBranche(t *testing.T) {
	fset, funcs := fibFuncs(t)
	fn := funcs["fast"]
	if fn == nil {
		t.Fatal("fib.go ne déclare pas fast")
	}
	loop := slices.IndexFunc(fn.Body.List, func(stmt ast.Stmt) bool { _, ok := stmt.(*ast.ForStmt); return ok })
	if loop < 0 {
		t.Fatal("fast n'a plus de boucle for")
	}
	last := fn.Body.List[loop+1:]
	pos := slices.IndexFunc(last, func(stmt ast.Stmt) bool {
		cond, ok := stmt.(*ast.IfStmt)
		return ok && isParityTest(cond.Cond)
	})
	if pos < 0 {
		t.Fatal("fast n'a plus de `if n&1 == 0` après sa boucle")
	}
	parity := last[pos].(*ast.IfStmt)
	even := parity.Body
	if n := len(even.List); n == 0 {
		t.Fatal("branche paire vide")
	} else if _, ok := even.List[n-1].(*ast.ReturnStmt); !ok {
		t.Fatal("la branche paire ne finit pas par un return")
	}
	var before, oddCalls []string
	for _, stmt := range last[:pos] {
		before = append(before, mulCalls(fset, stmt)...)
	}
	if parity.Init != nil {
		before = append(before, mulCalls(fset, parity.Init)...)
	}
	evenCalls := mulCalls(fset, even)
	if parity.Else != nil {
		oddCalls = append(oddCalls, mulCalls(fset, parity.Else)...)
	}
	for _, stmt := range last[pos+1:] {
		oddCalls = append(oddCalls, mulCalls(fset, stmt)...)
	}
	for _, zone := range []struct {
		subject string
		calls   []string
		want    int
	}{
		{"avant le test de parité", before, 0},
		{"branche paire", evenCalls, 1},
		{"branche impaire", oddCalls, 1},
	} {
		t.Run(fmt.Sprintf("PERF-GO-13 : %s appelle Mul %d fois", zone.subject, zone.want), func(t *testing.T) {
			if len(zone.calls) != zone.want {
				t.Errorf("%s appelle Mul %d fois, attendu %d", zone.subject, len(zone.calls), zone.want)
			}
		})
	}
}

func mulCalls(fset *token.FileSet, root ast.Node) []string {
	var calls []string
	ast.Inspect(root, func(node ast.Node) bool {
		if call, ok := node.(*ast.CallExpr); ok {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Mul" {
				calls = append(calls, fset.Position(call.Pos()).String())
			}
		}
		return true
	})
	return calls
}

func fibFuncs(t *testing.T) (*token.FileSet, map[string]*ast.FuncDecl) {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "fib.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	funcs := map[string]*ast.FuncDecl{}
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil {
			funcs[fn.Name.Name] = fn
		}
	}
	return fset, funcs
}

func isIdent(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

func isIntLit(e ast.Expr, value string) bool {
	lit, ok := e.(*ast.BasicLit)
	return ok && lit.Kind == token.INT && lit.Value == value
}

func isParityTest(e ast.Expr) bool {
	eq, ok := e.(*ast.BinaryExpr)
	if !ok || eq.Op != token.EQL || !isIntLit(eq.Y, "0") {
		return false
	}
	and, ok := eq.X.(*ast.BinaryExpr)
	return ok && and.Op == token.AND && isIdent(and.X, "n") && isIntLit(and.Y, "1")
}

func clauseLiteral(clause *ast.CaseClause) (lit *ast.BasicLit, ok bool) {
	if len(clause.List) != 1 {
		return nil, false
	}
	lit, ok = clause.List[0].(*ast.BasicLit)
	return lit, ok && lit.Kind == token.STRING
}

func returnsOwnCall(body []ast.Stmt, name string) bool {
	if len(body) != 1 {
		return false
	}
	ret, ok := body[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 2 || !isIdent(ret.Results[1], "nil") {
		return false
	}
	call, ok := ret.Results[0].(*ast.CallExpr)
	return ok && isIdent(call.Fun, name) && len(call.Args) == 1 && isIdent(call.Args[0], "n") && !call.Ellipsis.IsValid()
}

// PERF-GO-15 : gardes anti-débordement entier (capacités binaires) et réutilisation des tampons dans fast/matrix.
func TestPERFGO15_CapacitesSansDebordementEtTamponsReutilises(t *testing.T) {
	t.Run("PERF-GO-15 : fibListLimbsCap ne déborde ni n'enroule sur grands indices", func(t *testing.T) {
		if got := fibListLimbsCap(0); got != 0 {
			t.Errorf("fibListLimbsCap(0) = %d, attendu 0", got)
		}
		if got := fibListLimbsCap(10_000); got < 548_000 {
			t.Errorf("fibListLimbsCap(10000) = %d, attendu >= 548000", got)
		}
		for _, bigN := range []int{300_000_000, 10_000_000_000, math.MaxInt} {
			if got := fibListLimbsCap(bigN); got <= 0 {
				t.Errorf("fibListLimbsCap(%d) = %d, attendu strictement positif", bigN, got)
			}
		}
		if got := fibListLimbsCap(math.MaxInt); got != math.MaxInt {
			t.Errorf("fibListLimbsCap(MaxInt) = %d, attendu saturation à MaxInt", got)
		}
	})

	t.Run("PERF-GO-15 : fibBinaryLimbCap et iterativeWordsCap ne débordent pas jusqu'à MaxInt", func(t *testing.T) {
		if got := fibBinaryLimbCap(10_000_000_000); got != 109_375_003 {
			t.Errorf("fibBinaryLimbCap(10B) = %d, attendu 109375003", got)
		}
		for _, bigN := range []int{0, 10_000, 100_000, 10_000_000_000, math.MaxInt - 2, math.MaxInt} {
			if got := fibBinaryLimbCap(bigN); got <= 0 {
				t.Errorf("fibBinaryLimbCap(%d) = %d, attendu > 0", bigN, got)
			}
			if got := iterativeWordsCap(bigN); got <= 0 {
				t.Errorf("iterativeWordsCap(%d) = %d, attendu > 0", bigN, got)
			}
		}
	})

	t.Run("PERF-GO-15 : réutilisation des tampons dans fast et matrix sous nttFrom", func(t *testing.T) {
		if got := testing.AllocsPerRun(identityRuns, func() { identitySink = fast(1023) }); got > 9 {
			t.Errorf("fast(1023) alloue %v fois, attendu <= 9", got)
		}
		if got := testing.AllocsPerRun(identityRuns, func() { identitySink = matrix(1023) }); got > 10 {
			t.Errorf("matrix(1023) alloue %v fois, attendu <= 10", got)
		}
	})
}

// PERF-GO-16 : garde mathématique, parallèle et AST du moteur NTT Montgomery 64 bits à 2 premiers + CRT 128 bits base 2^32.
func TestPERFGO16_MoteurNTT2PremiersBase32ParalleleEtDernierBit(t *testing.T) {
	t.Run("PERF-GO-16 : constantes 2 premiers, Montgomery, marge P1*P2 et CRT 128 bits exactes", func(t *testing.T) {
		if len(nttPrimes) != 2 {
			t.Fatalf("len(nttPrimes) = %d, attendu 2", len(nttPrimes))
		}
		r := new(big.Int).Lsh(big.NewInt(1), 64)
		r2 := new(big.Int).Lsh(big.NewInt(1), 128)
		wantTwoAdic := [2]int{57, 56}
		for i, pr := range nttPrimes {
			p := new(big.Int).SetUint64(pr.mod)
			if !p.ProbablyPrime(20) {
				t.Fatalf("P%d = %d n'est pas premier", i+1, pr.mod)
			}
			if pr.mod >= 1<<62 {
				t.Errorf("P%d >= 2^62 : 4*P déborderait uint64", i+1)
			}
			if tz := bits.TrailingZeros64(pr.mod - 1); tz != wantTwoAdic[i] {
				t.Errorf("P%d : 2-adicité = %d, attendu %d", i+1, tz, wantTwoAdic[i])
			}
			if pr.mod2 != 2*pr.mod {
				t.Errorf("P%d : mod2 incohérent", i+1)
			}
			if pr.mod*pr.negInv != ^uint64(0) {
				t.Errorf("P%d : P*negInv = %#x, attendu 0xffffffffffffffff", i+1, pr.mod*pr.negInv)
			}
			if got := new(big.Int).Mod(r, p).Uint64(); got != pr.oneMont {
				t.Errorf("P%d : oneMont = %d, attendu %d", i+1, pr.oneMont, got)
			}
			if got := new(big.Int).Mod(r2, p).Uint64(); got != pr.r2 {
				t.Errorf("P%d : r2 = %d, attendu %d", i+1, pr.r2, got)
			}
			gMont := montMulStrict(pr.primRoot, pr.r2, pr.mod, pr.negInv)
			halfPow := pr.montPow(gMont, (pr.mod-1)/2)
			if halfStd := montMulStrict(halfPow, 1, pr.mod, pr.negInv); halfStd != pr.mod-1 {
				t.Errorf("P%d : g^((P-1)/2) = %d, attendu P-1", i+1, halfStd)
			}
			ensureRoots(i)
			w28, w28Inv := nttFwdRoot[i][28], nttInvRoot[i][28]
			if half28 := montMulStrict(pr.montPow(w28, 1<<27), 1, pr.mod, pr.negInv); half28 != pr.mod-1 {
				t.Errorf("P%d : w28^(2^27) != P-1", i+1)
			}
			if full28 := pr.montPow(w28, 1<<28); full28 != pr.oneMont {
				t.Errorf("P%d : w28^(2^28) != oneMont", i+1)
			}
			if prodInv := montMulStrict(w28, w28Inv, pr.mod, pr.negInv); prodInv != pr.oneMont {
				t.Errorf("P%d : w28*w28Inv != oneMont", i+1)
			}
		}
		if !(base32 < nttP2 && nttP2 < nttP1 && nttP1 < 3*nttP2) {
			t.Errorf("préconditions de réduction CRT violées : P1=%d P2=%d", nttP1, nttP2)
		}
		p1 := new(big.Int).SetUint64(nttP1)
		p2 := new(big.Int).SetUint64(nttP2)
		p1p2 := new(big.Int).Mul(p1, p2)
		// Borne de convolution à F(10^10) en base 2^32 : 2^28 * (2^32)^2 = 2^92; marge exigée > 10^9.
		maxConv := new(big.Int).Lsh(big.NewInt(1), 92)
		margin := new(big.Int).Quo(p1p2, maxConv)
		if margin.Cmp(big.NewInt(1_000_000_000)) <= 0 {
			t.Errorf("marge P1*P2 / 2^92 = %v, attendu > 10^9", margin)
		}
		inv12 := new(big.Int).ModInverse(p1, p2)
		if got := new(big.Int).Mod(new(big.Int).Mul(inv12, r), p2).Uint64(); got != crtInvP1ModP2Mont {
			t.Errorf("crtInvP1ModP2Mont = %d, attendu %d", crtInvP1ModP2Mont, got)
		}
	})

	t.Run("PERF-GO-16 : mulNTT et squareNTT parallèles base 2^32 (32K et 64K, stage >= nttSmallMaxStages) sur opérandes saturés", func(t *testing.T) {
		for _, L := range []int{9000, 17000} {
			allMax32 := make([]uint64, L)
			for i := range allMax32 {
				allMax32[i] = mask32
			}
			// (B^L - 1)^2 = B^(2L) - 2*B^L + 1
			for _, tc := range []struct {
				name string
				res  []uint64
			}{
				{"squareNTT", squareNTT(allMax32)},
				{"mulNTT", mulNTT(allMax32, allMax32)},
			} {
				got := tc.res
				if len(got) != 2*L || got[0] != 1 || got[L] != mask32-1 {
					t.Fatalf("%s(B^%d - 1) mal formé : len=%d got[0]=%d got[%d]=%d", tc.name, L, len(got), got[0], L, got[L])
				}
				for i := 1; i < L; i++ {
					if got[i] != 0 {
						t.Fatalf("%s(L=%d)[%d] = %d, attendu 0", tc.name, L, i, got[i])
					}
				}
				for i := L + 1; i < 2*L; i++ {
					if got[i] != mask32 {
						t.Fatalf("%s(L=%d)[%d] = %d, attendu %d", tc.name, L, i, got[i], mask32)
					}
				}
			}
		}
	})

	t.Run("PERF-GO-16 : continuité exacte à travers la frontière nttFrom (fast, matrix, FibPair et récurrence)", func(t *testing.T) {
		prev, err := Fib(nttFrom-1, "fast")
		if err != nil {
			t.Fatal(err)
		}
		at, err := Fib(nttFrom, "fast")
		if err != nil {
			t.Fatal(err)
		}
		next, err := Fib(nttFrom+1, "fast")
		if err != nil {
			t.Fatal(err)
		}
		if sum := new(big.Int).Add(prev, at); sum.Cmp(next) != 0 {
			t.Fatal("récurrence F(nttFrom-1) + F(nttFrom) == F(nttFrom+1) violée")
		}
		for _, tc := range []struct {
			n    int
			want *big.Int
		}{{nttFrom - 1, prev}, {nttFrom, at}, {nttFrom + 1, next}} {
			m, err := Fib(tc.n, "matrix")
			if err != nil {
				t.Fatal(err)
			}
			if m.Cmp(tc.want) != 0 {
				t.Fatalf("Fib(%d, matrix) != Fib(%d, fast)", tc.n, tc.n)
			}
		}
		pa, pb, err := FibPair(nttFrom)
		if err != nil {
			t.Fatal(err)
		}
		if pa.Cmp(at) != 0 || pb.Cmp(next) != 0 {
			t.Fatal("FibPair(nttFrom) diffère de (F(nttFrom), F(nttFrom+1))")
		}
	})

	t.Run("PERF-GO-16 : dernier bit de fastLimbs et matrixLimbs en un seul produit NTT par parité", func(t *testing.T) {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, "ntt.go", nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		funcs := map[string]*ast.FuncDecl{}
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil {
				funcs[fn.Name.Name] = fn
			}
		}
		countCalls := func(root ast.Node, target string) int {
			count := 0
			ast.Inspect(root, func(node ast.Node) bool {
				if call, ok := node.(*ast.CallExpr); ok {
					if id, ok := call.Fun.(*ast.Ident); ok && id.Name == target {
						count++
					}
				}
				return true
			})
			return count
		}
		for _, fnName := range []string{"fastLimbs", "matrixLimbs"} {
			fn := funcs[fnName]
			if fn == nil {
				t.Fatalf("ntt.go ne déclare pas %s", fnName)
			}
			loop := slices.IndexFunc(fn.Body.List, func(stmt ast.Stmt) bool { _, ok := stmt.(*ast.ForStmt); return ok })
			if loop < 0 {
				t.Fatalf("%s n'a pas de boucle for", fnName)
			}
			last := fn.Body.List[loop+1:]
			pos := slices.IndexFunc(last, func(stmt ast.Stmt) bool {
				cond, ok := stmt.(*ast.IfStmt)
				return ok && isParityTest(cond.Cond)
			})
			if pos < 0 {
				t.Fatalf("%s n'a pas de `if n&1 == 0` après sa boucle", fnName)
			}
			parity := last[pos].(*ast.IfStmt)
			even := parity.Body
			if k := len(even.List); k == 0 {
				t.Fatalf("%s : branche paire vide", fnName)
			} else if _, ok := even.List[k-1].(*ast.ReturnStmt); !ok {
				t.Fatalf("%s : la branche paire ne finit pas par un return", fnName)
			}
			for _, stmt := range last[:pos] {
				if m, s := countCalls(stmt, "mulNTT"), countCalls(stmt, "squareNTT"); m != 0 || s != 0 {
					t.Errorf("%s avant le test de parité : mulNTT=%d squareNTT=%d", fnName, m, s)
				}
			}
			if evenMul, evenSq := countCalls(even, "mulNTT"), countCalls(even, "squareNTT"); evenMul != 1 || evenSq != 0 {
				t.Errorf("%s branche paire : mulNTT=%d squareNTT=%d, attendu 1 et 0", fnName, evenMul, evenSq)
			}
			oddMul, oddSq := 0, 0
			if parity.Else != nil {
				oddMul += countCalls(parity.Else, "mulNTT")
				oddSq += countCalls(parity.Else, "squareNTT")
			}
			for _, stmt := range last[pos+1:] {
				oddMul += countCalls(stmt, "mulNTT")
				oddSq += countCalls(stmt, "squareNTT")
			}
			if oddMul != 1 || oddSq != 0 {
				t.Errorf("%s branche impaire : mulNTT=%d squareNTT=%d, attendu 1 et 0", fnName, oddMul, oddSq)
			}
		}
	})

	t.Run("PERF-GO-16 : appels concurrents à fastNTT et matrixNTT sans course de données", func(t *testing.T) {
		want := fastNTT(200_000)
		var wg sync.WaitGroup
		errs := make(chan error, 4)
		for _, fn := range []func(int) *big.Int{fastNTT, matrixNTT, fastNTT, matrixNTT} {
			wg.Add(1)
			go func(f func(int) *big.Int) {
				defer wg.Done()
				if got := f(200_000); got.Cmp(want) != 0 {
					errs <- fmt.Errorf("résultat NTT concurrent divergent")
				}
			}(fn)
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Error(err)
		}
	})
}

// PERF-GO-22 : vérifications internes des briques arithmétiques de exp.go (pow10U128, u128DivMod, div5by3, pow5FP191).
func TestPERFGO22_PrimitivesArithmetiquesExp(t *testing.T) {
	t.Run("PERF-GO-22 : pow10U128 vaut exactement 10^0 .. 10^38", func(t *testing.T) {
		ten := big.NewInt(10)
		cur := big.NewInt(1)
		for i := range pow10U128 {
			if u128ToBig(pow10U128[i]).Cmp(cur) != 0 {
				t.Fatalf("pow10U128[%d] diffère de 10^%d", i, i)
			}
			cur.Mul(cur, ten)
		}
	})

	t.Run("PERF-GO-22 : u128DivMod concorde avec big.Int.QuoRem sur les cas limites", func(t *testing.T) {
		pairs := [][2]u128{
			{{hi: 0, lo: 0}, {hi: 0, lo: 1}},
			{{hi: ^uint64(0), lo: ^uint64(0)}, {hi: 1 << 63, lo: 0}},
			{{hi: ^uint64(0), lo: ^uint64(0)}, {hi: 1 << 63, lo: ^uint64(0)}},
			{{hi: ^uint64(0), lo: ^uint64(0)}, {hi: 1, lo: ^uint64(0)}},
			{{hi: ^uint64(0), lo: ^uint64(0)}, {hi: 0, lo: ^uint64(0)}},
			{{hi: 0x123456789abcdef0, lo: 0xfedcba9876543210}, pow10U128[25]},
			{pow10U128[38], pow10U128[37]},
			{pow10U128[37], pow10U128[38]},
		}
		for _, p := range pairs {
			q, r := u128DivMod(p[0], p[1])
			wantQ, wantR := new(big.Int).QuoRem(u128ToBig(p[0]), u128ToBig(p[1]), new(big.Int))
			if u128ToBig(q).Cmp(wantQ) != 0 || u128ToBig(r).Cmp(wantR) != 0 {
				t.Fatalf("u128DivMod(%x, %x) = (%x, %x), attendu (%x, %x)", p[0], p[1], q, r, wantQ, wantR)
			}
		}
	})

	t.Run("PERF-GO-22 : pow5FP191 encadre exactement 5^k (lo*2^exp <= 5^k <= hi*2^exp)", func(t *testing.T) {
		five := big.NewInt(5)
		checkK := func(k uint32) {
			fp := pow5FP191(k)
			if fp.lo[2] < 1<<62 || fp.lo[2] >= 1<<63 {
				t.Fatalf("k=%d : lo non normalisé sur 191 bits : %x", k, fp.lo[2])
			}
			exact := new(big.Int).Exp(five, big.NewInt(int64(k)), nil)
			loBig := wordsToBigInt(fp.lo[:], BitLenWords(fp.lo[:]))
			hiBig := wordsToBigInt(fp.hi[:], BitLenWords(fp.hi[:]))
			if fp.exp >= 0 {
				loBig.Lsh(loBig, uint(fp.exp))
				hiBig.Lsh(hiBig, uint(fp.exp))
				if loBig.Cmp(exact) > 0 || exact.Cmp(hiBig) > 0 {
					t.Fatalf("k=%d : encadrement 5^k violé", k)
				}
			} else {
				scaled := new(big.Int).Lsh(exact, uint(-fp.exp))
				if loBig.Cmp(scaled) > 0 || scaled.Cmp(hiBig) > 0 {
					t.Fatalf("k=%d : encadrement 5^k (exp<0) violé", k)
				}
			}
		}
		for k := uint32(1); k <= 200; k++ {
			checkK(k)
		}
		for _, k := range []uint32{255, 256, 257, 1000, 2089, 5000} {
			checkK(k)
		}
	})

	t.Run("PERF-GO-22 : div5by3 concorde avec big.Int.QuoRem (lz=0, lz=1, reste nul et non nul)", func(t *testing.T) {
		words5ToBig := func(w [5]uint64) *big.Int { return wordsToBigInt(w[:], BitLenWords(w[:])) }
		words3ToBig := func(w [3]uint64) *big.Int { return wordsToBigInt(w[:], BitLenWords(w[:])) }
		dens := [][3]uint64{
			{0x123456789abcdef1, 0xfedcba9876543210, 1 << 62},            // lz = 1
			{^uint64(0), ^uint64(0), (1 << 63) - 1},                      // lz = 1 max
			{0x0000000000000001, 0x0000000000000000, 1 << 63},            // lz = 0 min
			{^uint64(0), ^uint64(0), ^uint64(0)},                         // lz = 0 max
			{0xaaaaaaaaaaaaaaaa, 0x5555555555555555, 0xc000000000000001}, // lz = 0
		}
		nums := [][5]uint64{
			{0, 0, 0, 0, 0},
			{1, 2, 3, 4, 1 << 30},
			{^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0), (1 << 37) - 1},
			{0x1111111111111111, 0x2222222222222222, 0x3333333333333333, 0x4444444444444444, 0x55555555},
		}
		for _, den := range dens {
			denBig := words3ToBig(den)
			// Aussi tester un multiple exact.
			exactMul := new(big.Int).Mul(denBig, u128ToBig(u128{hi: 0x12345678, lo: 0x9abcdef012345678}))
			var exactArr [5]uint64
			copyBigToLimbs(exactArr[:], exactMul)
			for _, num := range append(nums, exactArr) {
				q, hasRem := div5by3(num, den)
				wantQ, wantR := new(big.Int).QuoRem(words5ToBig(num), denBig, new(big.Int))
				if u128ToBig(q).Cmp(wantQ) != 0 || hasRem != (wantR.Sign() != 0) {
					t.Fatalf("div5by3 diverge : got=(%x, %v) want=(%x, %v)", q, hasRem, wantQ, wantR.Sign() != 0)
				}
			}
		}
	})
}
