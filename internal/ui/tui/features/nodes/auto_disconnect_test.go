package nodes

import (
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMatchConnectionsForDisconnect(t *testing.T) {
	conns := []model.Connection{
		{ID: "c-direct", Chains: []string{"DIRECT"}},
		{ID: "c-proxy", Chains: []string{"HK-01", "Proxy"}},
		{ID: "c-stream", Chains: []string{"US-01", "Stream"}},
	}

	assert.Nil(t, MatchConnectionsForDisconnect(conns, "none", "Proxy"))
	assert.Equal(t, []string{"c-proxy"}, MatchConnectionsForDisconnect(conns, "group", "Proxy"))
	assert.Nil(t, MatchConnectionsForDisconnect(conns, "group", "Missing"))
	assert.Equal(t, []string{"c-direct", "c-proxy", "c-stream"}, MatchConnectionsForDisconnect(conns, "all", "Proxy"))
}

func TestEffectiveTestURLAndGroupURLModal(t *testing.T) {
	s := NewState(nil, "http://www.gstatic.com/generate_204", 3000).
		ApplyGroups(map[string]model.Group{
			"AI":    {Name: "AI", Type: "Selector", All: []string{"NodeA"}},
			"Media": {Name: "Media", Type: "Selector", All: []string{"NodeB"}},
		}, []string{"AI", "Media"}).
		UpdateTestPreferences("http://www.gstatic.com/generate_204", 3000, "group", map[string]string{
			"AI": "https://api.openai.com/v1/models",
		})

	assert.Equal(t, "https://api.openai.com/v1/models", s.EffectiveTestURL("AI"))
	assert.Equal(t, "http://www.gstatic.com/generate_204", s.EffectiveTestURL("Media"))

	// Open 'U' modal on AI, clear URL -> reverts to global fallback.
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'U'}})
	require.True(t, s.groupURLModal.open)
	assert.True(t, s.InputCapture().Active)

	s.groupURLModal.input.SetValue("")
	s, cmd := s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	assert.False(t, s.groupURLModal.open)
	require.NotNil(t, cmd)
	assert.Equal(t, "http://www.gstatic.com/generate_204", s.EffectiveTestURL("AI"))
}

func TestGroupURLModalMouseInsideButtonsAndOutside(t *testing.T) {
	s := NewState(nil, "http://www.gstatic.com/generate_204", 3000).
		ApplyGroups(map[string]model.Group{
			"AI": {Name: "AI", Type: "Selector", All: []string{"NodeA"}},
		}, []string{"AI"})

	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'U'}})
	require.True(t, s.groupURLModal.open)
	s.groupURLModal.input.SetValue("https://custom.example/204")

	lay := layoutGroupTestURLDialog(s.groupURLModal, 90, 28)
	left, top, _, _ := lay.Dialog.Bounds()

	// Clicking inside keeps modal open (does not accidentally dismiss).
	s, _ = s.HandleMouseLeft(left+4, top+2, 90, 28)
	assert.True(t, s.groupURLModal.open)

	// Clicking Confirm saves and closes modal.
	confirmX := left + 2 + lay.Confirm.X
	confirmY := top + 1 + lay.ButtonsTop + lay.Confirm.Y
	s, cmd := s.HandleMouseLeft(confirmX, confirmY, 90, 28)
	assert.False(t, s.groupURLModal.open)
	require.NotNil(t, cmd)
	assert.Equal(t, "https://custom.example/204", s.EffectiveTestURL("AI"))

	// Reopen and click outside closes without saving change.
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'U'}})
	require.True(t, s.groupURLModal.open)
	s.groupURLModal.input.SetValue("https://ignored.example")
	s, cmd = s.HandleMouseLeft(0, 0, 90, 28)
	assert.False(t, s.groupURLModal.open)
	assert.Nil(t, cmd)
	assert.Equal(t, "https://custom.example/204", s.EffectiveTestURL("AI"))
}
