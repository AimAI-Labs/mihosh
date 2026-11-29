package layout

import (
	"fmt"
	"slices"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/styles"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/AimAI-Labs/mihosh/pkg/utils"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const MaxStatusMetrics = 3

func StatusMetricKeys() []string {
	return []string{"speed", "total", "core_memory", "connections", "app_memory", "peak"}
}

func StatusMetrics(configured []string) []string {
	keys := StatusMetricKeys()
	if configured == nil {
		return keys[:MaxStatusMetrics]
	}
	selected := make([]string, 0, MaxStatusMetrics)
	for _, metric := range configured {
		if slices.Contains(keys, metric) && !slices.Contains(selected, metric) {
			selected = append(selected, metric)
			if len(selected) == MaxStatusMetrics {
				break
			}
		}
	}
	return selected
}

func StatusModeLabel(mode string) string {
	switch strings.ToLower(mode) {
	case "rule", "global", "direct":
		return i18n.T("nodes.mode_" + strings.ToLower(mode))
	}
	if mode == "" {
		return "--"
	}
	return mode
}

type StatusBarData struct {
	Chart             *model.ChartData
	Connections       *model.ConnectionsResponse
	Mode, Group, Node string
	Delay             int
	Metrics           []string
	AppMemory         int64
	HasUpdate         bool
	LinkStatus        string
}

type StatusSpan struct{ Start, End int }

func (s StatusSpan) Contains(x int) bool { return x >= s.Start && x < s.End }

func (s *StatusSpan) appendTo(line *string, label string) {
	if label == "" {
		return
	}
	s.Start = lipgloss.Width(*line)
	*line += label
	s.End = s.Start + lipgloss.Width(label)
}

type StatusBarLayout struct {
	Text                     string
	Mode, Node, Delay        StatusSpan
	Metrics, History, Update StatusSpan
}

// LayoutStatusBar keeps controls visible and drops whole metric segments under width pressure.
func LayoutStatusBar(width int, data StatusBarData) StatusBarLayout {
	if width <= 0 {
		return StatusBarLayout{}
	}
	dim := lipgloss.NewStyle().Foreground(theme.Resolve(styles.Gray()))
	accent := lipgloss.NewStyle().Foreground(theme.Resolve(styles.Primary()))
	mode := StatusModeLabel(data.Mode)
	metrics, history := i18n.T("statusbar.metrics"), i18n.T("statusbar.history")
	update := ""
	if data.HasUpdate {
		update = " ↑"
	}
	if width < lipgloss.Width(metrics+" "+history+update)+45 {
		metrics, history = "≡", "◷"
	}
	controlsWidth := lipgloss.Width(metrics + " " + history + update)
	if controlsWidth >= width {
		metrics = ansi.Truncate(metrics, width, "")
		history, update = "", ""
		controlsWidth = lipgloss.Width(metrics)
	}
	room := max(0, width-controlsWidth-1)

	bar := StatusBarLayout{}
	line := ""
	bar.Mode.appendTo(&line, accent.Render(ansi.Truncate(mode, room, "…")))
	room -= lipgloss.Width(line)

	delay := "--"
	if data.Delay > 0 {
		delay = lipgloss.NewStyle().Foreground(theme.Resolve(theme.DelayColor(data.Delay))).Render(fmt.Sprintf("%dms", data.Delay))
	}
	values := renderStatusMetrics(data)
	var valueWidth int
	for _, value := range values {
		valueWidth += lipgloss.Width(value) + 3
	}
	if data.Node != "" && room >= 4 && data.LinkStatus == "" {
		const separator = " · "
		delayWidth := lipgloss.Width(separator + delay)
		nodeRoom := room - lipgloss.Width(separator)
		if nodeRoom > delayWidth+2 {
			nodeRoom -= delayWidth
		} else {
			delay = ""
		}
		if valueWidth > 0 {
			nodeRoom = max(min(10, nodeRoom), nodeRoom-valueWidth)
		}
		if groupRoom := nodeRoom - min(20, lipgloss.Width(data.Node)); data.Group != "" && groupRoom >= 10 {
			group := ansi.Truncate(data.Group, min(20, groupRoom-3), "…")
			line += dim.Render(separator + group)
			nodeRoom -= lipgloss.Width(separator + group)
		}
		line += dim.Render(separator)
		bar.Node.appendTo(&line, ansi.Truncate(data.Node, min(28, nodeRoom), "…"))
		if delay != "" {
			line += dim.Render(separator)
			bar.Delay.appendTo(&line, delay)
		}
	}
	if data.LinkStatus != "" && room > 3 {
		line += dim.Render(" · " + ansi.Truncate(data.LinkStatus, room-3, "…"))
	}

	right := ""
	for _, value := range values {
		segment := dim.Render(" │ ") + value
		if lipgloss.Width(line+right+segment)+controlsWidth+1 <= width {
			right += segment
		}
	}
	if right != "" {
		right += " "
	}
	line += strings.Repeat(" ", width-lipgloss.Width(line+right)-controlsWidth) + right
	bar.Metrics.appendTo(&line, accent.Render(metrics))
	if history != "" {
		line += " "
		bar.History.appendTo(&line, accent.Render(history))
	}
	if update != "" {
		line += " "
		bar.Update.appendTo(&line, accent.Render("↑"))
	}
	divider := styles.DividerStyle().Render(strings.Repeat("─", width))
	bar.Text = lipgloss.JoinVertical(lipgloss.Left, divider, line)
	return bar
}

func renderStatusMetrics(data StatusBarData) []string {
	up := lipgloss.NewStyle().Foreground(theme.Resolve(styles.Success()))
	down := lipgloss.NewStyle().Foreground(theme.Resolve(styles.Primary()))
	pair := func(upload, download int64, suffix string) string {
		return up.Render("↑"+utils.FormatBytes(upload)+suffix) + " " + down.Render("↓"+utils.FormatBytes(download)+suffix)
	}
	chart := data.Chart
	values := make([]string, 0, len(data.Metrics))
	for _, metric := range data.Metrics {
		value := "--"
		switch metric {
		case "speed":
			value = "↑-- ↓--"
			if data.LinkStatus == "" && chart != nil && len(chart.SpeedUpHistory) > 0 {
				value = pair(chart.SpeedUpHistory[len(chart.SpeedUpHistory)-1], chart.SpeedDownHistory[len(chart.SpeedDownHistory)-1], "/s")
			}
		case "total":
			value = "Σ ↑-- ↓--"
			if data.LinkStatus == "" && data.Connections != nil {
				value = "Σ " + pair(data.Connections.UploadTotal, data.Connections.DownloadTotal, "")
			}
		case "core_memory":
			if data.LinkStatus == "" && chart != nil && len(chart.MemoryHistory) > 0 {
				value = utils.FormatBytes(chart.MemoryHistory[len(chart.MemoryHistory)-1])
			}
			value = "MEM " + value
		case "connections":
			if data.LinkStatus == "" && data.Connections != nil {
				value = fmt.Sprint(len(data.Connections.Connections))
			}
			value = i18n.Tf("statusbar.connections_count", value)
		case "app_memory":
			value = "Go MEM " + utils.FormatBytes(data.AppMemory)
		case "peak":
			value = "↓--"
			if data.LinkStatus == "" && chart != nil && len(chart.SpeedDownHistory) > 0 {
				value = down.Render("↓" + utils.FormatBytes(slices.Max(chart.SpeedDownHistory)) + "/s")
			}
			value = i18n.T("statusbar.peak") + " " + value
		}
		values = append(values, value)
	}
	return values
}
