package layout

import (
	"fmt"
	"strings"
	"sync"

	"github.com/AimAI-Labs/mihosh/internal/ui/styles"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// PageType 页面类型
type PageType int

const (
	PageNodes PageType = iota
	PageConnections
	PageLogs
	PageRules
	PageSub
	PageSettings
	PageCore
	PageCount // 页面总数，必须放在最后
)

const TopNavHeight = 3

type TopNavRefreshStatus struct {
	Enabled          bool
	SecondsRemaining int
	Interval         int // configured refresh interval (seconds), used for stable width
	Synced           bool
	ShowBrand        bool
}

type topNavItemBounds struct {
	Page   PageType
	StartX int
	EndX   int
}

type topNavLabels struct {
	labels [PageCount]string
	bounds [PageCount]topNavItemBounds
}

var topNavLabelCache struct {
	sync.Mutex
	revision uint64
	data     *topNavLabels
}

func currentTopNavLabels() *topNavLabels {
	topNavLabelCache.Lock()
	defer topNavLabelCache.Unlock()
	revision := i18n.Revision()
	if topNavLabelCache.data == nil || topNavLabelCache.revision != revision {
		keys := [PageCount]string{
			"menu.nodes", "menu.connections", "menu.logs", "menu.rules",
			"menu.sub", "menu.settings", "menu.core",
		}
		data := &topNavLabels{}
		x := 0
		for i, key := range keys {
			label := " " + i18n.T(key) + " "
			data.labels[i] = label
			end := x + lipgloss.Width(label)
			data.bounds[i] = topNavItemBounds{Page: PageType(i), StartX: x, EndX: end}
			x = end + 1
		}
		topNavLabelCache.revision, topNavLabelCache.data = revision, data
	}
	return topNavLabelCache.data
}

// RenderTopNav 渲染顶部横向导航栏。导航栏无标题，使用与节点管理面板一致的方框语言。
func RenderTopNav(currentPage PageType, width int, refreshStatus ...TopNavRefreshStatus) string {
	if width < commonMinTopNavWidth() {
		width = commonMinTopNavWidth()
	}
	innerWidth := width - 2
	if innerWidth < 1 {
		innerWidth = 1
	}

	content := renderTopNavContent(currentPage, innerWidth, refreshStatus...)
	borderStyle := topNavBorderStyle()
	topLine := borderStyle.Render(theme.Frame().TopLeft + strings.Repeat("─", innerWidth) + theme.Frame().TopRight)
	middleLine := borderStyle.Render("│") +
		content +
		borderStyle.Render("│")
	bottomLine := borderStyle.Render(theme.Frame().BottomLeft + strings.Repeat("─", innerWidth) + theme.Frame().BottomRight)
	return topLine + "\n" + middleLine + "\n" + bottomLine
}

func commonMinTopNavWidth() int {
	return 24
}

func topNavBorderStyle() lipgloss.Style {
	return lipgloss.NewStyle().Foreground(theme.Resolve(styles.Border()))
}

func renderTopNavContent(currentPage PageType, width int, refreshStatus ...TopNavRefreshStatus) string {
	nav := currentTopNavLabels()
	activeStyle := lipgloss.NewStyle().
		Background(theme.Resolve(common.Selected())).
		Foreground(theme.Resolve(styles.Primary())).
		Bold(true)
	inactiveStyle := lipgloss.NewStyle().Foreground(theme.Resolve(styles.Gray()))
	separatorStyle := inactiveStyle

	parts := make([]string, 0, len(nav.labels)*2)
	for i, label := range nav.labels {
		if PageType(i) == currentPage {
			parts = append(parts, activeStyle.Render(label))
		} else {
			parts = append(parts, inactiveStyle.Render(label))
		}
		if i < len(nav.labels)-1 {
			parts = append(parts, separatorStyle.Render("│"))
		}
	}

	left := lipgloss.JoinHorizontal(lipgloss.Left, parts...)
	offset, visible, right := topNavViewport(currentPage, width, nav.bounds[:], refreshStatus...)
	left = ansi.Cut(left, offset, offset+visible)
	if right == "" {
		return fitTopNavLine(left, width)
	}
	if visible <= 0 {
		return fitTopNavLine(right, width)
	}
	return fitTopNavLine(left, width-lipgloss.Width(right)-1) + " " + right
}

// topNavViewport is shared by rendering and hit testing. Narrow terminals keep
// the selected page visible while retaining the existing refresh indicator.
func topNavViewport(currentPage PageType, width int, bounds []topNavItemBounds, status ...TopNavRefreshStatus) (int, int, string) {
	fullWidth := 0
	if len(bounds) > 0 {
		fullWidth = bounds[len(bounds)-1].EndX
	}
	right := ""
	if len(status) > 0 {
		right = renderTopNavRefreshStatus(status[0], true)
		if fullWidth+lipgloss.Width(right)+1 > width {
			right = renderTopNavRefreshStatus(status[0], false)
		}
		if right != "" && status[0].ShowBrand {
			right = renderTopNavBrand(lipgloss.Width(right))
		}
	}
	visible := width
	if right != "" {
		visible = max(0, width-lipgloss.Width(right)-1)
	}
	offset := 0
	for _, b := range bounds {
		if b.Page == currentPage && b.EndX > visible {
			offset = b.EndX - visible
			break
		}
	}
	return offset, visible, right
}

func fitTopNavLine(line string, width int) string {
	lineWidth := lipgloss.Width(line)
	if lineWidth > width {
		return truncateTopNavLine(line, width)
	}
	return line + strings.Repeat(" ", width-lineWidth)
}

func truncateTopNavLine(line string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(line) <= width {
		return line
	}
	var b strings.Builder
	current := 0
	inEscape := false
	for _, r := range line {
		if inEscape {
			b.WriteRune(r)
			if r == 'm' {
				inEscape = false
			}
			continue
		}
		if r == '\x1b' {
			inEscape = true
			b.WriteRune(r)
			continue
		}
		rw := lipgloss.Width(string(r))
		if current+rw > width {
			break
		}
		b.WriteRune(r)
		current += rw
	}
	if current < width {
		b.WriteString(strings.Repeat(" ", width-current))
	}
	return b.String()
}

// GetClickedTopNavPage 获取点击位置对应的顶部导航页面。
func GetClickedTopNavPage(x, y, width int) PageType {
	return GetClickedTopNavPageForState(x, y, width, PageNodes)
}

func GetClickedTopNavPageForState(x, y, width int, currentPage PageType, status ...TopNavRefreshStatus) PageType {
	page, _ := HitTestTopNav(x, y, width, currentPage, status...)
	return page
}

// HitTestTopNav 区分页面标签和右侧可切换的状态区。
func HitTestTopNav(x, y, width int, currentPage PageType, status ...TopNavRefreshStatus) (page PageType, statusHit bool) {
	if y != 1 || x <= 0 || x >= width-1 {
		return -1, false
	}
	nav := currentTopNavLabels()
	innerWidth := max(width, commonMinTopNavWidth()) - 2
	offset, visible, right := topNavViewport(currentPage, innerWidth, nav.bounds[:], status...)
	contentX := x - 1
	if contentX >= visible {
		return -1, contentX >= innerWidth-lipgloss.Width(right)
	}
	contentX += offset
	for _, bounds := range nav.bounds {
		if contentX >= bounds.StartX && contentX < bounds.EndX {
			return bounds.Page, false
		}
	}
	return -1, false
}

func renderTopNavBrand(refreshWidth int) string {
	// 保留原来的点击范围，方便在同一位置切回倒计时。
	const brand = "MIHOSH"
	return lipgloss.NewStyle().
		Width(max(refreshWidth, lipgloss.Width(brand))).
		Align(lipgloss.Right).
		Foreground(theme.Resolve(styles.Primary())).
		Bold(true).
		Render(brand)
}

func renderTopNavRefreshStatus(status TopNavRefreshStatus, includeLabel bool) string {
	if !status.Enabled {
		return ""
	}
	countdownStr := fmt.Sprintf("%ds", status.SecondsRemaining)

	// Compute a stable value width from the configured interval so that both
	// the countdown digits and the synced checkmark always occupy the same
	// cell count, preventing layout jitter during state transitions.
	ref := status.Interval
	if ref < status.SecondsRemaining {
		ref = status.SecondsRemaining
	}
	valueWidth := lipgloss.Width(fmt.Sprintf("%ds", ref))
	if minW := lipgloss.Width("✔"); minW > valueWidth {
		valueWidth = minW
	}

	var valueText string
	if status.Synced {
		valueText = "✔"
		if pad := valueWidth - lipgloss.Width(valueText); pad > 0 {
			valueText += strings.Repeat(" ", pad)
		}
	} else {
		valueText = countdownStr
		if pad := valueWidth - lipgloss.Width(valueText); pad > 0 {
			valueText = strings.Repeat(" ", pad) + valueText
		}
	}
	text := valueText
	if includeLabel {
		text = i18n.T("status.auto_refresh") + " " + valueText
	}
	return lipgloss.NewStyle().
		Align(lipgloss.Center).
		Foreground(theme.Resolve(styles.Success())).
		Render(text)
}

// GetPageTitle 获取页面标题
func GetPageTitle(page PageType) string {
	titles := []string{
		i18n.T("title.nodes"),
		i18n.T("title.connections"),
		i18n.T("title.logs"),
		i18n.T("title.rules"),
		i18n.T("title.sub"),
		i18n.T("title.settings"),
		i18n.T("title.core"),
	}
	if page >= 0 && int(page) < len(titles) {
		return titles[page]
	}
	return ""
}
