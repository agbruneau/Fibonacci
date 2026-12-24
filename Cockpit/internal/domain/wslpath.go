package domain

import (
	"errors"
	"fmt"
	"strings"
)

// WindowsToWSLPath converts an absolute Windows drive path (e.g. C:\Github\Fib)
// into a WSL2 DrvFs mount path (/mnt/c/Github/Fib). It rejects relative paths,
// UNC paths, NUL bytes, and non-ASCII drive letters without invoking wslpath.
func WindowsToWSLPath(winPath string) (string, error) {
	if winPath == "" {
		return "", errors.New("empty Windows path")
	}
	if strings.IndexByte(winPath, 0) >= 0 {
		return "", errors.New("windows path contains NUL byte")
	}
	if strings.HasPrefix(winPath, `\\`) || strings.HasPrefix(winPath, "//") {
		return "", fmt.Errorf("UNC path %q is not supported for WSL2 translation", winPath)
	}
	if len(winPath) < 2 || winPath[1] != ':' || !isASCIILetter(winPath[0]) {
		return "", fmt.Errorf("windows path %q must start with an ASCII drive letter (e.g. C:\\...)", winPath)
	}
	drive := toLowerASCII(winPath[0])
	rest := winPath[2:]
	if rest != "" && rest[0] != '\\' && rest[0] != '/' {
		return "", fmt.Errorf("windows path %q is drive-relative and not absolute", winPath)
	}
	slashRest := strings.ReplaceAll(rest, `\`, "/")
	slashRest = collapseSlashes(slashRest)
	if slashRest == "" || slashRest == "/" {
		return "/mnt/" + string(drive), nil
	}
	slashRest = strings.TrimSuffix(slashRest, "/")
	return "/mnt/" + string(drive) + slashRest, nil
}

// WSLToWindowsPath converts a WSL2 /mnt/<drive>/... path back into an absolute
// Windows drive path (e.g. /mnt/c/Github/Fib -> C:\Github\Fib).
func WSLToWindowsPath(wslPath string) (string, error) {
	if wslPath == "" {
		return "", errors.New("empty WSL path")
	}
	if strings.IndexByte(wslPath, 0) >= 0 {
		return "", errors.New("WSL path contains NUL byte")
	}
	cleaned := collapseSlashes(wslPath)
	if !strings.HasPrefix(cleaned, "/mnt/") || len(cleaned) < 6 {
		return "", fmt.Errorf("WSL path %q must start with /mnt/<drive>", wslPath)
	}
	driveByte := cleaned[5]
	if !isASCIILetter(driveByte) {
		return "", fmt.Errorf("WSL path %q has invalid drive letter %q", wslPath, driveByte)
	}
	if len(cleaned) > 6 && cleaned[6] != '/' {
		return "", fmt.Errorf("WSL path %q has multi-character mount name", wslPath)
	}
	driveUpper := toUpperASCII(driveByte)
	if len(cleaned) == 6 || cleaned[6:] == "/" {
		return string(driveUpper) + `:\`, nil
	}
	rel := strings.TrimSuffix(cleaned[6:], "/")
	return string(driveUpper) + ":" + strings.ReplaceAll(rel, "/", `\`), nil
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func toLowerASCII(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

func toUpperASCII(b byte) byte {
	if b >= 'a' && b <= 'z' {
		return b - ('a' - 'A')
	}
	return b
}

func collapseSlashes(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	prevSlash := false
	for i := range len(s) {
		ch := s[i]
		if ch == '/' {
			if prevSlash {
				continue
			}
			prevSlash = true
		} else {
			prevSlash = false
		}
		b.WriteByte(ch)
	}
	return b.String()
}
