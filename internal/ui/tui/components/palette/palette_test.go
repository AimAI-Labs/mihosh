package palette

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPaletteFuzzyRankingAndSelection(t *testing.T) {
	items := []Command{
		{ID: "page:core", Category: "Page", Title: "Core", Keywords: "overview core"},
		{ID: "page:connections", Category: "Page", Title: "Connections", Keywords: "traffic"},
		{ID: "action:flush_dns", Category: "Action", Title: "Flush DNS Cache", Keywords: "dns clear"},
		{ID: "group:hk", Category: "Group", Title: "HK-Auto", Keywords: "hongkong proxy"},
	}
	s := New(items)
	require.Len(t, s.Filtered(), 4)

	// Subsequence fuzzy match "fdc" hits "Flush DNS Cache".
	s = s.SetQuery("fdc")
	require.Len(t, s.Filtered(), 1)
	assert.Equal(t, "action:flush_dns", s.Filtered()[0].ID)

	// Prefix match beats broader matches.
	s = s.SetQuery("co")
	require.GreaterOrEqual(t, len(s.Filtered()), 2)
	assert.Equal(t, "page:core", s.Filtered()[0].ID)

	// Navigation and Enter returns ActionExecute with selected command.
	s, act := s.HandleKey(tea.KeyMsg{Type: tea.KeyDown})
	assert.Equal(t, ActionNone, act)
	cmd, ok := s.Selected()
	require.True(t, ok)
	assert.Equal(t, "page:connections", cmd.ID)

	s, act = s.HandleKey(tea.KeyMsg{Type: tea.KeyEnter})
	assert.Equal(t, ActionExecute, act)

	// Esc closes cleanly.
	_, act = s.HandleKey(tea.KeyMsg{Type: tea.KeyEsc})
	assert.Equal(t, ActionClose, act)
}

func TestPaletteDisabledAndEmptyQueryHandling(t *testing.T) {
	s := New([]Command{
		{ID: "disabled", Category: "Mode", Title: "Global", Disabled: true},
	})
	_, act := s.HandleKey(tea.KeyMsg{Type: tea.KeyEnter})
	assert.Equal(t, ActionNone, act)

	s = s.SetQuery("nomatch")
	assert.Empty(t, s.Filtered())
	_, ok := s.Selected()
	assert.False(t, ok)
}
