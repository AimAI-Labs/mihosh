package connections

import (
	"strings"
	"testing"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/connections/components"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func TestTrafficChartKeyboardCyclesStyleAndTimeRange(t *testing.T) {
	i18n.Init()
	s := NewState("", nil, nil, 1000, model.NewChartData(60))
	require.Equal(t, components.ChartStyleSmooth, s.ChartStyle())
	require.Equal(t, components.ChartRange1m, s.ChartTimeRange())

	// 'v' cycles Smooth -> Linear -> Bar -> Smooth
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'v'}})
	require.Equal(t, components.ChartStyleLinear, s.ChartStyle())
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'v'}})
	require.Equal(t, components.ChartStyleBar, s.ChartStyle())
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'v'}})
	require.Equal(t, components.ChartStyleSmooth, s.ChartStyle())

	// 't' cycles 1m -> 5m -> 10m -> 1m
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
	require.Equal(t, components.ChartRange5m, s.ChartTimeRange())
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
	require.Equal(t, components.ChartRange10m, s.ChartTimeRange())
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
	require.Equal(t, components.ChartRange1m, s.ChartTimeRange())
}

func TestTrafficChartMouseClickSelectsExactStyleAndRangeWideMode(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("zh-CN")
	t.Cleanup(func() { i18n.SetLanguageOverride("") })

	chart := model.NewChartData(60)
	chart.AddSpeedData(1024, 2048)
	s := NewState("", nil, nil, 1000, chart)

	const width, height = 120, 32

	wideBar := ansi.Strip(renderConnModeSwitch(s.ToPageState(chart, width, height)))
	require.Contains(t, wideBar, chartStyleIconSmooth)
	require.Contains(t, wideBar, chartStyleIconLinear)
	require.Contains(t, wideBar, chartStyleIconBar)
	for _, oldText := range []string{"平滑", "线性", "柱状", "Smooth", "Linear", "Bar"} {
		require.NotContains(t, wideBar, oldText)
	}

	// Click 10m range button
	x, y, ok := findConnMousePoint(s, width, height, MouseTargetChartTimeRange, int(components.ChartRange10m))
	require.True(t, ok, "expected 10m button hit in wide mode")
	s, _ = s.HandleMouseLeft(x, y, width, height)
	require.Equal(t, components.ChartRange10m, s.ChartTimeRange())

	// Click 5m range button
	x, y, ok = findConnMousePoint(s, width, height, MouseTargetChartTimeRange, int(components.ChartRange5m))
	require.True(t, ok, "expected 5m button hit in wide mode")
	s, _ = s.HandleMouseLeft(x, y, width, height)
	require.Equal(t, components.ChartRange5m, s.ChartTimeRange())

	// Click Linear style button
	x, y, ok = findConnMousePoint(s, width, height, MouseTargetChartStyle, int(components.ChartStyleLinear))
	require.True(t, ok, "expected linear style button hit in wide mode")
	s, _ = s.HandleMouseLeft(x, y, width, height)
	require.Equal(t, components.ChartStyleLinear, s.ChartStyle())

	// Click Bar style button
	x, y, ok = findConnMousePoint(s, width, height, MouseTargetChartStyle, int(components.ChartStyleBar))
	require.True(t, ok, "expected bar style button hit in wide mode")
	s, _ = s.HandleMouseLeft(x, y, width, height)
	require.Equal(t, components.ChartStyleBar, s.ChartStyle())

	// Rendered chart switches to bar center axis
	rendered := ansi.Strip(RenderConnectionsPage(s.ToPageState(chart, width, height)))
	require.Contains(t, rendered, "┼")
}

func TestTrafficChartModeSwitchCompactAndUltraNarrow(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("zh-CN")
	t.Cleanup(func() { i18n.SetLanguageOverride("") })

	chart := model.NewChartData(60)
	chart.AddSpeedData(1024, 2048)
	s := NewState("", nil, nil, 1000, chart)

	// Compact width (56): single active pills cycle on click
	const compactW, height = 56, 30
	compactBar := renderConnModeSwitch(s.ToPageState(chart, compactW, height))
	for _, line := range strings.Split(compactBar, "\n") {
		require.Equal(t, compactW, lipgloss.Width(line))
	}
	require.Contains(t, ansi.Strip(compactBar), chartStyleIconSmooth)

	rx, ry, ok := findConnMousePoint(s, compactW, height, MouseTargetChartTimeRange, -1)
	require.True(t, ok, "expected compact time range pill hit")
	s, _ = s.HandleMouseLeft(rx, ry, compactW, height)
	require.Equal(t, components.ChartRange5m, s.ChartTimeRange())

	sx, sy, ok := findConnMousePoint(s, compactW, height, MouseTargetChartStyle, -1)
	require.True(t, ok, "expected compact style pill hit")
	s, _ = s.HandleMouseLeft(sx, sy, compactW, height)
	require.Equal(t, components.ChartStyleLinear, s.ChartStyle())
	require.Contains(t, ansi.Strip(renderConnModeSwitch(s.ToPageState(chart, compactW, height))), chartStyleIconLinear)

	sx, sy, ok = findConnMousePoint(s, compactW, height, MouseTargetChartStyle, -1)
	require.True(t, ok, "expected compact style pill hit for bar")
	s, _ = s.HandleMouseLeft(sx, sy, compactW, height)
	require.Equal(t, components.ChartStyleBar, s.ChartStyle())
	require.Contains(t, ansi.Strip(renderConnModeSwitch(s.ToPageState(chart, compactW, height))), chartStyleIconBar)

	// Ultra-narrow width (32): no panic and exact width preserved
	const ultraW = 32
	ultraBar := renderConnModeSwitch(s.ToPageState(chart, ultraW, height))
	for _, line := range strings.Split(ultraBar, "\n") {
		require.Equal(t, ultraW, lipgloss.Width(line))
	}
}

func TestDoubleClickChartOpensTopNModalAcrossAllChartStyles(t *testing.T) {
	i18n.Init()
	base := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	chart := model.NewChartData(60)
	for i := 0; i < 10; i++ {
		chart.AddSpeedDataAt(int64(100+i*10), int64(200+i*20), base.Add(time.Duration(i)*time.Second))
	}

	for _, style := range []components.TrafficChartStyle{
		components.ChartStyleSmooth,
		components.ChartStyleLinear,
		components.ChartStyleBar,
	} {
		s := NewState("", nil, nil, 1000, chart)
		s.Connections = &model.ConnectionsResponse{
			Connections: []model.Connection{
				{ID: "c1", Upload: 10, Download: 100, Metadata: model.Metadata{Process: "app-1"}},
				{ID: "c2", Upload: 20, Download: 200, Metadata: model.Metadata{Process: "app-2"}},
			},
		}
		s.chartStyle = style

		const width, height = 120, 32
		ps := s.ToPageState(chart, width, height)
		var cx, cy int
		found := false
		for y := 0; y < height && !found; y++ {
			for x := 0; x < width; x++ {
				if ResolveMouseHit(ps, x, y).Target == MouseTargetChart {
					cx, cy, found = x, y, true
					break
				}
			}
		}
		require.True(t, found, "expected MouseTargetChart for style %d", style)

		s, _ = s.HandleMouseLeft(cx, cy, width, height)
		s, _ = s.HandleMouseLeft(cx, cy, width, height)
		require.True(t, s.topNModalMode, "expected TopN modal open on double click for style %d", style)
	}
}

func TestCoreTargetResetPreservesTrafficChartPreferences(t *testing.T) {
	s := NewState("", nil, nil, 1000, model.NewChartData(60))
	s.chartStyle = components.ChartStyleLinear
	s.chartTimeRange = components.ChartRange10m
	s.chartHideUp = true
	s.chartHideDown = true

	next, _ := s.Update(messages.CoreTargetChangedMsg{
		Reset:    true,
		ProxyURL: "http://127.0.0.1:7891",
	})
	require.Equal(t, components.ChartStyleLinear, next.ChartStyle())
	require.Equal(t, components.ChartRange10m, next.ChartTimeRange())
	require.True(t, next.ChartHideUp())
	require.True(t, next.ChartHideDown())
}

func TestTrafficChartToggleUploadDownloadKeysAndMouse(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("zh-CN")
	t.Cleanup(func() { i18n.SetLanguageOverride("") })

	chart := model.NewChartData(60)
	base := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 10; i++ {
		chart.AddSpeedDataAt(2*1024, 10*1024*1024, base.Add(time.Duration(i)*time.Second))
	}
	s := NewState("", nil, nil, 1000, chart)

	// Keyboard 'u' and 'd' toggle upload/download visibility without opening Unlock/DNS modals
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	require.True(t, s.ChartHideUp())
	require.False(t, s.ChartHideDown())
	require.False(t, s.unlock.open)
	require.False(t, s.dns.open)

	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	require.True(t, s.ChartHideUp())
	require.True(t, s.ChartHideDown())

	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	require.False(t, s.ChartHideUp())
	require.False(t, s.ChartHideDown())

	// Wide mode: mode bar shows ↑ and ↓ buttons, clicking toggles visibility & rescales chart
	const width, height = 120, 32
	wideBar := ansi.Strip(renderConnModeSwitch(s.ToPageState(chart, width, height)))
	require.Contains(t, wideBar, "↑")
	require.Contains(t, wideBar, "↓")

	ux, uy, ok := findConnMousePoint(s, width, height, MouseTargetChartToggleUp, -1)
	require.True(t, ok, "expected ↑ toggle hit in wide mode")
	s, _ = s.HandleMouseLeft(ux, uy, width, height)
	require.True(t, s.ChartHideUp())

	dx, dy, ok := findConnMousePoint(s, width, height, MouseTargetChartToggleDown, -1)
	require.True(t, ok, "expected ↓ toggle hit in wide mode")
	s, _ = s.HandleMouseLeft(dx, dy, width, height)
	require.True(t, s.ChartHideDown())

	// Re-enable upload only -> Y-axis rescales to 2.2 KB/s
	s, _ = s.HandleMouseLeft(ux, uy, width, height)
	require.False(t, s.ChartHideUp())
	require.True(t, s.ChartHideDown())
	rendered := ansi.Strip(RenderConnectionsPage(s.ToPageState(chart, width, height)))
	require.Contains(t, rendered, "2.2 KB/s")
	require.NotContains(t, rendered, "11.0 MB/s")

	// Compact mode (width = 56): still shows ↑ and ↓ and supports clicking without changing line width
	const compactW = 56
	compactBar := renderConnModeSwitch(s.ToPageState(chart, compactW, height))
	for _, line := range strings.Split(compactBar, "\n") {
		require.Equal(t, compactW, lipgloss.Width(line))
	}
	require.Contains(t, ansi.Strip(compactBar), "↑")
	require.Contains(t, ansi.Strip(compactBar), "↓")

	cux, cuy, ok := findConnMousePoint(s, compactW, height, MouseTargetChartToggleUp, -1)
	require.True(t, ok, "expected ↑ toggle hit in compact mode")
	s, _ = s.HandleMouseLeft(cux, cuy, compactW, height)
	require.True(t, s.ChartHideUp())

	cdx, cdy, ok := findConnMousePoint(s, compactW, height, MouseTargetChartToggleDown, -1)
	require.True(t, ok, "expected ↓ toggle hit in compact mode")
	s, _ = s.HandleMouseLeft(cdx, cdy, compactW, height)
	require.False(t, s.ChartHideDown())
}
