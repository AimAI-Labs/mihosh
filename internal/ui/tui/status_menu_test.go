package tui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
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
	left, top, _, bottom := m.statusMenuLayout().popup.Bounds()
	require.Equal(t, bar.Mode.Start, left)
	require.Equal(t, row, bottom)
	require.Contains(t, ansi.Strip(m.View()), i18n.T("statusbar.mode"))
	m, cmd := clickStatusMenu(m, left+2, top+2+1)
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
	require.Contains(t, m.notice.HistoryAt(0).Message.Text, layout.StatusModeLabel("global"))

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
	m, _ = clickStatusMenu(m, bar.Metrics.Start, m.mainPageLayout().statusRow()+1)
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
}

func TestStatusBarHistoryRetainsRecentNoticesAndCapturesInput(t *testing.T) {
	i18n.Init()
	m := Model{width: 60, height: 13, currentPage: layout.PageNodes}
	m.notice.Publish(messages.NoticeMsg{Text: "highest priority", Level: messages.NoticeError, Detail: "private detail"})
	for i := range 40 {
		m.notice.Publish(messages.NoticeMsg{Text: fmt.Sprintf("notice-%02d", i)})
	}
	m.notice.Publish(messages.NoticeMsg{Text: "notice-39"})
	require.Equal(t, "highest priority", m.notice.Message.Text)
	require.Equal(t, 32, m.notice.HistoryLen())
	require.Equal(t, "notice-39", m.notice.HistoryAt(0).Message.Text)
	require.Equal(t, "notice-08", m.notice.HistoryAt(31).Message.Text)
	bar := m.statusBar()
	m, _ = clickStatusMenu(m, bar.History.Start, m.mainPageLayout().statusRow()+1)
	require.Equal(t, statusMenuHistory, m.statusMenu.kind)
	require.Contains(t, ansi.Strip(m.View()), "notice-39")
	m.moveStatusMenu(31)
	require.Contains(t, ansi.Strip(m.View()), "notice-08")
	require.NotContains(t, ansi.Strip(m.View()), "private detail")
	m, _ = clickStatusMenu(m, 1, m.mainPageLayout().statusRow()+1)
	require.Equal(t, statusMenuClosed, m.statusMenu.kind)
	require.Equal(t, layout.PageNodes, m.currentPage)
}
