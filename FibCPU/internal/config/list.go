package config

import (
	"fmt"
	"math"
	"strings"
)

// ListSpec describes a parsed Fibonacci list specification from -list or -range.
// Either IsRange is true (contiguous inclusive range [Start, End]) or IsRange
// is false (explicit ordered list of arbitrary indices).
type ListSpec struct {
	IsRange bool
	Start   uint64
	End     uint64
	Indices []uint64
}

// Count returns the number of terms covered by the specification, saturating at
// math.MaxUint64 for the full uint64 range [0, math.MaxUint64].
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

// MaxN returns the largest Fibonacci index requested by the specification.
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
//
// Supported forms:
//   - -range A..B         -> contiguous inclusive range [A, B]
//   - -list N             -> contiguous inclusive range [0, N]
//   - -list A..B          -> contiguous inclusive range [A, B]
//   - -list n1,n2,...     -> arbitrary ordered list of unique indices
//
// Passing both -list and -range simultaneously is rejected. All indices must
// be canonical unsigned base-10 integers (no whitespace, no signs, no leading
// zeros except "0", no base prefixes).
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
