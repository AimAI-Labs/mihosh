package tui

import (
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
)

func TestBackgroundLogFrameInvalidation(t *testing.T) {
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	i18n.Init()
	if i18n.IsChinese() {
		defer i18n.SetLanguageOverride("zh-CN")
	} else {
		defer i18n.SetLanguageOverride("en-US")
	}
	defer theme.SetTheme(theme.CurrentName())
	m := newTestModel(nil, "http://127.0.0.1:1", 100)
	defer m.Close()
	m.width, m.height = 120, 32
	m.currentPage = layout.PageNodes
	m.connectionChecked, m.connectionReady = true, true
	m.config.StatusBarMetrics = nil
	batch := messages.CoreWSBatchMsg{
		Generation: m.wsClient.Generation(),
		Logs:       []model.LogEntry{{Type: "info", Payload: "test log"}},
	}
	send := func(msg tea.Msg) {
		t.Helper()
		next, _ := m.Update(msg)
		m = next.(Model)
		if m.logFrame != nil && m.View() != m.renderFrame() {
			t.Fatal("cached output differs from a full render")
		}
	}
	send(batch)
	frame := m.logFrame
	send(batch)
	if frame == nil || frame != m.logFrame || frame.text == "" || len(m.logsState.Logs()) != 2 {
		t.Fatal("background frame was not reused or logs were not delivered")
	}
	for _, lang := range []string{"en-US", "zh-CN"} {
		i18n.SetLanguageOverride(lang)
		send(batch)
	}
	for _, name := range theme.Names() {
		if name != theme.CurrentName() {
			theme.SetTheme(name)
			send(batch)
			break
		}
	}
	send(tea.WindowSizeMsg{Width: 72, Height: 20})
	if m.logFrame != nil {
		t.Fatal("resize retained the frame")
	}
	send(batch)
	traffic := batch
	traffic.Traffic = &messages.TrafficWSMsg{Up: 20, Down: 30}
	send(traffic)
	if m.logFrame != nil || len(m.chartData.SpeedUpHistory) != 1 {
		t.Fatal("mixed batch must update the live frame")
	}
	m.config.StatusBarMetrics = []string{"app_memory"}
	send(batch)
	if m.logFrame != nil {
		t.Fatal("live memory metric was cached")
	}
	m.config.StatusBarMetrics = nil
	m.showHelp = true
	send(batch)
	if m.logFrame != nil {
		t.Fatal("modal was cached")
	}
	m.showHelp = false
	m.currentPage = layout.PageLogs
	send(batch)
	if m.logFrame != nil {
		t.Fatal("visible logs were cached")
	}
}
