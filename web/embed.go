package web

import "embed"

//go:embed index.html all:ui
var Files embed.FS
