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
	targetWidth := max(0, width)
	confirmWidth, cancelWidth := lipgloss.Width(confirmLabel), lipgloss.Width(cancelLabel)
	if cancelWidth+len(gap)+confirmWidth > targetWidth {
		confirmLabel, cancelLabel = strings.TrimSpace(confirmLabel), strings.TrimSpace(cancelLabel)
		confirmWidth, cancelWidth = lipgloss.Width(confirmLabel), lipgloss.Width(cancelLabel)
	}
	if cancelWidth+len(gap)+confirmWidth <= targetWidth {
		totalWidth := cancelWidth + len(gap) + confirmWidth
		pad := max(0, targetWidth-totalWidth)
		return []string{strings.Repeat(" ", pad) + cancelStyle.Render(cancelLabel) + gap + confirmStyle.Render(confirmLabel)},
			ButtonHit{X: pad + cancelWidth + len(gap), Width: confirmWidth},
			ButtonHit{X: pad, Width: cancelWidth}
	}
	confirmLabel, cancelLabel = ansi.Truncate(confirmLabel, targetWidth, ""), ansi.Truncate(cancelLabel, targetWidth, "")
	confirmWidth, cancelWidth = lipgloss.Width(confirmLabel), lipgloss.Width(cancelLabel)
	cancelPad, confirmPad := max(0, targetWidth-cancelWidth), max(0, targetWidth-confirmWidth)
	return []string{
			strings.Repeat(" ", cancelPad) + cancelStyle.Render(cancelLabel),
			strings.Repeat(" ", confirmPad) + confirmStyle.Render(confirmLabel),
		},
		ButtonHit{X: confirmPad, Y: 1, Width: confirmWidth},
		ButtonHit{X: cancelPad, Y: 0, Width: cancelWidth}
}
