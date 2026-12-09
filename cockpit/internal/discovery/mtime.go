package discovery

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"time"
)

// IsStaleAgainstSources reports whether any matching source file under sourceDirs
// has a modification time strictly after binMtime.
func IsStaleAgainstSources(binMtime time.Time, sourceDirs []string, match func(name string) bool) (bool, error) {
	if match == nil {
		return false, nil
	}
	errStale := errors.New("stale")
	stale := false

	for _, dir := range sourceDirs {
		if dir == "" {
			continue
		}
		walkErr := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				switch d.Name() {
				case ".git", "node_modules", "target", ".build", "build", "bin", "vendor", ".cockpit-data":
					return filepath.SkipDir
				}
				return nil
			}
			if !match(d.Name()) {
				return nil
			}
			info, infoErr := d.Info()
			if infoErr != nil {
				return nil
			}
			if info.ModTime().After(binMtime) {
				stale = true
				return errStale
			}
			return nil
		})
		if walkErr != nil && !errors.Is(walkErr, errStale) {
			return false, walkErr
		}
		if stale {
			return true, nil
		}
	}
	return false, nil
}

// IsGoSourceFile matches non-test Go source files and module metadata.
func IsGoSourceFile(name string) bool {
	if strings.HasSuffix(name, "_test.go") {
		return false
	}
	return strings.HasSuffix(name, ".go") || name == "go.mod" || name == "go.sum"
}

// IsRustSourceFile matches Rust source files and Cargo manifests.
func IsRustSourceFile(name string) bool {
	return strings.HasSuffix(name, ".rs") || name == "Cargo.toml" || name == "Cargo.lock"
}

// IsTSSourceFile matches non-test TypeScript source files and build config.
func IsTSSourceFile(name string) bool {
	if strings.HasSuffix(name, ".test.ts") {
		return false
	}
	return strings.HasSuffix(name, ".ts") || name == "tsconfig.build.json"
}

// IsFibGPUNativeSourceFile matches C/C++/CUDA sources and headers for FibGPU ELF engines.
func IsFibGPUNativeSourceFile(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".c", ".h", ".cu", ".cuh", ".cpp", ".hpp":
		return true
	}
	return name == "Makefile"
}
