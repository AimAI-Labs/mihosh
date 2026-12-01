package dialog

import (
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// ButtonHit locates a button in the rows returned by ChoiceButtons.
type ButtonHit struct {
	X, Y, Width int
}

func (b ButtonHit) Contains(x, y int) bool {
	return y == b.Y && x >= b.X && x < b.X+b.Width
}

// ChoiceButtons renders the confirm and cancel buttons and their hit areas.
func ChoiceButtons(width int, confirmStyle lipgloss.Style) (rows []string, confirm, cancel ButtonHit) {
	t := theme.Current()
	cancelStyle := lipgloss.NewStyle().Foreground(theme.Resolve(t.Muted)).Background(theme.Resolve(t.Surface))
	confirmLabel := " " + i18n.T("core.dialog.confirm") + " "
	cancelLabel := " " + i18n.T("core.dialog.cancel") + " "
	const gap = "  "
	confirmWidth, cancelWidth := lipgloss.Width(confirmLabel), lipgloss.Width(cancelLabel)
	if confirmWidth+len(gap)+cancelWidth > width {
		confirmLabel, cancelLabel = strings.TrimSpace(confirmLabel), strings.TrimSpace(cancelLabel)
		confirmWidth, cancelWidth = lipgloss.Width(confirmLabel), lipgloss.Width(cancelLabel)
	}
	if confirmWidth+len(gap)+cancelWidth <= width {
		return []string{confirmStyle.Render(confirmLabel) + gap + cancelStyle.Render(cancelLabel)},
			ButtonHit{Width: confirmWidth}, ButtonHit{X: confirmWidth + len(gap), Width: cancelWidth}
	}
	confirmLabel, cancelLabel = ansi.Truncate(confirmLabel, width, ""), ansi.Truncate(cancelLabel, width, "")
	return []string{confirmStyle.Render(confirmLabel), cancelStyle.Render(cancelLabel)},
		ButtonHit{Width: lipgloss.Width(confirmLabel)}, ButtonHit{Y: 1, Width: lipgloss.Width(cancelLabel)}
}
