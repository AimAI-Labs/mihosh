package nodes

import (
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestComputeLatencyStats(t *testing.T) {
	empty := ComputeLatencyStats(nil)
	assert.Equal(t, NodeInspectorStats{}, empty)

	mixed := ComputeLatencyStats([]model.Delay{
		{Delay: 50},
		{Delay: 150},
		{Delay: 0, Error: "timeout"},
		{Delay: 100},
	})
	assert.Equal(t, 50, mixed.Min)
	assert.Equal(t, 150, mixed.Max)
	assert.Equal(t, 100, mixed.Avg)
	assert.Equal(t, 3, mixed.Samples)
	assert.Equal(t, 1, mixed.Timeouts)
	assert.Equal(t, "▁█!▄", mixed.Sparkline)

	equal := ComputeLatencyStats([]model.Delay{
		{Delay: 80},
		{Delay: 80},
	})
	assert.Equal(t, "▄▄", equal.Sparkline)
	assert.Equal(t, 80, equal.Min)
	assert.Equal(t, 80, equal.Max)
}

func TestNodesInspectorOpenCloseAndReadOnlyGuards(t *testing.T) {
	s := NewState(nil, "", 1000).
		ApplyGroups(map[string]model.Group{
			"Proxy": {Name: "Proxy", Type: "Selector", Now: "HK-01", All: []string{"HK-01", "JP-01"}},
		}, []string{"Proxy"}).
		ApplyProxies(map[string]model.Proxy{
			"HK-01": {
				Name:     "HK-01",
				Type:     "Shadowsocks",
				UDP:      true,
				Provider: "AirportA",
				History:  []model.Delay{{Time: "2026-12-15T01:02:03Z", Delay: 42}},
			},
		})

	// 'i' opens inspector for the selected node.
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}})
	require.True(t, s.ShowInspector)
	assert.Equal(t, "HK-01", s.InspectorProxy)
	assert.True(t, s.InputCapture().Active)

	// Rendered dialog includes protocol, UDP, provider, and stats.
	view := RenderNodesPage(s.ToPageState(90, 28))
	assert.Contains(t, view, "HK-01")
	assert.Contains(t, view, "Shadowsocks")
	assert.Contains(t, view, "AirportA")

	// Read-only mode blocks 't' and 'enter' mutations while still allowing 'esc'/'i' close.
	s.readOnly = true
	next, cmd := s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
	assert.Nil(t, cmd)
	assert.True(t, next.ShowInspector)

	next, cmd = s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	assert.Nil(t, cmd)
	assert.True(t, next.ShowInspector)

	// Esc closes inspector cleanly.
	next, _ = next.Update(tea.KeyMsg{Type: tea.KeyEsc})
	assert.False(t, next.ShowInspector)
	assert.Empty(t, next.InspectorProxy)
}

func TestNodesInspectorMouseClickInsideAndOutside(t *testing.T) {
	s := NewState(nil, "", 1000).
		ApplyGroups(map[string]model.Group{
			"Proxy": {Name: "Proxy", Type: "Selector", Now: "HK-01", All: []string{"HK-01"}},
		}, []string{"Proxy"}).
		ApplyProxies(map[string]model.Proxy{
			"HK-01": {Name: "HK-01", Type: "Shadowsocks"},
		})

	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}})
	require.True(t, s.ShowInspector)

	lay := layoutNodeInspectorDialog(s.ToPageState(90, 28))
	left, top, _, _ := lay.Dialog.Bounds()

	// Clicking inside dialog keeps inspector open.
	s, _ = s.HandleMouseLeft(left+4, top+2, 90, 28)
	assert.True(t, s.ShowInspector)

	// Clicking outside dialog closes inspector.
	s, _ = s.HandleMouseLeft(0, 0, 90, 28)
	assert.False(t, s.ShowInspector)
	assert.Empty(t, s.InspectorProxy)
}
