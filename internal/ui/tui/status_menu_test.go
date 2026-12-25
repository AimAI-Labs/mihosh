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
	"time"
	"unicode/utf8"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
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

func setStatusMenuClock(m *Model, now *time.Time) {
	m.statusMenu.now = func() time.Time { return *now }
}

func doubleClickStatusMenu(m Model, now *time.Time, x, y int) (Model, tea.Cmd) {
	m, _ = clickStatusMenu(m, x, y)
	*now = now.Add(150 * time.Millisecond)
	return clickStatusMenu(m, x, y)
}

func flushPendingMetricClick(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	require.NotNil(t, cmd)
	require.True(t, m.statusMenu.pending.active)
	next, _ := m.update(statusMetricClickTimeoutMsg{id: m.statusMenu.pending.id})
	return next.(Model)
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
	now := time.Unix(1700000000, 0)
	setStatusMenuClock(&m, &now)
	bar := m.statusBar()
	_, line, _ := strings.Cut(ansi.Strip(bar.Text), "\n")
	row := m.mainPageLayout().statusRow() + 1

	wantMetrics := []struct {
		text, key string
	}{
		{"↑-- ↓--", "speed"},
		{"Σ ↑-- ↓--", "total"},
		{"MEM --", "core_memory"},
	}
	for _, want := range wantMetrics {
		start := strings.Index(line, want.text)
		require.NotEqual(t, -1, start)
		x := lipgloss.Width(line[:start])
		pendingModel, cmd := clickStatusMenu(m, x, row)
		require.Equal(t, statusMenuClosed, pendingModel.statusMenu.kind)
		require.True(t, pendingModel.statusMenu.pending.active)
		opened := flushPendingMetricClick(t, pendingModel, cmd)
		require.Equal(t, statusMenuMetricDetail, opened.statusMenu.kind)
		require.Equal(t, want.key, opened.statusMenu.metric)
		require.Equal(t, x, opened.statusMenu.anchor)

		now = now.Add(time.Second)
		firstClick, firstCmd := clickStatusMenu(m, x, row)
		require.Equal(t, statusMenuClosed, firstClick.statusMenu.kind)
		require.NotNil(t, firstCmd)
		staleID := firstClick.statusMenu.pending.id
		now = now.Add(150 * time.Millisecond)
		picker, secondCmd := clickStatusMenu(firstClick, x, row)
		require.Nil(t, secondCmd)
		require.Equal(t, statusMenuMetrics, picker.statusMenu.kind)
		require.Equal(t, x, picker.statusMenu.anchor)
		require.False(t, picker.statusMenu.pending.active)
		// Stale timeout from first click must not overwrite the metrics picker.
		afterStale, _ := picker.update(statusMetricClickTimeoutMsg{id: staleID})
		require.Equal(t, statusMenuMetrics, afterStale.(Model).statusMenu.kind)
	}

	now = now.Add(time.Second)
	m, _ = doubleClickStatusMenu(m, &now, bar.Metrics.End-1, row)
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
	now = now.Add(time.Second)
	m, _ = clickStatusMenu(m, bar.Metrics.Start, row)
	require.Equal(t, statusMenuClosed, m.statusMenu.kind)
	now = now.Add(150 * time.Millisecond)
	m, _ = clickStatusMenu(m, bar.Metrics.Start, row)
	require.Equal(t, statusMenuMetrics, m.statusMenu.kind)
	require.Empty(t, m.statusMenu.draft)
}

func TestStatusBarMetricMenuScrollKeepsValidTextAndBounds(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("zh-CN")
	t.Cleanup(func() { i18n.SetLanguageOverride("") })
	m := Model{width: 42, height: 11, currentPage: layout.PageNodes}
	now := time.Unix(1700000000, 0)
	setStatusMenuClock(&m, &now)
	bar := m.statusBar()
	m, _ = doubleClickStatusMenu(m, &now, bar.Metrics.Start, m.mainPageLayout().statusRow()+1)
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
	require.Equal(t, i18n.T("status.err.history_summary"), reopened.notice.HistoryAt(2).Text)
	reopened, _ = clickStatusMenu(reopened, reopened.statusBar().History.Start, reopened.mainPageLayout().statusRow()+1)
	require.Contains(t, ansi.Strip(reopened.View()), i18n.T("status.err.history_summary"))
}

func TestStatusBarMetricDetailClickSwitchSlowCloseAndDoubleClickUpgrade(t *testing.T) {
	i18n.Init()
	m := Model{width: 110, height: 24, currentPage: layout.PageNodes}
	now := time.Unix(1700000000, 0)
	setStatusMenuClock(&m, &now)
	bar := m.statusBar()
	require.Len(t, bar.MetricItems, 3)
	row := m.mainPageLayout().statusRow() + 1

	// Single-click speed -> waits for double-click window, then opens speed detail.
	var cmd tea.Cmd
	m, cmd = clickStatusMenu(m, bar.MetricItems[0].Span.Start, row)
	require.Equal(t, statusMenuClosed, m.statusMenu.kind)
	m = flushPendingMetricClick(t, m, cmd)
	require.Equal(t, statusMenuMetricDetail, m.statusMenu.kind)
	require.Equal(t, "speed", m.statusMenu.metric)

	// Click core_memory while speed detail is open -> deferred until timeout, then switches to core_memory detail.
	m, cmd = clickStatusMenu(m, bar.MetricItems[2].Span.Start, row)
	require.Equal(t, "speed", m.statusMenu.metric)
	m = flushPendingMetricClick(t, m, cmd)
	require.Equal(t, statusMenuMetricDetail, m.statusMenu.kind)
	require.Equal(t, "core_memory", m.statusMenu.metric)

	// Double-clicking core_memory while speed detail is open goes directly to statusMenuMetrics without flashing core_memory detail.
	now = now.Add(time.Second)
	m.openMetricDetail("speed", bar.MetricItems[0].Span.Start)
	m, cmd = clickStatusMenu(m, bar.MetricItems[2].Span.Start, row)
	require.Equal(t, statusMenuMetricDetail, m.statusMenu.kind)
	require.Equal(t, "speed", m.statusMenu.metric)
	require.NotNil(t, cmd)
	staleID := m.statusMenu.pending.id
	now = now.Add(150 * time.Millisecond)
	m, cmd = clickStatusMenu(m, bar.MetricItems[2].Span.Start, row)
	require.Nil(t, cmd)
	require.Equal(t, statusMenuMetrics, m.statusMenu.kind)
	nextAfterStale, _ := m.update(statusMetricClickTimeoutMsg{id: staleID})
	m = nextAfterStale.(Model)
	require.Equal(t, statusMenuMetrics, m.statusMenu.kind)

	// Close metrics picker, open core_memory detail, then re-click core_memory slowly -> closes immediately,
	// and a rapid second click within 150ms opens statusMenuMetrics without re-opening detail.
	m.closeStatusMenu(true)
	now = now.Add(time.Second)
	m, cmd = clickStatusMenu(m, bar.MetricItems[2].Span.Start, row)
	m = flushPendingMetricClick(t, m, cmd)
	require.Equal(t, statusMenuMetricDetail, m.statusMenu.kind)
	require.Equal(t, "core_memory", m.statusMenu.metric)

	now = now.Add(500 * time.Millisecond)
	m, cmd = clickStatusMenu(m, bar.MetricItems[2].Span.Start, row)
	require.Nil(t, cmd)
	require.Equal(t, statusMenuClosed, m.statusMenu.kind)

	now = now.Add(150 * time.Millisecond)
	m, cmd = clickStatusMenu(m, bar.MetricItems[2].Span.Start, row)
	require.Nil(t, cmd)
	require.Equal(t, statusMenuMetrics, m.statusMenu.kind)

	// Cancelling a pending single click via keypress or non-status-bar click discards the stale timeout.
	m.closeStatusMenu(true)
	now = now.Add(time.Second)
	m, cmd = clickStatusMenu(m, bar.MetricItems[0].Span.Start, row)
	require.NotNil(t, cmd)
	cancelledID := m.statusMenu.pending.id
	nextKey, _ := m.update(tea.KeyMsg{Type: tea.KeyEsc})
	m = nextKey.(Model)
	require.False(t, m.statusMenu.pending.active)
	afterKeyTimeout, _ := m.update(statusMetricClickTimeoutMsg{id: cancelledID})
	require.Equal(t, statusMenuClosed, afterKeyTimeout.(Model).statusMenu.kind)

	now = now.Add(time.Second)
	m, cmd = clickStatusMenu(m, bar.MetricItems[0].Span.Start, row)
	require.NotNil(t, cmd)
	cancelledClickID := m.statusMenu.pending.id
	m, _ = clickStatusMenu(m, 5, 5)
	require.False(t, m.statusMenu.pending.active)
	afterMouseTimeout, _ := m.update(statusMetricClickTimeoutMsg{id: cancelledClickID})
	require.Equal(t, statusMenuClosed, afterMouseTimeout.(Model).statusMenu.kind)

	// Real tea.Tick command execution opens the detail popup after clickDelay.
	m.closeStatusMenu(true)
	m.statusMenu.clickDelay = time.Millisecond
	now = now.Add(time.Second)
	m, cmd = clickStatusMenu(m, bar.MetricItems[1].Span.Start, row)
	require.NotNil(t, cmd)
	tickMsg := cmd()
	timeoutMsg, ok := tickMsg.(statusMetricClickTimeoutMsg)
	require.True(t, ok)
	afterTick, _ := m.update(timeoutMsg)
	m = afterTick.(Model)
	require.Equal(t, statusMenuMetricDetail, m.statusMenu.kind)
	require.Equal(t, "total", m.statusMenu.metric)
}

func TestStatusBarMetricDetailViewsAllSixMetrics(t *testing.T) {
	i18n.Init()
	t.Cleanup(func() { i18n.SetLanguageOverride("") })

	chart := model.NewChartData(20)
	t0 := time.Date(2026, 12, 3, 10, 0, 0, 0, time.Local)
	chart.AddSpeedDataAt(1024, 4096, t0)
	chart.AddSpeedDataAt(2048, 8192, t0.Add(time.Second))
	chart.AddSpeedDataAt(512, 2048, t0.Add(2*time.Second))
	chart.AddMemorySample(10<<20, 64<<20)
	chart.AddMemorySample(16<<20, 64<<20)
	chart.AddConnCountData(2)
	chart.AddConnCountData(3)

	conns := &model.ConnectionsResponse{
		UploadTotal:   30720,
		DownloadTotal: 102400,
		Connections: []model.Connection{
			{
				ID:            "c1",
				Metadata:      model.Metadata{Network: "tcp", Host: "api.example.com", Process: "curl"},
				Upload:        10240,
				Download:      40960,
				UploadSpeed:   1024,
				DownloadSpeed: 4096,
				Chains:        []string{"HK-01", "Proxy"},
			},
			{
				ID:            "c2",
				Metadata:      model.Metadata{Network: "udp", DestinationIP: "1.1.1.1"},
				Upload:        5120,
				Download:      20480,
				UploadSpeed:   512,
				DownloadSpeed: 2048,
				Chains:        []string{"DIRECT"},
			},
			{
				ID:       "c3",
				Metadata: model.Metadata{Network: "tcp", Host: "idle.example.com"},
				Upload:   1024,
				Download: 2048,
				Chains:   []string{"HK-01"},
			},
		},
	}

	m := Model{
		width:           100,
		height:          24,
		currentPage:     layout.PageNodes,
		chartData:       chart,
		connectionReady: true,
	}
	m.connsState.Connections = conns
	m.nodesState = m.nodesState.ApplyConfigMode("rule")

	expectedSnippets := map[string][]string{
		"speed":       {"api.example.com", "↑", "↓"},
		"total":       {"api.example.com", "100.0 KB", "30.0 KB"},
		"core_memory": {"16.0 MB", "64.0 MB", "Rule"},
		"connections": {"HK-01", "TCP 2 · UDP 1"},
		"app_memory":  {"B"},
		"peak":        {"8.0 KB/s", "2.0 KB/s"},
	}

	for _, lang := range []string{"zh-CN", "en-US"} {
		i18n.SetLanguageOverride(lang)
		for _, metric := range layout.StatusMetricKeys() {
			m.openMetricDetail(metric, 20)
			rendered := m.View()
			stripped := ansi.Strip(rendered)
			require.True(t, utf8.ValidString(rendered), "%s/%s invalid UTF-8", lang, metric)
			require.NotContains(t, rendered, string(utf8.RuneError))
			require.Contains(t, stripped, i18n.T("statusbar.metric."+metric))
			if metric == "app_memory" {
				require.Contains(t, stripped, i18n.T("statusbar.detail.go_net"))
				require.Contains(t, stripped, i18n.T("statusbar.detail.go_heap_live"))
			}
			for _, snippet := range expectedSnippets[metric] {
				require.Contains(t, stripped, snippet, "%s/%s missing %q", lang, metric, snippet)
			}
			lines := strings.Split(stripped, "\n")
			require.Len(t, lines, m.height)
			for _, line := range lines {
				require.LessOrEqual(t, lipgloss.Width(line), m.width)
			}
		}
	}

	// Offline/disconnected state renders cleanly and still shows live Go runtime stats for app_memory.
	m.connectionChecked = true
	m.connectionReady = false
	for _, metric := range layout.StatusMetricKeys() {
		m.openMetricDetail(metric, 20)
		popupText := ansi.Strip(m.statusMenuLayout().popup.View())
		if metric == "app_memory" {
			require.NotContains(t, popupText, i18n.T("statusbar.disconnected"))
			require.Contains(t, popupText, i18n.T("statusbar.detail.go_net"))
		} else {
			require.Contains(t, popupText, i18n.T("statusbar.disconnected"))
		}
	}
}

func TestStatusBarConnectionRankingsTrackSnapshot(t *testing.T) {
	m := Model{}
	m.openMetricDetail("speed", 0)
	m.connsState = m.connsState.ApplyConnections(&model.ConnectionsResponse{Connections: []model.Connection{
		{ID: "b", UploadSpeed: 5, Upload: 4, Metadata: model.Metadata{Host: "alpha", Network: "tcp"}},
		{ID: "a", DownloadSpeed: 5, Download: 9, Metadata: model.Metadata{Host: "alpha", Network: "TCP"}},
		{ID: "c", UploadSpeed: 5, Upload: 8, Metadata: model.Metadata{Host: "omega", Network: "udp"}},
		{ID: "d", DownloadSpeed: 6, Download: 1, Metadata: model.Metadata{Host: "beta"}},
		{ID: "e", Upload: 2, Metadata: model.Metadata{Host: "zeta"}},
	}})
	speed := m.detailConnectionStats("speed").transfers
	require.Len(t, speed, 3)
	require.Equal(t, []string{"d", "a", "b"}, []string{speed[0].id, speed[1].id, speed[2].id})
	require.Same(t, &speed[0], &m.detailConnectionStats("speed").transfers[0])

	totals := m.detailConnectionStats("total")
	require.Equal(t, int64(14), totals.up)
	require.Equal(t, int64(10), totals.down)
	require.Len(t, totals.transfers, 3)
	require.Equal(t, []string{"a", "c", "b"}, []string{totals.transfers[0].id, totals.transfers[1].id, totals.transfers[2].id})
	counts := m.detailConnectionStats("connections")
	require.Equal(t, "TCP 2 · UDP 1 · Other 2", counts.protocols)
	require.Equal(t, []countPair{{"alpha", 2}, {"beta", 1}, {"omega", 1}}, counts.sources)
	require.Equal(t, []countPair{{"DIRECT", 5}}, counts.outbounds)

	m.connsState = m.connsState.ApplyConnections(&model.ConnectionsResponse{Connections: []model.Connection{
		{ID: "new", DownloadSpeed: 20},
	}})
	next := m.detailConnectionStats("speed").transfers
	require.Len(t, next, 1)
	require.Equal(t, "new", next[0].id)
	m.closeStatusMenu(true)
	require.Nil(t, m.statusMenu.connectionCache)
}

func TestStatusBarMetricDetailKeyboardAndNarrowScroll(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("zh-CN")
	t.Cleanup(func() { i18n.SetLanguageOverride("") })

	chart := model.NewChartData(10)
	chart.AddSpeedData(1024, 2048)
	chart.AddMemorySample(12<<20, 64<<20)
	m := Model{
		width:           120,
		height:          24,
		currentPage:     layout.PageNodes,
		chartData:       chart,
		connectionReady: true,
	}
	m.connsState.Connections = &model.ConnectionsResponse{
		UploadTotal:   2048,
		DownloadTotal: 4096,
		Connections: []model.Connection{
			{ID: "1", Metadata: model.Metadata{Network: "tcp", Host: "a.test"}, UploadSpeed: 100, DownloadSpeed: 200},
		},
	}

	bar := m.statusBar()
	var cmd tea.Cmd
	m, cmd = clickStatusMenu(m, bar.MetricItems[0].Span.Start, m.mainPageLayout().statusRow()+1)
	m = flushPendingMetricClick(t, m, cmd)
	require.Equal(t, statusMenuMetricDetail, m.statusMenu.kind)
	require.Equal(t, "speed", m.statusMenu.metric)

	next, _ := m.update(tea.KeyMsg{Type: tea.KeyRight})
	m = next.(Model)
	require.Equal(t, "total", m.statusMenu.metric)

	next, _ = m.update(tea.KeyMsg{Type: tea.KeyLeft})
	m = next.(Model)
	require.Equal(t, "speed", m.statusMenu.metric)

	// Narrow viewport scrolling stays within terminal bounds and valid UTF-8.
	m.width, m.height = 42, 11
	view := m.statusMenuLayout()
	require.Greater(t, view.count, view.visible)
	for _, input := range []tea.Msg{
		tea.KeyMsg{Type: tea.KeyDown},
		tea.MouseMsg{Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress},
		tea.KeyMsg{Type: tea.KeyUp},
		tea.MouseMsg{Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress},
	} {
		next, _ = m.update(input)
		m = next.(Model)
		rendered := m.View()
		require.True(t, utf8.ValidString(rendered))
		require.NotContains(t, rendered, string(utf8.RuneError))
		lines := strings.Split(ansi.Strip(rendered), "\n")
		require.Len(t, lines, m.height)
		for _, line := range lines {
			require.LessOrEqual(t, lipgloss.Width(line), m.width)
		}
	}

	// Alt+I switches to the metrics picker; Esc closes.
	next, _ = m.update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}, Alt: true})
	m = next.(Model)
	require.Equal(t, statusMenuMetrics, m.statusMenu.kind)

	next, _ = m.update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	require.Equal(t, statusMenuClosed, m.statusMenu.kind)
}

func TestMemoryWSMsgPropagatesOSLimit(t *testing.T) {
	i18n.Init()
	ws := api.NewWSClient("127.0.0.1:9090", "")
	m := Model{
		width:           100,
		height:          24,
		currentPage:     layout.PageNodes,
		wsClient:        ws,
		chartData:       model.NewChartData(10),
		connectionReady: true,
	}
	next, _ := m.handleWSMessages(messages.CoreWSBatchMsg{
		Generation: ws.Generation(),
		Memory:     &messages.MemoryWSMsg{Memory: 16 << 20, OSLimit: 128 << 20},
	})
	m = next.(Model)
	require.Equal(t, []int64{16 << 20}, m.chartData.MemoryHistory)
	require.Equal(t, int64(128<<20), m.chartData.MemoryOSLimit)

	m.openMetricDetail("core_memory", 20)
	stripped := ansi.Strip(m.View())
	require.Contains(t, stripped, "16.0 MB")
	require.Contains(t, stripped, "128.0 MB")
}

func TestStatusBarHistoryClickAndEnterOpenDetailDialog(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("zh-CN")
	t.Cleanup(func() { i18n.SetLanguageOverride("") })

	root := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", root)

	// Empty history click does nothing.
	empty := Model{width: 80, height: 18, currentPage: layout.PageNodes}
	empty, _ = clickStatusMenu(empty, empty.statusBar().History.Start, empty.mainPageLayout().statusRow()+1)
	require.Equal(t, statusMenuHistory, empty.statusMenu.kind)
	ev := empty.statusMenuLayout()
	eLeft, eTop, _, _ := ev.popup.Bounds()
	empty, _ = clickStatusMenu(empty, eLeft+2, eTop+ev.rowTop)
	require.False(t, empty.notice.DetailsOpen)
	require.Equal(t, statusMenuHistory, empty.statusMenu.kind)

	m := Model{width: 90, height: 20, currentPage: layout.PageNodes}
	closeHistory, err := m.OpenNoticeHistory()
	require.NoError(t, err)

	longWarn := "订阅更新完成但部分配置需要重启内核生效，请检查监听端口与本地覆写规则是否冲突：" + strings.Repeat("端口冲突详情/", 16)
	m.notice.Publish(messages.NoticeMsg{Text: longWarn, Level: messages.NoticeWarning})
	rawErr := "启动内核 · cannot bind proxy port 7890: listen tcp 127.0.0.1:7890: bind: address already in use\n" +
		`{"secret":"fixture-secret","details":"bind failed"}` + "\n" +
		strings.Repeat("排查建议：检查已有进程是否占用了本地代理端口。\n", 20)
	m.notice.Publish(messages.NoticeMsg{Text: "启动内核 · cannot bind proxy port 7890", Detail: rawErr, Level: messages.NoticeError})

	bar := m.statusBar()
	m, _ = clickStatusMenu(m, bar.History.Start, m.mainPageLayout().statusRow()+1)
	require.Equal(t, statusMenuHistory, m.statusMenu.kind)

	histView := m.statusMenuLayout()
	histLeft, histTop, _, _ := histView.popup.Bounds()
	histText := ansi.Strip(m.View())
	require.Contains(t, histText, i18n.T("status.err.history_summary"))
	require.Contains(t, histText, "…")
	require.NotContains(t, histText, "fixture-secret")

	// Single-click row 0 (error entry) -> opens centered error detail with full session detail.
	m, _ = clickStatusMenu(m, histLeft+4, histTop+histView.rowTop)
	require.True(t, m.notice.DetailsOpen)
	require.True(t, m.notice.Detail.FromHistory)
	detailView := ansi.Strip(m.View())
	require.Contains(t, detailView, i18n.T("status.err.detail"))
	require.Contains(t, detailView, i18n.T("status.notice.level.error"))
	require.Contains(t, detailView, "cannot bind proxy port 7890")
	require.Contains(t, detailView, i18n.T("status.notice.scroll_pos")[:3])

	// Scroll detail modal via keyboard and mouse wheel.
	lay := m.layoutNoticeDetail()
	require.Greater(t, lay.maxScroll, 0)
	next, _ := m.update(tea.KeyMsg{Type: tea.KeyDown})
	m = next.(Model)
	require.Equal(t, 1, m.notice.Detail.Scroll)
	next, _ = m.update(tea.MouseMsg{Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	m = next.(Model)
	require.Equal(t, 2, m.notice.Detail.Scroll)
	next, _ = m.update(tea.MouseMsg{Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress})
	m = next.(Model)
	require.Equal(t, 1, m.notice.Detail.Scroll)
	next, _ = m.update(tea.KeyMsg{Type: tea.KeyUp})
	m = next.(Model)
	require.Equal(t, 0, m.notice.Detail.Scroll)

	// Dismiss via Esc -> returns to statusMenuHistory preserving focus and live notice.
	next, _ = m.update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	require.False(t, m.notice.DetailsOpen)
	require.Equal(t, statusMenuHistory, m.statusMenu.kind)
	require.Equal(t, 0, m.statusMenu.focus)
	require.Equal(t, messages.NoticeError, m.notice.Message.Level)

	// Move down to row 1 (warning entry) and open via Enter.
	next, _ = m.update(tea.KeyMsg{Type: tea.KeyDown})
	m = next.(Model)
	require.Equal(t, 1, m.statusMenu.focus)
	next, _ = m.update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	require.True(t, m.notice.DetailsOpen)
	warnText := ansi.Strip(m.View())
	require.Contains(t, warnText, i18n.T("status.notice.detail_title"))
	require.Contains(t, warnText, i18n.T("status.notice.level.warning"))
	require.Contains(t, warnText, "端口冲突详情")

	// Dismiss by clicking outside the modal.
	warnLay := m.layoutNoticeDetail()
	left, top, _, _ := warnLay.modal.Dialog.Bounds()
	clickX, clickY := max(0, left-1), max(0, top-1)
	if left == 0 && top == 0 {
		clickX, clickY = m.width-1, m.height-1
	}
	m, _ = clickStatusMenu(m, clickX, clickY)
	require.False(t, m.notice.DetailsOpen)
	require.Equal(t, statusMenuHistory, m.statusMenu.kind)
	require.Equal(t, 1, m.statusMenu.focus)

	// Re-open with Enter and dismiss by clicking the Esc footer hint.
	next, _ = m.update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	require.True(t, m.notice.DetailsOpen)
	warnLay = m.layoutNoticeDetail()
	require.GreaterOrEqual(t, warnLay.modal.HintTop, 0)
	dLeft, dTop, _, _ := warnLay.modal.Dialog.Bounds()
	hintRow := warnLay.modal.Hints[len(warnLay.modal.Hints)-1]
	hintX := dLeft + 2 + warnLay.modal.InnerWidth - 1
	require.NotEmpty(t, hintRow)
	hintY := dTop + 1 + warnLay.modal.HintTop + len(warnLay.modal.Hints) - 1
	m, _ = clickStatusMenu(m, hintX, hintY)
	require.False(t, m.notice.DetailsOpen)
	require.Equal(t, statusMenuHistory, m.statusMenu.kind)
	require.Equal(t, 1, m.statusMenu.focus)

	// Bounds & UTF-8 checks on narrow and wide screens with CJK content.
	for _, size := range [][2]int{{40, 12}, {120, 30}} {
		m.width, m.height = size[0], size[1]
		for _, open := range []bool{false, true} {
			if open {
				m.notice.OpenHistoryDetails(0)
			} else {
				m.notice.CloseDetails()
			}
			rendered := m.View()
			require.True(t, utf8.ValidString(rendered), "size %v open=%v invalid UTF-8", size, open)
			require.NotContains(t, rendered, string(utf8.RuneError))
			lines := strings.Split(ansi.Strip(rendered), "\n")
			require.Len(t, lines, m.height)
			for _, line := range lines {
				require.LessOrEqual(t, lipgloss.Width(line), m.width, "size %v open=%v overflowed width: %q", size, open, line)
			}
		}
	}

	require.NoError(t, closeHistory())
	data, err := os.ReadFile(filepath.Join(root, "runtime", "notice-history.json"))
	require.NoError(t, err)
	require.NotContains(t, string(data), "fixture-secret")
	require.NotContains(t, string(data), "7890")
}

func TestStatusBarHistoryScrollbarAlignsRightEdge(t *testing.T) {
	i18n.Init()
	m := Model{width: 90, height: 14, currentPage: layout.PageNodes}
	entries := []string{
		"短消息",
		"已添加订阅",
		"配置已同步：检测到外部节点/模式变化",
		"⟳ 正在测速：自动选择 (已完成 3/38)",
		"◔ 7 条测速记录 (1 失败) [f]查看",
		"short ascii line",
		"待验证 (+36 / -0 节点) · 2 天内到期",
		"very long line " + strings.Repeat("abcdef", 18),
		"已切换订阅并重载核心",
		"⟳ 正在测速：NL | 荷兰 | 1x (已完成 5/38)",
	}
	for i, text := range entries {
		m.notice.Publish(messages.NoticeMsg{Text: text, Level: messages.NoticeLevel(i % 3)})
	}
	bar := m.statusBar()
	m, _ = clickStatusMenu(m, bar.History.Start, m.mainPageLayout().statusRow()+1)
	require.Equal(t, statusMenuHistory, m.statusMenu.kind)

	view := m.statusMenuLayout()
	require.Greater(t, view.count, view.visible)
	left, top, right, _ := view.popup.Bounds()
	lines := strings.Split(view.popup.View(), "\n")
	frame := theme.Frame()
	wantTrackSuffix := common.SymbolScrollbarTrack + " " + frame.Right
	wantThumbSuffix := common.SymbolScrollbarThumb + " " + frame.Right

	for row := 0; row < view.visible; row++ {
		plain := ansi.Strip(ansi.Cut(lines[top+view.rowTop+row], left, right))
		require.Equal(t, right-left, lipgloss.Width(plain), "row %d width mismatch: %q", row, plain)
		require.True(t,
			strings.HasSuffix(plain, wantTrackSuffix) || strings.HasSuffix(plain, wantThumbSuffix),
			"row %d scrollbar misaligned: %q", row, plain,
		)
	}
}
