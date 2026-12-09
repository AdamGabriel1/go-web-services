package cmd

import (
	"os"

	"golang.org/x/term"
)

// isTerminal reports whether the given *os.File is a TTY. We use x/term so the
// check works on Windows too.
func isTerminal(f *os.File) bool {
	return term.IsTerminal(int(f.Fd()))
}

// disableColor should be called once at startup if --no-color or NO_COLOR is
// present. It re-points lipgloss's global renderer to ASCII-only.
func disableColor() {
	_ = os.Setenv("NO_COLOR", "1")
	// lipgloss reads NO_COLOR lazily per render, so the env is enough.
}
