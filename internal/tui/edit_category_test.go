package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wesm/moneyflow/internal/app"
	"github.com/wesm/moneyflow/internal/domain"
)

func TestCategoryEditorOwnsInputAndCancelRestoresPresentation(t *testing.T) {
	t.Parallel()
	fixture := newPersistentModel(t, app.NewSession())
	model := press(t, fixture.model, keyRune('d'))
	model.cursor, model.scroll = 20, 5
	originalState := model.session.ViewState()
	originalIdentity := model.rowIdentity(model.cursor)

	model = press(t, model, keyRune('c'))
	require.Equal(t, overlayCategoryEditor, model.overlay)
	assert.True(t, model.category.input.Focused())
	model = press(t, model, keyRune('g'))
	model = press(t, model, keyRune('m'))
	model = press(t, model, keyRune('/'))
	assert.Equal(t, "gm/", model.category.input.Value())
	assert.Equal(t, originalState, model.session.ViewState())
	assert.Equal(t, overlayCategoryEditor, model.overlay)

	model = press(t, model, tea.KeyPressMsg{Code: tea.KeyEscape})
	assert.Equal(t, overlayNone, model.overlay)
	assert.Equal(t, originalState, model.session.ViewState())
	assert.Equal(t, originalIdentity, model.rowIdentity(model.cursor))
	assert.Equal(t, 5, model.scroll)
}

func TestCategoryEditorRequiresCapabilityAndTarget(t *testing.T) {
	t.Parallel()
	model := newTestModel(t, app.NewSession())
	model = press(t, model, keyRune('c'))
	assert.Equal(t, overlayNone, model.overlay)
	assert.Contains(t, model.status, "not available")
}

func TestCategoryEditorAssignsExistingCategory(t *testing.T) {
	t.Parallel()
	fixture := newPersistentModel(t, app.NewSession())
	model := press(t, fixture.model, keyRune('d'))
	originalState := model.session.ViewState()
	currentCategory := model.result.DetailRows[model.cursor].Transaction.Category.ID
	var destination app.EditorChoice
	for _, choice := range mustEditorCatalog(t, model).Categories {
		if string(choice.ID) != currentCategory {
			destination = choice
			break
		}
	}
	require.NotEmpty(t, destination.ID)

	model = press(t, model, keyRune('c'))
	assert.Equal(t, domain.SplitCategoryID, model.category.choices[0].ID)
	model = typeText(t, model, destination.Label)
	model = press(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
	assert.Equal(t, overlayNone, model.overlay)
	assert.Equal(t, originalState, model.session.ViewState())
	assert.Equal(t, currentCategory, model.result.DetailRows[model.cursor].Transaction.Category.ID)
	assert.True(t, model.result.DetailRows[model.cursor].Flags.Pending)
	model = press(t, model, keyRune('w'))
	require.Len(t, model.review.projection.ActiveOperations, 1)
	assert.Equal(t, destination.Label, model.review.projection.ActiveOperations[0].After)
	model = press(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
	assert.Equal(t, string(destination.ID), model.result.DetailRows[model.cursor].Transaction.Category.ID)
	assert.False(t, model.result.DetailRows[model.cursor].Flags.Pending)
}

func TestCategoryEditorCreatesOnTheFlyAfterGroupSelection(t *testing.T) {
	t.Parallel()
	fixture := newPersistentModel(t, app.NewSession())
	model := press(t, fixture.model, keyRune('d'))
	originalCategory := model.result.DetailRows[model.cursor].Transaction.Category.Name
	model = press(t, model, keyRune('c'))
	model = typeText(t, model, "New Category")
	model = press(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
	assert.Equal(t, categoryPhaseGroup, model.category.phase)
	assert.Equal(t, overlayCategoryEditor, model.overlay)
	require.NotEmpty(t, model.category.groups)

	model = press(t, model, tea.KeyPressMsg{Code: tea.KeyDown})
	model = press(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
	assert.Equal(t, overlayNone, model.overlay)
	assert.Equal(t, originalCategory, model.result.DetailRows[model.cursor].Transaction.Category.Name)
	assert.True(t, model.result.DetailRows[model.cursor].Flags.Pending)
	assert.Equal(t, 1, model.pending.ActiveOperations)
	model = press(t, model, keyRune('w'))
	require.Len(t, model.review.projection.ActiveOperations, 1)
	assert.Equal(t, "New Category", model.review.projection.ActiveOperations[0].After)
	model = press(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
	assert.Equal(t, "New Category", model.result.DetailRows[model.cursor].Transaction.Category.Name)
	assert.False(t, model.result.DetailRows[model.cursor].Flags.Pending)
}

func TestCategoryEditorEnterUsesHighlightedPartialMatch(t *testing.T) {
	for _, selected := range []bool{false, true} {
		name := "group"
		if selected {
			name = "selected transactions"
		}
		t.Run(name, func(t *testing.T) {
			fixture := newPersistentModel(t, app.NewSession())
			model := fixture.model
			if selected {
				model = press(t, model, keyRune('d'))
				model = press(t, model, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
				model = press(t, model, tea.KeyPressMsg{Code: tea.KeyDown})
				model = press(t, model, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
			}
			model = press(t, model, keyRune('c'))
			var destination app.EditorChoice
			for _, choice := range model.category.choices {
				if strings.HasPrefix(choice.Label, "Category ") {
					destination = choice
					break
				}
			}
			require.NotEmpty(t, destination.ID)
			model = typeText(t, model, "Category")
			assert.Contains(t, strings.Join(model.RenderScreen().Frame.PlainLines(), "\n"), "> "+destination.Label)
			model = press(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
			require.Equal(t, overlayNone, model.overlay)
			stored, err := fixture.profile.Load(fixture.ctx)
			require.NoError(t, err)
			require.Len(t, stored.Journal, 1)
			assert.Equal(t, domain.OperationCategoryAssign, stored.Journal[0].Type)
			require.NotNil(t, stored.Journal[0].Reassign)
			assert.Equal(t, destination.ID, stored.Journal[0].Reassign.DestinationID)
			if selected {
				assert.Equal(t, 2, model.pending.AffectedTransactions)
			}
		})
	}
}

func TestCategoryEditorCreatesTypedSubstringOnlyWhenCreateSelected(t *testing.T) {
	t.Parallel()
	model := press(t, newPersistentModel(t, app.NewSession()).model, keyRune('d'))
	model = press(t, model, keyRune('c'))
	var choice app.EditorChoice
	for _, candidate := range model.category.choices {
		if !candidate.Protected && len(candidate.Label) > 1 {
			choice = candidate
			break
		}
	}
	require.NotEmpty(t, choice.ID)
	wanted := choice.Label[:len(choice.Label)-1]
	model = typeText(t, model, wanted)
	for range model.category.choices {
		model = press(t, model, tea.KeyPressMsg{Code: tea.KeyDown})
	}
	assert.Contains(t, strings.Join(model.RenderScreen().Frame.PlainLines(), "\n"), "> Create \""+wanted+"\"")
	model = press(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})

	assert.Equal(t, categoryPhaseGroup, model.category.phase)
	assert.Equal(t, wanted, model.category.newLabel)
	model = press(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
	require.Equal(t, overlayNone, model.overlay)
	review, err := model.service.Review(model.ctx, model.service.Revision(), app.ReviewWindow{})
	require.NoError(t, err)
	require.Len(t, review.ActiveOperations, 1)
	assert.Equal(t, wanted, review.ActiveOperations[0].After)
}

func TestCategoryEditorExactMatchAndArrowSelection(t *testing.T) {
	t.Parallel()
	for _, chooseOther := range []bool{false, true} {
		fixture := newPersistentModel(t, app.NewSession())
		model := press(t, fixture.model, keyRune('C'))
		model = press(t, model, tea.KeyPressMsg{Code: tea.KeyDown})
		model = press(t, model, keyRune('n'))
		model = typeText(t, model, "Cat")
		model = press(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
		model = press(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
		require.Equal(t, taxonomyPhaseBrowse, model.categoryManager.phase)
		model = press(t, model, tea.KeyPressMsg{Code: tea.KeyEscape})
		model = press(t, model, keyRune('c'))
		model = typeText(t, model, "cat")
		assert.Regexp(t, `> Cat\s*\n`, strings.Join(model.RenderScreen().Frame.PlainLines(), "\n"))
		wanted := "Cat"
		if chooseOther {
			model = press(t, model, tea.KeyPressMsg{Code: tea.KeyUp})
			wanted = "Uncategorized"
			assert.Contains(t, strings.Join(model.RenderScreen().Frame.PlainLines(), "\n"), "> Uncategorized")
		}
		model = press(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
		require.Equal(t, overlayNone, model.overlay)
		review, err := model.service.Review(model.ctx, model.service.Revision(), app.ReviewWindow{})
		require.NoError(t, err)
		require.Len(t, review.ActiveOperations, 2)
		assert.Equal(t, wanted, review.ActiveOperations[1].After)
	}
}
