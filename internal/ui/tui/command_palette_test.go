package tui

import (
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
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

func TestCommandPaletteMouseClickAndWheel(t *testing.T) {
	m := newTestModel(nil, "", 1000)
	m.width, m.height = 100, 30
	m.currentPage = layout.PageCore

	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlK})
	updated := next.(Model)
	require.Equal(t, statusMenuPalette, updated.statusMenu.kind)

	// Scroll wheel down moves selection to item 1 (Nodes).
	next, _ = updated.Update(tea.MouseMsg{Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	updated = next.(Model)
	cmd, ok := updated.statusMenu.palette.Selected()
	require.True(t, ok)
	assert.Equal(t, "page:nodes", cmd.ID)

	// Clicking row 2 (Connections) executes it and closes the palette.
	lay := updated.commandPaletteLayout()
	left, top, _, _ := lay.Modal.Dialog.Bounds()
	rowY := top + 1 + lay.ListStart + 2
	next, _ = updated.Update(tea.MouseMsg{X: left + 4, Y: rowY, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	updated = next.(Model)
	assert.Equal(t, statusMenuClosed, updated.statusMenu.kind)
	assert.Equal(t, layout.PageConnections, updated.currentPage)

	// Reopen and click outside closes without changing page.
	next, _ = updated.Update(tea.KeyMsg{Type: tea.KeyCtrlK})
	updated = next.(Model)
	require.Equal(t, statusMenuPalette, updated.statusMenu.kind)
	next, _ = updated.Update(tea.MouseMsg{X: 0, Y: 0, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	updated = next.(Model)
	assert.Equal(t, statusMenuClosed, updated.statusMenu.kind)
	assert.Equal(t, layout.PageConnections, updated.currentPage)
}

func TestCommandPaletteItemsHaveResolvedTitles(t *testing.T) {
	i18n.Init()
	m := newTestModel(nil, "", 1000)
	for _, item := range m.buildCommandPaletteItems() {
		if item.ID == "page:connections" {
			assert.NotEqual(t, "title.conns", item.Title)
			assert.NotEqual(t, "title.connections", item.Title)
			return
		}
	}
	t.Fatal("missing page:connections palette item")
}
