package cli

import (
	"fmt"
	"math"
	"math/bits"
	"strings"

	"github.com/agbruneau/Fib/CPU/internal/fibc"
)

// ListSpec describes a parsed -list or -range target specification.
type ListSpec struct {
	IsRange bool
	Start   uint64
	End     uint64
	Indices []uint64
}

// Count returns the number of terms covered by s, saturating at math.MaxUint64.
func (s ListSpec) Count() uint64 {
	if s.IsRange {
		if s.End < s.Start {
			return 0
		}
		if s.Start == 0 && s.End == math.MaxUint64 {
			return math.MaxUint64
		}
		return s.End - s.Start + 1
	}
	return uint64(len(s.Indices))
}

// MaxN returns the largest index in s.
func (s ListSpec) MaxN() uint64 {
	if s.IsRange {
		return s.End
	}
	var maxN uint64
	for _, n := range s.Indices {
		if n > maxN {
			maxN = n
		}
	}
	return maxN
}

// ParseListSpec validates and parses -list and -range specifications.
func ParseListSpec(listStr, rangeStr string) (ListSpec, error) {
	if listStr != "" && rangeStr != "" {
		return ListSpec{}, fmt.Errorf("-list and -range are mutually exclusive")
	}
	if rangeStr != "" {
		return parseContiguousRange(rangeStr)
	}
	if listStr == "" {
		return ListSpec{}, nil
	}
	if strings.Contains(listStr, "..") {
		if strings.Contains(listStr, ",") {
			return ListSpec{}, fmt.Errorf("invalid -list %q: cannot mix range '..' and comma-separated indices", listStr)
		}
		return parseContiguousRange(listStr)
	}
	if strings.Contains(listStr, ",") {
		return parseIndexList(listStr)
	}
	n, err := parseStrictDecimalUint64(listStr)
	if err != nil {
		return ListSpec{}, fmt.Errorf("invalid -list %q: %w", listStr, err)
	}
	return ListSpec{IsRange: true, Start: 0, End: n}, nil
}

func parseContiguousRange(raw string) (ListSpec, error) {
	startStr, endStr, ok := strings.Cut(raw, "..")
	if !ok || strings.Contains(endStr, "..") {
		return ListSpec{}, fmt.Errorf("invalid range %q: expected A..B", raw)
	}
	start, err := parseStrictDecimalUint64(startStr)
	if err != nil {
		return ListSpec{}, fmt.Errorf("invalid range start %q in %q: %w", startStr, raw, err)
	}
	end, err := parseStrictDecimalUint64(endStr)
	if err != nil {
		return ListSpec{}, fmt.Errorf("invalid range end %q in %q: %w", endStr, raw, err)
	}
	if start > end {
		return ListSpec{}, fmt.Errorf("invalid range %q: start (%d) > end (%d)", raw, start, end)
	}
	return ListSpec{IsRange: true, Start: start, End: end}, nil
}

func parseIndexList(raw string) (ListSpec, error) {
	parts := strings.Split(raw, ",")
	indices := make([]uint64, 0, len(parts))
	seen := make(map[uint64]struct{}, len(parts))
	for _, p := range parts {
		if p == "" {
			return ListSpec{}, fmt.Errorf("invalid -list %q: empty index entry", raw)
		}
		v, err := parseStrictDecimalUint64(p)
		if err != nil {
			return ListSpec{}, fmt.Errorf("invalid index %q in -list %q: %w", p, raw, err)
		}
		if _, dup := seen[v]; dup {
			return ListSpec{}, fmt.Errorf("invalid -list %q: duplicate index %d", raw, v)
		}
		seen[v] = struct{}{}
		indices = append(indices, v)
	}
	return ListSpec{IsRange: false, Indices: indices}, nil
}

// ParseMerkleChunkSize parses a Merkle chunk size ("0", bytes, "<N>M", "<N>MiB").
func ParseMerkleChunkSize(raw string) (uint64, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "0" {
		return 0, nil
	}
	var bytesVal uint64
	upper := strings.ToUpper(trimmed)
	switch {
	case strings.HasSuffix(upper, "MIB"):
		n, err := parseStrictDecimalUint64(trimmed[:len(trimmed)-3])
		if err != nil || n > math.MaxUint64>>20 {
			return 0, fmt.Errorf("invalid merkle chunk size %q", raw)
		}
		bytesVal = n << 20
	case strings.HasSuffix(upper, "M"):
		n, err := parseStrictDecimalUint64(trimmed[:len(trimmed)-1])
		if err != nil || n > math.MaxUint64>>20 {
			return 0, fmt.Errorf("invalid merkle chunk size %q", raw)
		}
		bytesVal = n << 20
	default:
		n, err := parseStrictDecimalUint64(trimmed)
		if err != nil {
			return 0, fmt.Errorf("invalid merkle chunk size %q", raw)
		}
		bytesVal = n
	}
	if bytesVal < fibc.MinMerkleChunkBytes || bytesVal > fibc.MaxMerkleChunkBytes || bits.OnesCount64(bytesVal) != 1 {
		return 0, fmt.Errorf("merkle chunk size %q must be 0 or a power of 2 in [1M, 64M]", raw)
	}
	return bytesVal, nil
}
