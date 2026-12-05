package tui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
)

func TestResolveMainPageMouseHitUsesTopNavOffset(t *testing.T) {
	m := Model{
		width:  100,
		height: 30,
	}

	// 移除外边框后，内容直接从顶部导航下方开始
	pageX, pageY, pageWidth, _, ok := m.resolveMainPageMouseHit(2, pageTop)
	if !ok {
		t.Fatal("expected point inside main page content to resolve")
	}
	if pageX != 2 {
		t.Fatalf("expected pageX 2, got %d", pageX)
	}
	if pageY != 0 {
		t.Fatalf("expected pageY 0 after top nav offset, got %d", pageY)
	}
	if pageWidth != 100 {
		t.Fatalf("expected page width 100, got %d", pageWidth)
	}
}

func TestResolveMainPageMouseHitIgnoresTopNavRows(t *testing.T) {
	m := Model{
		width:  100,
		height: 30,
	}

	if _, _, _, _, ok := m.resolveMainPageMouseHit(2, 1); ok {
		t.Fatal("expected top nav row to be outside main page content")
	}
}

func TestMouseClickTopNavChangesPage(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("en-US")

	m := Model{
		currentPage: layout.PageNodes,
		width:       100,
		height:      30,
	}
	nav := layout.RenderTopNav(layout.PageNodes, m.width)
	lines := strings.Split(stripANSITUI(nav), "\n")
	if len(lines) != layout.TopNavHeight {
		t.Fatalf("expected top nav height %d, got %d in %q", layout.TopNavHeight, len(lines), nav)
	}
	x := -1
	for candidate := 0; candidate < m.width; candidate++ {
		if layout.GetClickedTopNavPage(candidate, 1, m.width) == layout.PageLogs {
			x = candidate
			break
		}
	}
	if x < 0 || !strings.Contains(lines[1], i18n.T("menu.logs")) {
		t.Fatalf("expected logs label and clickable coordinate in top nav, got %q", nav)
	}

	next, _ := m.Update(tea.MouseMsg{
		X:      x,
		Y:      1,
		Button: tea.MouseButtonLeft,
		Action: tea.MouseActionPress,
	})
	got := next.(Model).currentPage
	if got != layout.PageLogs {
		t.Fatalf("expected click on top nav logs item to switch to PageLogs, got %v", got)
	}
}

func TestMouseClickTopNavDoesNotActivateTopNavBorder(t *testing.T) {
	m := Model{
		currentPage: layout.PageNodes,
		width:       100,
		height:      30,
	}

	next, _ := m.Update(tea.MouseMsg{
		X:      2,
		Y:      1,
		Button: tea.MouseButtonLeft,
		Action: tea.MouseActionPress,
	})

	if next.(Model).topNavActive() {
		t.Fatal("expected top nav mouse click not to activate top nav border")
	}
}

func TestClickingCurrentNodesMenuRefreshesNodes(t *testing.T) {
	var proxies, configs atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/proxies":
			proxies.Add(1)
			_, _ = w.Write([]byte(`{"proxies":{}}`))
		case "/configs":
			configs.Add(1)
			_, _ = w.Write([]byte(`{"mode":"rule"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	m := Model{
		currentPage:       layout.PageNodes,
		width:             100,
		height:            30,
		client:            api.NewClient(config.MihomoEndpoint{ExternalController: server.URL}, 1000),
		connectionChecked: true,
		connectionReady:   true,
	}
	_, cmd := m.Update(tea.MouseMsg{X: 2, Y: 1, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if cmd == nil {
		t.Fatal("clicking the current Nodes menu should request updated data")
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Fatal("expected two independent refresh commands")
	}
	for _, command := range batch {
		completion := command().(messages.CoreHTTPMsg)
		snapshot := completion.Payload.(messages.NodeSnapshotMsg)
		if snapshot.Err != nil || snapshot.HasProxies == snapshot.HasMode {
			t.Fatalf("expected an independent proxy or mode result, got %+v", snapshot)
		}
	}
	if proxies.Load() != 1 || configs.Load() != 1 {
		t.Fatalf("expected one proxy snapshot and one mode read, got counts %d/%d", proxies.Load(), configs.Load())
	}
}

func TestNodeMenuRetriesControllerAfterFailedStartup(t *testing.T) {
	i18n.Init()
	available := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/version" {
			http.NotFound(w, r)
			return
		}
		select {
		case <-available:
			_, _ = w.Write([]byte(`{"version":"v1.20.0"}`))
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer server.Close()

	m := Model{
		currentPage:       layout.PageNodes,
		width:             100,
		height:            30,
		client:            api.NewClient(config.MihomoEndpoint{ExternalController: server.URL}, 1000),
		connectionChecked: true,
		wsStarted:         true,
	}
	click := tea.MouseMsg{X: 2, Y: 1, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress}
	next, cmd := m.Update(click)
	if cmd == nil {
		t.Fatal("opening the node menu must recheck an unavailable controller")
	}
	m = next.(Model)
	if _, duplicate := m.Update(click); duplicate != nil {
		t.Fatal("the version check is already in flight")
	}
	result := cmd().(messages.CoreConnectionMsg)
	if result.Err == nil {
		t.Fatal("expected the unavailable controller to fail the first menu check")
	}
	next, _ = m.Update(result)
	m = next.(Model)
	if m.currentPage != layout.PageNodes || m.connectionReady {
		t.Fatal("an unsuccessful menu check must keep the current page")
	}

	close(available)
	next, cmd = m.Update(click)
	if cmd == nil {
		t.Fatal("menu refresh must retry after an unsuccessful check")
	}
	next, refresh := next.Update(cmd())
	if !next.(Model).connectionReady || refresh == nil {
		t.Fatal("recovered controller must refresh page data")
	}
}

func TestMouseClickOutsideTopNavDoesNotActivateTopNavBorder(t *testing.T) {
	m := Model{
		currentPage: layout.PageNodes,
		width:       100,
		height:      30,
	}

	next, _ := m.Update(tea.MouseMsg{
		X:      50,
		Y:      10,
		Button: tea.MouseButtonLeft,
		Action: tea.MouseActionPress,
	})

	if next.(Model).topNavActive() {
		t.Fatal("expected non-top-nav mouse click not to activate top nav border")
	}
}

func TestMouseWheelOnTopNavDoesNotActivateTopNavBorder(t *testing.T) {
	m := Model{
		currentPage: layout.PageNodes,
		width:       100,
		height:      30,
	}

	next, _ := m.Update(tea.MouseMsg{
		X:      50,
		Y:      1,
		Button: tea.MouseButtonWheelDown,
		Action: tea.MouseActionPress,
	})

	if next.(Model).topNavActive() {
		t.Fatal("expected top nav mouse wheel scroll not to activate top nav border")
	}
}

func TestMouseWheelOutsideTopNavDoesNotActivateTopNavBorder(t *testing.T) {
	m := Model{
		currentPage: layout.PageNodes,
		width:       100,
		height:      30,
	}

	next, _ := m.Update(tea.MouseMsg{
		X:      50,
		Y:      10,
		Button: tea.MouseButtonWheelDown,
		Action: tea.MouseActionPress,
	})

	if next.(Model).topNavActive() {
		t.Fatal("expected non-top-nav mouse wheel scroll not to activate top nav border")
	}
}

func TestAutoRefreshSyncDoesNotActivateTopNavBorder(t *testing.T) {
	model := Model{
		autoRefreshSynced: true,
	}

	if model.topNavActive() {
		t.Fatal("expected auto refresh sync not to activate top nav border")
	}
}

func TestViewShowsAutoRefreshHintInTopNav(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("zh-CN")

	m := Model{
		currentPage:          layout.PageNodes,
		width:                104,
		height:               30,
		config:               &config.Config{AutoRefreshInterval: 5},
		autoRefreshRemaining: 5,
	}

	view := stripANSITUI(m.View())

	if !strings.Contains(view, "自动刷新") || !strings.Contains(view, "5s") {
		t.Fatalf("expected top nav to show auto refresh hint and countdown, got %q", view)
	}
}

func stripANSITUI(s string) string {
	var out strings.Builder
	inEscape := false
	for _, r := range s {
		if inEscape {
			if r == 'm' {
				inEscape = false
			}
			continue
		}
		if r == '\x1b' {
			inEscape = true
			continue
		}
		out.WriteRune(r)
	}
	return out.String()
}
