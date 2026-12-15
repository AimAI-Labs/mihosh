package components

import (
	"fmt"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
)

// TopNDimension selects which connection attribute is used for traffic aggregation.
type TopNDimension uint8

const (
	TopNByProcess TopNDimension = iota
	TopNByDevice
	TopNByDomain
	TopNByExitNode
	TopNDimCount
)

// TopNDimensionTitle returns the localized label for a TopN aggregation dimension.
func TopNDimensionTitle(dim TopNDimension) string {
	switch dim {
	case TopNByDevice:
		return i18n.T("conns.topn.dim_device")
	case TopNByDomain:
		return i18n.T("conns.topn.dim_domain")
	case TopNByExitNode:
		return i18n.T("conns.topn.dim_node")
	default:
		return i18n.T("conns.topn.dim_process")
	}
}

// TopNItem 上行+下行流量统计项
type TopNItem struct {
	Name       string
	TotalBytes int64
	ConnCount  int
}

func TopNSectionHeight(itemCount int) int {
	if itemCount == 0 {
		return 0
	}
	return itemCount + 2 // Single-line rows and two borders.
}

// RenderTopNSection 渲染吞吐量 Top N 排行榜
func RenderTopNSection(items []TopNItem, width int) string {
	return RenderTopNSectionForDim(items, TopNByProcess, width)
}

// RenderTopNSectionForDim 渲染指定聚合维度的吞吐量 Top N 排行榜
func RenderTopNSectionForDim(items []TopNItem, dim TopNDimension, width int) string {
	if len(items) == 0 {
		return ""
	}

	nameStyle := lipgloss.NewStyle().Foreground(common.TokyoForeground())
	bytesStyle := lipgloss.NewStyle().Foreground(common.TokyoCyan())
	barColor := common.TokyoPurple() // 紫色进度条

	// 总面板宽度与导航栏对齐
	panelWidth := width
	if panelWidth < 24 {
		panelWidth = 24
	}
	// contentWidth = 面板宽度 - 左右边框(2) - 左右padding(2) = panelWidth - 4
	contentWidth := panelWidth - 4

	lines := make([]string, 0, len(items))

	maxBytes := items[0].TotalBytes // 第一项是最大的

	// 动态计算名称所需的最大宽度
	maxNameWidth := 0
	for _, item := range items {
		label := item.Name
		if item.ConnCount > 0 {
			label = fmt.Sprintf("%s (%d)", label, item.ConnCount)
		}
		w := lipgloss.Width(label)
		if w > maxNameWidth {
			maxNameWidth = w
		}
	}

	// 计算可用于名字的绝对最大宽度（预留约 30 字符给数值和进度条）
	maxAllowedNameWidth := contentWidth - 30
	if maxAllowedNameWidth < 10 {
		maxAllowedNameWidth = 10
	}

	nameWidth := maxNameWidth
	if nameWidth > maxAllowedNameWidth {
		nameWidth = maxAllowedNameWidth
	}
	if nameWidth < 15 {
		nameWidth = 15
	}

	// 15是数值留宽, 4 是边距（│ + 前后空格）
	barsWidth := contentWidth - nameWidth - 15 - 4
	if barsWidth < 5 {
		barsWidth = 5
	}

	for _, item := range items {
		name := item.Name
		if item.ConnCount > 0 {
			name = fmt.Sprintf("%s (%d)", name, item.ConnCount)
		}
		name = strings.ReplaceAll(name, "\n", " ")
		name = common.TruncateDisplay(name, nameWidth)
		name = common.PadString(name, nameWidth)

		nameStr := nameStyle.Render(name)

		// 格式化数值，固定宽度 10
		bytesStr := FormatMemory(item.TotalBytes)
		padBytes := 12 - len(bytesStr)
		if padBytes < 0 {
			padBytes = 0
		}
		bytesStrRendered := bytesStyle.Render(strings.Repeat(" ", padBytes) + bytesStr)

		// 计算进度条
		ratio := float64(0)
		if maxBytes > 0 {
			ratio = float64(item.TotalBytes) / float64(maxBytes)
		}

		barLen := int(ratio * float64(barsWidth))
		if barLen < 1 && item.TotalBytes > 0 {
			barLen = 1
		}

		bar := lipgloss.NewStyle().Foreground(barColor).Render(strings.Repeat("█", barLen))
		emptyBar := lipgloss.NewStyle().Foreground(common.TokyoMuted()).Render(strings.Repeat("░", barsWidth-barLen))

		sep := common.TokyoMutedStyle().Render(" │ ")
		line := nameStr + sep + bar + emptyBar + " " + bytesStrRendered
		lines = append(lines, line)
	}

	body := strings.Join(lines, "\n")
	title := i18n.T("conns.topn_title")
	if dim != TopNByProcess {
		title = fmt.Sprintf("%s · %s", title, TopNDimensionTitle(dim))
	}
	return common.RenderTokyoPanel(title, body, panelWidth)
}
