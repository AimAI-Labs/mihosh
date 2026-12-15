package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/nodes"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
)

type mockControllerCore struct {
	server *httptest.Server
	secret string
	writes atomic.Int32
	conns  []*websocket.Conn
	mu     sync.Mutex
}

func newMockControllerCore(t *testing.T, name, version, mode, node string, delay int, secret string) *mockControllerCore {
	t.Helper()
	core := &mockControllerCore{secret: secret}
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	core.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if secret != "" {
			auth := r.Header.Get("Authorization")
			token := r.URL.Query().Get("token")
			if auth != "Bearer "+secret && token != secret {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
		}
		if websocket.IsWebSocketUpgrade(r) {
			conn, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			core.mu.Lock()
			core.conns = append(core.conns, conn)
			core.mu.Unlock()
			switch {
			case strings.HasPrefix(r.URL.Path, "/logs"):
				_ = conn.WriteJSON(service.LogData{Type: "info", Payload: name + "-ws-log"})
			case r.URL.Path == "/memory":
				_ = conn.WriteJSON(service.MemoryData{Inuse: 4096})
			case r.URL.Path == "/traffic":
				_ = conn.WriteJSON(service.TrafficData{Up: 100, Down: 200})
			case r.URL.Path == "/connections":
				_ = conn.WriteJSON(service.ConnectionsData{
					Connections: []api.ConnectionData{{
						ID:   name + "-ws-conn",
						Rule: "Match",
						Metadata: api.ConnectionMeta{
							Network: "tcp",
							Host:    name + ".ws.test",
						},
					}},
				})
			}
			for {
				if _, _, err := conn.ReadMessage(); err != nil {
					break
				}
			}
			_ = conn.Close()
			return
		}
		if r.Method != http.MethodGet {
			core.writes.Add(1)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		switch r.URL.Path {
		case "/version":
			_, _ = w.Write([]byte(`{"version":"` + version + `"}`))
		case "/configs":
			_, _ = w.Write([]byte(`{"mode":"` + mode + `"}`))
		case "/proxies":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"proxies": map[string]any{
					"Proxy": map[string]any{
						"name": "Proxy",
						"type": "Selector",
						"all":  []string{node},
						"now":  node,
					},
					node: map[string]any{
						"name":    node,
						"type":    "SS",
						"history": []map[string]any{{"delay": delay}},
					},
				},
			})
		case "/rules":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"rules": []map[string]any{{"type": "Match", "payload": name + "-rule", "proxy": "Proxy"}},
			})
		case "/connections":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"connections": []map[string]any{{
					"id":          name + "-conn",
					"rule":        "Match",
					"rulePayload": name + "-rule",
					"chains":      []string{node, "Proxy"},
					"metadata":    map[string]any{"network": "tcp", "host": name + ".test"},
				}},
			})
		case "/memory":
			_, _ = w.Write([]byte(`{"inuse":2048}`))
		case "/providers/proxies":
			_, _ = w.Write([]byte(`{"providers":{"` + name + `-p":{"vehicleType":"HTTP","proxies":[{}]}}}`))
		case "/providers/rules":
			_, _ = w.Write([]byte(`{"providers":{"` + name + `-r":{"vehicleType":"File","ruleCount":3}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(func() {
		core.mu.Lock()
		for _, c := range core.conns {
			_ = c.Close()
		}
		core.mu.Unlock()
		core.server.Close()
	})
	return core
}

func runBatchAndNestedCmds(t *testing.T, m Model, cmd tea.Cmd, limit int) Model {
	t.Helper()
	if cmd == nil || limit <= 0 {
		return m
	}
	done := make(chan tea.Msg, 1)
	go func() {
		done <- cmd()
	}()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(500 * time.Millisecond):
		// Skip long-lived timer ticks such as notice expiry or reconnect backoff.
		return m
	}
	if msg == nil {
		return m
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, subCmd := range batch {
			m = runBatchAndNestedCmds(t, m, subCmd, limit-1)
		}
		return m
	}
	next, follow := m.Update(msg)
	m = next.(Model)
	return runBatchAndNestedCmds(t, m, follow, limit-1)
}

func TestSavedControllerSwitchingIsolationAndReadOnly(t *testing.T) {
	i18n.Init()
	root := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", root)

	coreA := newMockControllerCore(t, "localA", "v1.18.0", "rule", "LocalNode", 35, "local-secret")
	coreB := newMockControllerCore(t, "remoteB", "v1.19.5", "global", "RemoteNode", 88, "remote-secret-value")
	badAuth := newMockControllerCore(t, "badAuth", "v1.19.9", "direct", "BadNode", 99, "expected-secret")

	cfg := config.DefaultConfig
	cfg.Core.Mode = "external"
	cfg.Core.ExternalController = coreA.server.URL
	cfg.Core.ExternalSecret = "local-secret"
	cfg.AutoRefreshInterval = 0
	require.NoError(t, config.Save(&cfg))

	cfgFile := filepath.Join(root, "config.yaml")
	beforeCfg, err := os.ReadFile(cfgFile)
	require.NoError(t, err)

	_, err = service.SaveControllerEntry("", service.SavedController{
		Name:    "Remote-B",
		Address: coreB.server.URL,
		Secret:  "remote-secret-value",
	})
	require.NoError(t, err)
	_, err = service.SaveControllerEntry("", service.SavedController{
		Name:    "Bad-Auth",
		Address: badAuth.server.URL,
		Secret:  "wrong-secret",
	})
	require.NoError(t, err)

	m := newTestModel(api.NewClient(config.MihomoEndpoint{ExternalController: coreA.server.URL, Secret: "local-secret"}, 1000), "", 1000)
	t.Cleanup(m.Close)
	m.config = &cfg
	m.width, m.height = 100, 30
	m.connectionChecked, m.connectionReady = true, true

	// Seed local state: nodes, test results, logs, active & closed connections.
	m.nodesState = m.nodesState.ApplyConfigMode("rule").ApplyGroups(
		map[string]model.Group{"Proxy": {Name: "Proxy", Type: "Selector", All: []string{"LocalNode"}, Now: "LocalNode"}},
		[]string{"Proxy"},
	).ApplyProxies(map[string]model.Proxy{
		"LocalNode": {Name: "LocalNode", History: []model.Delay{{Delay: 35}}},
	})
	var seedTestCmd tea.Cmd
	m.nodesState, seedTestCmd = m.nodesState.StartSingleTest("LocalNode")
	require.NotNil(t, seedTestCmd)
	next, _ := m.Update(messages.TestDoneMsg{Name: "LocalNode", Delay: 35, BatchID: 1, TaskID: 0})
	m = next.(Model)
	m.logsState = m.logsState.AppendLog("info", "localA-old-log")
	m.connsState = m.connsState.ApplyWSConnections(service.ConnectionsData{
		Connections: []api.ConnectionData{{ID: "localA-closed", Metadata: api.ConnectionMeta{Host: "closed.local"}}},
	})
	m.connsState = m.connsState.ApplyWSConnections(service.ConnectionsData{
		Connections: []api.ConnectionData{{ID: "localA-active", Metadata: api.ConnectionMeta{Host: "active.local"}}},
	})
	require.Len(t, m.connsState.ClosedConnections(), 1)

	// Capture an in-flight local request before switching so we can verify stale drops.
	staleLocalGroups := nodes.FetchSnapshot(m.client, false)
	staleWSGen := m.wsClient.Generation()

	// Open controllers switcher via Alt+C.
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}, Alt: true})
	m = next.(Model)
	require.True(t, m.controllers.Open)
	m = runBatchAndNestedCmds(t, m, cmd, 3)

	// Switch to Remote-B (alphabetical order: Local(0), Bad-Auth(1), Remote-B(2)).
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	next, _ = next.(Model).Update(tea.KeyMsg{Type: tea.KeyDown})
	next, cmd = next.(Model).Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	m = runBatchAndNestedCmds(t, m, cmd, 8)

	require.False(t, m.controllers.Open)
	require.True(t, m.usingSavedController())
	require.Equal(t, "Remote-B", m.controllers.Current.Name)
	require.Equal(t, "v1.19.5", m.controllers.Version)
	require.True(t, m.connectionReady)
	require.True(t, m.client.ReadOnly())
	require.Contains(t, ansi.Strip(m.statusBar().Text), "Remote-B")
	require.Contains(t, ansi.Strip(m.statusBar().Text), i18n.T("controllers.readonly_badge"))

	// Verify live WebSocket batch for current instance generation arrives.
	require.Eventually(t, func() bool {
		batch, _ := m.wsInbox.take(time.Now())
		if batch == nil {
			return false
		}
		updated, _ := m.Update(batch)
		m = updated.(Model)
		for _, entry := range m.logsState.Logs() {
			if strings.Contains(entry.Payload, "remoteB-ws-log") {
				return true
			}
		}
		return false
	}, 2*time.Second, 20*time.Millisecond)

	// Local history, logs, and test results are cleared and isolated.
	require.Empty(t, m.nodesState.TestResults())
	require.Empty(t, m.connsState.ClosedConnections())
	for _, entry := range m.logsState.Logs() {
		require.NotContains(t, entry.Payload, "localA-old-log")
	}
	require.Contains(t, m.nodesState.Proxies, "RemoteNode")
	require.NotContains(t, m.nodesState.Proxies, "LocalNode")
	require.Equal(t, "global", m.nodesState.Mode)

	// Stale local HTTP response & stale WS batch cannot leak into Remote-B.
	next, _ = m.Update(staleLocalGroups())
	m = next.(Model)
	require.NotContains(t, m.nodesState.Proxies, "LocalNode")
	next, _ = m.Update(messages.CoreWSBatchMsg{
		Generation: staleWSGen,
		Logs:       []model.LogEntry{{Type: "info", Payload: "stale-local-ws-log"}},
	})
	m = next.(Model)
	for _, entry := range m.logsState.Logs() {
		require.NotContains(t, entry.Payload, "stale-local-ws-log")
	}

	// Secret must never appear in rendered views.
	for _, page := range []layout.PageType{layout.PageCore, layout.PageNodes, layout.PageRules, layout.PageConnections, layout.PageLogs, layout.PageSub} {
		m.currentPage = page
		view := ansi.Strip(m.View())
		require.NotContains(t, view, "remote-secret-value")
	}

	// Read-only Core & Sub pages display read-only views and block local actions.
	m.currentPage = layout.PageCore
	coreView := ansi.Strip(m.View())
	require.Contains(t, coreView, "Remote-B")
	require.Contains(t, coreView, "v1.19.5")
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	require.Nil(t, cmd)
	m = next.(Model)

	m.currentPage = layout.PageSub
	require.Contains(t, ansi.Strip(m.View()), i18n.T("controllers.sub_readonly_title"))

	// Nodes page blocks mutations (switch, test, test all, mode, chain) & mode bar clicks.
	m.currentPage = layout.PageNodes
	for _, keyMsg := range []tea.KeyMsg{
		{Type: tea.KeyEnter},
		{Type: tea.KeyRunes, Runes: []rune{'t'}},
		{Type: tea.KeyRunes, Runes: []rune{'a'}},
		{Type: tea.KeyRunes, Runes: []rune{'m'}},
		{Type: tea.KeyRunes, Runes: []rune{'c'}},
		{Type: tea.KeyRunes, Runes: []rune{'f'}},
	} {
		next, cmd = m.Update(keyMsg)
		m = next.(Model)
		require.Nil(t, cmd)
	}
	bar := m.statusBar()
	row := m.mainPageLayout().statusRow()
	next, cmd = clickStatusMenu(m, bar.Mode.Start, row+1)
	m = next.(Model)
	require.Equal(t, statusMenuClosed, m.statusMenu.kind)
	require.Nil(t, cmd)

	// Providers on remote allow read/reload but disable update ('u') and check ('h').
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'p'}})
	m = runBatchAndNestedCmds(t, next.(Model), cmd, 3)
	require.True(t, m.pageInputCapture().Modal)
	require.Contains(t, ansi.Strip(m.View()), "remoteB-p")
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	require.Nil(t, cmd)
	next, cmd = next.(Model).Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	require.Nil(t, cmd)
	next, _ = next.(Model).Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)

	// Rules page blocks add/edit/delete/open-editor.
	m.currentPage = layout.PageRules
	for _, k := range []rune{'n', 'd', 'e'} {
		next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{k}})
		m = next.(Model)
		require.Nil(t, cmd)
		require.False(t, m.rulesState.ShowAddForm())
		require.False(t, m.rulesState.ShowDeleteConfirm())
	}

	// Connections page blocks unlock, DNS, close, and IP lookup.
	m.currentPage = layout.PageConnections
	for _, k := range []rune{'U', 'D', 'i', 'I', 's', 'S'} {
		next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{k}})
		m = next.(Model)
		require.Nil(t, cmd)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	m = next.(Model)
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	require.Nil(t, cmd)
	next, cmd = next.(Model).Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'X'}})
	require.Nil(t, cmd)
	m = next.(Model)
	require.Zero(t, coreB.writes.Load())
	require.Zero(t, coreA.writes.Load())

	// Attempt switch to Bad-Auth (index 1): auth error keeps Remote-B active!
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}, Alt: true})
	m = runBatchAndNestedCmds(t, next.(Model), cmd, 3)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp}) // from Remote-B (2) to Bad-Auth (1)
	next, cmd = next.(Model).Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runBatchAndNestedCmds(t, next.(Model), cmd, 3)
	require.True(t, m.controllers.Open)
	require.Equal(t, "Remote-B", m.controllers.Current.Name)
	require.Contains(t, ansi.Strip(m.View()), i18n.T("controllers.auth_failed"))
	require.Contains(t, m.nodesState.Proxies, "RemoteNode")

	// Rapid switch back to Local (index 0) and then Remote-B again, and back to Local.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp}) // Bad-Auth (1) -> Local (0)
	next, cmd = next.(Model).Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runBatchAndNestedCmds(t, next.(Model), cmd, 8)
	require.False(t, m.usingSavedController())
	require.False(t, m.client.ReadOnly())
	require.Contains(t, m.nodesState.Proxies, "LocalNode")
	require.NotContains(t, m.nodesState.Proxies, "RemoteNode")

	// Local config.yaml was never modified by instance switching.
	afterCfg, err := os.ReadFile(cfgFile)
	require.NoError(t, err)
	require.Equal(t, string(beforeCfg), string(afterCfg))

	// Switching back to Local succeeds even when Local core is offline.
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}, Alt: true})
	m = runBatchAndNestedCmds(t, next.(Model), cmd, 6)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	next, _ = next.(Model).Update(tea.KeyMsg{Type: tea.KeyDown})
	next, cmd = next.(Model).Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runBatchAndNestedCmds(t, next.(Model), cmd, 8)
	require.True(t, m.usingSavedController())

	coreA.mu.Lock()
	for _, c := range coreA.conns {
		_ = c.Close()
	}
	coreA.mu.Unlock()
	coreA.server.Close()
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}, Alt: true})
	m = runBatchAndNestedCmds(t, next.(Model), cmd, 6)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})            // Remote-B (2) -> Bad-Auth (1)
	next, _ = next.(Model).Update(tea.KeyMsg{Type: tea.KeyUp}) // Bad-Auth (1) -> Local (0)
	next, cmd = next.(Model).Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runBatchAndNestedCmds(t, next.(Model), cmd, 8)
	require.False(t, m.controllers.Open)
	require.False(t, m.usingSavedController())
	require.True(t, m.connectionChecked)
	require.False(t, m.connectionReady)
}

func TestControllersModalAndRemotePagesResponsiveBounds(t *testing.T) {
	i18n.Init()
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	t.Cleanup(func() { i18n.SetLanguageOverride("") })

	for _, lang := range []string{"zh-CN", "en-US"} {
		i18n.SetLanguageOverride(lang)
		for _, sz := range []struct{ w, h int }{{24, 12}, {48, 16}, {100, 30}} {
			m := newTestModel(nil, "", 1000)
			m.width, m.height = sz.w, sz.h
			m.connectionChecked, m.connectionReady = true, true
			m.controllers.Current = service.SavedController{Name: "EdgeRouter", Address: "http://10.0.0.1:9090"}
			m.controllers.Version = "v1.19.5"

			for _, page := range []layout.PageType{layout.PageCore, layout.PageSub} {
				m.currentPage = page
				out := m.View()
				require.True(t, utf8.ValidString(out))
				for _, line := range strings.Split(ansi.Strip(out), "\n") {
					require.LessOrEqual(t, lipgloss.Width(line), sz.w)
				}
			}

			// Open controllers list + editor and verify narrow/wide bounds.
			next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}, Alt: true})
			m = next.(Model)
			m.controllers = m.controllers.Listed(messages.ControllersListedMsg{
				ID:      1,
				Entries: []service.SavedController{{Name: "EdgeRouter", Address: "http://10.0.0.1:9090", Secret: "top-secret"}},
			})
			out := m.View()
			require.NotContains(t, ansi.Strip(out), "top-secret")
			for _, line := range strings.Split(ansi.Strip(out), "\n") {
				require.LessOrEqual(t, lipgloss.Width(line), sz.w)
			}
			next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
			editOut := next.(Model).View()
			for _, line := range strings.Split(ansi.Strip(editOut), "\n") {
				require.LessOrEqual(t, lipgloss.Width(line), sz.w)
			}
			m.Close()
		}
	}
}

func TestControllersModalKeyboardAddAndDelete(t *testing.T) {
	i18n.Init()
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())

	remote := newMockControllerCore(t, "edge", "v1.19.5", "rule", "EdgeNode", 20, "edge-sec")
	m := newTestModel(nil, "", 1000)
	t.Cleanup(m.Close)
	m.width, m.height = 90, 28

	// Open controllers modal via Alt+C.
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}, Alt: true})
	m = runBatchAndNestedCmds(t, next.(Model), cmd, 4)
	require.True(t, m.controllers.Open)

	// Press 'n' to open editor, type alias, tab, address, tab, secret, then Ctrl+S.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	m = next.(Model)
	require.True(t, m.controllers.Editing())

	typeText := func(model Model, text string) Model {
		for _, r := range text {
			u, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
			model = u.(Model)
		}
		return model
	}
	m = typeText(m, "Edge")
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = typeText(next.(Model), remote.server.URL)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = typeText(next.(Model), "edge-sec")
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	m = runBatchAndNestedCmds(t, next.(Model), cmd, 4)
	require.False(t, m.controllers.Editing())
	require.Contains(t, ansi.Strip(m.View()), i18n.T("controllers.saved"))

	// Switch into Edge (selected automatically after save).
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runBatchAndNestedCmds(t, next.(Model), cmd, 8)
	require.True(t, m.usingSavedController())
	require.Equal(t, "Edge", m.controllers.Current.Name)

	// Reopen modal: pressing 'd' on active saved controller must be blocked.
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}, Alt: true})
	m = runBatchAndNestedCmds(t, next.(Model), cmd, 4)
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	m = next.(Model)
	require.Nil(t, cmd)
	require.Contains(t, ansi.Strip(m.View()), i18n.T("controllers.delete_active_blocked"))

	// Switch back to Local, reopen, and delete Edge cleanly.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	next, cmd = next.(Model).Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runBatchAndNestedCmds(t, next.(Model), cmd, 8)
	require.False(t, m.usingSavedController())

	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}, Alt: true})
	m = runBatchAndNestedCmds(t, next.(Model), cmd, 4)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	next, cmd = next.(Model).Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	m = runBatchAndNestedCmds(t, next.(Model), cmd, 4)
	require.Contains(t, ansi.Strip(m.View()), i18n.T("controllers.deleted"))

	entries, err := service.ListSavedControllers()
	require.NoError(t, err)
	require.Empty(t, entries)
}

func TestControllersModalGlobalDialogTitleAndMouseClicks(t *testing.T) {
	i18n.Init()
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())

	coreB := newMockControllerCore(t, "edge", "v1.19.5", "rule", "EdgeNode", 20, "edge-sec")
	_, err := service.SaveControllerEntry("", service.SavedController{Name: "Edge", Address: coreB.server.URL, Secret: "edge-sec"})
	require.NoError(t, err)

	m := newTestModel(nil, "", 1000)
	t.Cleanup(m.Close)
	m.width, m.height = 90, 28

	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}, Alt: true})
	m = runBatchAndNestedCmds(t, next.(Model), cmd, 4)
	view := ansi.Strip(m.View())
	require.Contains(t, view, theme.Frame().TopLeft+"─ "+i18n.T("controllers.title")+" ")

	findCoords := func(rendered, needle string) (x, y int) {
		for rowIdx, line := range strings.Split(rendered, "\n") {
			if at := strings.Index(line, needle); at >= 0 {
				return lipgloss.Width(line[:at]) + 1, rowIdx
			}
		}
		t.Fatalf("missing %q in:\n%s", needle, rendered)
		return 0, 0
	}

	// Click "Edge" entry in modal to switch directly to it.
	x, y := findCoords(view, "Edge")
	next, cmd = m.Update(tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = runBatchAndNestedCmds(t, next.(Model), cmd, 8)
	require.False(t, m.controllers.Open)
	require.Equal(t, "Edge", m.controllers.Current.Name)

	// Reopen modal, open editor, click Address field row, and type into it.
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}, Alt: true})
	m = runBatchAndNestedCmds(t, next.(Model), cmd, 4)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	m = next.(Model)
	require.True(t, m.controllers.Editing())

	editView := ansi.Strip(m.View())
	addrX, addrY := findCoords(editView, i18n.T("controllers.address"))
	next, _ = m.Update(tea.MouseMsg{X: addrX, Y: addrY, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = next.(Model)
	for _, r := range "http://10.0.0.2:9090" {
		next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = next.(Model)
	}
	require.Contains(t, ansi.Strip(m.View()), "http://10.0.0.2:9090")

	// Clicking outside the modal closes it.
	next, _ = m.Update(tea.MouseMsg{X: 0, Y: 0, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = next.(Model)
	require.False(t, m.controllers.Open)
}

func TestControllersRuntimeControlRemoteAllowsMutationsWhileProtectingLocalConfig(t *testing.T) {
	i18n.Init()
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())

	coreLocal := newMockControllerCore(t, "local", "v1.19.0", "rule", "LocalNode", 10, "local-sec")
	coreRemote := newMockControllerCore(t, "remote", "v1.19.6", "rule", "RemoteNode", 20, "remote-sec")
	_, err := service.SaveControllerEntry("", service.SavedController{
		Name:    "Router",
		Address: coreRemote.server.URL,
		Secret:  "remote-sec",
		Access:  string(service.ControllerAccessRuntimeControl),
	})
	require.NoError(t, err)

	m := newTestModel(api.NewClient(config.MihomoEndpoint{ExternalController: coreLocal.server.URL, Secret: "local-sec"}, 1000), "", 1000)
	t.Cleanup(m.Close)
	m.currentPage = layout.PageNodes
	m.width, m.height = 100, 30
	m.connectionReady = true

	// Switch to runtime-control remote controller.
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}, Alt: true})
	m = runBatchAndNestedCmds(t, next.(Model), cmd, 4)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	next, cmd = next.(Model).Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runBatchAndNestedCmds(t, next.(Model), cmd, 8)

	require.True(t, m.usingSavedController())
	require.False(t, m.controllerReadOnly())
	require.Equal(t, service.ControllerAccessRuntimeControl, m.client.Access())
	require.Contains(t, ansi.Strip(m.View()), i18n.T("controllers.rw_badge"))

	// Runtime node selection must send PUT /proxies/Proxy to the remote controller.
	beforeWrites := coreRemote.writes.Load()
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runBatchAndNestedCmds(t, next.(Model), cmd, 4)
	require.Greater(t, coreRemote.writes.Load(), beforeWrites)

	// Mode switching on nodes page must send PATCH /configs to remote controller.
	beforeMode := coreRemote.writes.Load()
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'m'}})
	m = runBatchAndNestedCmds(t, next.(Model), cmd, 4)
	require.Greater(t, coreRemote.writes.Load(), beforeMode)

	// Local rule-edit form must remain blocked on remote controllers.
	m.currentPage = layout.PageRules
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	m = next.(Model)
	require.False(t, m.rulesState.ToPageState(100, 30).ShowAddForm)

	// Sub and Core pages stay isolated as remote status/local-only screens.
	m.currentPage = layout.PageCore
	require.Contains(t, ansi.Strip(m.View()), i18n.T("controllers.status_title_rw"))
	m.currentPage = layout.PageSub
	require.Contains(t, ansi.Strip(m.View()), i18n.T("controllers.sub_readonly_title"))

	// Toggling 'w' in controller list switches Router back to read-only immediately.
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}, Alt: true})
	m = runBatchAndNestedCmds(t, next.(Model), cmd, 4)
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
	m = runBatchAndNestedCmds(t, next.(Model), cmd, 4)
	require.True(t, m.controllerReadOnly())
	require.Equal(t, service.ControllerAccessReadOnly, m.client.Access())
}
