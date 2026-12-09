package template

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Use the embedded FS for parsing real manifests — that exercises the YAML
// schema against shipped content, not a stub.
func TestLoadManifest_Fastify(t *testing.T) {
	m, err := LoadManifest(testFS(), "fastify")
	assert.NoError(t, err)
	assert.Equal(t, "fastify", m.Name)
	assert.Equal(t, "Fastify (Node.js)", m.DisplayName)
	assert.Len(t, m.Features, 4)
	assert.Len(t, m.Validations, 1)
	assert.Equal(t, "oauth-requires-db", m.Validations[0].ID)
}

func TestLoadManifest_NotFound(t *testing.T) {
	_, err := LoadManifest(testFS(), "nope")
	assert.Error(t, err)
}

func TestManifest_FeatureLookup(t *testing.T) {
	m, _ := LoadManifest(testFS(), "fastify")
	auth := m.Feature("auth")
	if assert.NotNil(t, auth) {
		assert.Equal(t, []string{"jwt", "oauth"}, auth.Variants)
		assert.Equal(t, "auth-{{variant}}", auth.Overlay)
	}
	assert.Nil(t, m.Feature("nonexistent"))
}

func TestResolveOverlay_WithVariant(t *testing.T) {
	m, _ := LoadManifest(testFS(), "fastify")
	auth := m.Feature("auth")
	assert.Equal(t, "auth-jwt", auth.ResolveOverlay("jwt"))
	assert.Equal(t, "auth-oauth", auth.ResolveOverlay("oauth"))
}

func TestResolveOverlays_DeterministicOrder(t *testing.T) {
	m, _ := LoadManifest(testFS(), "fastify")
	sel := SelectionMap{
		"docker": {Name: "docker", Variant: "true"},
		"auth":   {Name: "auth", Variant: "jwt"},
		"ci":     {Name: "ci", Variant: "github"},
		"db":     {Name: "db", Variant: "postgres"},
	}
	out, err := m.ResolveOverlays(sel)
	assert.NoError(t, err)
	want := []string{"auth-jwt", "ci-github", "db-postgres", "docker"}
	got := make([]string, len(out))
	for i, o := range out {
		got[i] = o.Dir
	}
	assert.Equal(t, want, got, "overlays should be alphabetical by feature name")
}

func TestResolveOverlays_UnknownVariant(t *testing.T) {
	m, _ := LoadManifest(testFS(), "fastify")
	sel := SelectionMap{"auth": {Name: "auth", Variant: "weird"}}
	_, err := m.ResolveOverlays(sel)
	assert.Error(t, err)
}

func TestResolveOverlays_UnknownFeature(t *testing.T) {
	m, _ := LoadManifest(testFS(), "fastify")
	sel := SelectionMap{"unknown": {Name: "unknown", Variant: "true"}}
	_, err := m.ResolveOverlays(sel)
	assert.Error(t, err)
}
