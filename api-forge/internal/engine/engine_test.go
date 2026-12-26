package engine

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/AdamGabriel1/go-web-services/api-forge/internal/template"
	"github.com/AdamGabriel1/go-web-services/api-forge/internal/validate"
	"github.com/AdamGabriel1/go-web-services/api-forge/templates"
)

// helper: run engine in tempdir.
func runInTemp(t *testing.T, opts Options) (*Result, string) {
	t.Helper()
	dir := t.TempDir()
	opts.Out = filepath.Join(dir, opts.ProjectName)
	opts.NoHooks = true
	res, err := Run(context.Background(), templates.FS, opts)
	require.NoError(t, err)
	return res, dir
}

func TestRun_Fastify_BaseOnly(t *testing.T) {
	res, _ := runInTemp(t, Options{
		ProjectName: "myapi",
		Stack:       "fastify",
	})
	// key files exist
	for _, rel := range []string{"package.json", "src/index.js", "README.md", ".gitignore"} {
		_, err := os.Stat(filepath.Join(res.OutDir, rel))
		assert.NoError(t, err, "missing %s", rel)
	}
	// meta file
	_, err := os.Stat(filepath.Join(res.OutDir, ".api-forge.json"))
	assert.NoError(t, err)
	// package.json contains name
	raw, _ := os.ReadFile(filepath.Join(res.OutDir, "package.json"))
	assert.Contains(t, string(raw), `"name": "myapi"`)
}

func TestRun_Fastify_FullFeatureSet(t *testing.T) {
	res, _ := runInTemp(t, Options{
		ProjectName: "myapi",
		Stack:       "fastify",
		Auth:        "jwt",
		DB:          "postgres",
		Docker:      true,
		CI:          "github",
	})
	// overlays shipped files
	for _, rel := range []string{
		"Dockerfile",
		".dockerignore",
		"docker-compose.yml",
		".github/workflows/ci.yml",
		"src/plugins/auth.js",
		"src/db/index.js",
	} {
		_, err := os.Stat(filepath.Join(res.OutDir, rel))
		assert.NoError(t, err, "missing overlay file %s", rel)
	}
}

func TestRun_DryRun_DoesNotWrite(t *testing.T) {
	dir := t.TempDir()
	opts := Options{
		ProjectName: "myapi",
		Stack:       "fastify",
		Out:         filepath.Join(dir, "myapi"),
		DryRun:      true,
	}
	res, err := Run(context.Background(), templates.FS, opts)
	require.NoError(t, err)
	assert.NotNil(t, res)
	// directory must not exist
	_, err = os.Stat(opts.Out)
	assert.True(t, os.IsNotExist(err), "dry-run must not create files")
}

func TestRun_InvalidName(t *testing.T) {
	_, err := Run(context.Background(), templates.FS, Options{
		ProjectName: "BadName",
		Stack:       "fastify",
	})
	assert.ErrorIs(t, err, validate.ErrInvalidName)
}

func TestRun_OAuthWithoutDB_Fails(t *testing.T) {
	_, err := Run(context.Background(), templates.FS, Options{
		ProjectName: "myapi",
		Stack:       "fastify",
		Auth:        "oauth",
	})
	assert.ErrorIs(t, err, validate.ErrValidation)
}

func TestRun_DirNotEmpty_NoForce(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "myapi")
	require.NoError(t, os.Mkdir(target, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(target, "x"), []byte("y"), 0o644))
	_, err := Run(context.Background(), templates.FS, Options{
		ProjectName: "myapi",
		Stack:       "fastify",
		Out:         target,
		NoHooks:     true,
	})
	assert.ErrorIs(t, err, validate.ErrDirNotEmpty)
}

func TestRun_DirNotEmpty_WithForce_Overwrites(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "myapi")
	require.NoError(t, os.Mkdir(target, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(target, "stale.txt"), []byte("y"), 0o644))
	_, err := Run(context.Background(), templates.FS, Options{
		ProjectName: "myapi",
		Stack:       "fastify",
		Out:         target,
		NoHooks:     true,
		Force:       true,
	})
	assert.NoError(t, err)
}

func TestRun_Idempotent_RefusesOverwrite(t *testing.T) {
	res, _ := runInTemp(t, Options{ProjectName: "myapi", Stack: "fastify"})
	// second run without force should fail
	_, err := Run(context.Background(), templates.FS, Options{
		ProjectName: "myapi",
		Stack:       "fastify",
		Out:         res.OutDir,
		NoHooks:     true,
	})
	assert.ErrorIs(t, err, validate.ErrDirNotEmpty)
}

func TestRun_MetaFile_Contents(t *testing.T) {
	res, _ := runInTemp(t, Options{
		ProjectName: "myapi",
		Stack:       "fastify",
		Auth:        "jwt",
		DB:          "postgres",
		Docker:      true,
		CI:          "github",
	})
	raw, err := os.ReadFile(filepath.Join(res.OutDir, ".api-forge.json"))
	require.NoError(t, err)
	body := string(raw)
	assert.Contains(t, body, `"stack": "fastify"`)
	assert.Contains(t, body, `"project_name": "myapi"`)
	assert.Contains(t, body, `"auth": "jwt"`)
	assert.Contains(t, body, `"docker": "true"`)
	assert.Contains(t, body, `"overlays":`)
}

func TestRun_Gin_BaseOnly(t *testing.T) {
	res, _ := runInTemp(t, Options{ProjectName: "myapi", Stack: "gin"})
	for _, rel := range []string{"go.mod", "cmd/main.go", "README.md"} {
		_, err := os.Stat(filepath.Join(res.OutDir, rel))
		assert.NoError(t, err)
	}
}

func TestRun_Spring_BaseOnly(t *testing.T) {
	res, _ := runInTemp(t, Options{ProjectName: "myapi", Stack: "spring"})
	for _, rel := range []string{
		"pom.xml",
		"src/main/java/com/example/demo/Application.java",
		"src/main/resources/application.yml",
		"mvnw",
	} {
		_, err := os.Stat(filepath.Join(res.OutDir, rel))
		assert.NoError(t, err, "missing %s", rel)
	}
}

func TestRun_Spring_WithDocker(t *testing.T) {
	res, _ := runInTemp(t, Options{ProjectName: "myapi", Stack: "spring", Docker: true})
	_, err := os.Stat(filepath.Join(res.OutDir, "Dockerfile"))
	assert.NoError(t, err)
}

// -------- golden file tests --------

// planNames returns the sorted relative paths of a plan.
func planNames(plan []template.PlanEntry) []string {
	out := make([]string, 0, len(plan))
	for _, e := range plan {
		out = append(out, e.RelPath)
	}
	sort.Strings(out)
	return out
}

func TestGolden_Tree_Fastify_Full(t *testing.T) {
	if *updateGoldens {
		writeGolden(t, "testdata/golden/fastify_full.json", goldenFor(Options{
			ProjectName: "myapi",
			Stack:       "fastify",
			Auth:        "jwt",
			DB:          "postgres",
			Docker:      true,
			CI:          "github",
		}))
		return
	}
	want := loadGolden(t, "testdata/golden/fastify_full.json")
	got := goldenFor(Options{
		ProjectName: "myapi",
		Stack:       "fastify",
		Auth:        "jwt",
		DB:          "postgres",
		Docker:      true,
		CI:          "github",
	})
	assert.Equal(t, want, got)
}

func TestGolden_Tree_Fastify_BaseOnly(t *testing.T) {
	if *updateGoldens {
		writeGolden(t, "testdata/golden/fastify_base.json", goldenFor(Options{
			ProjectName: "myapi",
			Stack:       "fastify",
		}))
		return
	}
	want := loadGolden(t, "testdata/golden/fastify_base.json")
	got := goldenFor(Options{
		ProjectName: "myapi",
		Stack:       "fastify",
	})
	assert.Equal(t, want, got)
}

func TestGolden_Tree_Gin_BaseOnly(t *testing.T) {
	if *updateGoldens {
		writeGolden(t, "testdata/golden/gin_base.json", goldenFor(Options{
			ProjectName: "myapi",
			Stack:       "gin",
		}))
		return
	}
	want := loadGolden(t, "testdata/golden/gin_base.json")
	got := goldenFor(Options{
		ProjectName: "myapi",
		Stack:       "gin",
	})
	assert.Equal(t, want, got)
}

func TestGolden_Tree_Spring_BaseOnly(t *testing.T) {
	if *updateGoldens {
		writeGolden(t, "testdata/golden/spring_base.json", goldenFor(Options{
			ProjectName: "myapi",
			Stack:       "spring",
		}))
		return
	}
	want := loadGolden(t, "testdata/golden/spring_base.json")
	got := goldenFor(Options{
		ProjectName: "myapi",
		Stack:       "spring",
	})
	assert.Equal(t, want, got)
}

// goldenFor renders the plan in dry-run and returns a comparable shape.
func goldenFor(opts Options) goldenShape {
	opts.DryRun = true
	// Normalize Out so the golden is portable across machines: if no Out was
	// given the engine defaults to ./<name>, which we represent as "./myapi".
	if opts.Out == "" {
		opts.Out = "./myapi"
	}
	res, err := Run(context.Background(), templates.FS, opts)
	if err != nil {
		return goldenShape{Err: err.Error()}
	}
	out := opts.Out
	// Strip tempdir prefixes if present so machine-local paths don't break goldens.
	if idx := strings.LastIndex(out, "/myapi"); idx >= 0 {
		out = "./myapi"
	}
	return goldenShape{
		Stack:    res.Stack,
		Out:      out,
		Overlays: goldenOverlayNames(res.Overlays),
		Files:    planNames(res.Plan),
	}
}

type goldenShape struct {
	Stack    string   `json:"stack"`
	Out      string   `json:"out"`
	Overlays []string `json:"overlays"`
	Files    []string `json:"files"`
	Err      string   `json:"err,omitempty"`
}

// goldenOverlayNames mirrors overlayNames in engine.go but lives in the test
// package so we don't shadow the production symbol.
func goldenOverlayNames(os []template.ResolvedOverlay) []string {
	out := make([]string, len(os))
	for i, o := range os {
		out[i] = o.Dir
	}
	sort.Strings(out)
	return out
}

// String-based golden load/write — we keep the format simple so it diffs cleanly.

func loadGolden(t *testing.T, path string) goldenShape {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing golden %s (run with -update to create): %v", path, err)
	}
	// minimal JSON parse
	var g goldenShape
	if err := jsonUnmarshal(raw, &g); err != nil {
		t.Fatalf("parse golden %s: %v", path, err)
	}
	// Normalize Out to ./myapi for cross-machine comparison
	if strings.HasPrefix(g.Out, "/") {
		g.Out = "./myapi"
	}
	return g
}

func writeGolden(t *testing.T, path string, g goldenShape) {
	t.Helper()
	// normalize Out to ./myapi
	g.Out = "./myapi"
	raw, err := jsonMarshalIndent(g)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote golden %s", path)
}

func jsonUnmarshal(raw []byte, v interface{}) error {
	return jsonUnmarshalImpl(raw, v)
}

func jsonMarshalIndent(v interface{}) ([]byte, error) {
	return jsonMarshalIndentImpl(v)
}
