// Tests de garde de la CLI binaire « FIBC » v1 et format exponentiel O(1).
package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"fib"
)

type writeCounter struct{ chunks [][]byte }

func (w *writeCounter) Write(p []byte) (int, error) {
	w.chunks = append(w.chunks, slices.Clone(p))
	return len(p), nil
}

func (w *writeCounter) size() int {
	n := 0
	for _, chunk := range w.chunks {
		n += len(chunk)
	}
	return n
}

func (w *writeCounter) bytes() []byte {
	out := make([]byte, 0, w.size())
	for _, chunk := range w.chunks {
		out = append(out, chunk...)
	}
	return out
}

func (w *writeCounter) text() string {
	return string(w.bytes())
}

const minBlock = 32 << 10

// PERF-GO-6 : garde de l'écriture tamponnée (64 Kio) sur --list 10000 en binaire FIBC et en --exp.
func TestPERFGO6_ListeEcriteParBlocs(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"bin", []string{"--list", "10000"}},
		{"exp", []string{"--list", "--exp", "10000"}},
	} {
		t.Run(fmt.Sprintf("PERF-GO-6 : %s écrit sur stdout par blocs d'au moins %d octets", tc.name, minBlock), func(t *testing.T) {
			var w writeCounter
			if code := run(tc.args, &w, io.Discard, fib.Fib); code != 0 {
				t.Fatalf("run %v rend %d, attendu 0", tc.args, code)
			}
			size := w.size()
			if size == 0 {
				t.Fatalf("run %v n'écrit aucun octet sur stdout", tc.args)
			}
			maxCalls := (size + minBlock - 1) / minBlock
			if calls := len(w.chunks); calls > maxCalls {
				t.Errorf("%v fait %d appels à Write pour %d octets, attendu %d au plus", tc.args, calls, size, maxCalls)
			}
			if tc.name == "bin" {
				frames, err := fib.DecodeFIBCStream(bytes.NewReader(w.bytes()))
				if err != nil || len(frames) != 10001 {
					t.Fatalf("décodage FIBC --list 10000 : len=%d err=%v", len(frames), err)
				}
			}
		})
	}
}

// PERF-GO-7 : aucune initialisation au chargement dans fib ni dans fib/cmd/fib.
func TestPERFGO7_LeDemarrageNInitialiseRien(t *testing.T) {
	if testing.CoverMode() != "" {
		t.Skip("PERF-GO-7 saute sous couverture")
	}
	t.Run("PERF-GO-7 : le chargement de fib et de la commande n'exécute aucune initialisation", func(t *testing.T) {
		cmd := exec.Command(os.Args[0], "-test.run=^$")
		cmd.Env = append(os.Environ(), "GODEBUG=inittrace=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		traced := false
		for line := range strings.Lines(string(out)) {
			traced = traced || strings.HasPrefix(line, "init ")
			if strings.HasPrefix(line, "init fib ") || strings.HasPrefix(line, "init fib/cmd/fib ") {
				t.Errorf("initialisation au chargement : %s", strings.TrimSpace(line))
			}
		}
		if !traced {
			t.Fatalf("aucune ligne « init » : GODEBUG=inittrace=1 est sans effet\n%s", out)
		}
	})
}

// PERF-GO-8 : aucune dépendance regexp dans la commande.
func TestPERFGO8_LaCommandeNImporteAucuneRegexp(t *testing.T) {
	t.Run("PERF-GO-8 : go list -deps ne contient aucun paquet regexp", func(t *testing.T) {
		out, err := exec.Command("go", "list", "-deps", ".").Output()
		if err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				err = fmt.Errorf("%w\n%s", err, exit.Stderr)
			}
			t.Fatalf("go list -deps . : %v", err)
		}
		deps := strings.Fields(string(out))
		if !slices.Contains(deps, "fib") {
			t.Fatalf("go list -deps . ne liste pas fib : %q", deps)
		}
		for _, dep := range deps {
			if dep == "regexp" || strings.HasPrefix(dep, "regexp/") {
				t.Errorf("la commande dépend de %s", dep)
			}
		}
	})
}

// PERF-GO-9 : une discordance sous --algo all rend 3, sans stdout ni durée.
func TestPERFGO9_UneDiscordanceRend3SansStdoutNiDuree(t *testing.T) {
	for _, bad := range comparison {
		t.Run(fmt.Sprintf("PERF-GO-9 : si %s diffère des deux autres, --time --algo all 10 rend 3, sans stdout ni durée", bad), func(t *testing.T) {
			term := func(n int, algo string) (*big.Int, error) {
				v, err := fib.Fib(n, algo)
				if err != nil || algo != bad {
					return v, err
				}
				return new(big.Int).Add(v, big.NewInt(1)), nil
			}
			var stdout, stderr writeCounter
			if code := run([]string{"--time", "--algo", "all", "10"}, &stdout, &stderr, term); code != 3 {
				t.Errorf("code = %d, attendu 3", code)
			}
			if len(stdout.chunks) != 0 {
				t.Errorf("stdout reçoit %d appels à Write, attendu 0", len(stdout.chunks))
			}
			if len(stderr.chunks) != 1 {
				t.Fatalf("stderr reçoit %d appels à Write, attendu 1 : %q", len(stderr.chunks), stderr.text())
			}
			line := stderr.text()
			if !strings.HasPrefix(line, "fib: ") || strings.Count(line, "\n") != 1 || !strings.HasSuffix(line, "\n") || strings.Contains(line, " ms") || !isStrictASCII(line) {
				t.Errorf("stderr invalide : %q", line)
			}
		})
	}
}

// PERF-GO-10 : l'algorithme nommé par --time est celui qui a calculé, de 10 à maxTerm.
func TestPERFGO10_LAlgorithmeNommeEstCeluiQuiCalcule(t *testing.T) {
	for _, n := range []int{10, maxTerm} {
		for _, c := range []struct {
			options []string
			algos   []string
		}{
			{nil, []string{"fast"}},
			{[]string{"--algo", "iterative"}, []string{"iterative"}},
			{[]string{"--algo", "matrix"}, []string{"matrix"}},
			{[]string{"--algo", "all"}, []string{"fast", "iterative", "matrix"}},
		} {
			args := append(append([]string{"--time"}, c.options...), strconv.Itoa(n))
			t.Run(fmt.Sprintf("PERF-GO-10 : %s exécute %s", strings.Join(args, " "), strings.Join(c.algos, " puis ")), func(t *testing.T) {
				var called []string
				term := func(_ int, algo string) (*big.Int, error) {
					called = append(called, algo)
					return big.NewInt(1), nil
				}
				var stdout, stderr writeCounter
				if code := run(args, &stdout, &stderr, term); code != 0 {
					t.Fatalf("run %v rend %d, attendu 0", args, code)
				}
				frames, err := fib.DecodeFIBCStream(bytes.NewReader(stdout.bytes()))
				if err != nil || len(frames) != 1 || frames[0].N != uint64(n) || frames[0].BitLen != 1 {
					t.Fatalf("stdout FIBC inattendu : frames=%+v err=%v", frames, err)
				}
				var named []string
				for line := range strings.Lines(stderr.text()) {
					algo, _, _ := strings.Cut(line, " ")
					named = append(named, algo)
				}
				if !slices.Equal(named, c.algos) || !slices.Equal(called, named) {
					t.Errorf("called=%q named=%q, attendu %q", called, named, c.algos)
				}
			})
		}
	}
}

const (
	sleepSpan  = 20 * time.Millisecond
	roundHalf  = 0.0005
	floatSlack = 1e-9
)

// PERF-GO-12 : --time mesure réellement la durée de calcul.
func TestPERFGO12_LaDureeEstMesuree(t *testing.T) {
	ms := func(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
	for _, slow := range comparison {
		t.Run(fmt.Sprintf("PERF-GO-12 : si %s dort %d ms, sa ligne de durée le couvre", slow, sleepSpan.Milliseconds()), func(t *testing.T) {
			var slept time.Duration
			term := func(n int, algo string) (*big.Int, error) {
				if algo == slow {
					begin := time.Now()
					time.Sleep(sleepSpan)
					slept = time.Since(begin)
				}
				return fib.Fib(n, algo)
			}
			var stderr writeCounter
			begin := time.Now()
			code := run([]string{"--time", "--algo", "all", "10"}, io.Discard, &stderr, term)
			wall := time.Since(begin)
			if code != 0 {
				t.Fatalf("code = %d, attendu 0", code)
			}
			if slept < sleepSpan/2 {
				t.Fatalf("sommeil insuffisant : %v", slept)
			}
			var names []string
			var slowMs, total float64
			for line := range strings.Lines(stderr.text()) {
				fields := strings.Fields(line)
				if len(fields) != 3 || fields[2] != "ms" {
					t.Fatalf("ligne de durée illisible : %q", line)
				}
				d, err := strconv.ParseFloat(fields[1], 64)
				if err != nil {
					t.Fatalf("durée illisible : %q (%v)", line, err)
				}
				names = append(names, fields[0])
				total += d
				if fields[0] == slow {
					slowMs = d
				}
			}
			if !slices.Equal(names, comparison) {
				t.Fatalf("noms = %q, attendu %q", names, comparison)
			}
			if slowMs+roundHalf+floatSlack < ms(slept) {
				t.Errorf("ligne de %s = %.3f ms < sommeil %.3f ms", slow, slowMs, ms(slept))
			}
			if limit := ms(wall) + 3*roundHalf + floatSlack; total > limit {
				t.Errorf("somme %.3f ms > mur %.3f ms", total, ms(wall))
			}
		})
	}
}

func isStrictASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b != '\n' && (b < 0x20 || b > 0x7e) {
			return false
		}
	}
	return true
}

// PERF-GO-17 : bornes maxTerm=10B, maxList=100K, usage exact, --precision, plages A..B et listes n1,n2,...
func TestPERFGO17_BornesGrammaireEtRejets(t *testing.T) {
	if maxTerm != 10_000_000_000 || maxList != 100_000 {
		t.Fatalf("bornes inattendues : maxTerm=%d maxList=%d", maxTerm, maxList)
	}

	t.Run("PERF-GO-17 : --help et -h partout écrivent USAGE exact et sortent en 0", func(t *testing.T) {
		wantUsage := "usage: fib [--algo iterative|matrix|fast|all] [--format bin|exp|none] [--exp] [--precision P] [--time] N\n" +
			"       fib --list [--format bin|exp|none] [--exp] [--precision P] [--time] N|A..B|n1,n2,...\n" +
			"       fib --help\n"
		for _, args := range [][]string{{"--help"}, {"-h"}, {"--algo", "--help"}, {"--precision", "-h"}, {"--bogus", "--help"}} {
			var stdout, stderr writeCounter
			if code := run(args, &stdout, &stderr, fib.Fib); code != 0 {
				t.Errorf("run(%v) = %d, attendu 0", args, code)
			}
			if stdout.text() != wantUsage || stderr.size() != 0 {
				t.Errorf("run(%v) : stdout=%q stderr=%q", args, stdout.text(), stderr.text())
			}
		}
	})

	t.Run("PERF-GO-17 : parse accepte les bornes et la précédence --exp / --format", func(t *testing.T) {
		if o, err := parse([]string{"10000000000"}); err != nil || o.n != maxTerm || o.format != formatBin || o.precision != 7 {
			t.Fatalf("parse(10B) = (%+v, %v)", o, err)
		}
		if o, err := parse([]string{strings.Repeat("0", 5000) + "5"}); err != nil || o.n != 5 {
			t.Fatalf("parse(0*5000+5) = (%+v, %v)", o, err)
		}
		if o, err := parse([]string{"--list", "100000"}); err != nil || o.start != 0 || o.end != 100_000 {
			t.Fatalf("parse(--list 100000) = (%+v, %v)", o, err)
		}
		if o, err := parse([]string{"--list", "9999900000..10000000000"}); err != nil || o.start != 9_999_900_000 || o.end != 10_000_000_000 {
			t.Fatalf("parse(--list A..B) = (%+v, %v)", o, err)
		}
		if o, err := parse([]string{"--list", "0,10,10000000000"}); err != nil || !slices.Equal(o.indices, []int{0, 10, maxTerm}) {
			t.Fatalf("parse(--list n1,n2,n3) = (%+v, %v)", o, err)
		}
		maxArb := strings.TrimSuffix(strings.Repeat("0,", maxList+1), ",")
		if o, err := parse([]string{"--list", maxArb}); err != nil || len(o.indices) != maxList+1 {
			t.Fatalf("parse(--list %d indices) = (len=%d, %v)", maxList+1, len(o.indices), err)
		}
		if o, err := parse([]string{"--exp", "--format", "bin", "5"}); err != nil || o.format != formatBin {
			t.Fatalf("--exp puis --format bin : format=%v err=%v", o.format, err)
		}
		if o, err := parse([]string{"--format=none", "--exp", "--precision=34", "5"}); err != nil || o.format != formatExp || o.precision != 34 {
			t.Fatalf("--format=none --exp --precision=34 : %+v err=%v", o, err)
		}
		if o, err := parse([]string{"--exp", "--format=none", "--precision", "01", "5"}); err != nil || o.format != formatNone || o.precision != 1 {
			t.Fatalf("--exp --format=none --precision 01 : %+v err=%v", o, err)
		}
	})

	t.Run("PERF-GO-17 : rejets sortent en 2, stdout vide, une ligne stderr strict ASCII", func(t *testing.T) {
		badArgs := [][]string{
			{"10000000001"},
			{strings.Repeat("0", 5000) + "10000000001"},
			{"99999999999999999999"},
			{"--list", "100001"},
			{"--list", "10..5"},
			{"--list", "0..100001"},
			{"--list", "1..2..3"},
			{"--list", "1...2"},
			{"--list", "..5"},
			{"--list", "5.."},
			{"--list", "1,"},
			{"--list", ",1"},
			{"--list", "1,,2"},
			{"--list", "1,10000000001"},
			{"--list", strings.TrimSuffix(strings.Repeat("0,", maxList+2), ",")},
			{"--list", "--algo", "fast", "5"},
			{"--precision", "0", "5"},
			{"--precision", "35", "5"},
			{"--precision", "abc", "5"},
			{"--precision", "+7", "5"},
			{"--precision"},
			{"--format", "dec", "5"},
			{"--format"},
			{"--exp=1", "5"},
			{"--list=1", "5"},
			{"--time=1", "5"},
			{"--algo=bogus", "5"},
			{"--option-inconnue", "5"},
			{},
			{"1", "2"},
		}
		for _, args := range badArgs {
			var stdout, stderr writeCounter
			code := run(args, &stdout, &stderr, fib.Fib)
			if code != 2 {
				t.Errorf("run(%v) = %d, attendu 2", args, code)
			}
			if stdout.size() != 0 {
				t.Errorf("run(%v) écrit sur stdout : %q", args, stdout.bytes())
			}
			errText := stderr.text()
			if !strings.HasPrefix(errText, "fib: ") || strings.Count(errText, "\n") != 1 || !strings.HasSuffix(errText, "\n") || !isStrictASCII(errText) {
				t.Errorf("run(%v) stderr invalide : %q", args, errText)
			}
		}
	})
}

type failingWriter struct{ err error }

func (w failingWriter) Write(_ []byte) (int, error) { return 0, w.err }

// PERF-GO-18 : garde des formats bin/exp/none, plages A..B, listes n1,n2,... et erreurs I/O ASCII.
func TestPERFGO18_FormatsListesEtErreurIO(t *testing.T) {
	t.Run("PERF-GO-18 : --exp, --precision et --format none sur terme unique", func(t *testing.T) {
		var stdout, stderr writeCounter
		if code := run([]string{"--exp", "--precision", "7", "1000000"}, &stdout, &stderr, fib.Fib); code != 0 {
			t.Fatalf("code = %d stderr=%q", code, stderr.text())
		}
		if stdout.text() != "1.953282e+208987\n" {
			t.Errorf("stdout = %q, attendu 1.953282e+208987\\n", stdout.text())
		}

		var outNone, errNone writeCounter
		if code := run([]string{"--format", "none", "--time", "100"}, &outNone, &errNone, fib.Fib); code != 0 {
			t.Fatalf("code = %d stderr=%q", code, errNone.text())
		}
		if outNone.size() != 0 || !strings.HasPrefix(errNone.text(), "fast ") {
			t.Errorf("--format none --time : stdout=%d stderr=%q", outNone.size(), errNone.text())
		}
	})

	t.Run("PERF-GO-18 : --list A..B (--time iterative) et --list n1,n2,... (--time fast) en bin, exp et none", func(t *testing.T) {
		var outRange, errRange writeCounter
		if code := run([]string{"--list", "--exp", "--precision", "1", "--time", "8..11"}, &outRange, &errRange, fib.Fib); code != 0 {
			t.Fatalf("code = %d stderr=%q", code, errRange.text())
		}
		// F(8)=21 -> 2e+01, F(9)=34 -> 3e+01, F(10)=55 -> 6e+01 (half-to-even), F(11)=89 -> 9e+01
		wantRange := "2e+01\n3e+01\n6e+01\n9e+01\n"
		if outRange.text() != wantRange {
			t.Errorf("--list --exp --precision 1 8..11 = %q, attendu %q", outRange.text(), wantRange)
		}
		if !strings.HasPrefix(errRange.text(), "iterative ") {
			t.Errorf("--list 8..11 --time stderr = %q, attendu iterative ...", errRange.text())
		}

		var outArb, errArb writeCounter
		if code := run([]string{"--list", "--time", "0,10,5"}, &outArb, &errArb, fib.Fib); code != 0 {
			t.Fatalf("code = %d stderr=%q", code, errArb.text())
		}
		frames, err := fib.DecodeFIBCStream(bytes.NewReader(outArb.bytes()))
		if err != nil || len(frames) != 3 {
			t.Fatalf("FIBC --list 0,10,5 : len=%d err=%v", len(frames), err)
		}
		wantPairs := [][2]uint64{{0, 0}, {10, 55}, {5, 5}}
		for i, wp := range wantPairs {
			if frames[i].N != wp[0] || frames[i].BigInt().Uint64() != wp[1] {
				t.Errorf("frame[%d] = (n=%d, val=%v), attendu %v", i, frames[i].N, frames[i].BigInt(), wp)
			}
		}
		if !strings.HasPrefix(errArb.text(), "fast ") {
			t.Errorf("--list 0,10,5 --time stderr = %q, attendu fast ...", errArb.text())
		}

		var outListNone, errListNone writeCounter
		if code := run([]string{"--list", "--format", "none", "--time", "0..50"}, &outListNone, &errListNone, fib.Fib); code != 0 {
			t.Fatalf("code = %d", code)
		}
		if outListNone.size() != 0 || !strings.HasPrefix(errListNone.text(), "iterative ") {
			t.Errorf("--list --format none : stdout=%d stderr=%q", outListNone.size(), errListNone.text())
		}
	})

	t.Run("PERF-GO-18 : erreur d'écriture stdout accentuée rend code 1 et ligne stderr strict ASCII", func(t *testing.T) {
		for _, args := range [][]string{{"10"}, {"--exp", "10"}, {"--list", "10"}, {"--list", "0,10"}, {"--help"}} {
			var stderr writeCounter
			code := run(args, failingWriter{err: errors.New("accès refusé")}, &stderr, fib.Fib)
			if code != 1 {
				t.Errorf("run(%v) sur stdout défaillant = %d, attendu 1", args, code)
			}
			errText := stderr.text()
			if !strings.HasPrefix(errText, "fib: ") || !isStrictASCII(errText) {
				t.Errorf("run(%v) stderr après erreur I/O invalide : %q", args, errText)
			}
		}
	})
}

type slowStreamWriter struct {
	start      time.Time
	firstWrite time.Duration
	writeSlept time.Duration
	sleptOnce  bool
}

func (w *slowStreamWriter) Write(p []byte) (int, error) {
	if !w.sleptOnce {
		w.sleptOnce = true
		w.firstWrite = time.Since(w.start)
		begin := time.Now()
		time.Sleep(sleepSpan)
		w.writeSlept = time.Since(begin)
	}
	return len(p), nil
}

// PERF-GO-20 : --time sur terme unique couvre le calcul mais exclut l'écriture FIBC ou --exp.
func TestPERFGO20_FenetreTimeExclutSortieTermeUnique(t *testing.T) {
	ms := func(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"bin", []string{"--time", "100"}},
		{"exp", []string{"--time", "--exp", "100"}},
	} {
		t.Run(fmt.Sprintf("PERF-GO-20 : --time (%s) exclut le temps d'écriture stdout", tc.name), func(t *testing.T) {
			var calcSlept time.Duration
			spy := func(n int, algo string) (*big.Int, error) {
				begin := time.Now()
				time.Sleep(sleepSpan)
				calcSlept = time.Since(begin)
				return fib.Fib(n, algo)
			}
			t0 := time.Now()
			sw := &slowStreamWriter{start: t0}
			var stderr writeCounter
			if code := run(tc.args, sw, &stderr, spy); code != 0 {
				t.Fatalf("code = %d", code)
			}
			if calcSlept < sleepSpan/2 || sw.writeSlept < sleepSpan/2 {
				t.Fatalf("sommeils insuffisants : calc=%v write=%v", calcSlept, sw.writeSlept)
			}
			fields := strings.Fields(stderr.text())
			if len(fields) != 3 || fields[0] != "fast" || fields[2] != "ms" {
				t.Fatalf("ligne de durée illisible : %q", stderr.text())
			}
			reported, err := strconv.ParseFloat(fields[1], 64)
			if err != nil {
				t.Fatal(err)
			}
			if reported+roundHalf+floatSlack < ms(calcSlept) {
				t.Errorf("durée rapportée %.3f ms < calcul %.3f ms", reported, ms(calcSlept))
			}
			if reported > ms(sw.firstWrite)+roundHalf+floatSlack {
				t.Errorf("durée rapportée %.3f ms > premier Write %.3f ms : l'écriture est incluse dans --time", reported, ms(sw.firstWrite))
			}
		})
	}
}
