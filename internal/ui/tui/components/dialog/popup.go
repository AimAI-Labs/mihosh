package dialog

import (
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Popup places a themed panel immediately above an anchor row.
func Popup(rows []string, hint string, panelWidth, width, height, anchorX, anchorY int, border lipgloss.Color) Dialog {
	if width < 4 || anchorY < len(rows)+3 {
		return New("", 0, 0)
	}
	panelWidth = min(panelWidth, width)
	inner := panelWidth - 4
	lines := make([]string, 0, len(rows)+1)
	lines = append(lines, rows...)
	hint = lipgloss.PlaceHorizontal(inner, lipgloss.Right, ansi.Truncate(hint, inner, "…"))
	lines = append(lines, hint)
	content := common.RenderCard(panelWidth, border, lines)
	return New(content, width, height).AtColumn(anchorX).Below(anchorY - lipgloss.Height(content)).Clipped()
}
