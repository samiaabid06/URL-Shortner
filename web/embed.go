// Package web embeds the site so the server ships as a single binary.
package web

import "embed"

//go:embed *.html static
var Files embed.FS
