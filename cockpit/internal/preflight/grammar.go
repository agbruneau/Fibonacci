package preflight

import (
	"fmt"
	"math/bits"
	"regexp"
	"strconv"
	"strings"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

// MaxListTerms is the hard term cap for list/range specifications (PRD §3.3, Q08).
const MaxListTerms = 100_001

// MaxPolyTermN is the FibPolyglotte MAX_TERM upper bound (10B).
const MaxPolyTermN uint64 = 10_000_000_000

var (
	reStrictUint64 = regexp.MustCompile(`^[0-9]+$`)
	reBenchScale   = regexp.MustCompile(`^(?i)([0-9]+)([KMB])$`)
	reMemoryLimit  = regexp.MustCompile(`^(?i)([0-9]+)([KMGT])?$`)
	reSessionName  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	reGitRefChars  = regexp.MustCompile(`^[A-Za-z0-9._/@~^-]{1,128}$`)
)

// ParseBenchmarkScale parses a benchmark scale accepting either a strict decimal uint64
// ("100000", "1000000") or a short decimal suffix K/M/B ("100K", "1M", "10M", "1B", "10B"),
// returning both the uint64 value and its canonical decimal ASCII string.
func ParseBenchmarkScale(raw string) (uint64, string, error) {
	if reStrictUint64.MatchString(raw) {
		v, err := ParseUint64Strict(raw)
		if err != nil {
			return 0, "", err
		}
		return v, config.FormatUint64Decimal(v), nil
	}
	m := reBenchScale.FindStringSubmatch(raw)
	if len(m) != 3 {
		return 0, "", fmt.Errorf("échelle benchmark invalide %q (attendu entier positif ou suffixe K/M/B, ex. 100K, 1M, 10M)", raw)
	}
	base, err := strconv.ParseUint(m[1], 10, 64)
	if err != nil {
		return 0, "", fmt.Errorf("dépassement uint64 pour %q: %w", raw, err)
	}
	var mult uint64
	switch strings.ToUpper(m[2]) {
	case "K":
		mult = 1_000
	case "M":
		mult = 1_000_000
	case "B":
		mult = 1_000_000_000
	default:
		return 0, "", fmt.Errorf("suffixe d'échelle invalide %q", m[2])
	}
	hi, val := bits.Mul64(base, mult)
	if hi != 0 {
		return 0, "", fmt.Errorf("dépassement uint64 pour l'échelle %q", raw)
	}
	return val, config.FormatUint64Decimal(val), nil
}

// ExpandBenchmarkPreset resolves a named benchmark scale preset ("choc", "standard", "high", "extreme", "ultra")
// into its canonical decimal ASCII scale list.
func ExpandBenchmarkPreset(preset string) ([]string, error) {
	switch strings.ToLower(strings.TrimSpace(preset)) {
	case "choc":
		return []string{"100000", "1000000", "10000000"}, nil
	case "standard":
		return []string{"1000000", "10000000"}, nil
	case "high":
		return []string{"100000000", "1000000000"}, nil
	case "extreme":
		return []string{"1000000000", "10000000000"}, nil
	case "ultra":
		return []string{"50000000000", "100000000000"}, nil
	default:
		return nil, fmt.Errorf("préréglage benchmark inconnu %q (attendu choc, standard, high, extreme ou ultra)", preset)
	}
}

// ParseUint64Strict parses an unsigned base-10 integer matching ^[0-9]+$ (SEC-VAL-01).
func ParseUint64Strict(raw string) (uint64, error) {
	if !reStrictUint64.MatchString(raw) {
		return 0, fmt.Errorf("valeur entière non signée invalide %q (attendu ^[0-9]+$)", raw)
	}
	v, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("dépassement uint64 pour %q: %w", raw, err)
	}
	return v, nil
}

// ValidateListSpec validates a list/range specification ("N", "A..B", or "n1,n2,...")
// and enforces the <= 100,001 terms cap (SEC-VAL-01, FR-PLAY-01).
func ValidateListSpec(spec string) (count int, maxN uint64, err error) {
	if spec == "" {
		return 0, 0, fmt.Errorf("list_spec ne doit pas être vide")
	}

	// Case 1: Range "A..B" (inclusive).
	if strings.Contains(spec, "..") {
		if strings.Contains(spec, ",") {
			return 0, 0, fmt.Errorf("list_spec invalide %q: impossible de combiner plage '..' et liste ','", spec)
		}
		parts := strings.Split(spec, "..")
		if len(parts) != 2 {
			return 0, 0, fmt.Errorf("plage list_spec invalide %q (attendu A..B)", spec)
		}
		a, errA := ParseUint64Strict(parts[0])
		if errA != nil {
			return 0, 0, fmt.Errorf("borne inférieure invalide dans %q: %w", spec, errA)
		}
		b, errB := ParseUint64Strict(parts[1])
		if errB != nil {
			return 0, 0, fmt.Errorf("borne supérieure invalide dans %q: %w", spec, errB)
		}
		if b < a {
			return 0, 0, fmt.Errorf("plage inversée %q (B < A)", spec)
		}
		span := b - a
		if span >= MaxListTerms {
			return 0, 0, fmt.Errorf("plage %q dépasse le plafond de %d termes", spec, MaxListTerms)
		}
		return int(span + 1), b, nil
	}

	// Case 2: Comma-separated list "n1,n2,...".
	if strings.Contains(spec, ",") {
		parts := strings.Split(spec, ",")
		if len(parts) > MaxListTerms {
			return 0, 0, fmt.Errorf("liste %d termes dépasse le plafond de %d termes", len(parts), MaxListTerms)
		}
		var maxVal uint64
		for i, p := range parts {
			v, parseErr := ParseUint64Strict(p)
			if parseErr != nil {
				return 0, 0, fmt.Errorf("élément #%d invalide dans list_spec: %w", i+1, parseErr)
			}
			if v > maxVal {
				maxVal = v
			}
		}
		return len(parts), maxVal, nil
	}

	// Case 3: Single upper bound "N" meaning 0..N inclusive (N+1 terms).
	n, parseErr := ParseUint64Strict(spec)
	if parseErr != nil {
		return 0, 0, fmt.Errorf("list_spec invalide %q: %w", spec, parseErr)
	}
	if n >= MaxListTerms {
		return 0, 0, fmt.Errorf("list_spec %q (%d+1 termes) dépasse le plafond de %d termes", spec, n, MaxListTerms)
	}
	return int(n + 1), n, nil
}

// ValidateMemoryLimit validates and normalizes FibCPU --memory-limit values (K06):
// unsigned integer with optional single-letter suffix K/M/G/T (case-insensitive).
// Rejects "4GB", "512MB", "1.5G", negative numbers, etc.
func ValidateMemoryLimit(raw string) (string, error) {
	m := reMemoryLimit.FindStringSubmatch(raw)
	if len(m) != 3 {
		return "", fmt.Errorf("memory_limit invalide %q (attendu entier non signé + suffixe optionnel K/M/G/T, ex. 8G ou 1024M)", raw)
	}
	if _, err := strconv.ParseUint(m[1], 10, 64); err != nil {
		return "", fmt.Errorf("memory_limit hors bornes uint64 %q: %w", raw, err)
	}
	return m[1] + strings.ToUpper(m[2]), nil
}

// ValidateSessionName validates a Google Colab --session name (SEC-VAL-01).
func ValidateSessionName(raw string) error {
	if !reSessionName.MatchString(raw) {
		return fmt.Errorf("nom de session invalide %q (attendu ^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$)", raw)
	}
	return nil
}

// ValidateRunFilter validates a Go test -run filter expression (SEC-VAL-01: len <= 128 + valid regexp).
func ValidateRunFilter(expr string) error {
	if len(expr) > 128 {
		return fmt.Errorf("filtre -run trop long (%d > 128 caractères)", len(expr))
	}
	if _, err := regexp.Compile(expr); err != nil {
		return fmt.Errorf("expression régulière -run invalide: %w", err)
	}
	return nil
}

// ValidateGitRefSyntax validates a git ref string against SEC-VAL-01 constraints
// before invoking `git rev-parse --verify --end-of-options <ref>^{commit}`.
func ValidateGitRefSyntax(ref string) error {
	if !reGitRefChars.MatchString(ref) {
		return fmt.Errorf("référence git invalide %q", ref)
	}
	if strings.HasPrefix(ref, "/") || strings.HasPrefix(ref, "-") || strings.HasSuffix(ref, "/") {
		return fmt.Errorf("référence git invalide %q (préfixe/suffixe interdit)", ref)
	}
	if strings.Contains(ref, "..") || strings.Contains(ref, "@{") || strings.HasSuffix(ref, ".lock") {
		return fmt.Errorf("référence git invalide %q (séquence interdite)", ref)
	}
	return nil
}

// ValidateTier strictly validates one of the four tests/runner tiers without silent fallback (RF-BE-07).
func ValidateTier(raw string) (runner.Tier, error) {
	switch runner.Tier(raw) {
	case runner.TierStandard:
		return runner.TierStandard, nil
	case runner.TierHigh:
		return runner.TierHigh, nil
	case runner.TierExtreme:
		return runner.TierExtreme, nil
	case runner.TierUltra:
		return runner.TierUltra, nil
	default:
		return "", fmt.Errorf("palier de test inconnu %q (attendu standard, high, extreme ou ultra)", raw)
	}
}
