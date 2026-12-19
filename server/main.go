package main

import (
	"embed"
	"io/fs"
	"log"

	"stash/internal/app"
)

//go:embed dist
var assets embed.FS

func main() {
	static, err := fs.Sub(assets, "dist")
	if err != nil {
		log.Fatal(err)
	}
	app.Run(static)
}
