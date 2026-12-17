package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode/utf16"
)

// SchemaVersion is the closed JSON output schema version (ADR-0001 / GM-SYS-05).
const SchemaVersion = 1

// RenderError writes a single diagnostic line to stderr, tolerating closed fd 2 (2>&-).
func RenderError(errOut io.Writer, msg string) {
	if errOut == nil {
		return
	}
	_, _ = fmt.Fprintf(errOut, "fibcpugpu: %s\n", sanitizeSingleLineASCII(msg))
}

// RenderWarning writes a single warning line to stderr, tolerating closed fd 2.
func RenderWarning(errOut io.Writer, msg string) {
	if errOut == nil {
		return
	}
	_, _ = fmt.Fprintf(errOut, "[fibcpugpu] warning: %s\n", sanitizeSingleLineASCII(msg))
}

// RenderProgress writes a single progress line to stderr, tolerating closed fd 2.
func RenderProgress(errOut io.Writer, msg string) {
	if errOut == nil {
		return
	}
	_, _ = fmt.Fprintf(errOut, "[fibcpugpu] %s\n", sanitizeSingleLineASCII(msg))
}

// WriteJSON encodes v as compact single-line JSON without HTML escaping and strictly
// 7-bit ASCII LF-terminated output.
func WriteJSON(w io.Writer, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return err
	}
	return writeASCII(w, escapeJSONNonASCII(buf.String()))
}

func escapeJSONNonASCII(s string) string {
	hasNonASCII := false
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			hasNonASCII = true
			break
		}
	}
	if !hasNonASCII {
		return s
	}
	var buf strings.Builder
	buf.Grow(len(s) + 16)
	for _, r := range s {
		switch {
		case r >= 0 && r < 0x80:
			buf.WriteByte(byte(r))
		case r <= 0xFFFF:
			fmt.Fprintf(&buf, "\\u%04x", r)
		default:
			r1, r2 := utf16.EncodeRune(r)
			fmt.Fprintf(&buf, "\\u%04x\\u%04x", r1, r2)
		}
	}
	return buf.String()
}

func writeASCII(out io.Writer, s string) error {
	if out == nil {
		return nil
	}
	clean := strings.ReplaceAll(s, "\r\n", "\n")
	clean = strings.ReplaceAll(clean, "\r", "\n")
	_, err := io.WriteString(out, toPrintableASCIIPreservingLF(clean))
	return err
}

func toPrintableASCIIPreservingLF(s string) string {
	var buf strings.Builder
	buf.Grow(len(s))
	for i := 0; i < len(s); i++ {
		b := s[i]
		switch {
		case b == '\n' || (b >= 0x20 && b <= 0x7e):
			buf.WriteByte(b)
		case b == '\t':
			buf.WriteByte(' ')
		default:
			buf.WriteByte('?')
		}
	}
	return buf.String()
}

func sanitizeSingleLineASCII(s string) string {
	trimmed := strings.TrimSpace(s)
	var buf strings.Builder
	buf.Grow(len(trimmed))
	for i := 0; i < len(trimmed); i++ {
		b := trimmed[i]
		switch {
		case b == '\r' || b == '\n' || b == '\t':
			buf.WriteByte(' ')
		case b >= 0x20 && b <= 0x7e:
			buf.WriteByte(b)
		default:
			buf.WriteByte('?')
		}
	}
	return buf.String()
}
