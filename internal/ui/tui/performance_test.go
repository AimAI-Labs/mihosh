package tui

import (
	"fmt"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
)

func BenchmarkLiveView(b *testing.B) {
	i18n.Init()
	b.Setenv("MIHOSH_CONFIG_DIR", b.TempDir())
	m := newTestModel(nil, "http://127.0.0.1:1", 100)
	b.Cleanup(m.Close)
	m.width, m.height = 120, 36
	m.connectionChecked, m.connectionReady = true, true
	names := make([]string, 1000)
	proxies := make(map[string]model.Proxy, len(names))
	for i := range names {
		name := fmt.Sprintf("节点-%d", i)
		names[i] = name
		proxies[name] = model.Proxy{Name: name, Type: "SS", History: []model.Delay{{Delay: i + 1}}}
	}
	group := model.Group{Name: "test", Type: "Selector", Now: names[0], All: names}
	m.nodesState = m.nodesState.ApplySnapshot(messages.AutoRefreshResult{Groups: map[string]model.Group{"test": group}, OrderedNames: []string{"test"}, Proxies: proxies})
	logs := make([]model.LogEntry, 1000)
	for i := range logs {
		logs[i] = model.LogEntry{Type: "info", Payload: fmt.Sprintf("proxy update %d", i)}
	}
	m.logsState = m.logsState.AppendLogs(logs, 0)
	logBatch := messages.CoreWSBatchMsg{Generation: m.wsClient.Generation(), Logs: logs[:10]}
	traffic := messages.CoreWSBatchMsg{Generation: m.wsClient.Generation(), Traffic: &messages.TrafficWSMsg{Up: 1024, Down: 8192}}
	for _, tc := range []struct {
		name string
		page layout.PageType
		msg  messages.CoreWSBatchMsg
	}{
		{"nodes/logs", layout.PageNodes, logBatch},
		{"logs/logs", layout.PageLogs, logBatch},
		{"traffic/logs", layout.PageConnections, logBatch},
		{"rules/logs", layout.PageRules, logBatch},
		{"settings/logs", layout.PageSettings, logBatch},
		{"nodes/traffic", layout.PageNodes, traffic},
		{"traffic/traffic", layout.PageConnections, traffic},
	} {
		b.Run(tc.name, func(b *testing.B) {
			m.currentPage = tc.page
			b.ReportAllocs()
			for b.Loop() {
				updated, _ := m.Update(tc.msg)
				m = updated.(Model)
				_ = m.View()
			}
		})
	}
}
