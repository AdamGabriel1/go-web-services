package main

import (
	"embed"
	"io/fs"
)

// arquivosWeb é a interface empacotada no binário: funciona de qualquer pasta.
//
//go:embed public
var arquivosWeb embed.FS

// subWeb devolve o sistema de arquivos da interface, com "public" como raiz.
func subWeb() (fs.FS, error) {
	return fs.Sub(arquivosWeb, "public")
}
