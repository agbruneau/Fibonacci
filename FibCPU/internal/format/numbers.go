// Number formatting utilities shared across CLI and TUI layers.

package format

import (
	"fmt"
	"io"
	"strings"
)

// FormatNumberString inserts thousand separators into a numeric string.
// Optimized to reduce memory allocations
//
// Parameters:
//   - s: The numeric string to format.
//
// Returns:
//   - string: The formatted string with comma separators.
func FormatNumberString(s string) string {
	if s == "" {
		return ""
	}
	prefix := ""
	if s[0] == '-' || s[0] == '+' {
		prefix = s[:1]
		s = s[1:]
	}
	n := len(s)
	if n <= 3 {
		return prefix + s
	}

	// Precise calculation of the required capacity to avoid reallocations
	numSeparators := (n - 1) / 3
	capacity := len(prefix) + n + numSeparators
	var builder strings.Builder
	builder.Grow(capacity)
	builder.WriteString(prefix)

	firstGroupLen := n % 3
	if firstGroupLen == 0 {
		firstGroupLen = 3
	}
	builder.WriteString(s[:firstGroupLen])

	// Optimized loop with fewer function calls
	for i := firstGroupLen; i < n; i += 3 {
		builder.WriteByte(',')
		builder.WriteString(s[i : i+3])
	}
	return builder.String()
}

// WriteNumberString streams s to w with thousand comma separators inserted,
// using a fixed 4 KiB stack buffer instead of allocating a formatted copy.
// This avoids multi-gigabyte peak RAM spikes when printing huge results under
// verbose mode (-c -v at 1B/10B).
func WriteNumberString(w io.Writer, s string) error {
	if s == "" {
		return nil
	}
	var buf [4096]byte
	pos := 0
	flush := func() error {
		if pos == 0 {
			return nil
		}
		_, err := w.Write(buf[:pos])
		pos = 0
		return err
	}

	if s[0] == '-' || s[0] == '+' {
		buf[pos] = s[0]
		pos++
		s = s[1:]
	}
	n := len(s)
	if n <= 3 {
		pos += copy(buf[pos:], s)
		return flush()
	}

	firstGroupLen := n % 3
	if firstGroupLen == 0 {
		firstGroupLen = 3
	}
	pos += copy(buf[pos:], s[:firstGroupLen])

	for i := firstGroupLen; i < n; i += 3 {
		if pos+4 > len(buf) {
			if err := flush(); err != nil {
				return err
			}
		}
		buf[pos] = ','
		buf[pos+1] = s[i]
		buf[pos+2] = s[i+1]
		buf[pos+3] = s[i+2]
		pos += 4
	}
	return flush()
}

// FormatBytes formats a byte count as a human-readable string.
func FormatBytes(b uint64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(b)/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(b)/(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(b)/(1<<10))
	default:
		return fmt.Sprintf("%d B", b)
	}
}
