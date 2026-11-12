package web

import (
	"embed"
	"io/fs"
)

//go:embed app
var files embed.FS

func App() fs.FS {
	sub, err := fs.Sub(files, "app")
	if err != nil {
		panic(err)
	}
	return sub
}
