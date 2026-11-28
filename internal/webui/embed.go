// Package webui embeds the compiled frontend assets into the Go binary.
package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:assets
var assetsFS embed.FS

// FS returns the embedded frontend asset tree rooted at assets/.
func FS() (fs.FS, error) {
	return fs.Sub(assetsFS, "assets")
}
