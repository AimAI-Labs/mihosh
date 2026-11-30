package tui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"
)

func TestProviderShortcutsOpenPanelsForTheirPage(t *testing.T) {
	i18n.Init()
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/providers/proxies":
			_, _ = io.WriteString(w, `{"providers":{"alpha-nodes":{"vehicleType":"HTTP","proxies":[{}]}}}`)
		case "/providers/rules":
			_, _ = io.WriteString(w, `{"providers":{"beta-rules":{"vehicleType":"File","ruleCount":10}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	for _, tc := range []struct {
		page layout.PageType
		name string
	}{
		{layout.PageNodes, "alpha-nodes"},
		{layout.PageRules, "beta-rules"},
	} {
		client := api.NewClient(config.MihomoEndpoint{ExternalController: server.URL}, 1000)
		m := newTestModel(client, "", 1000)
		t.Cleanup(m.Close)
		m.width, m.height, m.currentPage = 90, 25, tc.page
		next, cmd := m.handleGlobalKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'p'}})
		require.NotNil(t, cmd)
		m, _ = next.(Model).applyWSMessage(cmd())
		require.True(t, m.pageInputCapture().Modal)
		require.Contains(t, m.View(), tc.name)
		next, _ = m.handleGlobalKeys(tea.KeyMsg{Type: tea.KeyEsc})
		m = next.(Model)
		require.False(t, m.pageInputCapture().Modal)
	}
}
