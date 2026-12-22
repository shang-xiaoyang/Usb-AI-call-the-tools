package main

import (
	"embed"
	"io/fs"
)

//go:embed web
var webFS embed.FS

var webContent, _ = fs.Sub(webFS, "web")
