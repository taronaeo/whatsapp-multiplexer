// Package web embeds the built Svelte SPA (web/dist) into the Go binary.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var wamDist embed.FS

// WamDist returns the built frontend files rooted at dist/.
func WamDist() fs.FS {
	sub, err := fs.Sub(wamDist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
