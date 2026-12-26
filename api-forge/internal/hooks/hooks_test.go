package hooks

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/AdamGabriel1/go-web-services/api-forge/internal/template"
)

func TestShouldRun_Always(t *testing.T) {
	assert.True(t, ShouldRun(template.Hook{When: "always"}, []string{}))
	assert.True(t, ShouldRun(template.Hook{When: ""}, []string{}))
}

func TestShouldRun_Feature(t *testing.T) {
	h := template.Hook{When: "docker"}
	assert.True(t, ShouldRun(h, []string{"docker"}))
	assert.False(t, ShouldRun(h, []string{"auth"}))
}

func TestShouldRun_CIAlias(t *testing.T) {
	h := template.Hook{When: "ci"}
	assert.True(t, ShouldRun(h, []string{"ci"}))
	assert.False(t, ShouldRun(h, []string{"docker"}))
}

func TestRunner_Success(t *testing.T) {
	dir := t.TempDir()
	r := &Runner{Dir: dir, Timeout: 5 * time.Second}
	if runtime.GOOS == "windows" {
		err := r.Run(context.Background(), template.Hook{Cmd: "echo hello > out.txt"})
		assert.NoError(t, err)
	} else {
		err := r.Run(context.Background(), template.Hook{Cmd: "echo hello > out.txt"})
		assert.NoError(t, err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "out.txt"))
	assert.NoError(t, err)
	assert.Contains(t, string(got), "hello")
}

func TestRunner_NonZeroExit(t *testing.T) {
	dir := t.TempDir()
	r := &Runner{Dir: dir, Timeout: 5 * time.Second}
	err := r.Run(context.Background(), template.Hook{Cmd: "exit 7"})
	assert.Error(t, err)
	var he *ErrHook
	assert.ErrorAs(t, err, &he)
}

func TestRunner_Timeout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sleep + timeout test is unix-specific")
	}
	dir := t.TempDir()
	r := &Runner{Dir: dir, Timeout: 50 * time.Millisecond}
	err := r.Run(context.Background(), template.Hook{Cmd: "sleep 2"})
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrTimeout)
}

func TestRunner_RunAll_StopsOnFirstFailure(t *testing.T) {
	dir := t.TempDir()
	r := &Runner{Dir: dir, Timeout: 5 * time.Second}
	hooks := []template.Hook{
		{Cmd: "echo a > a.txt", When: "always"},
		{Cmd: "exit 1", When: "always"},
		{Cmd: "echo b > b.txt", When: "always"},
	}
	err := r.RunAll(context.Background(), hooks, []string{})
	assert.Error(t, err)
	// a.txt should exist (first hook ran)
	_, err = os.Stat(filepath.Join(dir, "a.txt"))
	assert.NoError(t, err)
	// b.txt should NOT exist (third hook skipped after failure)
	_, err = os.Stat(filepath.Join(dir, "b.txt"))
	assert.True(t, os.IsNotExist(err), "third hook should not have run")
}

func TestFormatNextSteps(t *testing.T) {
	m := &template.Manifest{
		Name: "fastify",
		Run: template.RunSteps{Cmd: []string{
			"npm install", "npm run dev",
		}},
	}
	out := FormatNextSteps(m, "myapi")
	assert.Contains(t, out, "cd myapi")
	assert.Contains(t, out, "npm install")
	assert.Contains(t, out, "npm run dev")
}
