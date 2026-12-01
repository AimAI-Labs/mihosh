package dialog

import (
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/charmbracelet/lipgloss"
)

// PanelWidth computes a standard bounded dialog width with horizontal viewport margin.
func PanelWidth(viewportWidth, maxWidth int) int {
	return min(max(5, viewportWidth), max(24, min(maxWidth, viewportWidth-4)))
}

// Panel renders a themed global bordered panel with an embedded top-border title and viewport clipping.
func Panel(title, body string, panelWidth, width, height int) Dialog {
	return PanelWithColors(title, body, panelWidth, width, height, common.TokyoBlue(), common.TokyoForeground())
}

// PanelWithColors renders a clipped global bordered panel using explicit semantic border and title colors.
func PanelWithColors(title, body string, panelWidth, width, height int, borderColor, titleColor lipgloss.Color) Dialog {
	panel := common.RenderBorderedPanel(title, body, panelWidth, borderColor, titleColor)
	return New(panel, width, height).Clipped()
}
