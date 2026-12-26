// Package validate collects the validators used by api-forge before any file
// is written to disk. Each validator returns a typed error so callers can map
// to the right exit code (see cmd.ExitCodeValidation etc.).
package validate

import (
	"errors"
	"fmt"
	"os"
	"regexp"

	"github.com/AdamGabriel1/go-web-services/api-forge/internal/template"
)

var (
	// ErrInvalidName is returned when the project name is not valid kebab-case.
	ErrInvalidName = errors.New("invalid project name")
	// ErrDirNotEmpty is returned when --out points at a non-empty directory
	// without --force.
	ErrDirNotEmpty = errors.New("destination directory not empty")
	// ErrValidation is returned when one of the manifest's cross-feature
	// validation rules fails (e.g. oauth requires db).
	ErrValidation = errors.New("feature combination violates a validation rule")
)

var nameRe = regexp.MustCompile(`^[a-z][a-z0-9-]{1,63}$`)

// ProjectName validates the user-supplied name. Rules:
//   - ASCII kebab-case: lowercase letter followed by lowercase letters,
//     digits, or hyphens.
//   - Length 2–64 (inclusive).
//   - Cannot start or end with a hyphen, cannot contain consecutive hyphens.
func ProjectName(name string) error {
	if len(name) < 2 || len(name) > 64 {
		return fmt.Errorf("%w: %q must be 2–64 chars", ErrInvalidName, name)
	}
	if !nameRe.MatchString(name) {
		return fmt.Errorf("%w: %q must match ^[a-z][a-z0-9-]*$ and use kebab-case", ErrInvalidName, name)
	}
	if name[0] == '-' || name[len(name)-1] == '-' {
		return fmt.Errorf("%w: %q cannot start or end with '-'", ErrInvalidName, name)
	}
	if containsDoubleHyphen(name) {
		return fmt.Errorf("%w: %q cannot contain consecutive '-'", ErrInvalidName, name)
	}
	return nil
}

func containsDoubleHyphen(s string) bool {
	for i := 1; i < len(s); i++ {
		if s[i-1] == '-' && s[i] == '-' {
			return true
		}
	}
	return false
}

// OutputDir validates the --out path. Rules:
//   - If the directory does not exist → OK (it will be created).
//   - If the directory exists and is empty → OK.
//   - If the directory exists and is not empty and force is false → error.
//   - If the directory exists and is not empty and force is true → OK.
//
// forceOverwrite is irrelevant at this layer: it only affects individual file
// writes during rendering, never the directory check.
func OutputDir(out string, force bool) error {
	entries, err := os.ReadDir(out)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read destination dir %q: %w", out, err)
	}
	if len(entries) == 0 {
		return nil
	}
	if !force {
		return fmt.Errorf("%w: %q exists and is not empty (pass --force to allow)", ErrDirNotEmpty, out)
	}
	return nil
}

// Features runs every manifest validation rule against the selection and
// returns the first failure (or nil if all pass).
func Features(m *template.Manifest, sel template.SelectionMap) error {
	for _, rule := range m.Validations {
		ok, msg := template.EvalValidation(rule, sel)
		if !ok {
			return fmt.Errorf("%w: %s (rule: %s)", ErrValidation, msg, rule.ID)
		}
	}
	// Also enforce manifest-level `requires` (auth=oauth requires db, etc.).
	for _, feat := range m.Features {
		chosen := sel.Get(feat.Name)
		if chosen == "" || chosen == "none" {
			continue
		}
		for _, req := range feat.Requires {
			rv := sel.Get(req)
			if rv == "" || rv == "none" {
				return fmt.Errorf("%w: feature %q=%q requires --%s=<variant>", ErrValidation, feat.Name, chosen, req)
			}
		}
	}
	return nil
}
