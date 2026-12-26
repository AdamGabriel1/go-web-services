package cmd

import (
	"errors"
	"fmt"

	"github.com/AdamGabriel1/go-web-services/api-forge/internal/hooks"
	"github.com/AdamGabriel1/go-web-services/api-forge/internal/validate"
)

func isValidationErr(err error) bool {
	return errors.Is(err, validate.ErrInvalidName) ||
		errors.Is(err, validate.ErrValidation) ||
		errors.Is(err, hooks.ErrTimeout) ||
		isManifestErr(err)
}

func isManifestErr(err error) bool {
	s := err.Error()
	return contains(s, "stack not found") || contains(s, "manifest")
}

func contains(haystack, needle string) bool {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}

func isConflictErr(err error) bool {
	return errors.Is(err, validate.ErrDirNotEmpty) ||
		errors.Is(err, errFileConflictSentinel) ||
		contains(err.Error(), "file conflict") ||
		contains(err.Error(), "already exists")
}

func isHookErr(err error) bool {
	var he *hooks.ErrHook
	return errors.As(err, &he) || contains(err.Error(), "hook failed")
}

// errFileConflictSentinel is set when render encounters overlay collisions.
var errFileConflictSentinel = fmt.Errorf("file conflict")
