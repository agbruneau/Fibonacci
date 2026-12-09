package config

import (
	"fmt"
	"strconv"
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

// Count returns the number of terms covered by the specification.
func (s ListSpec) Count() uint64 {
	if s.IsRange {
		if s.End < s.Start {
			return 0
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
//   - -list n1,n2,...     -> arbitrary ordered list of indices
//
// Passing both -list and -range simultaneously is rejected.
func ParseListSpec(listStr, rangeStr string) (ListSpec, error) {
	listStr = strings.TrimSpace(listStr)
	rangeStr = strings.TrimSpace(rangeStr)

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

	n, err := strconv.ParseUint(listStr, 10, 64)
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
	startStr = strings.TrimSpace(startStr)
	endStr = strings.TrimSpace(endStr)
	start, err := strconv.ParseUint(startStr, 10, 64)
	if err != nil {
		return ListSpec{}, fmt.Errorf("invalid range start %q in %q: %w", startStr, raw, err)
	}
	end, err := strconv.ParseUint(endStr, 10, 64)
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
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			return ListSpec{}, fmt.Errorf("invalid -list %q: empty index entry", raw)
		}
		v, err := strconv.ParseUint(trimmed, 10, 64)
		if err != nil {
			return ListSpec{}, fmt.Errorf("invalid index %q in -list %q: %w", trimmed, raw, err)
		}
		indices = append(indices, v)
	}
	return ListSpec{IsRange: false, Indices: indices}, nil
}
