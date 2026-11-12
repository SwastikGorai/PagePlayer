package web

import (
	"embed"
	"io/fs"
)

//go:embed app shared site/assets/tokens.css
var files embed.FS

func Dir(name string) fs.FS {
	sub, err := fs.Sub(files, name)
	if err != nil {
		panic(err)
	}
	return sub
}
