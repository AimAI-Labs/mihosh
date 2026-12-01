package tui

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func TestConnectionDetailMouseDragReleasesOutsidePanel(t *testing.T) {
	i18n.Init()
	for _, width := range []int{46, 120} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			testConnectionDetailMouseDragReleasesOutsidePanel(t, width)
		})
	}
}

func testConnectionDetailMouseDragReleasesOutsidePanel(t *testing.T, width int) {
	t.Helper()
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	m := newTestModel(nil, "", 1000)
	t.Cleanup(m.Close)
	m.width, m.height, m.currentPage = width, 32, layout.PageConnections
	var data service.ConnectionsData
	require.NoError(t, json.Unmarshal([]byte(`{"connections":[{"id":"sample-connection"}]}`), &data))
	m.connsState = m.connsState.ApplyWSConnections(data)
	next, _ := m.handleGlobalKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	next, _ = next.(Model).handleGlobalKeys(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	require.True(t, m.connsState.DetailMode())
	if width < 100 {
		var tabX, tabY int
		for row, rendered := range strings.Split(m.View(), "\n") {
			line := ansi.Strip(rendered)
			label := strings.Index(line, "JSON")
			if label >= 0 && strings.Contains(line, i18n.T("conns.detail.tab_overview")) {
				tabX, tabY = ansi.StringWidth(line[:label]), row
				break
			}
		}
		require.Positive(t, tabX)
		next, _ = m.handleGlobalMouse(tea.MouseMsg{X: tabX, Y: tabY, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
		m = next.(Model)
	}

	var x, y int
	const field = `"id": "sample-connection"`
	for row, rendered := range strings.Split(m.View(), "\n") {
		line := ansi.Strip(rendered)
		if index := strings.Index(line, field); index >= 0 {
			x, y = ansi.StringWidth(line[:index]), row
			break
		}
	}
	require.Positive(t, x)
	next, cmd := m.handleGlobalMouse(tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	require.Nil(t, cmd)
	next, cmd = next.(Model).handleGlobalMouse(tea.MouseMsg{X: x + len(field) - 1, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	require.Nil(t, cmd)
	next, cmd = next.(Model).handleGlobalMouse(tea.MouseMsg{X: 0, Y: 0, Action: tea.MouseActionRelease})
	require.NotNil(t, cmd)
	next, cmd = next.(Model).handleGlobalMouse(tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	require.Nil(t, cmd)
	require.True(t, next.(Model).connsState.DetailMode())
}

func TestConnectionDetailRoutesToProviderAndPolicyGroup(t *testing.T) {
	i18n.Init()
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rules":
			_, _ = io.WriteString(w, `{"rules":[{"type":"RuleSet","payload":"work-set","proxy":"Work"},{"type":"Match","proxy":"DIRECT"}]}`)
		case "/providers/rules":
			_, _ = io.WriteString(w, `{"providers":{"other":{"vehicleType":"HTTP","ruleCount":2},"work-set":{"vehicleType":"File","ruleCount":5}}}`)
		case "/proxies":
			_, _ = io.WriteString(w, `{"proxies":{"Work":{"type":"Selector","all":["Nested"],"now":"Nested"},"Nested":{"type":"Selector","all":["node"],"now":"node"},"node":{"type":"SS"}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	openDetail := func(t *testing.T, captured string, history bool) Model {
		t.Helper()
		client := api.NewClient(config.MihomoEndpoint{ExternalController: server.URL}, 1000)
		m := newTestModel(client, "", 1000)
		t.Cleanup(m.Close)
		m.width, m.height, m.currentPage = 96, 30, layout.PageConnections
		var data service.ConnectionsData
		require.NoError(t, json.Unmarshal([]byte(captured), &data))
		m.connsState = m.connsState.ApplyWSConnections(data)
		next, _ := m.handleGlobalKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
		m = next.(Model)
		if history {
			m.connsState = m.connsState.ApplyWSConnections(service.ConnectionsData{})
			next, _ := m.handleGlobalKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
			m = next.(Model)
		}
		next, _ = m.handleGlobalKeys(tea.KeyMsg{Type: tea.KeyEnter})
		m = next.(Model)
		require.True(t, m.connsState.DetailMode())
		return m
	}

	const captured = `{"connections":[{"id":"c1","rule":"RuleSet","rulePayload":"work-set","chains":["node","Nested","Work"],"metadata":{"host":"work.test"}}]}`
	m := openDetail(t, captured, false)
	next, cmd := m.handleGlobalKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	require.NotNil(t, cmd)
	m, nextCmd := next.(Model).applyWSMessage(cmd())
	require.Equal(t, layout.PageRules, m.currentPage)
	require.NotNil(t, nextCmd)
	m, _ = m.applyWSMessage(nextCmd())
	require.True(t, m.pageInputCapture().Modal)
	require.Contains(t, m.View(), "› work-set")

	m = openDetail(t, captured, true)
	next, cmd = m.handleGlobalKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'g'}})
	require.NotNil(t, cmd)
	m, _ = next.(Model).applyWSMessage(cmd())
	require.Equal(t, layout.PageNodes, m.currentPage)
	require.Equal(t, "Work", m.nodesState.GroupNames[m.nodesState.SelectedGroup])

	const retired = `{"connections":[{"id":"c2","rule":"RuleSet","rulePayload":"removed-set","chains":["Retired"]}]}`
	m = openDetail(t, retired, true)
	next, cmd = m.handleGlobalKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	require.NotNil(t, cmd)
	m, _ = next.(Model).applyWSMessage(cmd())
	require.Equal(t, layout.PageConnections, m.currentPage)
	require.True(t, m.connsState.DetailMode())
	require.Equal(t, i18n.T("connections.route.rule_changed"), m.visibleNotice().Text)
}
