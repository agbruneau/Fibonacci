package runner

import (
	"bytes"
	"strings"
)

// ToWSLPath converts a Windows drive path (e.g. `C:\Github\Fibonacci\foo` or `C:/foo`)
// into its canonical WSL2 mount path (`/mnt/c/Github/Fibonacci/foo`).
// Paths that are already POSIX absolute paths (starting with `/`) are returned unchanged
// after normalizing any stray backslashes.
func ToWSLPath(winPath string) string {
	p := strings.TrimSpace(winPath)
	if p == "" {
		return ""
	}
	// Strip Windows extended-length path prefix if present (`\\?\C:\...`).
	p = strings.TrimPrefix(p, `\\?\`)
	p = strings.TrimPrefix(p, `//?/`)

	// Already a POSIX absolute path.
	if strings.HasPrefix(p, "/") {
		return strings.ReplaceAll(p, `\`, "/")
	}

	// Drive-letter path: `C:\...`, `C:/...`, or bare `C:`.
	if len(p) >= 2 && isASCIIAlpha(p[0]) && p[1] == ':' {
		drive := toLowerASCII(p[0])
		rest := strings.ReplaceAll(p[2:], `\`, "/")
		rest = strings.TrimPrefix(rest, "/")
		if rest == "" {
			return "/mnt/" + string(drive)
		}
		return "/mnt/" + string(drive) + "/" + rest
	}

	// Relative path: normalize path separators.
	return strings.ReplaceAll(p, `\`, "/")
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func toLowerASCII(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

// shellSingleQuote safely wraps a string in POSIX single quotes for bash -lc probes.
func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// limitedBuffer captures up to max bytes without failing writes beyond the cap,
// keeping stderr/stdout capture strictly O(1) memory even for misbehaving processes.
type limitedBuffer struct {
	buf       bytes.Buffer
	max       int
	truncated bool
}

func newLimitedBuffer(max int) *limitedBuffer {
	return &limitedBuffer{max: max}
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.max <= 0 {
		l.truncated = true
		return len(p), nil
	}
	remaining := l.max - l.buf.Len()
	if remaining <= 0 {
		l.truncated = true
		return len(p), nil
	}
	if len(p) > remaining {
		_, _ = l.buf.Write(p[:remaining])
		l.truncated = true
		return len(p), nil
	}
	_, _ = l.buf.Write(p)
	return len(p), nil
}

func (l *limitedBuffer) Bytes() []byte {
	return l.buf.Bytes()
}

func (l *limitedBuffer) String() string {
	s := l.buf.String()
	if l.truncated {
		return s + "...[truncated]"
	}
	return s
}
