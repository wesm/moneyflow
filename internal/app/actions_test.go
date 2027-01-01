package app_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wesm/moneyflow/internal/app"
)

func TestActionRegistryHasUniqueIDsAndCannotBeChanged(t *testing.T) {
	t.Parallel()

	actions := app.ReadOnlyActions()
	seen := make(map[app.ActionID]struct{}, len(actions))
	for _, definition := range actions {
		assert.NotEmpty(t, definition.ID)
		_, duplicate := seen[definition.ID]
		assert.False(t, duplicate, definition.ID)
		seen[definition.ID] = struct{}{}
	}

	actions[0].Description = "changed"
	first, ok := app.ActionByID(actions[0].ID)
	require.True(t, ok)
	assert.NotEqual(t, "changed", first.Description)

	_, ok = app.ActionByID("missing")
	assert.False(t, ok)
}
