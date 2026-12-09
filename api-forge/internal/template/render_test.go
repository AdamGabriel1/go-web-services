package template

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRenderFile_BasicPlaceholders(t *testing.T) {
	out, err := RenderFile("x.tmpl", "name={{.ProjectName}} stack={{.Stack}}", Data{
		ProjectName: "my-api",
		Stack:       "fastify",
	})
	assert.NoError(t, err)
	assert.Equal(t, "name=my-api stack=fastify", out)
}

func TestRenderFile_ConditionalBlocks(t *testing.T) {
	tmpl := `before{{if eq .Auth "jwt"}}
JWT=true{{end}}after`
	out, err := RenderFile("x.tmpl", tmpl, Data{Auth: "jwt"})
	assert.NoError(t, err)
	assert.Contains(t, out, "JWT=true")

	out, err = RenderFile("x.tmpl", tmpl, Data{Auth: "none"})
	assert.NoError(t, err)
	assert.NotContains(t, out, "JWT=true")
}

func TestRenderFile_KebabFunc(t *testing.T) {
	out, err := RenderFile("x.tmpl", `{{kebab .ProjectName}}`, Data{ProjectName: "MyAPI"})
	assert.NoError(t, err)
	assert.Equal(t, "my-api", out)
}

func TestRenderFile_PascalFunc(t *testing.T) {
	out, err := RenderFile("x.tmpl", `{{pascal .ProjectName}}`, Data{ProjectName: "my-api"})
	assert.NoError(t, err)
	assert.Equal(t, "MyApi", out)
}

func TestBuildPlan_BaseOnly_Fastify(t *testing.T) {
	plan, err := BuildPlan(testFS(), PlanSpec{Stack: "fastify", Base: "base"}, Data{
		ProjectName: "myapi",
		Stack:       "fastify",
	})
	assert.NoError(t, err)
	// fastify base has: package.json.tmpl, src/index.js.tmpl, README.md.tmpl, .gitignore, .eslintrc.json
	names := planNames(plan)
	assert.Contains(t, names, "package.json")
	assert.Contains(t, names, "src/index.js")
	assert.Contains(t, names, "README.md")
	assert.Contains(t, names, ".gitignore")
	assert.Contains(t, names, ".eslintrc.json")
}

func TestBuildPlan_WithOverlays(t *testing.T) {
	plan, err := BuildPlan(testFS(), PlanSpec{
		Stack:    "fastify",
		Base:     "base",
		Overlays: []ResolvedOverlay{{Feature: "docker", Dir: "docker"}},
	}, Data{ProjectName: "myapi", Stack: "fastify"})
	assert.NoError(t, err)
	names := planNames(plan)
	assert.Contains(t, names, "Dockerfile")
	assert.Contains(t, names, ".dockerignore")
	assert.Contains(t, names, "docker-compose.yml")
}

func TestBuildPlan_ConflictDetection(t *testing.T) {
	// Build an in-memory FS with two overlays that both want the same file.
	// Use fstest.MapFS via FSProvider.
	fsys := newConflictFS()
	_, err := BuildPlan(fsys, PlanSpec{
		Stack:    "fake",
		Base:     "base",
		Overlays: []ResolvedOverlay{{Feature: "a", Dir: "ov-a"}, {Feature: "b", Dir: "ov-b"}},
	}, Data{ProjectName: "x", Stack: "fake"})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "conflict")
}

func planNames(plan []PlanEntry) []string {
	out := make([]string, len(plan))
	for i, e := range plan {
		out[i] = e.RelPath
	}
	return out
}
