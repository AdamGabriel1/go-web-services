package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// listItem is implemented by both stackItem and choiceItem in tui.go.
// We need a small type alias because bubbles/list expects list.DefaultItem.
type listItem = list.DefaultItem

// textInput wraps bubbles/textinput with a stable constructor.
type textInput struct{ ti textinput.Model }

func newTextInput(placeholder string) textInput {
	ti := textinput.New()
	ti.Placeholder = placeholder
	ti.Focus()
	ti.CharLimit = 64
	ti.Width = 40
	return textInput{ti: ti}
}

func (t textInput) Update(msg tea.Msg) (textInput, tea.Cmd) {
	var cmd tea.Cmd
	t.ti, cmd = t.ti.Update(msg)
	return t, cmd
}

func (t textInput) View() string { return t.ti.View() }

func (t textInput) Value() string { return t.ti.Value() }

// listInput wraps bubbles/list in a tiny keyset we use.
type listInput struct {
	l list.Model
}

func newListInput(title string, items []listItem) listInput {
	delegate := list.NewDefaultDelegate()
	// Convert []listItem to []list.Item (Go's slices don't auto-convert).
	its := make([]list.Item, len(items))
	for i, it := range items {
		its[i] = it
	}
	l := list.New(its, delegate, 60, 12)
	l.Title = title
	l.SetShowStatusBar(false)
	l.SetFilteringEnabled(false)
	l.SetShowHelp(false)
	l.DisableQuitKeybindings()
	return listInput{l: l}
}

func (l listInput) Update(msg tea.Msg) (listInput, tea.Cmd) {
	var cmd tea.Cmd
	l.l, cmd = l.l.Update(msg)
	return l, cmd
}

func (l listInput) View() string {
	// Truncate to keep the form compact.
	s := l.l.View()
	// Strip everything after the first 12 newlines so the list stays small.
	lines := strings.Split(s, "\n")
	if len(lines) > 14 {
		lines = lines[:14]
	}
	return strings.Join(lines, "\n")
}

func (l listInput) SelectedItem() interface{} {
	return l.l.SelectedItem()
}

func (l listInput) SelectedIndex() int {
	return l.l.Index()
}

// Ensure fmt is used even when list helper compilation strips it.
var _ = fmt.Sprintf
