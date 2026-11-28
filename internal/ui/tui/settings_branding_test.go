package tui

import (
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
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
