package tui

import (
	"strings"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func TestServiceStatusMouseDragRoutesThroughMainPage(t *testing.T) {
	i18n.Init()
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	m := newTestModel(nil, "", 1000)
	t.Cleanup(m.Close)
	m.width, m.height, m.currentPage = 90, 40, layout.PageCore
	next, _ := m.handleGlobalKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'5'}})
	m = next.(Model)
	require.True(t, m.coreState.IsMihomoPage())
	const unit = "mihosh-example.service"
	const logLine = "mock service started"
	m.coreState, _ = m.coreState.Update(messages.CoreStatusMsg{Status: service.CoreStatus{ServiceUnit: unit}})
	m.coreState, _ = m.coreState.Update(messages.CoreServiceLogMsg{Unit: unit, Output: logLine})

	var x, y int
	for row, rendered := range strings.Split(m.View(), "\n") {
		line := ansi.Strip(rendered)
		if offset := strings.Index(line, logLine); offset >= 0 {
			x, y = ansi.StringWidth(line[:offset]), row
			break
		}
	}
	require.Positive(t, x)
	next, cmd := m.handleGlobalMouse(tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	require.Nil(t, cmd)
	next, cmd = next.(Model).handleGlobalMouse(tea.MouseMsg{X: x + len(logLine) - 1, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	require.Nil(t, cmd)
	next, cmd = next.(Model).handleGlobalMouse(tea.MouseMsg{X: 0, Y: 0, Action: tea.MouseActionRelease})
	require.NotNil(t, cmd)
	_, cmd = next.(Model).handleGlobalMouse(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionRelease})
	require.Nil(t, cmd)
}
