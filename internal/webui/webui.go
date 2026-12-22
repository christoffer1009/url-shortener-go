package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var embeddedFiles embed.FS

// DistFS returns the embedded frontend build directory (served at / and /assets/*).
func DistFS() (fs.FS, error) {
	return fs.Sub(embeddedFiles, "dist")
}
