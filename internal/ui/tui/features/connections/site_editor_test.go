package connections

import (
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSiteEditorAddReorderDeleteAndReset(t *testing.T) {
	s := NewState("", model.DefaultSiteTests(), nil, 5000, nil)
	s.openSiteEditor()
	require.True(t, s.siteEditor.open)
	initialLen := len(s.siteEditor.items)
	require.Greater(t, initialLen, 2)

	// Move cursor down once and shift item up with 'K'.
	secondName := s.siteEditor.items[1].Name
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyDown})
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'K'}})
	assert.Equal(t, secondName, s.siteEditor.items[0].Name)

	// Open add form with 'n', type Name & URL, confirm.
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	require.True(t, s.siteEditor.adding)
	for _, r := range "Docs" {
		s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	for _, r := range "https://example.org" {
		s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	assert.False(t, s.siteEditor.adding)
	require.Len(t, s.siteEditor.items, initialLen+1)
	assert.Equal(t, "Docs", s.siteEditor.items[initialLen].Name)

	// Delete newly added site and save in-memory (no configSvc).
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	require.Len(t, s.siteEditor.items, initialLen)

	s, cmd := s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	assert.False(t, s.siteEditor.open)
	assert.NotNil(t, cmd)
}

func TestSetCustomProbesPreservesMeasuredDelay(t *testing.T) {
	initial := []model.SiteTest{
		{Name: "GitHub", URL: "https://github.com", Icon: "G", Delay: 85},
	}
	s := NewState("", initial, nil, 5000, nil)
	s = s.SetCustomProbes(
		[]model.SiteTestConfig{
			{Name: "GH", URL: "https://github.com"},
			{Name: "Custom", URL: "https://example.com"},
		},
		[]model.CustomUnlockProbe{{Name: "CustomAI", URL: "https://api.example.com"}},
	)
	require.Len(t, s.siteTests, 2)
	assert.Equal(t, 85, s.siteTests[0].Delay)
	assert.Equal(t, "●", s.siteTests[1].Icon)

	s.openUnlock()
	assert.Greater(t, len(s.unlock.items), 1)
	assert.Equal(t, "CustomAI", s.unlock.items[len(s.unlock.items)-1].name)
}

func TestSiteEditorMouseInteractionAndNoLeak(t *testing.T) {
	s := NewState("", model.DefaultSiteTests(), nil, 5000, nil)
	s.connViewMode = ConnViewTraffic
	s.openSiteEditor()
	require.True(t, s.siteEditor.open)
	require.Greater(t, len(s.siteEditor.items), 2)

	// Wheel down moves cursor inside site editor, not underlying page.
	s, _ = s.HandleMouseScroll(false, 10, 10, 100, 30)
	assert.Equal(t, 1, s.siteEditor.cursor)

	// Clicking row 2 inside list selects item 2 and keeps modal open.
	lay := layoutSiteEditorDialog(s.siteEditor, 100, 30)
	left, top, _, _ := lay.modal.Dialog.Bounds()
	s, _ = s.HandleMouseLeft(left+4, top+1+lay.listStart+2, 100, 30)
	require.True(t, s.siteEditor.open)
	assert.Equal(t, 2, s.siteEditor.cursor)

	// Clicking Cancel closes editor.
	cancelX := left + 2 + lay.modal.Cancel.X
	cancelY := top + 1 + lay.modal.ButtonsTop + lay.modal.Cancel.Y
	s, _ = s.HandleMouseLeft(cancelX, cancelY, 100, 30)
	assert.False(t, s.siteEditor.open)

	// Clicking outside closes editor without triggering traffic site test.
	s.openSiteEditor()
	require.True(t, s.siteEditor.open)
	s, cmd := s.HandleMouseLeft(0, 0, 100, 30)
	assert.False(t, s.siteEditor.open)
	assert.Nil(t, cmd)
}
