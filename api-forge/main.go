// Command api-forge scaffolds multi-stack backend projects from versioned
// templates embedded in the binary.
package main

import (
	"os"

	"github.com/AdamGabriel1/api-forge/cmd"
)

func main() {
	os.Exit(cmd.Execute())
}
