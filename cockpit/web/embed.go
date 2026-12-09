//go:build embed_ui

package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var embeddedDist embed.FS

// DistFS serves the compiled Vite frontend assets rooted at dist/.
var DistFS fs.FS

func init() {
	sub, err := fs.Sub(embeddedDist, "dist")
	if err != nil {
		panic("web: failed to sub embedded dist filesystem: " + err.Error())
	}
	DistFS = sub
}
