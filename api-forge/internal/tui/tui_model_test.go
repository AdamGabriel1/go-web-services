package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
)

func TestNewModel_Initial(t *testing.T) {
	m := newModel([]string{"fastify", "gin", "spring"})
	assert.Equal(t, stepName, m.step)
	assert.NotEmpty(t, m.stacks)
	assert.Equal(t, "", m.name.Value()) // empty until user types
}

func TestModel_Advance_FromName(t *testing.T) {
	m := newModel([]string{"fastify"})
	m.name.ti.SetValue("my-api")
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m2 := out.(model)
	assert.Equal(t, stepStack, m2.step)
}

func TestModel_Advance_InvalidName_Stays(t *testing.T) {
	m := newModel([]string{"fastify"})
	m.name.ti.SetValue("Bad_Name")
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m2 := out.(model)
	assert.Equal(t, stepName, m2.step)
	assert.NotEmpty(t, m2.err)
}

func TestModel_Cancel(t *testing.T) {
	m := newModel([]string{"fastify"})
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	m2 := out.(model)
	assert.True(t, m2.cancelled)
}

func TestModel_Cancel_Esc(t *testing.T) {
	m := newModel([]string{"fastify"})
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m2 := out.(model)
	assert.True(t, m2.cancelled)
}

func TestModel_Back_FromStack_ToName(t *testing.T) {
	m := newModel([]string{"fastify"})
	m.step = stepStack
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	m2 := out.(model)
	assert.Equal(t, stepName, m2.step)
}

func TestModel_Back_AtName_NoOp(t *testing.T) {
	m := newModel([]string{"fastify"})
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	m2 := out.(model)
	assert.Equal(t, stepName, m2.step)
}

func TestModel_Advance_FullPath_ReachesConfirm(t *testing.T) {
	m := newModel([]string{"fastify"})
	m.name.ti.SetValue("my-api")
	// step through stack, auth, db, docker, ci, preview, confirm
	for _, wantStep := range []step{stepStack, stepAuth, stepDB, stepDocker, stepCI, stepPreview, stepConfirm} {
		out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		m = out.(model)
		assert.Equal(t, wantStep, m.step)
	}
	// Final enter should confirm
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(model)
	assert.True(t, m.confirmed)
}

func TestModel_View_AllSteps(t *testing.T) {
	m := newModel([]string{"fastify"})
	for step := stepName; step <= stepConfirm; step++ {
		m.step = step
		s := m.View()
		assert.NotEmpty(t, s)
	}
}

func TestModel_View_PreviewShowsFiles(t *testing.T) {
	m := newModel([]string{"fastify"})
	m.name.ti.SetValue("my-api")
	// skip ahead to preview
	m.step = stepAuth
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(model)
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // db
	m = out.(model)
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // docker
	m = out.(model)
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // ci → preview
	m = out.(model)
	assert.Equal(t, stepPreview, m.step)
	assert.Contains(t, m.preview, "package.json")
}

func TestChoicesFor_AllStacksHaveVariant(t *testing.T) {
	out := choicesFor("auth", []string{"fastify", "gin", "spring"}, []string{})
	// fastify has jwt+oauth; gin and spring only have jwt
	values := make(map[string]bool)
	for _, it := range out {
		values[it.(choiceItem).value] = true
	}
	assert.True(t, values["none"])
	assert.True(t, values["jwt"])
	assert.True(t, values["oauth"])
}

func TestChoicesFor_NoStacksProvided(t *testing.T) {
	out := choicesFor("auth", nil, []string{"jwt", "oauth"})
	assert.NotEmpty(t, out)
	assert.Equal(t, "none", out[0].(choiceItem).value)
}
