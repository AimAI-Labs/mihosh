package tui

import (
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCommandPaletteOpensFiltersAndSwitchesPageOrGroup(t *testing.T) {
	m := newTestModel(nil, "", 1000)
	m.width, m.height = 100, 30
	m.currentPage = layout.PageNodes
	m.nodesState = m.nodesState.ApplyGroups(map[string]model.Group{
		"Proxy":  {Name: "Proxy", Type: "Selector", Now: "HK-01"},
		"Stream": {Name: "Stream", Type: "Selector", Now: "JP-01"},
	}, []string{"Proxy", "Stream"})

	// Open with Ctrl+K.
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlK})
	updated := next.(Model)
	require.Equal(t, statusMenuPalette, updated.statusMenu.kind)

	// Type "Stream" and press Enter to jump to group Stream.
	for _, r := range "Stream" {
		next, _ = updated.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		updated = next.(Model)
	}
	next, _ = updated.Update(tea.KeyMsg{Type: tea.KeyEnter})
	updated = next.(Model)
	assert.Equal(t, statusMenuClosed, updated.statusMenu.kind)
	assert.Equal(t, layout.PageNodes, updated.currentPage)
	assert.Equal(t, "Stream", updated.nodesState.GroupNames[updated.nodesState.SelectedGroup])

	// Open with ":" when no page input is active, navigate to Connections.
	next, _ = updated.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{':'}})
	updated = next.(Model)
	require.Equal(t, statusMenuPalette, updated.statusMenu.kind)

	next, _ = updated.executePaletteCommand("page:connections")
	updated = next.(Model)
	assert.Equal(t, layout.PageConnections, updated.currentPage)
}
