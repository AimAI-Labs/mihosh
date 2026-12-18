package tui

import (
	"errors"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	corepage "github.com/AimAI-Labs/mihosh/internal/ui/tui/features/core"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

var coreDependentPages = []layout.PageType{
	layout.PageNodes,
	layout.PageConnections,
	layout.PageLogs,
	layout.PageRules,
}

func placeholderModel(page layout.PageType) Model {
	return Model{
		currentPage:       page,
		width:             100,
		height:            30,
		connectionChecked: true,
		connectionReady:   false,
	}
}

func TestDisconnectedCoreRendersPlaceholderOnCoreDependentPages(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("en-US")
	t.Cleanup(func() { i18n.SetLanguageOverride("") })

	for _, page := range coreDependentPages {
		m := placeholderModel(page)
		require.True(t, m.coreUnavailable(), "page %d should show the placeholder", page)
		require.Contains(t, ansi.Strip(m.View()), i18n.T("placeholder.title"), "page %d", page)
		pageLayout := m.mainPageLayout()
		require.Len(t, pageLayout.help, 1)
		require.Len(t, pageLayout.help[0], 1)
		require.Equal(t, "d", pageLayout.help[0][0].Key, "page %d should only offer diagnostics", page)
	}
}

func TestDisconnectedPageCanOpenCoreDiagnostics(t *testing.T) {
	m := placeholderModel(layout.PageNodes)
	svc := service.NewCoreService()
	t.Cleanup(svc.Close)
	m.coreState = corepage.NewState(svc, nil, nil)
	next, cmd := m.handleGlobalKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	require.NotNil(t, cmd)
	require.Equal(t, layout.PageCore, next.(Model).currentPage)
	require.True(t, next.(Model).coreState.DoctorOpen())
}

func TestConnectedCoreRendersRealPages(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("en-US")
	t.Cleanup(func() { i18n.SetLanguageOverride("") })

	m := placeholderModel(layout.PageNodes)
	m.connectionReady = true
	require.False(t, m.coreUnavailable())
	require.NotContains(t, ansi.Strip(m.View()), i18n.T("placeholder.title"))
}

func TestUncheckedConnectionKeepsPageUntilFirstCheck(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("en-US")
	t.Cleanup(func() { i18n.SetLanguageOverride("") })

	m := Model{currentPage: layout.PageNodes, width: 100, height: 30}
	require.False(t, m.coreUnavailable())
	require.NotContains(t, ansi.Strip(m.View()), i18n.T("placeholder.title"))
}

func TestCoreSettingsAndSubscriptionsNeverShowPlaceholder(t *testing.T) {
	for _, page := range []layout.PageType{layout.PageCore, layout.PageSettings, layout.PageSub} {
		m := placeholderModel(page)
		require.False(t, m.coreUnavailable(), "page %d must stay usable", page)
	}
}

func TestPlaceholderTickAdvancesAnimationWhileDisconnected(t *testing.T) {
	m := placeholderModel(layout.PageNodes)
	next, cmd := m.Update(messages.PlaceholderTickMsg{})
	advanced := next.(Model)
	require.Equal(t, 1, advanced.placeholderState.Frame())
	require.NotNil(t, cmd, "animation must keep ticking while the placeholder is visible")

	connected := placeholderModel(layout.PageNodes)
	connected.connectionReady = true
	next, cmd = connected.Update(messages.PlaceholderTickMsg{})
	require.Nil(t, cmd, "animation must stop once the core is connected")
	require.Equal(t, 0, next.(Model).placeholderState.Frame())
}

func TestCoreConnectionFailureShowsPlaceholderAndRecoveryRestoresPage(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("en-US")
	t.Cleanup(func() { i18n.SetLanguageOverride("") })

	m := Model{currentPage: layout.PageNodes, width: 100, height: 30}

	next, cmd := m.Update(messages.CoreConnectionMsg{Epoch: 0, Err: errors.New("connection refused"), KeepPage: true})
	m = next.(Model)
	require.True(t, m.coreUnavailable())
	require.NotNil(t, cmd, "placeholder must start its animation")
	require.Contains(t, ansi.Strip(m.View()), i18n.T("placeholder.title"))

	next, _ = m.Update(messages.CoreConnectionMsg{Epoch: 0, Version: "v1.20.0"})
	m = next.(Model)
	require.False(t, m.coreUnavailable())
	require.NotContains(t, ansi.Strip(m.View()), i18n.T("placeholder.title"))
}

func TestPlaceholderSwallowsPageInput(t *testing.T) {
	m := placeholderModel(layout.PageRules)
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	require.False(t, next.(Model).rulesState.ShowAddForm(), "page shortcuts must not open hidden dialogs")
}

func TestRefreshingLogsAndSubscriptionsReconnects(t *testing.T) {
	for _, page := range []layout.PageType{layout.PageLogs, layout.PageSub} {
		m := placeholderModel(page)
		m.client = api.NewClient(config.MihomoEndpoint{ExternalController: "127.0.0.1:9090"}, 1000)
		require.NotNil(t, m.refreshMenu())
		require.True(t, m.connectionChecking, "page %d did not request a connection check", page)
	}
}

func TestPlaceholderReleasesPageCaptureSoUserIsNeverSoftLocked(t *testing.T) {
	i18n.Init()
	m := capturedPage(t, "node filter")
	require.True(t, m.nodesState.InputCapture().Active)

	// Simulate core stopping without endpoint change (Reset=false).
	m.connectionReady = false
	m.connectionChecked = true
	require.True(t, m.coreUnavailable())
	require.False(t, m.pageInputCapture().Active)

	// Tab switches pages instead of being swallowed by invisible filter.
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	require.NotEqual(t, layout.PageNodes, next.(Model).currentPage)

	// q quits cleanly.
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	require.NotNil(t, cmd)
	_, isQuit := cmd().(tea.QuitMsg)
	require.True(t, isQuit)
}
