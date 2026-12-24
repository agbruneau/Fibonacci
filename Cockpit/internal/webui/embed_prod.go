//go:build embed_web

package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var distFS embed.FS

// Embedded reports whether the compiled SPA bundle is embedded in this binary.
func Embedded() bool {
	return true
}

func assetsFS() (fs.FS, error) {
	return fs.Sub(distFS, "dist")
}
