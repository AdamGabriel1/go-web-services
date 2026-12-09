package template

import (
	"bytes"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"strings"
	"text/template"
	"unicode"
)

// TemplateFuncs are the custom template helpers available inside every .tmpl
// file rendered by api-forge. They are intentionally small and pure.
var TemplateFuncs = template.FuncMap{
	"kebab":  toKebab,
	"snake":  toSnake,
	"pascal": toPascal,
	"camel":  toCamel,
	"lower":  strings.ToLower,
	"upper":  strings.ToUpper,
	// title: simple wrapper; we don't use golang.org/x/text/cases because
	// the func only needs ASCII casing for template strings.
	"title": func(s string) string {
		if s == "" {
			return s
		}
		r := []rune(s)
		r[0] = unicode.ToUpper(r[0])
		return string(r)
	},
}

// Data is the root template execution context. Every overlay and base file
// sees the same Data: project_name plus the variant strings and a map for
// arbitrary --var overrides.
type Data struct {
	ProjectName string
	Stack       string
	Auth        string
	DB          string
	CI          string
	Docker      bool
	Vars        map[string]string
}

// MergeVars returns a copy of d.Vars with the given key/values layered in.
func (d Data) MergeVars(extra map[string]string) map[string]string {
	out := make(map[string]string, len(d.Vars)+len(extra))
	for k, v := range d.Vars {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

// RenderFile renders a single template text against Data.
func RenderFile(name, text string, data Data) (string, error) {
	tmpl, err := template.New(name).Funcs(TemplateFuncs).Parse(text)
	if err != nil {
		return "", fmt.Errorf("parse template %s: %w", name, err)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("execute template %s: %w", name, err)
	}
	return buf.String(), nil
}

// PlanEntry is one file that will be written to the destination.
type PlanEntry struct {
	// RelPath is the destination path relative to out, OS-cleaned. Template
	// source path uses '/' separators (embed.FS); the destination uses the
	// host OS separator.
	RelPath string
	// Content is the rendered bytes.
	Content []byte
	// Mode is the file mode to set (0755 for scripts, 0644 otherwise).
	Mode FileMode
}

// FileMode is the POSIX file mode to use for a generated file.
type FileMode uint32

const (
	ModeRegular FileMode = 0644
	ModeExec    FileMode = 0755
)

// PlanSpec describes what to render: base dir + ordered overlays.
type PlanSpec struct {
	Stack    string
	Base     string
	Overlays []ResolvedOverlay
}

// BuildPlan walks the embedded template tree (base + overlays) and produces
// the deterministic list of files to write. Overlays are layered in order;
// any duplicate path between base and an overlay (or between two overlays)
// is an error: api-forge never silently overwrites.
//
// The directory `dryrun/` is optional and can be used to test hooks without
// touching disk; here it is unused.
func BuildPlan(fsys FSProvider, spec PlanSpec, data Data) ([]PlanEntry, error) {
	seen := map[string]string{} // relpath → owning source (for conflict msgs)
	var out []PlanEntry

	dirs := []string{spec.Base}
	for _, o := range spec.Overlays {
		dirs = append(dirs, o.Dir)
	}
	for _, sub := range dirs {
		root := path.Join(StackDir(spec.Stack), sub)
		err := fs.WalkDir(fsys, root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			rel := strings.TrimPrefix(p, root+"/")
			if rel == p {
				// p was equal to root, shouldn't happen post IsDir check
				return nil
			}
			// Compute destination path: strip ".tmpl" suffix if present.
			relDest := strings.TrimSuffix(rel, ".tmpl")
			relDest = filepath.FromSlash(relDest)

			// Conflict detection.
			if owner, exists := seen[relDest]; exists {
				return fmt.Errorf("file conflict: %q claimed by both %q and %q — overlays must not collide", relDest, owner, sub)
			}
			seen[relDest] = sub

			raw, rerr := fsys.ReadFile(p)
			if rerr != nil {
				return fmt.Errorf("read %s: %w", p, rerr)
			}
			rendered, rerr := RenderFile(p, string(raw), data)
			if rerr != nil {
				return rerr
			}
			out = append(out, PlanEntry{
				RelPath: relDest,
				Content: []byte(rendered),
				Mode:    pickMode(relDest),
			})
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("walk %s: %w", root, err)
		}
	}
	return out, nil
}

// pickMode returns exec mode for known script extensions.
func pickMode(rel string) FileMode {
	switch {
	case strings.HasSuffix(rel, ".sh"),
		strings.HasSuffix(rel, "mvnw"),
		strings.HasSuffix(rel, "gradlew"),
		strings.HasSuffix(rel, ".ps1"):
		return ModeExec
	}
	return ModeRegular
}
