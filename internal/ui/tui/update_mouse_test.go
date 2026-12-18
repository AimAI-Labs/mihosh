package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func TestDownloadSettingsWheelScrollsAcrossWindow(t *testing.T) {
	i18n.Init()
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	m := newTestModel(nil, "", 1000)
	t.Cleanup(m.Close)
	m.width, m.height, m.currentPage = 100, 16, layout.PageCore
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
	next, _ = next.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	m = next.(Model)
	start := ansi.Strip(m.View())
	require.Contains(t, start, i18n.T("core.action.network"))
	deadline := i18n.T("core.download_timeout")
	require.NotContains(t, start, deadline)

	page := m.mainPageLayout()
	for _, row := range []int{pageTop + 2, 1, page.noticeRow(), page.noticeRow() + 1, m.height - 1} {
		wheel := tea.MouseMsg{X: 1, Y: row, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress}
		for range 12 {
			next, _ = m.Update(wheel)
			m = next.(Model)
		}
		require.Contains(t, ansi.Strip(m.View()), deadline, "mouse at row %d", row)
		require.Equal(t, layout.PageCore, m.currentPage)

		wheel.Button = tea.MouseButtonWheelUp
		for range 12 {
			next, _ = m.Update(wheel)
			m = next.(Model)
		}
		require.Equal(t, start, ansi.Strip(m.View()), "mouse at row %d", row)
	}
}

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

func TestClickingStreamWarningOnNodesPageDoesNotOpenTestDetailModal(t *testing.T) {
	i18n.Init()
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	m := newTestModel(nil, "", 1000)
	t.Cleanup(m.Close)
	m.width, m.height, m.currentPage = 100, 30, layout.PageNodes
	m.wsFailures[api.WSTraffic] = errors.New("stream disconnected")

	noticeMsg := m.visibleNotice()
	require.NotEmpty(t, noticeMsg.Text)
	page := m.mainPageLayout()
	next, _ := m.handleGlobalMouse(tea.MouseMsg{
		X:      2,
		Y:      page.noticeRow(),
		Button: tea.MouseButtonLeft,
		Action: tea.MouseActionPress,
	})
	updated := next.(Model)
	require.False(t, updated.nodesState.ShowTestDetail)
}
