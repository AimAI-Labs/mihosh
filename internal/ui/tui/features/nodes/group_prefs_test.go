package nodes

import (
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestComputeVisibleGroupNamesPinHideAndReveal(t *testing.T) {
	raw := []string{"Proxy", "Stream", "Domestic", "Fallback"}

	// Pinned group moves first; hidden group omitted when showHidden=false.
	visible, hiddenCount := computeVisibleGroupNames(raw, []string{"Stream", "Missing"}, []string{"Domestic"}, false)
	assert.Equal(t, []string{"Stream", "Proxy", "Fallback"}, visible)
	assert.Equal(t, 1, hiddenCount)

	// Reveal shows all including hidden groups while preserving pin order.
	visible, hiddenCount = computeVisibleGroupNames(raw, []string{"Stream"}, []string{"Domestic"}, true)
	assert.Equal(t, []string{"Stream", "Proxy", "Domestic", "Fallback"}, visible)
	assert.Equal(t, 1, hiddenCount)

	// All groups hidden falls back to raw list so UI never becomes empty.
	visible, hiddenCount = computeVisibleGroupNames([]string{"Proxy", "Direct"}, nil, []string{"Proxy", "Direct"}, false)
	assert.Equal(t, []string{"Proxy", "Direct"}, visible)
	assert.Equal(t, 2, hiddenCount)
}

func TestNodesPinHideToggleAndFastestNodeSelect(t *testing.T) {
	groups := map[string]model.Group{
		"Proxy": {
			Name: "Proxy",
			Type: "Selector",
			Now:  "HK-Slow",
			All:  []string{"HK-Slow", "HK-Timeout", "JP-Fast", "SG-Med"},
		},
		"Stream": {
			Name: "Stream",
			Type: "Selector",
			Now:  "US-01",
			All:  []string{"US-01"},
		},
	}
	proxies := map[string]model.Proxy{
		"HK-Slow":    {Name: "HK-Slow", History: []model.Delay{{Delay: 180}}},
		"HK-Timeout": {Name: "HK-Timeout", History: []model.Delay{{Error: "timeout", Delay: 0}}},
		"JP-Fast":    {Name: "JP-Fast", History: []model.Delay{{Delay: 35}}},
		"SG-Med":     {Name: "SG-Med", History: []model.Delay{{Delay: 90}}},
	}

	s := NewState(nil, "", 1000).
		ApplyGroups(groups, []string{"Proxy", "Stream"}).
		ApplyProxies(proxies)

	// Pin "Stream" (index 1) -> moves to index 0 and keeps focus on Stream.
	s.SelectedGroup = 1
	s, cmd := s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'P'}})
	require.NotNil(t, cmd)
	assert.Equal(t, []string{"Stream", "Proxy"}, s.GroupNames)
	assert.Equal(t, 0, s.SelectedGroup)

	// Hide "Stream" -> removed from visible list and replaced by "Proxy".
	s, cmd = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'H'}})
	require.NotNil(t, cmd)
	assert.Equal(t, []string{"Proxy"}, s.GroupNames)
	assert.Equal(t, 0, s.SelectedGroup)

	// Ctrl+H reveals hidden groups.
	s, cmd = s.Update(tea.KeyMsg{Type: tea.KeyCtrlH})
	require.NotNil(t, cmd)
	assert.Contains(t, s.GroupNames, "Stream")
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyCtrlH})

	// Select fastest node with 'b': picks JP-Fast (35ms).
	s.SelectedGroup = 0 // Proxy
	s.updateCurrentProxies()
	s, cmd = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	require.NotNil(t, cmd)
	assert.Equal(t, 2, s.SelectedProxy)
	notice, ok := cmd().(messages.NoticeMsg)
	require.True(t, ok)
	assert.Equal(t, messages.NoticeSuccess, notice.Level)

	// Read-only blocks fastest node switch.
	s.readOnly = true
	_, cmd = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	assert.Nil(t, cmd)
}

func TestApplyProxiesUnderDelaySortPreservesHiddenGroups(t *testing.T) {
	groups := map[string]model.Group{
		"Proxy":  {Name: "Proxy", Type: "Selector", Now: "A", All: []string{"A"}},
		"Hidden": {Name: "Hidden", Type: "Selector", Now: "B", All: []string{"B"}},
	}
	proxies := map[string]model.Proxy{
		"A": {Name: "A", History: []model.Delay{{Delay: 50}}},
		"B": {Name: "B", History: []model.Delay{{Delay: 80}}},
	}
	s := NewState(nil, "", 1000).ApplyGroupPrefs(nil, []string{"Hidden"})
	s.ProxySortOrder = SortOrderDelayAsc
	s = s.ApplyGroups(groups, []string{"Proxy", "Hidden"})
	assert.Equal(t, []string{"Proxy"}, s.GroupNames)
	assert.Equal(t, 1, s.hiddenCount)

	s = s.ApplyProxies(proxies)
	assert.Equal(t, []string{"Proxy"}, s.GroupNames)
	assert.Equal(t, 1, s.hiddenCount)

	// Ctrl+H must still reveal the hidden group.
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyCtrlH})
	assert.Equal(t, []string{"Proxy", "Hidden"}, s.GroupNames)
}
