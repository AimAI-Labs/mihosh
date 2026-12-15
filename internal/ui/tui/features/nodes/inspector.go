package nodes

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
)

var sparkBlocks = []rune{'▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

// NodeInspectorStats summarizes a proxy node's recorded latency samples and sparkline trend.
type NodeInspectorStats struct {
	Min       int
	Max       int
	Avg       int
	Samples   int
	Timeouts  int
	Sparkline string
}

// ComputeLatencyStats computes min/avg/max/timeouts and an 8-level Unicode sparkline
// from a proxy's delay history (using "!" for timeouts or errored samples).
func ComputeLatencyStats(history []model.Delay) NodeInspectorStats {
	if len(history) == 0 {
		return NodeInspectorStats{}
	}
	var sum int
	stats := NodeInspectorStats{}
	for _, entry := range history {
		if entry.Error != "" || entry.Delay <= 0 {
			stats.Timeouts++
			continue
		}
		if stats.Samples == 0 || entry.Delay < stats.Min {
			stats.Min = entry.Delay
		}
		if entry.Delay > stats.Max {
			stats.Max = entry.Delay
		}
		sum += entry.Delay
		stats.Samples++
	}
	if stats.Samples > 0 {
		stats.Avg = sum / stats.Samples
	}

	var b strings.Builder
	span := stats.Max - stats.Min
	for _, entry := range history {
		if entry.Error != "" || entry.Delay <= 0 {
			b.WriteByte('!')
			continue
		}
		if span <= 0 {
			b.WriteRune(sparkBlocks[3])
			continue
		}
		idx := (entry.Delay - stats.Min) * (len(sparkBlocks) - 1) / span
		idx = max(0, min(idx, len(sparkBlocks)-1))
		b.WriteRune(sparkBlocks[idx])
	}
	stats.Sparkline = b.String()
	return stats
}

func renderNodeInspectorDialog(state PageState) dialog.Dialog {
	panelW := dialog.PanelWidth(state.Width, 68)
	innerW := max(20, panelW-4)

	name := state.InspectorProxy
	proxy, ok := state.Proxies[name]
	if ok && proxy.Name != "" {
		name = proxy.Name
	}

	labelStyle := lipgloss.NewStyle().Foreground(common.TokyoCyan()).Bold(true)
	valueStyle := lipgloss.NewStyle().Foreground(common.TokyoForeground())
	mutedStyle := lipgloss.NewStyle().Foreground(common.TokyoMuted())
	warnStyle := lipgloss.NewStyle().Foreground(common.TokyoRed())

	row := func(label, val string) string {
		return common.TruncateDisplay(labelStyle.Render(label+": ")+val, innerW)
	}

	var lines []string
	lines = append(lines, row(i18n.T("nodes.inspector.name"), valueStyle.Bold(true).Render(name)))

	proto := "--"
	if ok && proxy.Type != "" {
		proto = proxy.Type
	}
	lines = append(lines, row(i18n.T("nodes.inspector.type"), valueStyle.Render(proto)))

	udpText := i18n.T("nodes.inspector.udp_no")
	if ok && proxy.UDP {
		udpText = lipgloss.NewStyle().Foreground(theme.Resolve(common.TokyoGreen())).Render(i18n.T("nodes.inspector.udp_yes"))
	} else {
		udpText = mutedStyle.Render(udpText)
	}
	lines = append(lines, row(i18n.T("nodes.inspector.udp"), udpText))

	if ok && proxy.Provider != "" {
		lines = append(lines, row(i18n.T("nodes.inspector.provider"), valueStyle.Render(proxy.Provider)))
	}
	if ok && proxy.Now != "" {
		lines = append(lines, row(i18n.T("nodes.inspector.outbound"), valueStyle.Render(proxy.Now)))
	}
	if ok && len(proxy.All) > 0 {
		lines = append(lines, row(i18n.T("nodes.inspector.members"), valueStyle.Render(fmt.Sprintf("%d", len(proxy.All)))))
	}
	if state.ActiveChain.Enabled && slices.Contains(state.ActiveChain.Nodes, name) {
		lines = append(lines, row(i18n.T("nodes.inspector.chain"), valueStyle.Render(strings.Join(state.ActiveChain.Nodes, " -> "))))
	}

	lines = append(lines, "")
	lines = append(lines, labelStyle.Render(i18n.T("nodes.inspector.history")))
	stats := ComputeLatencyStats(proxy.History)
	if len(proxy.History) == 0 {
		lines = append(lines, mutedStyle.Render(i18n.T("nodes.inspector.no_history")))
	} else {
		lines = append(lines, common.TruncateDisplay(valueStyle.Render(stats.Sparkline), innerW))
		summary := i18n.Tf("nodes.inspector.stats", stats.Min, stats.Avg, stats.Max, stats.Samples, stats.Timeouts)
		lines = append(lines, common.TruncateDisplay(mutedStyle.Render(summary), innerW))

		start := max(0, len(proxy.History)-6)
		for i := len(proxy.History) - 1; i >= start; i-- {
			sample := proxy.History[i]
			ts := formatInspectorTimestamp(sample.Time)
			var val string
			if sample.Error != "" || sample.Delay <= 0 {
				val = warnStyle.Render(i18n.T("nodes.inspector.timeout"))
			} else {
				delayStyle := lipgloss.NewStyle().Foreground(theme.Resolve(theme.DelayColor(sample.Delay)))
				val = delayStyle.Render(fmt.Sprintf("%dms", sample.Delay))
			}
			entry := fmt.Sprintf("  %s  %s", mutedStyle.Render(ts), val)
			lines = append(lines, common.TruncateDisplay(entry, innerW))
		}
	}

	lines = append(lines, "")
	footerKey := "nodes.inspector.footer"
	if state.ReadOnly {
		footerKey = "nodes.inspector.footer_readonly"
	}
	lines = append(lines, mutedStyle.Render(common.TruncateDisplay(i18n.T(footerKey), innerW)))

	return dialog.Panel(i18n.T("nodes.inspector.title"), strings.Join(lines, "\n"), panelW, state.Width, state.Height)
}

func formatInspectorTimestamp(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "--:--:--"
	}
	if parsed, err := time.Parse(time.RFC3339Nano, trimmed); err == nil {
		return parsed.Local().Format("15:04:05")
	}
	if parsed, err := time.Parse(time.RFC3339, trimmed); err == nil {
		return parsed.Local().Format("15:04:05")
	}
	return trimmed
}
