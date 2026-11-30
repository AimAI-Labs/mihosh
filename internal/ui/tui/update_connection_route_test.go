package tui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"
)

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
