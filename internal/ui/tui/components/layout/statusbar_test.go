package layout

import (
	"strings"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
	"github.com/stretchr/testify/require"
)

func TestStatusBarKeepsControlsAndWholeMetricsVisible(t *testing.T) {
	i18n.Init()
	chart := model.NewChartData(60)
	chart.AddSpeedData(1000, 5000)
	chart.AddMemoryData(4096)
	data := StatusBarData{
		Chart: chart, Connections: &model.ConnectionsResponse{UploadTotal: 100000, DownloadTotal: 200000},
		Mode: "rule", Group: "这是一个非常长的策略组", Node: "🇭🇰 一个位于香港的超长节点名称 123456789",
		Delay: 120, Metrics: StatusMetrics(nil),
	}
	for _, width := range []int{1, 2, 3, 4, 13, 20, 40, 60, 80, 120, 180} {
		bar := LayoutStatusBar(width, data)
		divider, line, ok := strings.Cut(ansi.Strip(bar.Text), "\n")
		require.True(t, ok)
		require.Equal(t, width, lipgloss.Width(divider))
		require.Equal(t, width, lipgloss.Width(line))
		require.Equal(t, "◷", ansi.Cut(line, bar.History.Start, bar.History.End))
		if width < 13 {
			continue
		}
		for _, span := range []StatusSpan{bar.Metrics, bar.History} {
			require.Positive(t, span.End-span.Start, "width %d: %q", width, line)
			require.LessOrEqual(t, span.End, width)
			require.NotEmpty(t, strings.TrimSpace(ansi.Cut(line, span.Start, span.End)))
		}
		if width >= 60 {
			require.Contains(t, line, "/s")
			require.Equal(t, "120ms", ansi.Cut(line, bar.Delay.Start, bar.Delay.End))
			require.NotEmpty(t, ansi.Cut(line, bar.Node.Start, bar.Node.End))
		}
		if width == 180 {
			require.Contains(t, line, "这是一个非常长")
			require.Contains(t, line, "MEM ")
			require.Contains(t, line, "Σ ")
		}
	}
}

func TestStatusBarUsesEnglishModesAndOnlyAnIconForHistory(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("zh-CN")
	t.Cleanup(func() { i18n.SetLanguageOverride("") })
	for mode, want := range map[string]string{"RULE": "Rule", "global": "Global", "direct": "Direct"} {
		bar := LayoutStatusBar(100, StatusBarData{Mode: mode})
		_, line, _ := strings.Cut(ansi.Strip(bar.Text), "\n")
		require.Equal(t, want, ansi.Cut(line, bar.Mode.Start, bar.Mode.End))
		require.Equal(t, "◷", ansi.Cut(line, bar.History.Start, bar.History.End))
		require.Equal(t, "—", ansi.Cut(line, bar.Metrics.Start, bar.Metrics.End))
		require.NotContains(t, line, i18n.T("statusbar.metrics"))
		require.NotContains(t, line, i18n.T("statusbar.history"))
	}
}

func TestStatusBarMetricsSelectionOrderAndOfflineState(t *testing.T) {
	i18n.Init()
	selection := StatusMetrics([]string{"invalid", "connections", "connections", "peak", "app_memory", "speed"})
	require.Equal(t, []string{"connections", "peak", "app_memory"}, selection)
	require.Empty(t, StatusMetrics([]string{}))
	chart := model.NewChartData(10)
	chart.AddSpeedData(100, 2048)
	chart.AddSpeedData(200, 1024)
	data := StatusBarData{
		Chart: chart, Connections: &model.ConnectionsResponse{Connections: make([]model.Connection, 2)},
		Mode: "direct", Metrics: selection, AppMemory: 4096,
	}
	line := ansi.Strip(LayoutStatusBar(120, data).Text)
	conns := i18n.Tf("statusbar.connections_count", "2")
	peak := i18n.T("statusbar.peak")
	require.Contains(t, line, conns)
	require.Contains(t, line, peak+" ↓2.0 KB/s")
	require.Greater(t, strings.Index(line, peak), strings.Index(line, conns))
	require.Greater(t, strings.Index(line, "Go MEM"), strings.Index(line, peak))
	data.LinkStatus = i18n.T("statusbar.disconnected")
	line = ansi.Strip(LayoutStatusBar(120, data).Text)
	require.Contains(t, line, data.LinkStatus)
	require.Contains(t, line, i18n.Tf("statusbar.connections_count", "--"))
	require.Contains(t, line, peak+" ↓--")
}

func TestStatusBarFiveTierDelayColors(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() {
		lipgloss.SetColorProfile(prev)
		theme.SetTheme("tokyo-night")
	})

	for _, themeName := range []string{"tokyo-night", "catppuccin"} {
		theme.SetTheme(themeName)
		th := theme.Current()
		for tier, sample := range []struct {
			delay int
			text  string
		}{{50, "50ms"}, {150, "150ms"}, {300, "300ms"}, {600, "600ms"}, {900, "900ms"}} {
			bar := LayoutStatusBar(120, StatusBarData{Mode: "rule", Node: "HK-01", Delay: sample.delay})
			want := lipgloss.NewStyle().Foreground(theme.Resolve(th.Latency[tier])).Render(sample.text)
			require.Contains(t, bar.Text, want, "%s: expected tier %d color", themeName, tier)
		}
	}
}

func TestStatusBarInstanceAndReadOnlySpans(t *testing.T) {
	i18n.Init()
	t.Cleanup(func() { i18n.SetLanguageOverride("") })

	for _, lang := range []string{"zh-CN", "en-US"} {
		i18n.SetLanguageOverride(lang)
		for _, readOnly := range []bool{false, true} {
			for _, width := range []int{1, 4, 13, 20, 40, 80, 120, 180} {
				bar := LayoutStatusBar(width, StatusBarData{
					Instance: "RemoteEdge",
					ReadOnly: readOnly,
					Mode:     "rule",
					Node:     "HK-01",
					Delay:    45,
					Metrics:  StatusMetrics(nil),
				})
				divider, line, ok := strings.Cut(ansi.Strip(bar.Text), "\n")
				require.True(t, ok)
				require.Equal(t, width, lipgloss.Width(divider))
				require.Equal(t, width, lipgloss.Width(line))
				if width >= 13 {
					inst := ansi.Cut(line, bar.Instance.Start, bar.Instance.End)
					require.NotEmpty(t, inst)
					if readOnly && width >= 40 {
						require.Contains(t, inst, i18n.T("controllers.readonly_badge"))
					}
				}
			}
		}
	}
}

func TestStatusBarMetricItemsAndHitTesting(t *testing.T) {
	i18n.Init()
	chart := model.NewChartData(10)
	chart.AddSpeedData(1024, 2048)
	chart.AddMemoryData(4096)
	conns := &model.ConnectionsResponse{
		UploadTotal:   10240,
		DownloadTotal: 20480,
		Connections:   make([]model.Connection, 3),
	}

	bar := LayoutStatusBar(140, StatusBarData{
		Chart:       chart,
		Connections: conns,
		Mode:        "rule",
		Metrics:     []string{"connections", "peak", "app_memory"},
		AppMemory:   8192,
	})
	_, line, _ := strings.Cut(ansi.Strip(bar.Text), "\n")
	require.Len(t, bar.MetricItems, 3)
	require.Equal(t, bar.MetricItems[0].Span.Start, bar.Metrics.Start)
	require.Equal(t, bar.MetricItems[2].Span.End, bar.Metrics.End)
	for i, wantKey := range []string{"connections", "peak", "app_memory"} {
		item := bar.MetricItems[i]
		require.Equal(t, wantKey, item.Key)
		text := ansi.Cut(line, item.Span.Start, item.Span.End)
		require.NotEmpty(t, text)
		hit, ok := bar.MetricAt(item.Span.Start)
		require.True(t, ok)
		require.Equal(t, wantKey, hit.Key)
		hitEnd, ok := bar.MetricAt(item.Span.End - 1)
		require.True(t, ok)
		require.Equal(t, wantKey, hitEnd.Key)
	}
	// Separators between items should not match any individual metric item.
	sepX := bar.MetricItems[0].Span.End + 1
	_, ok := bar.MetricAt(sepX)
	require.False(t, ok)
	require.True(t, bar.Metrics.Contains(sepX))

	// Narrow width drops whole trailing metrics without leaving stale spans.
	narrow := LayoutStatusBar(40, StatusBarData{
		Chart:       chart,
		Connections: conns,
		Mode:        "rule",
		Node:        "HK-01",
		Delay:       50,
		Metrics:     []string{"speed", "total", "core_memory"},
	})
	_, narrowLine, _ := strings.Cut(ansi.Strip(narrow.Text), "\n")
	require.LessOrEqual(t, len(narrow.MetricItems), 3)
	for _, item := range narrow.MetricItems {
		require.NotEmpty(t, strings.TrimSpace(ansi.Cut(narrowLine, item.Span.Start, item.Span.End)))
		hit, ok := narrow.MetricAt(item.Span.Start)
		require.True(t, ok)
		require.Equal(t, item.Key, hit.Key)
	}

	// Offline state keeps metric spans aligned to placeholder text.
	offline := LayoutStatusBar(120, StatusBarData{
		Mode:       "direct",
		LinkStatus: i18n.T("statusbar.disconnected"),
		Metrics:    []string{"speed", "core_memory"},
	})
	_, offlineLine, _ := strings.Cut(ansi.Strip(offline.Text), "\n")
	require.Len(t, offline.MetricItems, 2)
	require.Equal(t, "↑-- ↓--", ansi.Cut(offlineLine, offline.MetricItems[0].Span.Start, offline.MetricItems[0].Span.End))
	require.Equal(t, "MEM --", ansi.Cut(offlineLine, offline.MetricItems[1].Span.Start, offline.MetricItems[1].Span.End))

	// Empty metrics selection renders "—" in bar.Metrics with empty MetricItems.
	empty := LayoutStatusBar(100, StatusBarData{Mode: "rule", Metrics: []string{}})
	require.Empty(t, empty.MetricItems)
	require.Positive(t, empty.Metrics.End-empty.Metrics.Start)
	_, ok = empty.MetricAt(empty.Metrics.Start)
	require.False(t, ok)
}
