// Package template loads embedded manifests, resolves overlays and renders
// scaffolded projects into a destination directory.
package template

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Manifest describes a single stack. It is loaded from the embedded
// `templates/stacks/<stack>/manifest.yaml` file and drives validation,
// overlay resolution and hook scheduling.
type Manifest struct {
	Name         string        `yaml:"name"`
	DisplayName  string        `yaml:"display_name"`
	Placeholders []Placeholder `yaml:"placeholders"`
	Features     []Feature     `yaml:"features"`
	Hooks        Hooks         `yaml:"hooks"`
	Validations  []Validation  `yaml:"validations"`
	Run          RunSteps      `yaml:"run"` // contextual next-steps
}

// Placeholder is a named variable rendered into the templates.
type Placeholder struct {
	Name     string `yaml:"name"`
	Required bool   `yaml:"required"`
	Default  string `yaml:"default"`
}

// Feature is a toggler overlay group (e.g. auth, db, ci).
type Feature struct {
	Name     string   `yaml:"name"`
	Variants []string `yaml:"variants"`
	Overlay  string   `yaml:"overlay"`  // may contain {{variant}}
	Requires []string `yaml:"requires"` // feature names required (any variant)
}

// Hooks groups post-generation hooks by phase.
type Hooks struct {
	PostGenerate []Hook `yaml:"post_generate"`
}

// Hook is a single command executed after the scaffold is written.
type Hook struct {
	Cmd  string `yaml:"cmd"`
	When string `yaml:"when"` // "always", or a feature name / "ci" alias
}

// Validation is a declarative cross-feature rule.
//
// Expression grammar (intentionally tiny):
//
//	"<lhs> == '<value>' -> <rhs> != ''"
//	"<lhs> == '<value>' -> <rhs> == '<value>'"
//
// The left side is a precondition; the right side is the requirement that
// must hold when the precondition is satisfied.
type Validation struct {
	ID      string `yaml:"id"`
	Expr    string `yaml:"expr"`
	Message string `yaml:"message"`
}

// RunSteps is the per-stack next-steps block printed after generation.
type RunSteps struct {
	Cmd []string `yaml:"cmd"`
}

// StackDir returns the embedded directory for a stack.
func StackDir(stack string) string {
	return path.Join("stacks", stack)
}

// LoadManifest reads and parses the manifest for the given stack from the
// embedded FS. It returns ErrStackNotFound when the stack is unknown.
func LoadManifest(fsys FSProvider, stack string) (*Manifest, error) {
	p := path.Join(StackDir(stack), "manifest.yaml")
	raw, err := fsys.ReadFile(p)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrStackNotFound, stack)
		}
		return nil, fmt.Errorf("read manifest %s: %w", p, err)
	}
	var m Manifest
	if err := yaml.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("parse manifest %s: %w", p, err)
	}
	if m.Name == "" {
		m.Name = stack
	}
	if err := m.Validate(); err != nil {
		return nil, fmt.Errorf("manifest %s invalid: %w", stack, err)
	}
	return &m, nil
}

// ListStacks returns the names of every stack discoverable in the embedded
// `stacks/` directory, sorted alphabetically.
func ListStacks(fsys FSProvider) ([]string, error) {
	entries, err := fsys.ReadDir("stacks")
	if err != nil {
		return nil, fmt.Errorf("read stacks dir: %w", err)
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return out, nil
}

// Feature returns the named feature or nil if absent.
func (m *Manifest) Feature(name string) *Feature {
	for i := range m.Features {
		if m.Features[i].Name == name {
			return &m.Features[i]
		}
	}
	return nil
}

// Validate runs internal consistency checks on the manifest itself.
func (m *Manifest) Validate() error {
	if m.Name == "" {
		return errors.New("manifest: name is required")
	}
	for i, f := range m.Features {
		if f.Name == "" {
			return fmt.Errorf("manifest %s: feature[%d] missing name", m.Name, i)
		}
		if f.Overlay == "" {
			return fmt.Errorf("manifest %s: feature %s missing overlay", m.Name, f.Name)
		}
		// variants and {{variant}} should be consistent
		if len(f.Variants) > 0 && !strings.Contains(f.Overlay, "{{variant}}") {
			return fmt.Errorf("manifest %s: feature %s has variants but overlay %q lacks {{variant}}", m.Name, f.Name, f.Overlay)
		}
		if strings.Contains(f.Overlay, "{{variant}}") && len(f.Variants) == 0 {
			return fmt.Errorf("manifest %s: feature %s overlay uses {{variant}} but declares no variants", m.Name, f.Name)
		}
	}
	return nil
}

// ResolveOverlay expands {{variant}} in the overlay template string.
func (f *Feature) ResolveOverlay(variant string) string {
	return strings.ReplaceAll(f.Overlay, "{{variant}}", variant)
}

var ErrStackNotFound = errors.New("stack not found")
