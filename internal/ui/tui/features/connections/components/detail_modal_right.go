package components

import (
	"encoding/json"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type detailJSONRow struct {
	text, visible string
	offset        int
}

type detailJSONViewport struct {
	rows      []detailJSONRow
	width     int
	maxScroll int
}

func (v detailJSONViewport) cellAt(x, y int) (start, end int, ok bool) {
	if x < 0 || x >= v.width || y < 0 || y >= len(v.rows) {
		return 0, 0, false
	}
	row := v.rows[y]
	start = row.offset
	for rest := row.visible; rest != ""; {
		cluster, width := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
		if x < width {
			return start, start + len(cluster), true
		}
		x -= width
		start += len(cluster)
		rest = rest[len(cluster):]
	}
	end = row.offset + len(row.text)
	// The truncation marker represents the remainder of the source line.
	return start, end, true
}

// RenderDetailModalRight 渲染详情模态框的右侧（JSON详情）。
//
// 当内容超过可视区域时，不再使用「还有 N 行」文本提示，
// 改为在正文右侧绘制一条垂直滚动条，与项目其它列表（rules/nodes）保持一致。
func RenderDetailModalRight(conn *model.Connection, width, height, scrollTop int, isFocused bool) string {
	panel, _ := layoutDetailJSON(ConnectionJSONText(conn), width, height, scrollTop, isFocused, [2]int{})
	return panel
}

func layoutDetailJSON(text string, width, height, scrollTop int, isFocused bool, selection [2]int) (string, detailJSONViewport) {
	maxHeight := max(1, height-2)
	jsonLines := strings.Split(text, "\n")
	totalLines := len(jsonLines)
	needScrollbar := totalLines > maxHeight
	contentWidth := max(5, width) - 4
	if needScrollbar {
		contentWidth--
	}
	maxScroll := max(0, totalLines-maxHeight)
	scrollTop = min(max(0, scrollTop), maxScroll)
	endIdx := min(totalLines, scrollTop+maxHeight)
	jsonStyle := lipgloss.NewStyle().Foreground(common.TokyoGreen())
	selectedStyle := jsonStyle.Reverse(true)

	viewport := detailJSONViewport{width: contentWidth, maxScroll: maxScroll}
	contentLines := make([]string, maxHeight)
	offset := 0
	for _, line := range jsonLines[:scrollTop] {
		offset += len(line) + 1
	}
	for i, line := range jsonLines[scrollTop:endIdx] {
		visible, tail := line, ""
		if ansi.StringWidth(line) > contentWidth {
			tail = strings.Repeat(".", min(3, contentWidth))
			visible = ansi.Truncate(line, contentWidth-len(tail), "")
		}
		viewport.rows = append(viewport.rows, detailJSONRow{text: line, visible: visible, offset: offset})
		start := min(len(visible), max(0, selection[0]-offset))
		end := min(len(visible), max(0, selection[1]-offset))
		contentLines[i] = jsonStyle.Render(visible[:start]) + selectedStyle.Render(visible[start:end]) + jsonStyle.Render(visible[end:])
		if tail != "" && selection[0] < offset+len(line) && selection[1] > offset+len(visible) {
			contentLines[i] += selectedStyle.Render(tail)
		} else {
			contentLines[i] += jsonStyle.Render(tail)
		}
		offset += len(line) + 1
	}

	body := strings.Join(contentLines, "\n")
	if needScrollbar {
		scrollbar := common.BuildVerticalScrollbar(maxHeight, totalLines, scrollTop, isFocused)
		fixedContent := lipgloss.NewStyle().Width(contentWidth).Render(body)
		body = joinLineByLine(fixedContent, scrollbar)
	}
	return wrapDetailJSONPanel(body, width, isFocused), viewport
}

// wrapDetailJSONPanel 用带标题的圆角边框包裹 JSON 正文
func wrapDetailJSONPanel(body string, width int, isFocused bool) string {
	borderColor := common.TokyoMuted()
	titleColor := common.TokyoBlue()
	if isFocused {
		borderColor = common.TokyoPurple()
		titleColor = common.TokyoCyan()
	}
	return common.RenderBorderedPanel(i18n.T("conns.detail.title_json"), body, width, borderColor, titleColor)
}

// joinLineByLine 将两个多行字符串逐行横向拼接（左块右块行数应相同）
func joinLineByLine(left, right string) string {
	leftLines := strings.Split(left, "\n")
	rightLines := strings.Split(right, "\n")

	n := len(leftLines)
	if len(rightLines) < n {
		n = len(rightLines)
	}

	rows := make([]string, 0, n)
	for i := 0; i < n; i++ {
		rows = append(rows, leftLines[i]+rightLines[i])
	}
	return strings.Join(rows, "\n")
}

func ConnectionJSONText(conn *model.Connection) string {
	jsonData, err := json.MarshalIndent(conn, "", "  ")
	if err != nil {
		return i18n.Tf("conns.detail.parse_failed", err)
	}
	return string(jsonData)
}
