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
