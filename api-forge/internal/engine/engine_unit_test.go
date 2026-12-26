package engine

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/AdamGabriel1/go-web-services/api-forge/internal/template"
	"github.com/AdamGabriel1/go-web-services/api-forge/templates"
)

func TestTreeString_BaseOnly(t *testing.T) {
	plan, err := template.BuildPlan(templates.FS, template.PlanSpec{
		Stack: "fastify", Base: "base",
	}, template.Data{ProjectName: "myapi", Stack: "fastify"})
	assert.NoError(t, err)
	tree := TreeString(plan)
	assert.Contains(t, tree, "package.json")
	assert.Contains(t, tree, "src")
	assert.Contains(t, tree, "├──")
}

func TestTreeString_EmptyPlan(t *testing.T) {
	tree := TreeString(nil)
	assert.Equal(t, "", tree)
}

func TestTreeString_FileKindAnnotations(t *testing.T) {
	plan := []template.PlanEntry{
		{RelPath: "Dockerfile", Content: []byte("FROM x")},
		{RelPath: ".github/workflows/ci.yml", Content: []byte("name: CI")},
		{RelPath: "src/db/index.js", Content: []byte("// js")},
		{RelPath: "src/main.go", Content: []byte("package main")},
		{RelPath: "src/App.java", Content: []byte("class App")},
		{RelPath: "foo.json", Content: []byte("{}")},
		{RelPath: "bar.yaml", Content: []byte("x: y")},
		{RelPath: ".env.example", Content: []byte("FOO=bar")},
		{RelPath: "src/plugins/auth.js", Content: []byte("// auth")},
	}
	tree := TreeString(plan)
	assert.Contains(t, tree, "[docker]")
	assert.Contains(t, tree, "[ci]")
	assert.Contains(t, tree, "[db]")
	assert.Contains(t, tree, "[go]")
	assert.Contains(t, tree, "[java]")
	assert.Contains(t, tree, "[json]")
	assert.Contains(t, tree, "[yml]")
	assert.Contains(t, tree, "[env]")
	assert.Contains(t, tree, "[auth]")
}

func TestFormatDryRun(t *testing.T) {
	res, err := Run(testCtx(), templates.FS, Options{
		ProjectName: "myapi",
		Stack:       "fastify",
		Auth:        "jwt",
		Docker:      true,
		CI:          "github",
		DryRun:      true,
		Out:         "./myapi",
	})
	assert.NoError(t, err)
	out := FormatDryRun(res)
	assert.Contains(t, out, "[dry-run] stack: fastify")
	assert.Contains(t, out, "[dry-run] destination:")
	assert.Contains(t, out, "[dry-run] tree:")
	assert.Contains(t, out, "[dry-run] hooks that would run:")
	assert.Contains(t, out, "npm install")
	assert.True(t, strings.HasPrefix(out, "[dry-run]"))
}

func TestTreeString_DeterministicOrder(t *testing.T) {
	plan, _ := template.BuildPlan(templates.FS, template.PlanSpec{
		Stack: "fastify", Base: "base",
		Overlays: []template.ResolvedOverlay{{Feature: "docker", Dir: "docker"}},
	}, template.Data{ProjectName: "x", Stack: "fastify"})
	t1 := TreeString(plan)
	t2 := TreeString(plan)
	assert.Equal(t, t1, t2)
}
