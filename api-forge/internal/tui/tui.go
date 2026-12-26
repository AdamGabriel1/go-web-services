// Package tui implements the interactive Bubbletea form for `api-forge new`
// when no flags are supplied. It collects name, stack, auth, db, docker, ci
// and then shows a preview + confirmation before yielding back to the caller.
package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/AdamGabriel1/go-web-services/api-forge/internal/template"
	"github.com/AdamGabriel1/go-web-services/api-forge/templates"
)

// Answers is what the form returns to the caller.
type Answers struct {
	Name   string
	Stack  string
	Auth   string // "none" if not set
	DB     string // "none" if not set
	CI     string // "none" if not set
	Docker bool
	Out    string
}

// Run starts the interactive form. It returns nil answers (and nil error)
// when the user cancels (Esc / Ctrl+C). The form never writes to disk —
// generation happens after Run returns.
func Run() (*Answers, error) {
	stacks, err := template.ListStacks(templates.FS)
	if err != nil {
		return nil, err
	}
	if len(stacks) == 0 {
		return nil, fmt.Errorf("no stacks embedded in binary")
	}

	m := newModel(stacks)
	p := tea.NewProgram(m, tea.WithOutput(os.Stderr))
	out, err := p.Run()
	if err != nil {
		return nil, err
	}
	res := out.(model)
	if res.cancelled {
		return nil, nil
	}
	if !res.confirmed {
		return nil, nil
	}
	a := &Answers{
		Name:   res.name.Value(),
		Stack:  res.stack.SelectedItem().(stackItem).name,
		Auth:   res.auth.SelectedItem().(choiceItem).value,
		DB:     res.db.SelectedItem().(choiceItem).value,
		CI:     res.ci.SelectedItem().(choiceItem).value,
		Docker: res.docker.SelectedIndex() == 0,
		Out:    "",
	}
	if a.Auth == "" {
		a.Auth = "none"
	}
	if a.DB == "" {
		a.DB = "none"
	}
	if a.CI == "" {
		a.CI = "none"
	}
	a.Out = filepath.Join(".", a.Name)
	return a, nil
}

// ----- model -----

type step int

const (
	stepName step = iota
	stepStack
	stepAuth
	stepDB
	stepDocker
	stepCI
	stepPreview
	stepConfirm
)

type model struct {
	step      step
	stacks    []string
	name      textInput
	stack     listInput
	auth      listInput
	db        listInput
	docker    listInput
	ci        listInput
	preview   string
	confirmed bool
	cancelled bool
	width     int
	height    int
	err       string
}

type stackItem struct {
	name, display string
}

func (s stackItem) Title() string       { return s.display }
func (s stackItem) Description() string { return s.name }
func (s stackItem) FilterValue() string { return s.name }

type choiceItem struct {
	value, label string
}

func (c choiceItem) Title() string       { return c.label }
func (c choiceItem) Description() string { return c.value }
func (c choiceItem) FilterValue() string { return c.value }

func newModel(stacks []string) model {
	m := model{stacks: stacks}
	m.name = newTextInput("my-api")
	// stack list
	si := make([]listItem, len(stacks))
	for i, s := range stacks {
		man, _ := template.LoadManifest(templates.FS, s)
		disp := s
		if man != nil {
			disp = man.DisplayName
		}
		si[i] = stackItem{name: s, display: disp}
	}
	m.stack = newListInput("Pick a stack", si)
	// auth choices: none + every variant declared by every stack that has auth
	m.auth = newListInput("Auth", choicesFor("auth", stacks, []string{"jwt", "oauth"}))
	m.db = newListInput("Database", choicesFor("db", stacks, []string{"postgres", "mysql", "sqlite"}))
	m.docker = newListInput("Docker", []listItem{
		choiceItem{value: "true", label: "Yes"},
		choiceItem{value: "false", label: "No"},
	})
	m.ci = newListInput("CI", choicesFor("ci", stacks, []string{"github", "gitlab"}))
	return m
}

// choicesFor returns "none" + every variant that appears across the stacks'
// feature declarations. This way the form is permissive: it shows every
// variant the embedded templates know about, even if some stacks don't
// support them (the engine will reject the combination).
func choicesFor(feature string, stacks []string, fallback []string) []listItem {
	seen := map[string]bool{"none": true}
	out := []listItem{choiceItem{value: "none", label: "none (off)"}}
	for _, s := range stacks {
		man, err := template.LoadManifest(templates.FS, s)
		if err != nil {
			continue
		}
		f := man.Feature(feature)
		if f == nil {
			continue
		}
		for _, v := range f.Variants {
			if seen[v] {
				continue
			}
			seen[v] = true
			out = append(out, choiceItem{value: v, label: v})
		}
	}
	if len(out) == 1 {
		// no stack declared this feature: surface the fallback list so the
		// user still has something to choose (they will get a clean error from
		// the engine when they pick it).
		for _, v := range fallback {
			if seen[v] {
				continue
			}
			seen[v] = true
			out = append(out, choiceItem{value: v, label: v})
		}
	}
	return out
}

func (m model) Init() tea.Cmd { return nil }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "esc":
			m.cancelled = true
			return m, tea.Quit
		case "enter":
			return m.advance()
		case "left", "shift+tab":
			return m.back()
		}
	}
	// forward to current step
	switch m.step {
	case stepName:
		m.name, _ = m.name.Update(msg)
	case stepStack:
		m.stack, _ = m.stack.Update(msg)
	case stepAuth:
		m.auth, _ = m.auth.Update(msg)
	case stepDB:
		m.db, _ = m.db.Update(msg)
	case stepDocker:
		m.docker, _ = m.docker.Update(msg)
	case stepCI:
		m.ci, _ = m.ci.Update(msg)
	}
	return m, nil
}

func (m model) advance() (tea.Model, tea.Cmd) {
	switch m.step {
	case stepName:
		v := m.name.Value()
		if !validName(v) {
			m.err = "name must be kebab-case (a-z0-9-), 2-64 chars"
			return m, nil
		}
		m.err = ""
		m.step = stepStack
	case stepStack:
		m.step = stepAuth
	case stepAuth:
		m.step = stepDB
	case stepDB:
		m.step = stepDocker
	case stepDocker:
		m.step = stepCI
	case stepCI:
		// pre-render preview
		m.preview = m.buildPreview()
		m.step = stepPreview
	case stepPreview:
		m.step = stepConfirm
	case stepConfirm:
		m.confirmed = true
		return m, tea.Quit
	}
	return m, nil
}

func (m model) back() (tea.Model, tea.Cmd) {
	if m.step == stepName {
		return m, nil
	}
	m.step--
	return m, nil
}

// buildPreview renders the planned tree without writing to disk.
func (m model) buildPreview() string {
	opts := selectionFromModel(m)
	man, err := template.LoadManifest(templates.FS, opts.Stack)
	if err != nil {
		return fmt.Sprintf("(error loading manifest: %v)", err)
	}
	sel := template.SelectionMap{}
	if opts.Auth != "none" {
		sel["auth"] = template.FeatureSelection{Name: "auth", Variant: opts.Auth}
	}
	if opts.DB != "none" {
		sel["db"] = template.FeatureSelection{Name: "db", Variant: opts.DB}
	}
	if opts.CI != "none" {
		sel["ci"] = template.FeatureSelection{Name: "ci", Variant: opts.CI}
	}
	if opts.Docker {
		sel["docker"] = template.FeatureSelection{Name: "docker", Variant: "true"}
	}
	// Validate
	for _, rule := range man.Validations {
		if ok, msg := template.EvalValidation(rule, sel); !ok {
			return fmt.Sprintf("✗ %s", msg)
		}
	}
	overlays, err := man.ResolveOverlays(sel)
	if err != nil {
		return fmt.Sprintf("✗ %v", err)
	}
	plan, err := template.BuildPlan(templates.FS, template.PlanSpec{
		Stack:    opts.Stack,
		Base:     "base",
		Overlays: overlays,
	}, template.Data{
		ProjectName: opts.Name,
		Stack:       opts.Stack,
		Auth:        opts.Auth,
		DB:          opts.DB,
		CI:          opts.CI,
		Docker:      opts.Docker,
	})
	if err != nil {
		return fmt.Sprintf("✗ %v", err)
	}
	return previewTree(plan)
}

func previewTree(plan []template.PlanEntry) string {
	var b strings.Builder
	b.WriteString("Files to be generated:\n")
	for _, e := range plan {
		fmt.Fprintf(&b, "  %s\n", filepath.ToSlash(e.RelPath))
	}
	return b.String()
}

func selectionFromModel(m model) sel {
	return sel{
		Name:   m.name.Value(),
		Stack:  m.stack.SelectedItem().(stackItem).name,
		Auth:   m.auth.SelectedItem().(choiceItem).value,
		DB:     m.db.SelectedItem().(choiceItem).value,
		CI:     m.ci.SelectedItem().(choiceItem).value,
		Docker: m.docker.SelectedIndex() == 0,
	}
}

type sel struct {
	Name, Stack, Auth, DB, CI string
	Docker                    bool
}

func (m model) View() string {
	var b strings.Builder
	switch m.step {
	case stepName:
		b.WriteString(titleStyle.Render("api-forge · new project"))
		b.WriteString("\n\nProject name (kebab-case):\n")
		b.WriteString(m.name.View())
		if m.err != "" {
			b.WriteString("\n" + errStyle.Render(m.err))
		}
	case stepStack:
		b.WriteString(titleStyle.Render("Pick a stack"))
		b.WriteString("\n\n")
		b.WriteString(m.stack.View())
	case stepAuth:
		b.WriteString(titleStyle.Render("Auth"))
		b.WriteString("\n\n")
		b.WriteString(m.auth.View())
	case stepDB:
		b.WriteString(titleStyle.Render("Database"))
		b.WriteString("\n\n")
		b.WriteString(m.db.View())
	case stepDocker:
		b.WriteString(titleStyle.Render("Docker"))
		b.WriteString("\n\n")
		b.WriteString(m.docker.View())
	case stepCI:
		b.WriteString(titleStyle.Render("CI"))
		b.WriteString("\n\n")
		b.WriteString(m.ci.View())
	case stepPreview:
		b.WriteString(titleStyle.Render("Preview"))
		b.WriteString("\n\n")
		b.WriteString(m.preview)
		b.WriteString("\n" + hintStyle.Render("Enter to confirm · Esc to cancel"))
	case stepConfirm:
		b.WriteString(titleStyle.Render("Generate?"))
		b.WriteString("\n\n")
		b.WriteString("Press Enter to generate, Esc to cancel.")
	}
	b.WriteString("\n\n" + footerStyle.Render("↑/↓ navigate · Enter next · Esc cancel"))
	return b.String()
}

var (
	titleStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("63"))
	errStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
	hintStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	footerStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
)

func validName(s string) bool {
	if len(s) < 2 || len(s) > 64 {
		return false
	}
	for i, r := range s {
		if r >= 'a' && r <= 'z' {
			continue
		}
		if i > 0 && ((r >= '0' && r <= '9') || r == '-') {
			continue
		}
		return false
	}
	if s[0] == '-' || s[len(s)-1] == '-' {
		return false
	}
	return !strings.Contains(s, "--")
}

// EnsureContext is a no-op for parity with future versions.
func EnsureContext(ctx context.Context) context.Context { return ctx }
