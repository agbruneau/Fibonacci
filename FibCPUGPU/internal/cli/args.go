package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math"
	"math/bits"
	"strconv"
	"strings"
	"time"
)

// Precision and tile bounds enforced across CLI parsing.
const (
	MinSciPrecision     = 1
	MaxSciPrecision     = 34
	DefaultSciPrecision = 7

	MinTileS     = 64
	MaxTileS     = 65536
	DefaultTileS = 1024

	MinTileK     = 2
	MaxTileK     = 4096
	DefaultTileK = 256
)

// Modulus IDs matching FIBM v1 header encoding.
const (
	ModulusIDCustom  uint8 = 0
	ModulusIDPow2_64 uint8 = 1
	ModulusID1e9p7   uint8 = 2
	ModulusIDMers61  uint8 = 3
	ModulusIDCRT2x32 uint8 = 4

	ModulusVal1e9p7   uint64 = 1_000_000_007
	ModulusValMers61  uint64 = (1 << 61) - 1
	ModulusValCRT2x32 uint64 = 0x3b9aca073b800001
)

// ParseUint64Suffix parses an integer matching ^[0-9]+([KMB])?$ without uint64 overflow.
func ParseUint64Suffix(raw string) (uint64, error) {
	if raw == "" {
		return 0, errors.New("invalid operand N: must not be empty")
	}
	var mult uint64 = 1
	digits := raw
	last := raw[len(raw)-1]
	switch last {
	case 'K':
		mult = 1_000
		digits = raw[:len(raw)-1]
	case 'M':
		mult = 1_000_000
		digits = raw[:len(raw)-1]
	case 'B':
		mult = 1_000_000_000
		digits = raw[:len(raw)-1]
	}
	if digits == "" {
		return 0, fmt.Errorf("invalid operand %q: missing digits before suffix", raw)
	}
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return 0, fmt.Errorf("invalid operand %q: expected ^[0-9]+([KMB])?$", raw)
		}
	}
	base, err := strconv.ParseUint(digits, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid operand %q: overflows uint64", raw)
	}
	hi, prod := bits.Mul64(base, mult)
	if hi != 0 {
		return 0, fmt.Errorf("invalid operand %q: scaled value overflows uint64", raw)
	}
	return prod, nil
}

// ParseUint64Strict parses strict ^[0-9]+$ into uint64.
func ParseUint64Strict(raw string) (uint64, error) {
	if raw == "" {
		return 0, errors.New("invalid integer: must not be empty")
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, fmt.Errorf("invalid integer %q: ASCII digits 0-9 required", raw)
		}
	}
	v, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid integer %q: overflows uint64", raw)
	}
	return v, nil
}

// ParseIntNonNegativeStrict parses a strict ASCII non-negative integer bounded by math.MaxInt.
func ParseIntNonNegativeStrict(flagName, s string) (int, error) {
	if s == "" {
		return 0, fmt.Errorf("invalid %s: requires a non-negative integer", flagName)
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, fmt.Errorf("invalid %s value %q: expected non-negative integer", flagName, s)
		}
	}
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil || v > math.MaxInt {
		return 0, fmt.Errorf("invalid %s value %q: out of range", flagName, s)
	}
	return int(v), nil
}

// ParseRange parses an inclusive range A..B with A <= B.
func ParseRange(raw string) (start, end uint64, err error) {
	parts := strings.Split(raw, "..")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid range %q: expected A..B", raw)
	}
	start, err = ParseUint64Suffix(parts[0])
	if err != nil {
		return 0, 0, fmt.Errorf("invalid range start in %q: %w", raw, err)
	}
	end, err = ParseUint64Suffix(parts[1])
	if err != nil {
		return 0, 0, fmt.Errorf("invalid range end in %q: %w", raw, err)
	}
	if start > end {
		return 0, 0, fmt.Errorf("invalid range %q: start %d > end %d", raw, start, end)
	}
	return start, end, nil
}

// ParseValuesList parses comma-separated Fibonacci indices n1,n2,... forbidding empty elements.
func ParseValuesList(raw string) ([]uint64, error) {
	if raw == "" {
		return nil, errors.New("invalid list operand: must not be empty")
	}
	parts := strings.Split(raw, ",")
	vals := make([]uint64, 0, len(parts))
	for _, p := range parts {
		v, err := ParseUint64Suffix(p)
		if err != nil {
			return nil, fmt.Errorf("invalid list element in %q: %w", raw, err)
		}
		vals = append(vals, v)
	}
	return vals, nil
}

// ReadStdinIndices reads one ^[0-9]+([KMB])?$ index per non-blank line from r.
func ReadStdinIndices(r io.Reader) ([]uint64, error) {
	if r == nil {
		return nil, errors.New("invalid stdin input: nil reader")
	}
	scanner := bufio.NewScanner(r)
	var vals []uint64
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		trimmed := strings.TrimSpace(scanner.Text())
		if trimmed == "" {
			continue
		}
		v, err := ParseUint64Suffix(trimmed)
		if err != nil {
			return nil, fmt.Errorf("invalid stdin line %d: %w", lineNum, err)
		}
		vals = append(vals, v)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read stdin indices: %w", err)
	}
	if len(vals) == 0 {
		return nil, errors.New("invalid stdin input: no Fibonacci indices provided")
	}
	return vals, nil
}

// ModulusSpec holds the normalized FIBM v1 modulus representation.
type ModulusSpec struct {
	Label string
	ID    uint8
	Value uint64
}

// ParseModulus parses and normalizes --modulus values according to FIBM v1 rules.
func ParseModulus(raw string) (ModulusSpec, error) {
	switch raw {
	case "2^64":
		return ModulusSpec{Label: "2^64", ID: ModulusIDPow2_64, Value: 0}, nil
	case "10^9+7":
		return ModulusSpec{Label: "10^9+7", ID: ModulusID1e9p7, Value: ModulusVal1e9p7}, nil
	case "2^61-1":
		return ModulusSpec{Label: "2^61-1", ID: ModulusIDMers61, Value: ModulusValMers61}, nil
	case "crt2x32":
		return ModulusSpec{Label: "crt2x32", ID: ModulusIDCRT2x32, Value: ModulusValCRT2x32}, nil
	default:
		v, err := ParseUint64Strict(raw)
		if err != nil {
			return ModulusSpec{}, fmt.Errorf("invalid --modulus %q: expected 2^64, 10^9+7, 2^61-1, crt2x32, or uint64 >= 2", raw)
		}
		if v < 2 {
			return ModulusSpec{}, fmt.Errorf("invalid --modulus %d: must be >= 2", v)
		}
		if v == ModulusVal1e9p7 {
			return ModulusSpec{Label: "10^9+7", ID: ModulusID1e9p7, Value: ModulusVal1e9p7}, nil
		}
		if v == ModulusValMers61 {
			return ModulusSpec{Label: "2^61-1", ID: ModulusIDMers61, Value: ModulusValMers61}, nil
		}
		return ModulusSpec{Label: raw, ID: ModulusIDCustom, Value: v}, nil
	}
}

func splitFlag(arg string) (name, val string, hasEq bool) {
	if idx := strings.IndexByte(arg, '='); idx >= 0 {
		return arg[:idx], arg[idx+1:], true
	}
	return arg, "", false
}

func requireFlagValue(name, val string, hasEq bool, args []string, idx int) (resolved string, consumed bool, err error) {
	if hasEq {
		if val == "" {
			return "", false, fmt.Errorf("invalid %s: value must not be empty", name)
		}
		return val, false, nil
	}
	if idx+1 >= len(args) {
		return "", false, fmt.Errorf("invalid %s: missing value", name)
	}
	if args[idx+1] == "" {
		return "", false, fmt.Errorf("invalid %s: value must not be empty", name)
	}
	return args[idx+1], true, nil
}

func parsePrecisionFlag(name, val string, hasEq bool, args []string, idx int) (precision int, consumed bool, err error) {
	v, consumed, err := requireFlagValue(name, val, hasEq, args, idx)
	if err != nil {
		return 0, false, err
	}
	parsed, pErr := ParseIntNonNegativeStrict(name, v)
	if pErr != nil {
		return 0, false, pErr
	}
	if parsed < MinSciPrecision || parsed > MaxSciPrecision {
		return 0, false, fmt.Errorf("invalid %s %d: must be in [%d, %d]", name, parsed, MinSciPrecision, MaxSciPrecision)
	}
	return parsed, consumed, nil
}

func parseTileSFlag(name, val string, hasEq bool, args []string, idx int) (tileS int, consumed bool, err error) {
	v, consumed, err := requireFlagValue(name, val, hasEq, args, idx)
	if err != nil {
		return 0, false, err
	}
	parsed, pErr := ParseIntNonNegativeStrict(name, v)
	if pErr != nil {
		return 0, false, pErr
	}
	if parsed < MinTileS || parsed > MaxTileS || parsed%64 != 0 {
		return 0, false, fmt.Errorf("invalid %s %d: must be a multiple of 64 in [%d, %d]", name, parsed, MinTileS, MaxTileS)
	}
	return parsed, consumed, nil
}

func parseTileKFlag(name, val string, hasEq bool, args []string, idx int) (tileK int, consumed bool, err error) {
	v, consumed, err := requireFlagValue(name, val, hasEq, args, idx)
	if err != nil {
		return 0, false, err
	}
	parsed, pErr := ParseIntNonNegativeStrict(name, v)
	if pErr != nil {
		return 0, false, pErr
	}
	if parsed < MinTileK || parsed > MaxTileK || parsed%2 != 0 {
		return 0, false, fmt.Errorf("invalid %s %d: must be even in [%d, %d]", name, parsed, MinTileK, MaxTileK)
	}
	return parsed, consumed, nil
}

func parseTimeoutFlag(name, val string, hasEq bool, args []string, idx int) (dur time.Duration, consumed bool, err error) {
	v, consumed, err := requireFlagValue(name, val, hasEq, args, idx)
	if err != nil {
		return 0, false, err
	}
	d, dErr := time.ParseDuration(v)
	if dErr != nil || d <= 0 {
		return 0, false, fmt.Errorf("invalid %s %q: must be positive duration", name, v)
	}
	return d, consumed, nil
}

func parseBoundedIntFlag(name, val string, hasEq bool, args []string, idx, minVal, maxVal int) (parsed int, consumed bool, err error) {
	v, consumed, err := requireFlagValue(name, val, hasEq, args, idx)
	if err != nil {
		return 0, false, err
	}
	parsed, pErr := ParseIntNonNegativeStrict(name, v)
	if pErr != nil {
		return 0, false, pErr
	}
	if parsed < minVal || parsed > maxVal {
		return 0, false, fmt.Errorf("invalid %s %d: must be in [%d, %d]", name, parsed, minVal, maxVal)
	}
	return parsed, consumed, nil
}

func parsePositiveFloatFlag(name, val string, hasEq bool, args []string, idx int) (parsed float64, consumed bool, err error) {
	v, consumed, err := requireFlagValue(name, val, hasEq, args, idx)
	if err != nil {
		return 0, false, err
	}
	parsed, pErr := strconv.ParseFloat(v, 64)
	if pErr != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) || parsed <= 0 {
		return 0, false, fmt.Errorf("invalid %s %q: must be a positive finite number", name, v)
	}
	return parsed, consumed, nil
}
