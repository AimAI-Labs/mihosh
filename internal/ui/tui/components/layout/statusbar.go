package layout

import (
	"fmt"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/styles"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/pkg/utils"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
)

// renderNodeInfo 渲染节点信息：Mode ● Group · Node · Delay
// 窄屏（<60列）隐藏策略组名
func renderNodeInfo(mode, groupName, nodeName string, delay, width int) string {
	// 无数据时显示占位符
	if mode == "" && groupName == "" && nodeName == "" {
		return lipgloss.NewStyle().Foreground(theme.Resolve(styles.Gray())).Render("● -- · --")
	}

	// 样式
	grayStyle := lipgloss.NewStyle().Foreground(theme.Resolve(styles.Gray()))
	nodeStyle := lipgloss.NewStyle().Foreground(theme.Resolve(styles.Text()))
	dotStyle := lipgloss.NewStyle().Foreground(theme.Resolve(common.TokyoCyan()))

	// 构建各部分
	modeDisplay := mode
	if modeDisplay == "" {
		modeDisplay = "--"
	}
	modeStr := grayStyle.Render(modeDisplay)
	dot := dotStyle.Render(" ● ")
	sep := grayStyle.Render(" · ")

	// 节点名截断（最大 20 字符）
	nodeDisplay := truncateRunes(nodeName, 20)
	if nodeDisplay == "" {
		nodeDisplay = "--"
	}
	nodeStr := nodeStyle.Render(nodeDisplay)

	// 延迟
	var delayStr string
	if delay > 0 {
		delayStr = lipgloss.NewStyle().Foreground(theme.Resolve(theme.DelayColor(delay))).Render(fmt.Sprintf("%dms", delay))
	} else {
		delayStr = grayStyle.Render("--")
	}

	// 组装（宽屏含策略组名，窄屏隐藏）
	if width >= 60 && groupName != "" {
		groupStr := grayStyle.Render(groupName)
		return modeStr + dot + groupStr + sep + nodeStr + sep + delayStr
	}
	return modeStr + dot + nodeStr + sep + delayStr
}

type StatusBarLayout struct {
	Text    string
	NodeEnd int
	UpdateX int
}

// LayoutStatusBar builds the status bar and its clickable columns.
func LayoutStatusBar(width int, chartData *model.ChartData, uploadTotal int64, downloadTotal int64, mode string, groupName string, nodeName string, delay int, hasUpdate bool) StatusBarLayout {
	// ── 左侧：节点信息 ──
	nodeInfo := renderNodeInfo(mode, groupName, nodeName, delay, width)

	// ── 右侧：实时指标 ──
	var metricsStr string
	dimStyle := lipgloss.NewStyle().Foreground(theme.Resolve(styles.Gray()))
	upStyle := lipgloss.NewStyle().Foreground(theme.Resolve(styles.Success()))
	downStyle := lipgloss.NewStyle().Foreground(theme.Resolve(styles.Primary()))
	sep := dimStyle.Render(" │ ")

	// 当前实时流量
	if chartData != nil {
		upSpeed := lastValue(chartData.SpeedUpHistory)
		downSpeed := lastValue(chartData.SpeedDownHistory)

		metricsStr = upStyle.Render(fmt.Sprintf("↑%s/s", utils.FormatBytes(upSpeed))) +
			"  " + downStyle.Render(fmt.Sprintf("↓%s/s", utils.FormatBytes(downSpeed)))
	}

	// 总流量
	if uploadTotal > 0 || downloadTotal > 0 {
		totalStr := upStyle.Render(fmt.Sprintf("↑%s", utils.FormatBytes(uploadTotal))) +
			"  " + downStyle.Render(fmt.Sprintf("↓%s", utils.FormatBytes(downloadTotal)))
		if metricsStr != "" {
			metricsStr = metricsStr + sep + totalStr
		} else {
			metricsStr = totalStr
		}
	}

	// MEM 放在最右边
	if chartData != nil {
		mem := lastValue(chartData.MemoryHistory)
		memStr := dimStyle.Render(fmt.Sprintf("MEM %s", utils.FormatBytes(mem)))
		if metricsStr != "" {
			metricsStr = metricsStr + sep + memStr
		} else {
			metricsStr = memStr
		}
	}

	// ── 分隔线 ──
	divider := styles.DividerStyle().
		Render(strings.Repeat("─", width))

	var rightIcon string
	if hasUpdate {
		rightIcon = lipgloss.NewStyle().Foreground(theme.Resolve(common.TokyoCyan())).Blink(true).Render(" ◉")
	}

	// ── 组装状态行 ──
	// 计算右侧空间并右对齐
	nodeWidth := lipgloss.Width(nodeInfo)
	metricsWidth := lipgloss.Width(metricsStr)
	iconWidth := lipgloss.Width(rightIcon)
	gap := width - nodeWidth - metricsWidth - iconWidth - 2
	if gap < 0 {
		gap = 0
	}
	statusLine := nodeInfo + strings.Repeat(" ", gap) + metricsStr + rightIcon
	visibleWidth := width
	if width > 0 && nodeWidth+gap+metricsWidth+iconWidth > width {
		statusLine = ansi.Truncate(statusLine, width, "…")
		visibleWidth--
	}

	result := StatusBarLayout{Text: lipgloss.JoinVertical(lipgloss.Left, divider, statusLine), UpdateX: -1}
	if nodeName != "" {
		result.NodeEnd = max(0, min(nodeWidth, visibleWidth))
	}
	if x := nodeWidth + gap + metricsWidth + iconWidth - 1; hasUpdate && x < visibleWidth {
		result.UpdateX = x
	}
	return result
}

func truncateRunes(s string, max int) string {
	if runewidth.StringWidth(s) <= max {
		return s
	}
	if max <= 1 {
		return "…"
	}

	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := runewidth.RuneWidth(r)
		if w+rw > max-1 {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	b.WriteString("…")
	return b.String()
}

// lastValue 获取切片最后一个元素，空切片返回 0
func lastValue(data []int64) int64 {
	if len(data) == 0 {
		return 0
	}
	return data[len(data)-1]
}
