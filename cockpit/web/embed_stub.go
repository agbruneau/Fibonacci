//go:build !embed_ui

package web

import (
	"io/fs"
	"testing/fstest"
)

const stubIndexHTML = `<!doctype html>
<html lang="fr">
<head>
  <meta charset="utf-8">
  <meta name="cockpit-token" content="__COCKPIT_TOKEN__">
  <title>Fibonacci Cockpit</title>
</head>
<body>
  <div id="root"></div>
</body>
</html>
`

// DistFS provides a minimal in-memory filesystem when built without the embed_ui tag
// so Go tests compile and pass without building the Vite frontend first.
var DistFS fs.FS = fstest.MapFS{
	"index.html": &fstest.MapFile{
		Data: []byte(stubIndexHTML),
		Mode: 0o444,
	},
}
