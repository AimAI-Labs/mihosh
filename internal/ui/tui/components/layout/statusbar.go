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
	case "rule":
		return "Rule"
	case "global":
		return "Global"
	case "direct":
		return "Direct"
	case "":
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
	LinkStatus        string
	Instance          string
	ReadOnly          bool
	Remote            bool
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

type StatusMetricSpan struct {
	Key  string
	Span StatusSpan
}

type StatusBarLayout struct {
	Text              string
	Mode, Node, Delay StatusSpan
	Metrics, History  StatusSpan
	Instance          StatusSpan
	MetricItems       []StatusMetricSpan
}

func (b StatusBarLayout) MetricAt(x int) (StatusMetricSpan, bool) {
	for _, item := range b.MetricItems {
		if item.Span.Contains(x) {
			return item, true
		}
	}
	return StatusMetricSpan{}, false
}

// LayoutStatusBar keeps controls visible and drops whole metric segments under width pressure.
func LayoutStatusBar(width int, data StatusBarData) StatusBarLayout {
	if width <= 0 {
		return StatusBarLayout{}
	}
	dim := lipgloss.NewStyle().Foreground(theme.Resolve(styles.Gray()))
	accent := lipgloss.NewStyle().Foreground(theme.Resolve(styles.Primary()))
	mode := StatusModeLabel(data.Mode)
	const history = "◷"
	controlsWidth := lipgloss.Width(history)
	// Leave room for a clickable placeholder when no metrics are visible.
	room := max(0, width-controlsWidth-2)

	bar := StatusBarLayout{}
	line := ""
	if data.Instance != "" && room >= 5 {
		name := ansi.Truncate(data.Instance, min(16, room-4), "…")
		style := accent
		if data.ReadOnly {
			badge := " [" + i18n.T("controllers.readonly_badge") + "]"
			candidate := name + badge
			if room-4-lipgloss.Width(candidate) >= 3 && lipgloss.Width(candidate) <= 24 {
				name = candidate
			}
			style = lipgloss.NewStyle().Foreground(theme.Resolve(styles.Warning()))
		} else if data.Remote {
			badge := " [" + i18n.T("controllers.rw_badge") + "]"
			candidate := name + badge
			if room-4-lipgloss.Width(candidate) >= 3 && lipgloss.Width(candidate) <= 24 {
				name = candidate
			}
			style = lipgloss.NewStyle().Foreground(theme.Resolve(styles.Success()))
		}
		bar.Instance.appendTo(&line, style.Render(name))
		line += dim.Render(" │ ")
		room -= lipgloss.Width(line)
	}
	modeLabel := accent.Render(ansi.Truncate(mode, room, "…"))
	bar.Mode.appendTo(&line, modeLabel)
	room -= lipgloss.Width(modeLabel)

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

	type metricItem struct {
		key, text string
	}
	separator := dim.Render(" │ ")
	sepWidth := lipgloss.Width(separator)
	lineWidth := lipgloss.Width(line)
	fitted := make([]metricItem, 0, len(values))
	fittedWidth := 0
	for i, value := range values {
		segWidth := sepWidth + lipgloss.Width(value)
		if lineWidth+fittedWidth+segWidth+controlsWidth+1 <= width {
			key := ""
			if i < len(data.Metrics) {
				key = data.Metrics[i]
			}
			fitted = append(fitted, metricItem{key: key, text: value})
			fittedWidth += segWidth
		}
	}
	if len(fitted) > 0 {
		gap := width - lineWidth - fittedWidth - controlsWidth
		line += strings.Repeat(" ", gap-1)
		bar.MetricItems = make([]StatusMetricSpan, 0, len(fitted))
		for _, item := range fitted {
			line += separator
			var span StatusSpan
			span.appendTo(&line, item.text)
			bar.MetricItems = append(bar.MetricItems, StatusMetricSpan{Key: item.key, Span: span})
		}
		bar.Metrics = StatusSpan{
			Start: bar.MetricItems[0].Span.Start,
			End:   bar.MetricItems[len(bar.MetricItems)-1].Span.End,
		}
		line += " "
	} else if lineWidth+controlsWidth+2 <= width {
		placeholder := dim.Render("—")
		gap := width - lipgloss.Width(line+placeholder) - controlsWidth
		line += strings.Repeat(" ", gap-1)
		bar.Metrics.appendTo(&line, placeholder)
		line += " "
	} else {
		gap := width - lineWidth - controlsWidth
		line += strings.Repeat(" ", gap)
	}
	bar.History.appendTo(&line, accent.Render(history))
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
