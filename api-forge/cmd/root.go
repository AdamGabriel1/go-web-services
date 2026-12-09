// Package cmd wires the cobra commands together. The root command has no
// behavior of its own; everything is dispatched to subcommands.
package cmd

import (
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"
)

// Exit codes are stable per category so CI scripts can branch on them.
const (
	ExitOK           = 0
	ExitGeneric      = 1
	ExitValidation   = 2
	ExitFileConflict = 3
	ExitHookFailure  = 4
)

// NO_COLOR support: the standard `NO_COLOR` env (any value) disables color.
// `--no-color` flag mirrors this for callers that want to be explicit.

// common global flags
var (
	flagVerbose bool
	flagNoColor bool
)

// Execute is the entry point for `main`. It returns the exit code that the
// process should exit with.
func Execute() int {
	if flagNoColor || os.Getenv("NO_COLOR") != "" {
		disableColor()
	}
	root := buildRoot(os.Stdout, os.Stderr)
	if err := root.Execute(); err != nil {
		PrintErr(err)
		return exitCodeFor(err)
	}
	return ExitOK
}

// buildRoot constructs a fresh root cobra command with stdout/stderr wired to
// the given writers. It exists so tests can rebind the output buffers per
// invocation instead of mutating package-global state.
func buildRoot(stdout, stderr io.Writer) *cobra.Command {
	root := &cobra.Command{
		Use:           "api-forge",
		Short:         "Scaffold multi-stack backend projects from versioned templates",
		Long:          rootLong,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.PersistentFlags().BoolVarP(&flagVerbose, "verbose", "v", false, "verbose output")
	root.PersistentFlags().BoolVar(&flagNoColor, "no-color", false, "disable colored output (respects NO_COLOR)")
	if flagNoColor || os.Getenv("NO_COLOR") != "" {
		disableColor()
	}
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.AddCommand(newNewCmd())
	root.AddCommand(newListCmd())
	root.AddCommand(newVersionCmd())
	return root
}

const rootLong = `api-forge generates the initial structure (scaffold) of a backend project
from templates embedded in the binary. It supports interactive and flag modes,
overlays for features like auth, docker, CI and DB, and post-generate hooks.

Templates ship with the binary (no network access required at runtime).
Run 'api-forge list' to see what stacks and features are available.`

// PrintErrTo writes an error to the given writer in the same shape PrintErr
// uses, but to a caller-chosen destination (used by tests).
func PrintErrTo(w io.Writer, err error) {
	fmt.Fprintf(w, "api-forge: %v\n", err)
}

// exitCodeFor maps a returned error to the right exit code. Errors created by
// the engine or validators carry a typed sentinel (ErrInvalidName etc.); for
// everything else we fall back to 1.
func exitCodeFor(err error) int {
	switch {
	case err == nil:
		return ExitOK
	case isValidationErr(err):
		return ExitValidation
	case isConflictErr(err):
		return ExitFileConflict
	case isHookErr(err):
		return ExitHookFailure
	}
	return ExitGeneric
}

// Helper that prints the error to stderr in a consistent format before main
// returns. Called from main.go.
func PrintErr(err error) {
	fmt.Fprintf(os.Stderr, "api-forge: %v\n", err)
}
