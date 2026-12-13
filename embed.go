package main

import (
	"embed"
	"io/fs"
)

//go:embed all:public
var embeddedPublic embed.FS

func getPublicFS() fs.FS {
	sub, err := fs.Sub(embeddedPublic, "public")
	if err != nil {
		return embeddedPublic
	}
	return sub
}
