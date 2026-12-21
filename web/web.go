// Package web contiene le pagine, incluse direttamente nei programmi.
package web

import (
	"embed"
	"io/fs"
)

//go:embed app casa
var file embed.FS

func sotto(d string) fs.FS {
	f, err := fs.Sub(file, d)
	if err != nil {
		panic(err)
	}
	return f
}

func App() fs.FS  { return sotto("app") }  // telecomando sul telefono
func Casa() fs.FS { return sotto("casa") } // configurazione della centralina (index) e pannello Windows
