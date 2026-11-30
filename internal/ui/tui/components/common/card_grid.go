package common

import (
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const CardGap = 2

// CardGrid lays out complete rows of cards and shares coordinates with mouse hit testing.
type CardGrid struct {
	Window     ListWindow
	CardHeight int
	Width      int
	Widths     []int
	Rows       ListWindow
	TotalRows  int
}

func LayoutCardGrid(total, selected, scrollTop, height, preferredHeight int, widths ...int) CardGrid {
	columns := len(widths)
	cardHeight := max(1, min(height, preferredHeight))
	totalRows := (total + columns - 1) / columns
	selected = max(0, min(selected, total-1))
	rows := ResolveListWindow(totalRows, selected/columns, scrollTop/columns, height/cardHeight)
	width := CardGap * (columns - 1)
	for _, w := range widths {
		width += w
	}
	return CardGrid{
		Window:     ListWindow{Selected: selected, Start: rows.Start * columns, End: min(total, rows.End*columns)},
		CardHeight: cardHeight,
		Width:      width,
		Widths:     widths,
		Rows:       rows,
		TotalRows:  totalRows,
	}
}

func (g CardGrid) ItemAt(x, y int) int {
	if x < 0 || y < 0 {
		return -1
	}
	for col, width := range g.Widths {
		if x < width {
			index := g.Window.Start + (y/g.CardHeight)*len(g.Widths) + col
			if index < g.Window.End {
				return index
			}
			return -1
		}
		x -= width + CardGap
		if x < 0 {
			return -1
		}
	}
	return -1
}

// CardOrigin returns the top-left coordinate and width of a visible card.
func (g CardGrid) CardOrigin(index int) (x, y, width int) {
	column := (index - g.Window.Start) % len(g.Widths)
	for _, w := range g.Widths[:column] {
		x += w + CardGap
	}
	return x, ((index - g.Window.Start) / len(g.Widths)) * g.CardHeight, g.Widths[column]
}

func (g CardGrid) Render(card func(index, width, height int) string) string {
	columns := len(g.Widths)
	var rows []string
	for start := g.Window.Start; start < g.Window.End; start += columns {
		var row []string
		for index := start; index < min(start+columns, g.Window.End); index++ {
			if index != start {
				row = append(row, strings.Repeat(" ", CardGap))
			}
			row = append(row, card(index, g.Widths[index-start], g.CardHeight))
		}
		rows = append(rows, lipgloss.PlaceHorizontal(g.Width, lipgloss.Left, lipgloss.JoinHorizontal(lipgloss.Top, row...)))
	}
	return strings.Join(rows, "\n")
}

// CardHeading reserves the last cells of the title row for its action.
func CardHeading(width int, title, action string) string {
	if action == "" {
		return ansi.Truncate(title, width, "…")
	}
	actionWidth := lipgloss.Width(action)
	title = ansi.Truncate(title, max(0, width-actionWidth-1), "…")
	return title + strings.Repeat(" ", max(0, width-lipgloss.Width(title)-actionWidth)) + action
}

func RenderCard(width int, border lipgloss.Color, rows []string) string {
	return RenderCardWithBorder(width, theme.Frame(), border, rows)
}

// RenderCardWithBorder renders a bordered card using a custom border frame.
func RenderCardWithBorder(width int, frame lipgloss.Border, border lipgloss.Color, rows []string) string {
	inner := max(1, width-4)
	bodyStyle, prepared := prepareCardRows(inner, rows)
	return bodyStyle.Border(frame).
		BorderForeground(theme.Resolve(border)).
		Padding(0, 1).Width(width - 2).Render(strings.Join(prepared, "\n"))
}

// RenderCardWithFlowingBorder renders a card whose border carries a clockwise flowing highlight.
func RenderCardWithFlowingBorder(width int, frame lipgloss.Border, border lipgloss.Color, rows []string, animFrame int) string {
	if width < 4 || len(rows) == 0 {
		return RenderCardWithBorder(width, frame, border, rows)
	}
	palette := theme.Current()
	inner := width - 4
	height := len(rows) + 2
	perimeter := 2*(width-1) + 2*(height-1)
	step := 2
	if perimeter < 24 {
		step = 1
	}
	head := ((animFrame*step)%perimeter + perimeter) % perimeter
	tailLen := max(6, min(18, perimeter/5))

	// Foreground-only styles keep subscription cards compatible with terminal default backgrounds.
	tierStyles := [4]lipgloss.Style{
		lipgloss.NewStyle().Foreground(theme.Resolve(border)),
		lipgloss.NewStyle().Foreground(theme.Resolve(palette.Primary)),
		lipgloss.NewStyle().Foreground(theme.Resolve(palette.Info)).Bold(true),
		lipgloss.NewStyle().Foreground(theme.Resolve(palette.Bright)).Bold(true),
	}
	tierFor := func(idx int) int {
		dist := (head - idx + perimeter) % perimeter
		switch {
		case dist < 3:
			return 3
		case dist < max(4, tailLen/2):
			return 2
		case dist < tailLen:
			return 1
		default:
			return 0
		}
	}
	glyphFor := func(glyph string, tier int) string {
		if tier >= 2 {
			switch glyph {
			case "─":
				return "━"
			case "│":
				return "┃"
			}
		}
		return glyph
	}
	renderHorizontal := func(leftCorner, fill, rightCorner string, idxAt func(x int) int) string {
		var out strings.Builder
		runTier := -1
		var run strings.Builder
		flush := func() {
			if run.Len() > 0 && runTier >= 0 {
				out.WriteString(tierStyles[runTier].Render(run.String()))
				run.Reset()
			}
		}
		for x := 0; x < width; x++ {
			ch := fill
			switch x {
			case 0:
				ch = leftCorner
			case width - 1:
				ch = rightCorner
			}
			tier := tierFor(idxAt(x))
			if tier != runTier {
				flush()
				runTier = tier
			}
			run.WriteString(glyphFor(ch, tier))
		}
		flush()
		return out.String()
	}

	topLine := renderHorizontal(frame.TopLeft, frame.Top, frame.TopRight, func(x int) int { return x })
	bottomBase := (width - 1) + (height - 1)
	bottomLine := renderHorizontal(frame.BottomLeft, frame.Bottom, frame.BottomRight, func(x int) int {
		return bottomBase + (width - 1 - x)
	})

	bodyStyle, prepared := prepareCardRows(inner, rows)
	out := make([]string, 0, height)
	out = append(out, topLine)
	leftBase := 2*(width-1) + (height - 1)
	for rowIdx, content := range prepared {
		y := rowIdx + 1
		leftTier := tierFor(leftBase + (height - 1 - y))
		rightTier := tierFor((width - 1) + y)
		leftEdge := tierStyles[leftTier].Render(glyphFor(frame.Left, leftTier))
		rightEdge := tierStyles[rightTier].Render(glyphFor(frame.Right, rightTier))
		pad := max(0, inner-lipgloss.Width(content))
		mid := bodyStyle.Render(" " + content + strings.Repeat(" ", pad+1))
		out = append(out, leftEdge+mid+rightEdge)
	}
	out = append(out, bottomLine)
	return strings.Join(out, "\n")
}

func prepareCardRows(inner int, rows []string) (lipgloss.Style, []string) {
	bodyStyle := lipgloss.NewStyle().Foreground(theme.Resolve(theme.Current().Foreground))
	reset := ansi.SGR(0)
	base := strings.TrimSuffix(bodyStyle.Inline(true).Render(""), reset)
	// Restore the themed foreground after an inline label resets its color.
	restore := strings.NewReplacer(reset, reset+base, ansi.ResetStyle, ansi.ResetStyle+base)
	prepared := make([]string, len(rows))
	for i, row := range rows {
		prepared[i] = restore.Replace(ansi.Truncate(row, inner, "…"))
	}
	return bodyStyle, prepared
}
