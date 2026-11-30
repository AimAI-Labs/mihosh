package tui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
	"github.com/stretchr/testify/require"
)

func clickStatusMenu(m Model, x, y int) (Model, tea.Cmd) {
	next, cmd := m.update(tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	return next.(Model), cmd
}

func TestStatusBarModeMenuAndNodeLocation(t *testing.T) {
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	i18n.Init()
	changed := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch || r.URL.Path != "/configs" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		var req model.UpdateConfigRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode mode request: %v", err)
		}
		changed <- req.Mode
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)
	m := newTestModel(api.NewClient(config.MihomoEndpoint{ExternalController: server.URL}, 1000), "", 1000)
	t.Cleanup(m.Close)
	m.width, m.height, m.currentPage = 80, 24, layout.PageSettings
	m.connectionChecked, m.connectionReady = true, true
	m.nodesState = m.nodesState.ApplyConfigMode("rule").ApplyGroups(map[string]model.Group{
		"Other": {Now: "node-1", All: []string{"node-1"}},
		"Proxy": {Now: "node-2", All: []string{"node-2"}},
	}, []string{"Other", "Proxy"})

	bar := m.statusBar()
	row := m.mainPageLayout().statusRow()
	m, _ = clickStatusMenu(m, bar.Mode.Start, row+1)
	require.Equal(t, statusMenuMode, m.statusMenu.kind)
	setStatusPopupColorProfile(t)
	view := m.statusMenuLayout()
	left, top, _, bottom := view.popup.Bounds()
	require.Equal(t, bar.Mode.Start, left)
	require.Equal(t, row, bottom)
	assertStatusPopup(t, view, i18n.T("statusbar.mode"), "Esc")
	m, cmd := clickStatusMenu(m, left+2, top+view.rowTop+1)
	require.Equal(t, statusMenuClosed, m.statusMenu.kind)
	require.NotNil(t, cmd)
	next, _ := m.update(cmd())
	m = next.(Model)
	select {
	case mode := <-changed:
		require.Equal(t, "global", mode)
	default:
		t.Fatal("mock Mihomo did not receive a mode change")
	}
	require.Equal(t, "global", m.nodesState.Mode)
	require.Contains(t, m.notice.HistoryAt(0).Text, layout.StatusModeLabel("global"))

	m.nodesState = m.nodesState.ApplyConfigMode("rule")
	bar = m.statusBar()
	require.Greater(t, bar.Node.End, bar.Node.Start)
	m, _ = clickStatusMenu(m, bar.Node.Start, row+1)
	require.Equal(t, layout.PageNodes, m.currentPage)
	require.Equal(t, "Proxy", m.nodesState.GroupNames[m.nodesState.SelectedGroup])
	require.Equal(t, "node-2", m.nodesState.CurrentProxies[m.nodesState.SelectedProxy])
	require.False(t, m.nodesState.Testing)
}

func TestStatusBarMetricMenuPersistsSelectionAndOrder(t *testing.T) {
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	i18n.Init()
	svc := service.NewConfigService()
	m := Model{width: 100, height: 24, configSvc: svc, currentPage: layout.PageNodes}
	bar := m.statusBar()
	_, line, _ := strings.Cut(ansi.Strip(bar.Text), "\n")
	for _, value := range []string{"↑-- ↓--", "Σ ↑-- ↓--", "MEM --"} {
		start := strings.Index(line, value)
		require.NotEqual(t, -1, start)
		x := lipgloss.Width(line[:start])
		opened, _ := clickStatusMenu(m, x, m.mainPageLayout().statusRow()+1)
		require.Equal(t, statusMenuMetrics, opened.statusMenu.kind)
		require.Equal(t, x, opened.statusMenu.anchor)
	}
	m, _ = clickStatusMenu(m, bar.Metrics.End-1, m.mainPageLayout().statusRow()+1)
	require.Equal(t, statusMenuMetrics, m.statusMenu.kind)
	left, top, right, _ := m.statusMenuLayout().popup.Bounds()

	m, _ = clickStatusMenu(m, left+2, top+2+3)
	require.Equal(t, layout.StatusMetrics(nil), m.statusMenu.draft)
	m, _ = clickStatusMenu(m, left+2, top+2+2)
	m, _ = clickStatusMenu(m, left+2, top+2+3)
	require.Equal(t, []string{"speed", "total", "connections"}, m.statusMenu.draft)
	m, _ = clickStatusMenu(m, right-5, top+2+2)
	require.Equal(t, []string{"speed", "connections", "total"}, m.statusMenu.draft)

	view := m.statusMenuLayout()
	m, cmd := clickStatusMenu(m, left+2, top+2+view.visible)
	require.True(t, m.statusMenu.saving)
	require.NotNil(t, cmd)
	next, _ := m.update(cmd())
	m = next.(Model)
	require.Equal(t, statusMenuClosed, m.statusMenu.kind)
	require.Equal(t, []string{"speed", "connections", "total"}, m.selectedStatusMetrics())
	cfg, err := svc.LoadConfig()
	require.NoError(t, err)
	require.Equal(t, m.selectedStatusMetrics(), cfg.StatusBarMetrics)
	require.NoError(t, svc.SaveStatusBarMetrics([]string{}))
	cfg, err = svc.LoadConfig()
	require.NoError(t, err)
	require.NotNil(t, cfg.StatusBarMetrics)
	require.Empty(t, layout.StatusMetrics(cfg.StatusBarMetrics))
	m.config = cfg
	bar = m.statusBar()
	m, _ = clickStatusMenu(m, bar.Metrics.Start, m.mainPageLayout().statusRow()+1)
	require.Equal(t, statusMenuMetrics, m.statusMenu.kind)
	require.Empty(t, m.statusMenu.draft)
}

func TestStatusBarMetricMenuScrollKeepsValidTextAndBounds(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("zh-CN")
	t.Cleanup(func() { i18n.SetLanguageOverride("") })
	m := Model{width: 42, height: 11, currentPage: layout.PageNodes}
	bar := m.statusBar()
	m, _ = clickStatusMenu(m, bar.Metrics.Start, m.mainPageLayout().statusRow()+1)
	require.Equal(t, statusMenuMetrics, m.statusMenu.kind)
	left, top, right, bottom := m.statusMenuLayout().popup.Bounds()
	scrolled := false
	for i, input := range []tea.Msg{
		tea.KeyMsg{Type: tea.KeyDown},
		tea.MouseMsg{Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress},
		tea.MouseMsg{Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress},
		tea.KeyMsg{Type: tea.KeyDown},
		tea.MouseMsg{Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress},
		tea.KeyMsg{Type: tea.KeyUp},
		tea.MouseMsg{Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress},
	} {
		next, _ := m.update(input)
		m = next.(Model)
		require.Equal(t, []int{1, 2, 3, 4, 5, 4, 3}[i], m.statusMenu.focus)
		view := m.statusMenuLayout()
		scrolled = scrolled || view.first > 0
		x, y, endX, endY := view.popup.Bounds()
		require.Equal(t, [4]int{left, top, right, bottom}, [4]int{x, y, endX, endY})
		rendered := m.View()
		require.True(t, utf8.ValidString(rendered), "focus %d rendered invalid UTF-8", m.statusMenu.focus)
		require.NotContains(t, rendered, string(utf8.RuneError))
		lines := strings.Split(ansi.Strip(rendered), "\n")
		require.Len(t, lines, m.height)
		for _, line := range lines {
			require.LessOrEqual(t, lipgloss.Width(line), m.width)
		}
		if view.first <= 1 && 1 < view.first+view.visible {
			require.Contains(t, lines[top+2+1-view.first], "↑ ↓")
		}
	}
	require.True(t, scrolled, "test did not scroll the popup viewport")
}

func TestStatusBarHistoryRetainsRecentNoticesAndCapturesInput(t *testing.T) {
	i18n.Init()
	m := Model{width: 60, height: 13, currentPage: layout.PageNodes}
	m.notice.Publish(messages.NoticeMsg{Text: "highest priority", Level: messages.NoticeError, Detail: "private detail"})
	for i := range service.NoticeHistoryLimit + 8 {
		m.notice.Publish(messages.NoticeMsg{Text: fmt.Sprintf("notice-%02d", i)})
	}
	require.Equal(t, "highest priority", m.notice.Message.Text)
	require.Equal(t, service.NoticeHistoryLimit, m.notice.HistoryLen())
	latest := fmt.Sprintf("notice-%02d", service.NoticeHistoryLimit+7)
	require.Equal(t, latest, m.notice.HistoryAt(0).Text)
	require.Equal(t, "notice-08", m.notice.HistoryAt(service.NoticeHistoryLimit-1).Text)
	bar := m.statusBar()
	m, _ = clickStatusMenu(m, bar.History.Start, m.mainPageLayout().statusRow()+1)
	require.Equal(t, statusMenuHistory, m.statusMenu.kind)
	setStatusPopupColorProfile(t)
	assertStatusPopup(t, m.statusMenuLayout(), i18n.T("statusbar.history"), i18n.T("statusbar.history_help"))
	require.Contains(t, ansi.Strip(m.View()), latest)
	m.moveStatusMenu(service.NoticeHistoryLimit - 1)
	require.Contains(t, ansi.Strip(m.View()), "notice-08")
	require.NotContains(t, ansi.Strip(m.View()), "private detail")
	m, _ = clickStatusMenu(m, 1, m.mainPageLayout().statusRow()+1)
	require.Equal(t, statusMenuClosed, m.statusMenu.kind)
	require.Equal(t, layout.PageNodes, m.currentPage)
}

func setStatusPopupColorProfile(t *testing.T) {
	t.Helper()
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })
}

func assertStatusPopup(t *testing.T, view statusMenuView, title, hint string) {
	t.Helper()
	left, top, right, bottom := view.popup.Bounds()
	rendered := view.popup.View()
	lines := strings.Split(rendered, "\n")
	panel := ansi.Cut(lines[top], left, right)
	border := lipgloss.NewStyle().Foreground(theme.Resolve(theme.Current().Primary))
	frame := theme.Frame()
	color, _, _ := strings.Cut(border.Render(frame.TopLeft), frame.TopLeft)
	require.True(t, strings.HasPrefix(panel, color+frame.TopLeft))
	require.NotContains(t, ansi.Strip(strings.Join(lines[top:bottom], "\n")), title)
	require.Equal(t, 1, view.rowTop)
	require.True(t, strings.HasSuffix(ansi.Strip(ansi.Cut(lines[bottom-2], left, right)), hint+" "+frame.Right))
}

func TestStatusBarHistoryRestoresNoticeSummariesAfterRestart(t *testing.T) {
	i18n.Init()
	root := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", root)
	m := Model{width: 72, height: 15, currentPage: layout.PageNodes}
	closeHistory, err := m.OpenNoticeHistory()
	require.NoError(t, err)
	next, _ := m.Update(messages.NoticeMsg{
		Text:   "Fetch https://user:password@example.test/sub?token=private-token failed",
		Detail: "private details",
		Level:  messages.NoticeError,
	})
	m = next.(Model)
	for range 2 {
		next, _ = m.Update(messages.NoticeMsg{Text: "suppressed warning", Level: messages.NoticeWarning})
		m = next.(Model)
	}
	require.NoError(t, closeHistory())

	path := filepath.Join(root, "runtime", "notice-history.json")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NotContains(t, string(data), "private-token")
	require.NotContains(t, string(data), "private details")

	reopened := Model{width: m.width, height: m.height, currentPage: m.currentPage}
	closeReopened, err := reopened.OpenNoticeHistory()
	require.NoError(t, err)
	defer func() { require.NoError(t, closeReopened()) }()
	require.Empty(t, reopened.notice.Message.Text)
	require.Equal(t, 3, reopened.notice.HistoryLen())
	require.Equal(t, "suppressed warning", reopened.notice.HistoryAt(0).Text)
	require.Equal(t, "suppressed warning", reopened.notice.HistoryAt(1).Text)
	require.Equal(t, "Fetch [URL] failed", reopened.notice.HistoryAt(2).Text)
	reopened, _ = clickStatusMenu(reopened, reopened.statusBar().History.Start, reopened.mainPageLayout().statusRow()+1)
	require.Contains(t, ansi.Strip(reopened.View()), "Fetch [URL] failed")
}
