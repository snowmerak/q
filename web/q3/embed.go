// Package q3web holds the UI shared by the local HTTP and Wails applications.
package q3web

import (
	"embed"
	"errors"
	"io/fs"
)

//go:embed orb.png
var Icon []byte

//go:embed all:dist
var files embed.FS

func Assets() (fs.FS, error) {
	if _, err := fs.Stat(files, "dist/index.html"); err != nil {
		return nil, errors.New("Q3 UI missing: run pnpm --dir web build:q3 and rebuild the binary")
	}
	return fs.Sub(files, "dist")
}
