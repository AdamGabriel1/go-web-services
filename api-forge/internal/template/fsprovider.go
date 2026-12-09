package template

import "io/fs"

// FSProvider is the minimum interface the loader/renderer need from a file
// system. Both embed.FS and fstest.MapFS satisfy it, which keeps the engine
// testable without the embedded tree.
type FSProvider interface {
	fs.FS
	fs.ReadFileFS
	fs.ReadDirFS
}
