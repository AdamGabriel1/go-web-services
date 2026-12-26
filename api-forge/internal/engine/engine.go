// Package engine orchestrates the whole generation flow: resolve selection
// against a manifest, build the file plan, validate inputs, write atomically,
// run hooks, and report the resulting tree.
package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/AdamGabriel1/go-web-services/api-forge/internal/hooks"
	"github.com/AdamGabriel1/go-web-services/api-forge/internal/template"
	"github.com/AdamGabriel1/go-web-services/api-forge/internal/validate"
)

// Version is the api-forge binary version, injected via -ldflags at build time.
// It defaults to "dev" when not set (e.g. `go build` without flags).
var Version = "dev"

// Options is the full input to a single `api-forge new` invocation.
type Options struct {
	ProjectName string
	Stack       string
	Auth        string // "none" if empty
	DB          string
	CI          string
	Docker      bool
	Out         string // destination dir; if "" defaults to "./<name>"
	Vars        map[string]string
	DryRun      bool
	NoHooks     bool
	Force       bool
	// ForceOverwrite allows overwriting preexisting files. Without it, a
	// destination file that already exists (in --force mode) is a hard error.
	ForceOverwrite bool
	// Stdout/Stderr let tests capture output. Default to os.Stdout/Stderr.
	Stdout io.Writer
	Stderr io.Writer
}

// Result describes what was (or would be) generated.
type Result struct {
	Stack    string
	OutDir   string
	Plan     []template.PlanEntry
	Overlays []template.ResolvedOverlay
	Hooks    []template.Hook // hooks that ran (or would run if DryRun)
	Manifest *template.Manifest
}

// MetaFile is the JSON file written at the destination root describing the
// generation. Useful for future `update` commands (out of scope).
const MetaFile = ".api-forge.json"

// GenerateMeta is the on-disk shape of `.api-forge.json`.
type GenerateMeta struct {
	CLIVersion  string            `json:"cli_version"`
	Stack       string            `json:"stack"`
	ProjectName string            `json:"project_name"`
	Features    map[string]string `json:"features"`
	Overlays    []string          `json:"overlays"`
	GeneratedAt string            `json:"generated_at"`
}

// Engine ties together the manifest, validator, renderer and hook runner.
// It is stateless; all per-run state lives in Options and Result.
type Engine struct{}

// selectionFrom builds a SelectionMap from Options.
func selectionFrom(o Options) template.SelectionMap {
	sel := template.SelectionMap{}
	if o.Auth != "" && o.Auth != "none" {
		sel["auth"] = template.FeatureSelection{Name: "auth", Variant: o.Auth}
	}
	if o.DB != "" && o.DB != "none" {
		sel["db"] = template.FeatureSelection{Name: "db", Variant: o.DB}
	}
	if o.CI != "" && o.CI != "none" {
		sel["ci"] = template.FeatureSelection{Name: "ci", Variant: o.CI}
	}
	if o.Docker {
		sel["docker"] = template.FeatureSelection{Name: "docker", Variant: "true"}
	}
	return sel
}

// dataFrom builds the template.Data context from Options + manifest.
func dataFrom(o Options) template.Data {
	return template.Data{
		ProjectName: o.ProjectName,
		Stack:       o.Stack,
		Auth:        o.Auth,
		DB:          o.DB,
		CI:          o.CI,
		Docker:      o.Docker,
		Vars:        o.Vars,
	}
}

// Run executes the full flow and returns the Result.
//
// Order:
//  1. Validate name.
//  2. Load manifest.
//  3. Validate feature combination against manifest.validations.
//  4. Resolve overlays.
//  5. Build plan (rendering every template in memory).
//  6. If --dry-run: report plan + hooks, return early without writing.
//  7. Validate destination dir (force / overwrite rules).
//  8. Write atomically to <out>.tmp-<rand>, then rename.
//  9. Write .api-forge.json meta file.
//
// 10. Run hooks (unless --no-hooks).
//
// All errors are typed (see validate.Err* and hooks.Err*) so the CLI can map
// them to dedicated exit codes.
func Run(ctx context.Context, fsys template.FSProvider, o Options) (*Result, error) {
	out := o.Out
	if out == "" {
		out = "./" + o.ProjectName
	}
	if o.Stdout == nil {
		o.Stdout = os.Stdout
	}
	if o.Stderr == nil {
		o.Stderr = os.Stderr
	}

	if err := validate.ProjectName(o.ProjectName); err != nil {
		return nil, err
	}

	m, err := template.LoadManifest(fsys, o.Stack)
	if err != nil {
		return nil, err
	}

	sel := selectionFrom(o)
	if err := validate.Features(m, sel); err != nil {
		return nil, err
	}

	overlays, err := m.ResolveOverlays(sel)
	if err != nil {
		return nil, err
	}

	plan, err := template.BuildPlan(fsys, template.PlanSpec{
		Stack:    o.Stack,
		Base:     "base",
		Overlays: overlays,
	}, dataFrom(o))
	if err != nil {
		return nil, err
	}

	res := &Result{
		Stack:    o.Stack,
		OutDir:   out,
		Plan:     plan,
		Overlays: overlays,
		Hooks:    m.Hooks.PostGenerate,
		Manifest: m,
	}

	if o.DryRun {
		return res, nil
	}

	if err := validate.OutputDir(out, o.Force); err != nil {
		return nil, err
	}

	if err := writeAtomic(fsys, out, plan, o); err != nil {
		return nil, err
	}

	// Audit meta. Written after the rename so a missing meta file means an
	// interrupted generation.
	if err := writeMeta(out, o, overlays); err != nil {
		return nil, fmt.Errorf("write %s: %w", MetaFile, err)
	}

	if !o.NoHooks {
		runner := &hooks.Runner{Dir: out}
		active := sel.ActiveFeatures()
		if err := runner.RunAll(ctx, m.Hooks.PostGenerate, active); err != nil {
			// Hook failure is non-fatal to the on-disk tree; surface the path so
			// the user can decide whether to delete the generated dir.
			fmt.Fprintf(o.Stderr, "hook failed: %v\n", err)
			fmt.Fprintf(o.Stderr, "the project was generated at %s — review and finish manually\n", out)
			return res, &HookError{Cause: err, Dir: out}
		}
	}

	return res, nil
}

// HookError wraps a hook failure and remembers the on-disk path that was
// already produced. The CLI maps it to exit code 4.
type HookError struct {
	Cause error
	Dir   string
}

func (e *HookError) Error() string { return e.Cause.Error() }
func (e *HookError) Unwrap() error { return e.Cause }

// writeAtomic writes the plan into a sibling temp dir, then renames it to
// the final destination. On any error the temp dir is removed.
func writeAtomic(_ template.FSProvider, out string, plan []template.PlanEntry, o Options) error {
	abs, err := filepath.Abs(out)
	if err != nil {
		return fmt.Errorf("resolve %s: %w", out, err)
	}
	parent := filepath.Dir(abs)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return fmt.Errorf("mkdir parent %s: %w", parent, err)
	}
	tmp, err := os.MkdirTemp(parent, filepath.Base(abs)+".tmp-*")
	if err != nil {
		return fmt.Errorf("mktemp: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(tmp) }

	for _, e := range plan {
		dst := filepath.Join(tmp, filepath.FromSlash(e.RelPath))
		if err := writeFile(dst, e.Content, os.FileMode(e.Mode), o.ForceOverwrite); err != nil {
			cleanup()
			return fmt.Errorf("write %s: %w", e.RelPath, err)
		}
	}

	// Atomic rename. On Windows, if the destination exists we must remove it
	// first (only allowed under --force / --force-overwrite, which the caller
	// has already validated).
	if _, err := os.Stat(abs); err == nil {
		// destination exists — only allowed with --force
		if !o.Force {
			cleanup()
			return fmt.Errorf("%w: %s exists", ErrDirExists, abs)
		}
		if err := os.RemoveAll(abs); err != nil {
			cleanup()
			return fmt.Errorf("remove existing %s: %w", abs, err)
		}
	}
	if err := os.Rename(tmp, abs); err != nil {
		cleanup()
		return fmt.Errorf("rename %s -> %s: %w", tmp, abs, err)
	}
	return nil
}

var ErrDirExists = errors.New("destination directory exists")

// writeFile writes a file at the given path, creating parent directories as
// needed. If overwrite is false and the file already exists, it returns an
// error (the renderer already prevents intra-template conflicts, but a
// preexisting file from the user must be respected).
func writeFile(dst string, content []byte, mode os.FileMode, overwrite bool) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if !overwrite {
		if _, err := os.Stat(dst); err == nil {
			return fmt.Errorf("%w: %s (use --force-overwrite to allow)", ErrFileExists, dst)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return os.WriteFile(dst, content, mode)
}

var ErrFileExists = errors.New("file already exists")

// writeMeta writes the .api-forge.json audit file at the destination root.
func writeMeta(out string, o Options, overlays []template.ResolvedOverlay) error {
	meta := GenerateMeta{
		CLIVersion:  Version,
		Stack:       o.Stack,
		ProjectName: o.ProjectName,
		Features: map[string]string{
			"auth":   o.Auth,
			"db":     o.DB,
			"ci":     o.CI,
			"docker": boolStr(o.Docker),
		},
		Overlays:    overlayNames(overlays),
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
	}
	raw, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, MetaFile), raw, 0o644)
}

func overlayNames(os []template.ResolvedOverlay) []string {
	out := make([]string, len(os))
	for i, o := range os {
		out[i] = o.Dir
	}
	return out
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// randSuffix is the random token appended to temp dirs (4 bytes hex). It is
// currently unused — kept as a reminder that temp dir naming could be
// deterministic in tests — but reserved for future use.
func randSuffix() string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "dead"
	}
	return hex.EncodeToString(b)
}

var _ = randSuffix

// TreeString formats the plan as a deterministic ASCII tree. It is used both
// for `--dry-run` output and the post-generation summary.
func TreeString(plan []template.PlanEntry) string {
	type node struct {
		name     string
		children map[string]*node
		isFile   bool
	}
	root := &node{name: "", children: map[string]*node{}}
	insert := func(rel string) {
		parts := strings.Split(filepath.ToSlash(rel), "/")
		cur := root
		for i, p := range parts {
			isFile := i == len(parts)-1
			n, ok := cur.children[p]
			if !ok {
				n = &node{name: p, children: map[string]*node{}, isFile: isFile}
				cur.children[p] = n
			}
			cur = n
		}
	}
	for _, e := range plan {
		insert(e.RelPath)
	}

	var b strings.Builder
	var walk func(*node, string, string)
	walk = func(n *node, prefix, pathPrefix string) {
		names := make([]string, 0, len(n.children))
		for k := range n.children {
			names = append(names, k)
		}
		sort.Strings(names)
		for i, k := range names {
			c := n.children[k]
			last := i == len(names)-1
			branch := "├── "
			cont := "│   "
			if last {
				branch = "└── "
				cont = "    "
			}
			kind := " "
			fullPath := path.Join(pathPrefix, k)
			if c.isFile {
				kind = fileKind(fullPath)
			}
			b.WriteString(prefix + branch + kind + " " + k + "\n")
			walk(c, prefix+cont, fullPath)
		}
	}
	walk(root, "", "")
	return b.String()
}

// fileKind returns a short tag for tree annotations. The full relative path is
// passed so a file under `.github/workflows/` is annotated as CI even though
// its basename (e.g. "ci.yml") might also match the yml rule.
func fileKind(path string) string {
	low := strings.ToLower(path)
	switch {
	case strings.Contains(low, "dockerfile"):
		return "[docker]"
	case strings.Contains(low, ".github") || strings.Contains(low, ".gitlab"):
		return "[ci]"
	case strings.Contains(low, "auth"):
		return "[auth]"
	case strings.Contains(low, "/db/") || strings.Contains(low, "datasource") || strings.Contains(low, "postgres"):
		return "[db]"
	case strings.Contains(low, ".env"):
		return "[env]"
	case strings.HasSuffix(low, ".json"):
		return "[json]"
	case strings.HasSuffix(low, ".go"):
		return "[go]"
	case strings.HasSuffix(low, ".js"):
		return "[js]"
	case strings.HasSuffix(low, ".java"):
		return "[java]"
	case strings.HasSuffix(low, ".yml"), strings.HasSuffix(low, ".yaml"):
		return "[yml]"
	}
	return "[file]"
}

// FormatDryRun renders the plan + hooks as a `--dry-run` report. Each line is
// prefixed with `[dry-run]` so a caller can grep for it.
func FormatDryRun(res *Result) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[dry-run] stack: %s\n", res.Stack)
	fmt.Fprintf(&b, "[dry-run] destination: %s\n", res.OutDir)
	fmt.Fprintf(&b, "[dry-run] overlays: %s\n", strings.Join(overlayNames(res.Overlays), ", "))
	if len(res.Overlays) == 0 {
		fmt.Fprintf(&b, "[dry-run] overlays: (none)\n")
	}
	fmt.Fprintf(&b, "[dry-run] tree:\n")
	for _, line := range strings.Split(TreeString(res.Plan), "\n") {
		if line == "" {
			continue
		}
		fmt.Fprintf(&b, "[dry-run]   %s\n", line)
	}
	fmt.Fprintf(&b, "[dry-run] hooks that would run:\n")
	anyHook := false
	for _, h := range res.Hooks {
		if h.When == "" || h.When == "always" || res.Manifest != nil {
			fmt.Fprintf(&b, "[dry-run]   %s  (when=%s)\n", h.Cmd, defaultWhen(h.When))
			anyHook = true
		}
	}
	if !anyHook {
		fmt.Fprintf(&b, "[dry-run]   (none)\n")
	}
	return b.String()
}

func defaultWhen(w string) string {
	if w == "" {
		return "always"
	}
	return w
}
