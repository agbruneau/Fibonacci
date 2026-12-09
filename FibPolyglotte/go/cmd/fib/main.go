// Commande fib : adaptateur mince autour de la bibliothèque fib
// (contrat du PRD § 4, analyse manuelle selon l'ADR-0002).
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

const usage = `usage: fib [--algo iterative|matrix|fast|all] [--time] N
       fib --list [--time] N
       fib --help
`

// Bornes F8 : 10 000 000 000 exige un int 64 bits (plateformes 64 bits), la liste reste bornée à 10 000.
const (
	maxTerm = 10_000_000_000
	maxList = 10_000

	// Seuils mesurés pour basculer la CLI vers FibDecimal (base 10^18 + streaming WriteTo sans conversion binaire → décimal) :
	// à 100 000, math/big + Append reste plus rapide au démarrage à froid; dès 150 000, FibDecimal l'emporte nettement.
	decimalFrom    = 150_000
	decimalAllFrom = 500_000
)

// Tranches statiques pour éviter d'allouer un []string ou []byte sur le tas à chaque lancement (zéro init() : PERF-GO-7).
var (
	comparison    = []string{"fast", "iterative", "matrix"}
	onlyFast      = []string{"fast"}
	onlyIterative = []string{"iterative"}
	onlyMatrix    = []string{"matrix"}
	newlineByte   = [1]byte{'\n'}
)

var errDiscordance = errors.New("discordance entre les algorithmes")

// termFunc et decimalFunc calculent un terme : paramètres de run/runWith plutôt qu'une map de paquet (PERF-GO-7).
type termFunc func(n int, algo string) (*big.Int, error)
type decimalFunc func(n int, algo string) (fib.DecimalTerm, error)

type options struct {
	algos []string
	list  bool
	time  bool
	n     int
}

// parse applique la grammaire du PRD § 4.
// L'argument fautif est cité, en ASCII (%+q).
func parse(args []string) (options, error) {
	var o options
	var positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--algo" || strings.HasPrefix(a, "--algo="):
			// --algo X : X est l'argument suivant, quel qu'il soit; chaque occurrence doit être valide,
			// la dernière gagne.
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
	// Les chiffres ASCII passent avant toute conversion : Atoi accepte « +5 », et un indice trop grand pour un int
	// est hors borne.
	if !isDigits(positional[0]) {
		return o, errors.New("indice invalide : chiffres ASCII seulement")
	}
	bound := maxTerm
	if o.list {
		bound = maxList
	}
	n, err := strconv.Atoi(positional[0])
	if err != nil || n > bound {
		return o, fmt.Errorf("indice hors borne (%d au plus)", bound)
	}
	o.n = n
	return o, nil
}

// isDigits dit si s est non vide et ne compte que des chiffres ASCII (^[0-9]+$ du PRD § 4); une boucle sur les octets
// évite de compiler une regexp à chaque démarrage.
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

// shouldUseDecimal indique si le calcul passe par FibDecimal (fast/matrix dès decimalFrom, all/iterative dès decimalAllFrom).
func shouldUseDecimal(o options, decTerm decimalFunc) bool {
	if o.list || decTerm == nil {
		return false
	}
	if len(o.algos) == 1 && o.algos[0] != "iterative" {
		return o.n >= decimalFrom
	}
	return o.n >= decimalAllFrom
}

// computeDecimal calcule en base 10^18 et vérifie la concordance avant toute écriture sur stdout (F3).
func computeDecimal(o options, decTerm decimalFunc) (fib.DecimalTerm, []byte, error) {
	var first fib.DecimalTerm
	var durBuf []byte
	for i, algo := range o.algos {
		var start time.Time
		if o.time {
			start = time.Now()
		}
		v, err := decTerm(o.n, algo)
		if o.time {
			durBuf = appendLap(durBuf, algo, start)
		}
		if err != nil {
			return fib.DecimalTerm{}, nil, err
		}
		if i == 0 {
			first = v
		} else if !v.Equal(first) {
			return fib.DecimalTerm{}, nil, fmt.Errorf("%w pour l'indice %d", errDiscordance, o.n)
		}
	}
	return first, durBuf, nil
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

// writeBigTerm écrit v suivi de '\n' en un seul appel à stdout.Write, sur la pile pour les petits termes (zéro allocation de 64 Kio).
func writeBigTerm(stdout io.Writer, v *big.Int) error {
	if v.BitLen() <= 180 {
		var stack [64]byte
		b := v.Append(stack[:0], 10)
		b = append(b, '\n')
		_, err := stdout.Write(b)
		return err
	}
	// Préallocation exacte (~0,30103 chiffres par bit + '\n'), calculée sans débordement intermédiaire.
	u := uint64(v.BitLen())
	capBytes := int((u/1000)*302+(u%1000)*302/1000) + 4
	b := make([]byte, 0, capBytes)
	b = v.Append(b, 10)
	b = append(b, '\n')
	_, err := stdout.Write(b)
	return err
}

// run rend le code de sortie : 0 succès, 2 erreur d'usage, 3 discordance (compatible avec PERF-GO-6, 9, 10 et 12).
func run(args []string, stdout, stderr io.Writer, term termFunc) int {
	return runWith(args, stdout, stderr, term, nil)
}

// runWith étend run avec un chemin décimal optionnel (decTerm) pour streamer directement les grands termes sans string géante.
func runWith(args []string, stdout, stderr io.Writer, term termFunc, decTerm decimalFunc) int {
	// L'aide l'emporte sur tout le reste, y compris à la place de la valeur de --algo.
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
		var start time.Time
		if o.time {
			start = time.Now()
		}
		lines, err := fib.FibList(o.n)
		var durBuf []byte
		if o.time {
			durBuf = appendLap(durBuf, "iterative", start)
		}
		if err != nil {
			fmt.Fprintf(stderr, "fib: %v\n", err)
			return 2
		}
		// 64 Ko : sans tampon, --list 10000 ferait un appel système par terme; mesuré, 4 Ko coûte 12 % de plus.
		out := bufio.NewWriterSize(stdout, 64<<10)
		for _, line := range lines {
			out.WriteString(line)
			out.WriteByte('\n')
		}
		if err := out.Flush(); err != nil {
			fmt.Fprintf(stderr, "fib: erreur ecriture : %+q\n", err.Error())
			return 1
		}
		if o.time {
			stderr.Write(durBuf)
		}
		return 0
	}

	if shouldUseDecimal(o, decTerm) {
		val, durBuf, err := computeDecimal(o, decTerm)
		if err != nil {
			fmt.Fprintf(stderr, "fib: %v\n", err)
			if errors.Is(err, errDiscordance) {
				return 3
			}
			return 2
		}
		// Streaming direct hors fenêtre --time (F6) : WriteTo tamponne déjà par blocs de 64 Kio, donc aucun bufio.Writer
		// autour de stdout afin d'éviter une double copie des 2,09 Go à 10B.
		if _, err := val.WriteTo(stdout); err != nil {
			fmt.Fprintf(stderr, "fib: erreur ecriture : %+q\n", err.Error())
			return 1
		}
		if _, err := stdout.Write(newlineByte[:]); err != nil {
			fmt.Fprintf(stderr, "fib: erreur ecriture : %+q\n", err.Error())
			return 1
		}
		if o.time {
			stderr.Write(durBuf)
		}
		return 0
	}

	val, durBuf, err := computeBig(o, term)
	if err != nil {
		fmt.Fprintf(stderr, "fib: %v\n", err)
		if errors.Is(err, errDiscordance) {
			return 3
		}
		return 2
	}
	if err := writeBigTerm(stdout, val); err != nil {
		fmt.Fprintf(stderr, "fib: erreur ecriture : %+q\n", err.Error())
		return 1
	}
	if o.time {
		stderr.Write(durBuf)
	}
	return 0
}

func main() {
	os.Exit(runWith(os.Args[1:], os.Stdout, os.Stderr, fib.Fib, fib.FibDecimal))
}
