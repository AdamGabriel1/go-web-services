package template

import (
	"testing/fstest"
)

// newConflictFS builds an in-memory FS where two overlays want the same file
// path, used to test conflict detection.
func newConflictFS() FSProvider {
	return fstest.MapFS{
		"stacks/fake/manifest.yaml":       {Data: []byte("name: fake\n")},
		"stacks/fake/base/hello.txt.tmpl": {Data: []byte("hi")},
		"stacks/fake/ov-a/hello.txt.tmpl": {Data: []byte("a")},
		"stacks/fake/ov-b/hello.txt.tmpl": {Data: []byte("b")},
	}
}
