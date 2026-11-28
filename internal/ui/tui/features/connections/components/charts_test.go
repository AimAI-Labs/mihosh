package components

import (
	"strings"
	"testing"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func TestRenderSpeedChartOnlyShowsMaxYAxisLabel(t *testing.T) {
	result := RenderSpeedChart(
		[]int64{1024, 2048, 4096},
		[]int64{4096, 2048, 1024},
		FormatSpeed,
		80,
		4,
	)

	// Since there are two charts (upload and download), the max label should appear twice.
	if got := strings.Count(result, "4.0 KB/s"); got != 2 {
		t.Fatalf("expected max Y-axis label twice (once per chart), got %d in \n%s", got, result)
	}
	if strings.Contains(result, "2.0 KB/s") {
		t.Fatalf("expected half Y-axis label to be hidden, got \n%s", result)
	}
}

func TestRenderSpeedChartUsesNeutralCenterAxis(t *testing.T) {
	result := RenderSpeedChart(
		[]int64{1024, 2048, 4096},
		[]int64{4096, 2048, 1024},
		FormatSpeed,
		80,
		4,
	)

	centerLine := findChartCenterLine(t, result)
	if strings.Contains(centerLine, "█") || strings.Contains(centerLine, "▄") || strings.Contains(centerLine, "▆") {
		t.Fatalf("expected center axis to stay neutral without data bars, got %q", centerLine)
	}
}

func findChartCenterLine(t *testing.T, chart string) string {
	t.Helper()

	for _, line := range strings.Split(chart, "\n") {
		if strings.Contains(line, "┼") {
			return line
		}
	}
	t.Fatalf("expected chart to contain a center axis, got \n%s", chart)
	return ""
}

func containsBrailleRune(s string) bool {
	for _, r := range s {
		if r >= 0x2800 && r <= 0x28FF {
			return true
		}
	}
	return false
}

func TestRenderTrafficLineChartSmoothAndLinear(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("zh-CN")
	t.Cleanup(func() { i18n.SetLanguageOverride("") })

	base := time.Date(2026, 11, 28, 14, 30, 0, 0, time.UTC)
	up := make([]int64, 30)
	down := make([]int64, 30)
	ts := make([]time.Time, 30)
	for i := 0; i < 30; i++ {
		up[i] = int64((i%10 + 1) * 100 * 1024)
		down[i] = int64((i%15 + 2) * 200 * 1024)
		ts[i] = base.Add(time.Duration(i*2) * time.Second)
	}

	smooth := ansi.Strip(RenderTrafficLineChart(up, down, ts, FormatSpeed, 80, 9, ChartRenderOptions{
		Style:     ChartStyleSmooth,
		TimeRange: ChartRange1m,
	}))
	linear := ansi.Strip(RenderTrafficLineChart(up, down, ts, FormatSpeed, 80, 9, ChartRenderOptions{
		Style:     ChartStyleLinear,
		TimeRange: ChartRange1m,
	}))

	require.True(t, containsBrailleRune(smooth), "expected Braille runes in smooth chart")
	require.True(t, containsBrailleRune(linear), "expected Braille runes in linear chart")
	require.NotEqual(t, smooth, linear, "smooth and linear charts should render differently")

	// 3 Y-axis ticks (top, mid, 0 B/s), MM:SS time axis, and no redundant speed/legend header
	for _, view := range []string{smooth, linear} {
		require.Equal(t, 9, lipgloss.Height(view))
		firstLine := strings.Split(view, "\n")[0]
		require.Contains(t, firstLine, "┤", "expected first row to be top Y-axis tick")
		for _, unwanted := range []string{"↑", "↓", "上传", "下载", "Upload", "Download"} {
			require.NotContains(t, view, unwanted)
		}
		require.Contains(t, view, "0 B/s")
		require.Contains(t, view, "30:00")
		require.Contains(t, view, "30:58")
		require.GreaterOrEqual(t, strings.Count(view, "┤"), 2, "expected top and mid Y-axis ticks")
	}

	// 5m / 10m range with >2m span uses HH:MM labels
	tsLong := []time.Time{base, base.Add(5 * time.Minute)}
	longView := ansi.Strip(RenderTrafficLineChart([]int64{1024, 2048}, []int64{4096, 8192}, tsLong, FormatSpeed, 80, 9, ChartRenderOptions{
		Style:     ChartStyleSmooth,
		TimeRange: ChartRange5m,
	}))
	require.Contains(t, longView, "14:30")
	require.Contains(t, longView, "14:35")
}

func TestRenderChartsSectionStylesShareIdenticalHeight(t *testing.T) {
	i18n.Init()
	chart := model.NewChartData(60)
	base := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 20; i++ {
		chart.AddSpeedDataAt(int64((i+1)*1024), int64((i+1)*4096), base.Add(time.Duration(i)*time.Second))
	}

	for _, maxH := range []int{0, 6} {
		for _, style := range []TrafficChartStyle{ChartStyleSmooth, ChartStyleLinear, ChartStyleBar} {
			got := RenderChartsSectionWithOptions(chart, 100, maxH, ChartRenderOptions{Style: style, TimeRange: ChartRange1m})
			require.Empty(t, got, "expected empty chart when maxHeight=%d", maxH)
		}
	}

	for _, tc := range []struct {
		maxH   int
		expect int
	}{
		{7, 7},
		{9, 9},
		{11, 11},
		{20, 11},
	} {
		for _, style := range []TrafficChartStyle{ChartStyleSmooth, ChartStyleLinear, ChartStyleBar} {
			out := RenderChartsSectionWithOptions(chart, 100, tc.maxH, ChartRenderOptions{Style: style, TimeRange: ChartRange1m})
			require.Equal(t, tc.expect, lipgloss.Height(out), "height mismatch for style=%d maxH=%d", style, tc.maxH)
		}
	}
}

func TestRenderTrafficLineChartWindowSlicingAndEdgeCases(t *testing.T) {
	i18n.Init()

	// Empty data & zero data render cleanly without panic
	emptyChart := model.NewChartData(60)
	for _, style := range []TrafficChartStyle{ChartStyleSmooth, ChartStyleLinear} {
		out := RenderChartsSectionWithOptions(emptyChart, 80, 11, ChartRenderOptions{Style: style, TimeRange: ChartRange1m})
		require.Equal(t, 11, lipgloss.Height(out))
		require.Contains(t, ansi.Strip(out), "1.0 KB/s")
	}

	// Single sample
	singleChart := model.NewChartData(60)
	singleChart.AddSpeedData(512, 1024)
	singleOut := RenderChartsSectionWithOptions(singleChart, 80, 11, ChartRenderOptions{Style: ChartStyleSmooth, TimeRange: ChartRange1m})
	require.Equal(t, 11, lipgloss.Height(singleOut))

	// >600 samples across 1m / 5m / 10m
	bigChart := model.NewChartData(1000)
	base := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	for i := 0; i < 700; i++ {
		bigChart.AddSpeedDataAt(int64(i*100), int64(i*200), base.Add(time.Duration(i)*time.Second))
	}
	up1, _, _ := sliceTrafficWindow(bigChart, ChartRange1m)
	up5, _, _ := sliceTrafficWindow(bigChart, ChartRange5m)
	up10, _, _ := sliceTrafficWindow(bigChart, ChartRange10m)
	require.Equal(t, 61, len(up1))
	require.Equal(t, 301, len(up5))
	require.Equal(t, 601, len(up10))

	// Narrow widths (28 and 40) never wrap or exceed panelWidth
	for _, w := range []int{28, 40} {
		out := RenderChartsSectionWithOptions(bigChart, w, 11, ChartRenderOptions{Style: ChartStyleSmooth, TimeRange: ChartRange10m})
		for _, line := range strings.Split(out, "\n") {
			require.LessOrEqual(t, lipgloss.Width(line), w, "line exceeded width=%d: %q", w, ansi.Strip(line))
		}
	}
}

func TestRenderTrafficChartToggleUploadDownloadVisibility(t *testing.T) {
	i18n.Init()
	chart := model.NewChartData(60)
	base := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 20; i++ {
		chart.AddSpeedDataAt(2*1024, 10*1024*1024, base.Add(time.Duration(i)*time.Second))
	}

	both := ansi.Strip(RenderChartsSectionWithOptions(chart, 100, 11, ChartRenderOptions{
		Style:     ChartStyleSmooth,
		TimeRange: ChartRange1m,
	}))
	require.Contains(t, both, "11.0 MB/s")
	require.True(t, containsBrailleRune(both))

	// Hide download -> Y-axis rescales down to upload (~2.2 KB/s) and still renders Braille curve
	upOnly := ansi.Strip(RenderChartsSectionWithOptions(chart, 100, 11, ChartRenderOptions{
		Style:        ChartStyleSmooth,
		TimeRange:    ChartRange1m,
		HideDownload: true,
	}))
	require.NotContains(t, upOnly, "11.0 MB/s")
	require.Contains(t, upOnly, "2.2 KB/s")
	require.True(t, containsBrailleRune(upOnly))

	// Hide upload -> download curve only, differs from both-visible when upload is comparable
	symChart := model.NewChartData(60)
	for i := 0; i < 20; i++ {
		symChart.AddSpeedDataAt(8*1024, 4*1024, base.Add(time.Duration(i)*time.Second))
	}
	symBoth := ansi.Strip(RenderChartsSectionWithOptions(symChart, 100, 11, ChartRenderOptions{
		Style:     ChartStyleLinear,
		TimeRange: ChartRange1m,
	}))
	symDownOnly := ansi.Strip(RenderChartsSectionWithOptions(symChart, 100, 11, ChartRenderOptions{
		Style:      ChartStyleLinear,
		TimeRange:  ChartRange1m,
		HideUpload: true,
	}))
	require.NotEqual(t, symBoth, symDownOnly)
	require.Contains(t, symDownOnly, "4.4 KB/s")
	require.True(t, containsBrailleRune(symDownOnly))

	// Hide both -> clean empty plot with fallback 1.0 KB/s scale and no Braille runes
	noneVisible := ansi.Strip(RenderChartsSectionWithOptions(chart, 100, 11, ChartRenderOptions{
		Style:        ChartStyleSmooth,
		TimeRange:    ChartRange1m,
		HideUpload:   true,
		HideDownload: true,
	}))
	require.Contains(t, noneVisible, "1.0 KB/s")
	require.False(t, containsBrailleRune(noneVisible))

	// Bar style also rescales and preserves exact height when hiding series
	barUpOnly := ansi.Strip(RenderChartsSectionWithOptions(chart, 100, 11, ChartRenderOptions{
		Style:        ChartStyleBar,
		TimeRange:    ChartRange1m,
		HideDownload: true,
	}))
	require.Equal(t, 11, lipgloss.Height(barUpOnly))
	require.Contains(t, barUpOnly, "2.0 KB/s")
	require.NotContains(t, barUpOnly, "10.0 MB/s")
}
