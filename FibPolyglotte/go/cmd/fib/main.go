// Commande fib : adaptateur mince autour de la bibliothèque fib
// (format binaire canonique « FIBC » v1, format exponentiel O(1) et listes en streaming O(N) RAM).
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"fib"
)

const usage = `usage: fib [--algo iterative|matrix|fast|all] [--format bin|exp|none] [--exp] [--precision P] [--time] N
       fib --list [--format bin|exp|none] [--exp] [--precision P] [--time] N|A..B|n1,n2,...
       fib --help
`

const (
	maxTerm          = 10_000_000_000
	maxList          = 100_000
	minPrecision     = fib.ExpMinPrecision
	maxPrecision     = fib.ExpMaxPrecision
	defaultPrecision = fib.ExpDefaultPrecision
)

type outputFormat uint8

const (
	formatBin outputFormat = iota
	formatExp
	formatNone
)

type listKind uint8

const (
	listNone listKind = iota
	listRange
	listArbitrary
)

// Tranches statiques pour éviter toute allocation au démarrage (zéro init() : PERF-GO-7).
var (
	comparison    = []string{"fast", "iterative", "matrix"}
	onlyFast      = []string{"fast"}
	onlyIterative = []string{"iterative"}
	onlyMatrix    = []string{"matrix"}
)

type constError string

func (e constError) Error() string { return string(e) }

const errDiscordance constError = "discordance entre les algorithmes"

// termFunc calcule un terme : paramètre de run plutôt qu'une map de paquet (PERF-GO-7).
type termFunc func(n int, algo string) (*big.Int, error)

type options struct {
	algos     []string
	format    outputFormat
	precision int
	list      bool
	listMode  listKind
	time      bool
	n         int
	start     int
	end       int
	indices   []int
}

// parse applique la grammaire de la CLI. Les arguments fautifs sont cités en ASCII (%+q).
func parse(args []string) (options, error) {
	o := options{
		format:    formatBin,
		precision: defaultPrecision,
	}
	var positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--algo" || strings.HasPrefix(a, "--algo="):
			value, ok := strings.CutPrefix(a, "--algo=")
			if !ok {
				i++
				if i == len(args) {
					return o, errors.New("--algo demande une valeur")
				}
				value = args[i]
			}
			switch value {
			case "all":
				o.algos = comparison
			case "fast":
				o.algos = onlyFast
			case "iterative":
				o.algos = onlyIterative
			case "matrix":
				o.algos = onlyMatrix
			default:
				return o, fmt.Errorf("algorithme inconnu : %+q", value)
			}
		case a == "--format" || strings.HasPrefix(a, "--format="):
			value, ok := strings.CutPrefix(a, "--format=")
			if !ok {
				i++
				if i == len(args) {
					return o, errors.New("--format demande une valeur")
				}
				value = args[i]
			}
			switch value {
			case "bin":
				o.format = formatBin
			case "exp":
				o.format = formatExp
			case "none":
				o.format = formatNone
			default:
				return o, fmt.Errorf("format inconnu : %+q", value)
			}
		case a == "--exp":
			o.format = formatExp
		case a == "--precision" || strings.HasPrefix(a, "--precision="):
			value, ok := strings.CutPrefix(a, "--precision=")
			if !ok {
				i++
				if i == len(args) {
					return o, errors.New("--precision demande une valeur")
				}
				value = args[i]
			}
			if !isDigits(value) {
				return o, fmt.Errorf("precision invalide : %+q", value)
			}
			p, err := strconv.Atoi(value)
			if err != nil || p < minPrecision || p > maxPrecision {
				return o, fmt.Errorf("precision hors borne (%d..%d) : %+q", minPrecision, maxPrecision, value)
			}
			o.precision = p
		case a == "--list":
			o.list = true
		case a == "--time":
			o.time = true
		case strings.HasPrefix(a, "-"):
			return o, fmt.Errorf("option inconnue : %+q", a)
		default:
			positional = append(positional, a)
		}
	}
	if o.list && o.algos != nil {
		return o, errors.New("--list et --algo s'excluent")
	}
	if o.algos == nil {
		o.algos = onlyFast
	}
	if len(positional) != 1 {
		return o, errors.New("exactement un indice attendu")
	}

	spec := positional[0]
	if !o.list {
		n, err := parseBoundedIndex(spec, maxTerm)
		if err != nil {
			return o, err
		}
		o.n = n
		return o, nil
	}

	if strings.Contains(spec, ",") {
		parts := strings.Split(spec, ",")
		if len(parts) > maxList+1 {
			return o, fmt.Errorf("liste trop longue (%d termes au plus)", maxList+1)
		}
		indices := make([]int, len(parts))
		for i, part := range parts {
			v, err := parseBoundedIndex(part, maxTerm)
			if err != nil {
				return o, err
			}
			indices[i] = v
		}
		o.listMode = listArbitrary
		o.indices = indices
		return o, nil
	}

	if strings.Contains(spec, "..") {
		aStr, bStr, ok := strings.Cut(spec, "..")
		if !ok || strings.Contains(bStr, "..") {
			return o, fmt.Errorf("plage invalide : %+q", spec)
		}
		a, err := parseBoundedIndex(aStr, maxTerm)
		if err != nil {
			return o, err
		}
		b, err := parseBoundedIndex(bStr, maxTerm)
		if err != nil {
			return o, err
		}
		if a > b {
			return o, fmt.Errorf("plage invalide : %d > %d", a, b)
		}
		if b-a > maxList {
			return o, fmt.Errorf("plage trop large (%d termes au plus)", maxList+1)
		}
		o.listMode = listRange
		o.start = a
		o.end = b
		return o, nil
	}

	n, err := parseBoundedIndex(spec, maxList)
	if err != nil {
		return o, err
	}
	o.listMode = listRange
	o.start = 0
	o.end = n
	return o, nil
}

func parseBoundedIndex(s string, bound int) (int, error) {
	if !isDigits(s) {
		return 0, fmt.Errorf("indice invalide : %+q", s)
	}
	n, err := strconv.Atoi(s)
	if err != nil || n > bound {
		return 0, fmt.Errorf("indice hors borne (%d au plus)", bound)
	}
	return n, nil
}

// isDigits dit si s est non vide et ne compte que des chiffres ASCII (^[0-9]+$); évite toute regexp au démarrage (PERF-GO-8).
func isDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

// appendLap ajoute la ligne « <algo> <durée> ms\n » dans dst sans fmt.Sprintf ni réflexion, en ASCII indépendant de la locale.
func appendLap(dst []byte, algo string, start time.Time) []byte {
	ms := float64(time.Since(start)) / float64(time.Millisecond)
	dst = append(dst, algo...)
	dst = append(dst, ' ')
	dst = strconv.AppendFloat(dst, ms, 'f', 3, 64)
	return append(dst, " ms\n"...)
}

// computeBig calcule par termFunc et vérifie la concordance sans retenir plus de deux grands entiers simultanément.
func computeBig(o options, term termFunc) (*big.Int, []byte, error) {
	var first *big.Int
	var durBuf []byte
	for i, algo := range o.algos {
		var start time.Time
		if o.time {
			start = time.Now()
		}
		v, err := term(o.n, algo)
		if o.time {
			durBuf = appendLap(durBuf, algo, start)
		}
		if err != nil {
			return nil, nil, err
		}
		if i == 0 {
			first = v
		} else if v.Cmp(first) != 0 {
			return nil, nil, fmt.Errorf("%w pour l'indice %d", errDiscordance, o.n)
		}
	}
	return first, durBuf, nil
}

// writeSingleTerm émet un terme unique au format demandé (bin, exp ou none), hors fenêtre --time.
func writeSingleTerm(stdout io.Writer, n int, v *big.Int, format outputFormat, precision int) error {
	switch format {
	case formatBin:
		return fib.WriteFIBCBig(stdout, uint64(n), v)
	case formatExp:
		var stack [64]byte
		b, err := fib.AppendExpBig(stack[:0], v, precision)
		if err != nil {
			return err
		}
		b = append(b, '\n')
		_, err = stdout.Write(b)
		return err
	case formatNone:
		return nil
	}
	return nil
}

// run rend le code de sortie : 0 succès, 1 erreur I/O, 2 erreur d'usage, 3 discordance.
func run(args []string, stdout, stderr io.Writer, term termFunc) int {
	// L'aide l'emporte sur tout le reste, y compris à la place de la valeur d'une option.
	if slices.Contains(args, "--help") || slices.Contains(args, "-h") {
		if _, err := io.WriteString(stdout, usage); err != nil {
			fmt.Fprintf(stderr, "fib: erreur ecriture : %+q\n", err.Error())
			return 1
		}
		return 0
	}
	o, err := parse(args)
	if err != nil {
		fmt.Fprintf(stderr, "fib: %v\n", err)
		return 2
	}

	if o.list {
		return runList(o, stdout, stderr, term)
	}

	val, durBuf, err := computeBig(o, term)
	if err != nil {
		fmt.Fprintf(stderr, "fib: %v\n", err)
		if errors.Is(err, errDiscordance) {
			return 3
		}
		return 2
	}
	if err := writeSingleTerm(stdout, o.n, val, o.format, o.precision); err != nil {
		fmt.Fprintf(stderr, "fib: erreur ecriture : %+q\n", err.Error())
		return 1
	}
	if o.time {
		stderr.Write(durBuf)
	}
	return 0
}

func runList(o options, stdout, stderr io.Writer, term termFunc) int {
	var out *bufio.Writer
	if o.format != formatNone {
		out = bufio.NewWriterSize(stdout, 64<<10)
	}
	var lineBuf [64]byte

	if o.listMode == listRange {
		var writeErr error
		var start time.Time
		if o.time {
			start = time.Now()
		}
		err := fib.StreamFibRange(o.start, o.end, func(k uint64, limbs []uint64, bitLen uint64) error {
			switch o.format {
			case formatBin:
				if err := fib.WriteFIBCWords(out, k, limbs, bitLen); err != nil {
					writeErr = err
					return err
				}
			case formatExp:
				b, err := fib.AppendExpWords(lineBuf[:0], limbs, bitLen, o.precision)
				if err != nil {
					return err
				}
				b = append(b, '\n')
				if _, err := out.Write(b); err != nil {
					writeErr = err
					return err
				}
			}
			return nil
		})
		var durBuf []byte
		if o.time {
			durBuf = appendLap(durBuf, "iterative", start)
		}
		if writeErr != nil {
			fmt.Fprintf(stderr, "fib: erreur ecriture : %+q\n", writeErr.Error())
			return 1
		}
		if err != nil {
			fmt.Fprintf(stderr, "fib: %v\n", err)
			return 2
		}
		if out != nil {
			if err := out.Flush(); err != nil {
				fmt.Fprintf(stderr, "fib: erreur ecriture : %+q\n", err.Error())
				return 1
			}
		}
		if o.time {
			stderr.Write(durBuf)
		}
		return 0
	}

	// Liste arbitraire n1,n2,... : calculée terme à terme par fast, streamée dans out.
	var start time.Time
	if o.time {
		start = time.Now()
	}
	for _, idx := range o.indices {
		v, err := term(idx, "fast")
		if err != nil {
			fmt.Fprintf(stderr, "fib: %v\n", err)
			return 2
		}
		switch o.format {
		case formatBin:
			if err := fib.WriteFIBCBig(out, uint64(idx), v); err != nil {
				fmt.Fprintf(stderr, "fib: erreur ecriture : %+q\n", err.Error())
				return 1
			}
		case formatExp:
			b, err := fib.AppendExpBig(lineBuf[:0], v, o.precision)
			if err != nil {
				fmt.Fprintf(stderr, "fib: %v\n", err)
				return 2
			}
			b = append(b, '\n')
			if _, err := out.Write(b); err != nil {
				fmt.Fprintf(stderr, "fib: erreur ecriture : %+q\n", err.Error())
				return 1
			}
		}
	}
	var durBuf []byte
	if o.time {
		durBuf = appendLap(durBuf, "fast", start)
	}
	if out != nil {
		if err := out.Flush(); err != nil {
			fmt.Fprintf(stderr, "fib: erreur ecriture : %+q\n", err.Error())
			return 1
		}
	}
	if o.time {
		stderr.Write(durBuf)
	}
	return 0
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, fib.Fib))
}
