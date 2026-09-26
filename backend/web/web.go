// Package web embeds the built frontend (frontend/dist) into the binary.
// Refresh it with: robocopy /MIR ..\frontend\dist web\dist  (or the Docker build does it).
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var distFS embed.FS

// Dist returns the embedded frontend file system rooted at dist/.
func Dist() fs.FS {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
