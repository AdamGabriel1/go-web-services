package template

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/AdamGabriel1/go-web-services/api-forge/templates"
)

// testFS returns the real embedded FS for tests that exercise shipped
// manifests and templates.
func testFS() FSProvider { return templates.FS }

func TestEvalValidation_OAuthRequiresDB(t *testing.T) {
	rule := Validation{
		ID:      "oauth-requires-db",
		Expr:    "auth == 'oauth' -> db != ''",
		Message: "auth=oauth requires --db=<postgres|mysql|sqlite>",
	}
	// pass: auth=oauth with db set
	ok, _ := EvalValidation(rule, SelectionMap{
		"auth": {Name: "auth", Variant: "oauth"},
		"db":   {Name: "db", Variant: "postgres"},
	})
	assert.True(t, ok)
	// pass: auth is not oauth (precondition false)
	ok, _ = EvalValidation(rule, SelectionMap{
		"auth": {Name: "auth", Variant: "jwt"},
	})
	assert.True(t, ok)
	// fail: auth=oauth without db
	ok, msg := EvalValidation(rule, SelectionMap{
		"auth": {Name: "auth", Variant: "oauth"},
	})
	assert.False(t, ok)
	assert.Contains(t, msg, "auth=oauth")
}

func TestEvalValidation_Malformed(t *testing.T) {
	r := Validation{ID: "bad", Expr: "this is not a rule", Message: "boom"}
	ok, msg := EvalValidation(r, SelectionMap{})
	assert.False(t, ok)
	assert.Equal(t, "boom", msg)
}
