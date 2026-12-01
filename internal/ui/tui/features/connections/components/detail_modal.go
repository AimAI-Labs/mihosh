package components

import (
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	"github.com/charmbracelet/lipgloss"
)

const ConnectionDetailWideWidth = 100

type detailPanelBounds struct {
	x, y, width, height int
}

// ConnectionDetailLayout keeps the rendered panels and their actual bounds together.
type ConnectionDetailLayout struct {
	Content  string
	panels   [2]detailPanelBounds
	overview detailOverviewViewport
	json     detailTextViewport
}

type ConnectionDetailSelection struct {
	Text  string
	Span  [2]int
	Panel int
}

func (l ConnectionDetailLayout) GeoToggleAt(x, y int) bool {
	panel := l.panels[0]
	row := l.overview.geoToggleRow
	return row > 0 && row < panel.height && y == panel.y+row &&
		x >= panel.x+2 && x < panel.x+panel.width-2
}

func (l ConnectionDetailLayout) MaxScroll(panel int) int {
	if panel == 0 {
		return l.overview.maxScroll
	}
	return l.json.maxScroll
}

func (l ConnectionDetailLayout) textViewport(panel int) detailTextViewport {
	if panel == 0 {
		return l.overview.detailTextViewport
	}
	return l.json
}

func (l ConnectionDetailLayout) Text(panel int) string {
	return l.textViewport(panel).text
}

// TextCellAt returns the panel and the byte range under a rendered body cell.
func (l ConnectionDetailLayout) TextCellAt(x, y int) (panel, start, end int, ok bool) {
	panel = l.PanelAt(x, y)
	if panel >= 0 {
		bounds := l.panels[panel]
		start, end, ok = l.textViewport(panel).cellAt(x-bounds.x-2, y-bounds.y-1)
	}
	return panel, start, end, ok
}

// PanelAt returns the panel under the pointer, or -1 for gaps and empty space.
func (l ConnectionDetailLayout) PanelAt(x, y int) int {
	for i, panel := range l.panels {
		if x >= panel.x && x < panel.x+panel.width && y >= panel.y && y < panel.y+panel.height {
			return i
		}
	}
	return -1
}

// RenderConnectionDetailImmersive 渲染沉浸式连接详情（嵌在导航栏下方）
func RenderConnectionDetailImmersive(
	conn *model.Connection,
	ipInfo *model.IPInfo,
	width, height, leftScroll, rightScroll, focusPanel int,
) string {
	return LayoutConnectionDetailImmersive(conn, ConnectionGeoDetail{Info: ipInfo}, width, height, leftScroll, rightScroll, focusPanel, "", "", ConnectionDetailSelection{}).Content
}

func LayoutConnectionDetailImmersive(
	conn *model.Connection,
	geo ConnectionGeoDetail,
	width, height, leftScroll, rightScroll, focusPanel int,
	jsonText, duration string,
	selection ConnectionDetailSelection,
) ConnectionDetailLayout {
	if conn == nil || width <= 0 || height <= 0 {
		return ConnectionDetailLayout{}
	}

	wide := width >= ConnectionDetailWideWidth
	leftW, rightW, rightX := width, width, 0
	if wide {
		leftW = width / 3
		rightX = leftW + 2
		rightW = width - rightX
	}

	var layout ConnectionDetailLayout
	var leftPanel, rightPanel string
	if wide || focusPanel == 0 {
		leftPanel, layout.overview = layoutDetailOverview(conn, geo, leftW, height, leftScroll, focusPanel == 0, duration, selection)
		layout.panels[0] = detailPanelBounds{width: leftW, height: min(height, lipgloss.Height(leftPanel))}
	}
	if wide || focusPanel == 1 {
		if jsonText == "" {
			jsonText = ConnectionJSONText(conn)
		}
		var span [2]int
		if selection.Panel == 1 && selection.Text == jsonText {
			span = selection.Span
		}
		rightPanel, layout.json = layoutDetailJSON(jsonText, rightW, height, rightScroll, focusPanel == 1, span)
		layout.panels[1] = detailPanelBounds{x: rightX, width: rightW, height: min(height, lipgloss.Height(rightPanel))}
	}

	content := leftPanel + rightPanel
	if wide {
		content = lipgloss.JoinHorizontal(lipgloss.Top, leftPanel, "  ", rightPanel)
	}
	placement := dialog.New(content, width, height).Below(0).Clipped()
	left, top, _, _ := placement.Bounds()
	for i := range layout.panels {
		layout.panels[i].x += left
		layout.panels[i].y += top
	}
	layout.Content = placement.View()
	return layout
}
