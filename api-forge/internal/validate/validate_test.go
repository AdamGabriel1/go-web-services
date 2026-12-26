package validate

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/AdamGabriel1/go-web-services/api-forge/internal/template"
	"github.com/AdamGabriel1/go-web-services/api-forge/templates"
)

func TestProjectName_Valid(t *testing.T) {
	for _, n := range []string{"my", "my-api", "my-api-2", "a1", "abc-xyz-123", "ab"} {
		if err := ProjectName(n); err != nil {
			t.Errorf("ProjectName(%q) unexpected error: %v", n, err)
		}
	}
}

func TestProjectName_Invalid(t *testing.T) {
	cases := []string{
		"",                    // too short
		"a",                   // too short
		"X",                   // uppercase, too short
		"BadName",             // uppercase
		"my_api",              // underscore not allowed
		"-my",                 // leading dash
		"my-",                 // trailing dash
		"my--api",             // double dash
		"x" + repeat("-", 70), // too long
	}
	for _, n := range cases {
		if err := ProjectName(n); err == nil {
			t.Errorf("ProjectName(%q) expected error, got nil", n)
		}
	}
}

func repeat(s string, n int) string {
	out := ""
	for i := 0; i < n; i++ {
		out += s
	}
	return out
}

func TestOutputDir_NonExistent(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "does-not-exist")
	err := OutputDir(dir, false)
	assert.NoError(t, err)
}

func TestOutputDir_EmptyExists(t *testing.T) {
	dir := t.TempDir()
	err := OutputDir(dir, false)
	assert.NoError(t, err)
}

func TestOutputDir_NonEmptyNoForce(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := OutputDir(dir, false)
	assert.ErrorIs(t, err, ErrDirNotEmpty)
}

func TestOutputDir_NonEmptyWithForce(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := OutputDir(dir, true)
	assert.NoError(t, err)
}

func TestFeatures_OAuthRequiresDB_Pass(t *testing.T) {
	m, err := template.LoadManifest(templates.FS, "fastify")
	assert.NoError(t, err)
	sel := template.SelectionMap{
		"auth": {Name: "auth", Variant: "oauth"},
		"db":   {Name: "db", Variant: "postgres"},
	}
	assert.NoError(t, Features(m, sel))
}

func TestFeatures_OAuthRequiresDB_Fail(t *testing.T) {
	m, err := template.LoadManifest(templates.FS, "fastify")
	assert.NoError(t, err)
	sel := template.SelectionMap{
		"auth": {Name: "auth", Variant: "oauth"},
	}
	err = Features(m, sel)
	assert.ErrorIs(t, err, ErrValidation)
}

func TestFeatures_Jwt_NoDb_OK(t *testing.T) {
	m, err := template.LoadManifest(templates.FS, "fastify")
	assert.NoError(t, err)
	sel := template.SelectionMap{
		"auth": {Name: "auth", Variant: "jwt"},
	}
	assert.NoError(t, Features(m, sel))
}
