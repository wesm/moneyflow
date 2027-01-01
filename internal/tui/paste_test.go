package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wesm/moneyflow/internal/app"
)

func paste(t testing.TB, model Model, content string) Model {
	t.Helper()
	updated, _ := model.Update(tea.PasteMsg{Content: content})
	return updated.(Model)
}

func TestPastedNamesChooseTheSameEntryAsTypedOnes(t *testing.T) {
	t.Parallel()
	for name, editor := range map[string]struct {
		open  rune
		label func(Model) string
	}{
		"merchant": {'m', func(model Model) string { return model.merchant.choices[1].Label }},
		"category": {'c', func(model Model) string { return model.category.choices[1].Label }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			model := press(t, newPersistentModel(t, app.NewSession()).model, keyRune(editor.open))
			label := editor.label(model)

			model = paste(t, model, label)
			model = press(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
			require.Equal(t, overlayNone, model.overlay, "%s %s", model.merchant.err, model.category.err)
			model = press(t, model, keyRune('w'))

			assert.Contains(t, strings.Join(model.RenderScreen().Frame.PlainLines(), "\n"), label)
		})
	}
}

func TestPasteReachesEveryTextBox(t *testing.T) {
	t.Parallel()
	for name, box := range map[string]struct {
		keys  []tea.KeyPressMsg
		paste string
		value func(Model) string
	}{
		"search": {
			[]tea.KeyPressMsg{keyRune('/')}, "grocery", func(model Model) string { return model.session.Search },
		},
		"period": {
			[]tea.KeyPressMsg{keyRune('p')}, "2025-03", func(model Model) string { return model.timeChooser.anchor.Format("2006-01") },
		},
		"filter start date": {
			[]tea.KeyPressMsg{keyRune('f')}, "2025-03-01", func(model Model) string { return model.filters.start.Value() },
		},
		"category manager": {
			[]tea.KeyPressMsg{keyRune('C')}, "enter", func(model Model) string { return model.categoryManager.input.Value() },
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			model := newPersistentModel(t, app.NewSession()).model
			for _, key := range box.keys {
				model = press(t, model, key)
			}

			model = paste(t, model, box.paste)

			assert.Equal(t, box.paste, box.value(model))
		})
	}
}

// Dialogs without a text box read single letters as commands.
func TestPasteIsNotReadAsCommands(t *testing.T) {
	t.Parallel()
	model := newPersistentModel(t, app.NewSession()).model
	model = paste(t, model, "h")
	assert.Zero(t, model.service.Pending().ActiveOperations)

	model = press(t, model, keyRune('q'))
	require.Equal(t, overlayQuit, model.overlay)
	_, command := model.Update(tea.PasteMsg{Content: "y"})
	assert.Nil(t, command, "a pasted y must not confirm quitting")
}

func TestEnterInAnUntouchedEditorStagesNothing(t *testing.T) {
	t.Parallel()
	for _, open := range []rune{'m', 'c'} {
		model := press(t, newPersistentModel(t, app.NewSession()).model, keyRune(open))
		model = press(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
		assert.NotEqual(t, overlayNone, model.overlay)
		assert.Zero(t, model.service.Pending().ActiveOperations)
		assert.Contains(t, model.merchant.err+model.category.err, "Enter or choose a")

		model = press(t, model, tea.KeyPressMsg{Code: tea.KeyDown})
		model = press(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
		assert.Equal(t, overlayNone, model.overlay)
		assert.Equal(t, 1, model.service.Pending().ActiveOperations)
	}
}

func TestKeysDoNotEditBehindTheResizeMessage(t *testing.T) {
	t.Parallel()
	model := newPersistentModel(t, app.NewSession()).model
	resize := func(width int) {
		updated, _ := model.Update(tea.WindowSizeMsg{Width: width, Height: minimumHeight})
		model = updated.(Model)
	}

	resize(minimumWidth - 1)
	model = press(t, model, keyRune('h'))
	model = press(t, model, keyRune('m'))
	model = paste(t, model, "Example")
	assert.Zero(t, model.service.Pending().ActiveOperations)
	assert.Equal(t, overlayNone, model.overlay)

	resize(minimumWidth)
	model = press(t, model, keyRune('h'))
	assert.Equal(t, 1, model.service.Pending().ActiveOperations)
}

func TestQuitWorksBehindTheResizeMessage(t *testing.T) {
	t.Parallel()
	model := newPersistentModel(t, app.NewSession()).model
	model.width = minimumWidth - 1

	_, command := model.Update(keyRune('q'))

	require.NotNil(t, command)
	assert.IsType(t, tea.QuitMsg{}, command())
}

func TestSetupKeysWaitForALargeEnoughWindow(t *testing.T) {
	t.Parallel()
	dependencies, _ := fakeShellDependencies(t)
	shell, err := NewShell(t.Context(), dependencies, Options{ColorMode: ColorModeNone})
	require.NoError(t, err)

	shell.width = minimumWidth - 1
	shell = updateShell(t, shell, keyMessage("a"))
	assert.Equal(t, shellSelector, shell.screen)

	shell.width = minimumWidth
	shell = updateShell(t, shell, keyMessage("a"))
	assert.Equal(t, shellProvider, shell.screen)
}
