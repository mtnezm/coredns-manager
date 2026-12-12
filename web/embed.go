// Package web embeds the built UI (web/build, produced by `npm run build`).
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:build
var build embed.FS

func FS() fs.FS {
	f, _ := fs.Sub(build, "build")
	return f
}
