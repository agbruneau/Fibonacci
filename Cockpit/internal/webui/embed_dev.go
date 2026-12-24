//go:build !embed_web

package webui

import "io/fs"

// Embedded reports whether the compiled SPA bundle is embedded in this binary.
func Embedded() bool {
	return false
}

func assetsFS() (fs.FS, error) {
	return nil, nil
}
