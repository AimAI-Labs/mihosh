package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func TestSettingsBrandingTicksOnlyOnSettingsPage(t *testing.T) {
	i18n.Init()
	m := Model{currentPage: layout.PageSettings, config: &config.Config{}}
	const width, height = 80, 32
	before := m.renderPage(width, height)
	require.NotNil(t, m.onPageChange())
	started := m.renderPage(width, height)
	require.NotEqual(t, ansi.Strip(before), ansi.Strip(started))
	require.Nil(t, m.settingsState.StartBranding(), "a tick is already scheduled")

	next, cmd := m.Update(messages.BrandingTickMsg{})
	m = next.(Model)
	require.NotNil(t, cmd)
	require.NotEqual(t, ansi.Strip(started), ansi.Strip(m.renderPage(width, height)))

	m.currentPage = layout.PageCore
	next, cmd = m.Update(messages.BrandingTickMsg{})
	m = next.(Model)
	require.Nil(t, cmd)
	m.currentPage = layout.PageSettings
	require.NotNil(t, m.onPageChange())
	require.Nil(t, m.settingsState.StartBranding(), "re-entry schedules a single tick")
}

func TestClickCurrentVersionChecksForUpdates(t *testing.T) {
	i18n.Init()
	m := Model{currentPage: layout.PageSettings, config: &config.Config{}, width: 36, height: 25}
	m.onPageChange()
	for y, line := range strings.Split(ansi.Strip(m.View()), "\n") {
		if at := strings.Index(line, "Mihosh "+model.Version); at >= 0 {
			_, cmd := m.Update(tea.MouseMsg{X: lipgloss.Width(line[:at]), Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
			require.NotNil(t, cmd)
			require.Equal(t, updateCheckRequestedMsg{manual: true}, cmd())
			return
		}
	}
	t.Fatal("current version row is missing")
}

func TestManualUpdateCheckQueuesOnceAndReportsResult(t *testing.T) {
	i18n.Init()
	info := &model.UpdateInfo{Version: "v9.8.7"}
	m := Model{updateInfo: info}
	m, _, _ = m.applyCoreEvent(updateCheckRequestedMsg{})
	manual := updateCheckRequestedMsg{manual: true}
	m, cmd, _ := m.applyCoreEvent(manual)
	require.Nil(t, cmd, "wait for the automatic check to finish")
	require.Equal(t, i18n.T("update.checking"), m.notice.Message.Text)
	m, cmd, _ = m.applyCoreEvent(messages.UpdateCheckedMsg{})
	require.NotNil(t, cmd, "start the queued check")
	m, cmd, _ = m.applyCoreEvent(manual)
	require.Nil(t, cmd, "deduplicate repeated clicks")
	m, _, _ = m.applyCoreEvent(messages.UpdateCheckedMsg{Manual: true, Err: errors.New("network unavailable")})
	require.Equal(t, i18n.T("update.check_failed"), m.notice.Message.Text)
	require.Equal(t, info, m.updateInfo)
	m, cmd, _ = m.applyCoreEvent(manual)
	require.NotNil(t, cmd, "allow rechecking after failure")
	m, _, _ = m.applyCoreEvent(messages.UpdateCheckedMsg{Manual: true})
	require.Equal(t, i18n.T("update.up_to_date"), m.notice.Message.Text)
	require.Nil(t, m.updateInfo)
}

func TestSettingsBrandingClickRipples(t *testing.T) {
	i18n.Init()
	m := Model{currentPage: layout.PageSettings, config: &config.Config{}, width: 100, height: 34}
	m.onPageChange()
	width, height := m.getPageSize()
	const crest = "◦"
	view := func(m Model) string { return ansi.Strip(m.renderPage(width, height)) }
	click := func(m Model, x, y int) Model {
		next, _ := m.Update(tea.MouseMsg{X: x, Y: pageTop + y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
		return next.(Model)
	}

	base := view(m)
	row := 0
	for y, line := range strings.Split(base, "\n") {
		if strings.ContainsAny(line, "·∘") {
			row = y
			break
		}
	}
	require.Positive(t, row, "the branding backdrop must be visible")
	require.NotContains(t, view(click(m, 0, row)), crest, "the margin is outside the animation")
	require.NotContains(t, view(click(m, 16, height-1)), crest, "the footer is outside the animation")

	clicked := click(click(m, 16, row), 83, row)
	line := strings.Split(view(clicked), "\n")[row]
	require.Equal(t, crest, ansi.Cut(line, 16, 17))
	require.Equal(t, crest, ansi.Cut(line, 83, 84))
	require.Contains(t, view(clicked), "Mihosh "+model.Version)
	next, _ := clicked.Update(messages.BrandingTickMsg{})
	advanced := next.(Model)
	line = strings.Split(view(advanced), "\n")[row]
	require.Equal(t, crest, ansi.Cut(line, 18, 19), "the crest should expand from the click")
	for range 20 {
		next, _ = advanced.Update(messages.BrandingTickMsg{})
		advanced = next.(Model)
	}
	require.False(t, strings.ContainsAny(view(advanced), "◦∙⠄"), "the ripple should fade away")

	next, _ = clicked.Update(tea.WindowSizeMsg{Width: 100, Height: 35})
	require.NotContains(t, view(next.(Model)), crest, "resizing invalidates click coordinates")
	clicked.onPageLeave()
	require.NotContains(t, view(clicked), crest, "leaving settings clears old ripples")

	m.showHelp = true
	require.NotContains(t, view(click(m, 16, row)), crest, "a modal intercepts the click")
}

func TestUpdateReminderOpensFromSettingsVersionInfo(t *testing.T) {
	i18n.Init()
	t.Cleanup(func() { i18n.SetLanguageOverride("") })
	for _, tc := range []struct {
		lang          string
		width, height int
	}{{"en-US", 100, 34}, {"zh-CN", 36, 25}} {
		t.Run(tc.lang, func(t *testing.T) {
			i18n.SetLanguageOverride(tc.lang)
			m := Model{currentPage: layout.PageNodes, config: &config.Config{}, width: tc.width, height: tc.height}
			footer := m.statusBar().Text
			info := &model.UpdateInfo{Version: "v9.8.7"}
			next, _ := m.Update(messages.UpdateCheckedMsg{Info: info})
			m = next.(Model)
			require.Equal(t, footer, m.statusBar().Text)
			require.NotContains(t, ansi.Strip(m.View()), info.Version)

			m.currentPage = layout.PageSettings
			m.onPageChange()
			text := ansi.Strip(m.View())
			label := "↑ " + info.Version
			require.Contains(t, text, label)
			for y, line := range strings.Split(text, "\n") {
				if at := strings.Index(line, label); at >= 0 {
					x := lipgloss.Width(line[:at])
					click := tea.MouseMsg{X: x - 2, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}
					next, _ := m.Update(click)
					require.False(t, next.(Model).showUpdateDialog)
					click.X = x
					next, _ = m.Update(click)
					require.True(t, next.(Model).showUpdateDialog)
					break
				}
			}
			next, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
			require.True(t, next.(Model).showUpdateDialog)
		})
	}
}
