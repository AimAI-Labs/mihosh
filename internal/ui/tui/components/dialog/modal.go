package dialog

import (
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Divider renders a muted horizontal separator line sized to width.
func Divider(width int) string {
	return common.DimStyle().Render(strings.Repeat("─", max(1, width)))
}

func rightAlign(s string, width int) string {
	pad := max(0, width-lipgloss.Width(s))
	if pad == 0 {
		return s
	}
	return strings.Repeat(" ", pad) + s
}

// FormatInputRow renders a single labeled textinput line constrained to innerWidth.
func FormatInputRow(label string, input textinput.Model, innerWidth int, focused bool) string {
	labelStyle := common.TokyoMutedStyle()
	if focused {
		labelStyle = common.TokyoCyanStyle()
	}
	labelText := ""
	if trimmed := strings.TrimSpace(label); trimmed != "" {
		candidate := trimmed + ": "
		if innerWidth >= lipgloss.Width(candidate)+8 {
			labelText = candidate
		}
	}
	input.Width = max(1, innerWidth-lipgloss.Width(labelText)-lipgloss.Width(input.Prompt)-1)
	rendered := input.View()
	if labelText == "" {
		return ansi.Truncate(rendered, max(1, innerWidth), "")
	}
	return ansi.Truncate(labelStyle.Render(labelText)+rendered, max(1, innerWidth), "")
}

// ModalSpec configures a standardized bordered modal dialog with optional
// action buttons and clickable inline footer hints.
type ModalSpec struct {
	Title         string
	Body          []string
	ShowButtons   bool
	ConfirmStyle  lipgloss.Style
	FooterHints   []common.InlineHelpHint
	FooterText    string
	MaxWidth      int
	Width, Height int
	ReserveBottom int
	BorderColor   lipgloss.Color
	TitleColor    lipgloss.Color
}

// ModalLayout holds the rendered Dialog alongside relative hit-testing metadata.
type ModalLayout struct {
	Dialog     Dialog
	PanelWidth int
	InnerWidth int
	BodyTop    int
	bodyCount  int
	ButtonsTop int
	Confirm    ButtonHit
	Cancel     ButtonHit
	HintTop    int
	Hints      [][]common.InlineHelpHint
}

// Modal builds a standardized themed modal dialog with optional buttons and footer hints.
func Modal(spec ModalSpec) ModalLayout {
	maxW := spec.MaxWidth
	if maxW <= 0 {
		maxW = 68
	}
	panelW := PanelWidth(spec.Width, maxW)
	innerW := max(1, panelW-4)
	viewportH := max(1, spec.Height-max(0, spec.ReserveBottom))

	t := theme.Current()
	confirmStyle := spec.ConfirmStyle
	if confirmStyle.Value() == "" &&
		confirmStyle.GetForeground() == (lipgloss.NoColor{}) &&
		confirmStyle.GetBackground() == (lipgloss.NoColor{}) {
		confirmStyle = lipgloss.NewStyle().
			Background(theme.Resolve(t.Primary)).
			Foreground(theme.Resolve(t.Background)).
			Bold(true)
	}
	borderColor := spec.BorderColor
	if borderColor == "" {
		borderColor = common.TokyoBlue()
	}
	titleColor := spec.TitleColor
	if titleColor == "" {
		titleColor = common.TokyoForeground()
	}

	innerBudget := max(0, viewportH-2)
	body := append([]string(nil), spec.Body...)

	var buttonRows []string
	var confirm, cancel ButtonHit
	if spec.ShowButtons {
		buttonRows, confirm, cancel = ChoiceButtons(innerW, confirmStyle)
	}

	var hints [][]common.InlineHelpHint
	footerRows := 0
	switch {
	case len(spec.FooterHints) > 0:
		hints = common.WrapInlineHints(spec.FooterHints, innerW)
		footerRows = len(hints)
	case spec.FooterText != "":
		footerRows = 1
	}

	if spec.ShowButtons && len(buttonRows) > 0 && innerBudget > 0 {
		maxBody := max(0, innerBudget-len(buttonRows))
		if len(body) > maxBody {
			body = body[:maxBody]
		}
	}

	sections := append([]string(nil), body...)
	bodyCount := len(sections)

	buttonsTop := -1
	if spec.ShowButtons {
		if len(sections) > 0 {
			canKeepBlankWithFooter := viewportH >= len(sections)+len(buttonRows)+footerRows+3
			footerFitsOnlyWithoutBlank := footerRows > 0 && viewportH >= len(sections)+len(buttonRows)+footerRows+2 && !canKeepBlankWithFooter
			if viewportH >= len(sections)+len(buttonRows)+3 && !footerFitsOnlyWithoutBlank {
				sections = append(sections, "")
			}
		}
		buttonsTop = len(sections)
		sections = append(sections, buttonRows...)
	}

	hintTop := -1
	switch {
	case len(spec.FooterHints) > 0:
		if !spec.ShowButtons || viewportH >= len(sections)+len(hints)+2 {
			if viewportH >= len(sections)+len(hints)+3 {
				sections = append(sections, Divider(innerW))
			}
			hintTop = len(sections)
			for _, row := range hints {
				sections = append(sections, rightAlign(common.FormatInlineHintRow(row), innerW))
			}
		} else {
			hints = nil
		}
	case spec.FooterText != "":
		if !spec.ShowButtons || viewportH >= len(sections)+3 {
			if viewportH >= len(sections)+4 {
				sections = append(sections, Divider(innerW))
			}
			footer := common.TokyoMutedStyle().Render(ansi.Truncate(spec.FooterText, innerW, "…"))
			sections = append(sections, rightAlign(footer, innerW))
		}
	}

	for i := range sections {
		sections[i] = ansi.Truncate(sections[i], innerW, "…")
	}

	d := PanelWithColors(spec.Title, strings.Join(sections, "\n"), panelW, spec.Width, viewportH, borderColor, titleColor)
	return ModalLayout{
		Dialog:     d,
		PanelWidth: panelW,
		InnerWidth: innerW,
		BodyTop:    0,
		bodyCount:  bodyCount,
		ButtonsTop: buttonsTop,
		Confirm:    confirm,
		Cancel:     cancel,
		HintTop:    hintTop,
		Hints:      hints,
	}
}

// Overlay renders the modal centered above base while dimming the background.
func (l ModalLayout) Overlay(base string) string {
	return l.Dialog.Overlay(base, true)
}

// ClickOutside reports whether (x, y) is outside the modal dialog box.
func (l ModalLayout) ClickOutside(x, y int) bool {
	return !l.Dialog.Contains(x, y)
}

// BodyRowAt returns the 0-based index within Spec.Body hit by page coordinate (x, y).
func (l ModalLayout) BodyRowAt(x, y int) (int, bool) {
	cx, cy, inside := l.Dialog.ContentCoords(x, y)
	if !inside || cx < 0 || cx >= l.InnerWidth || cy < 0 || cy >= l.bodyCount {
		return 0, false
	}
	return cy, true
}

// HitButton reports whether page coordinate (x, y) clicked the confirm or cancel button.
func (l ModalLayout) HitButton(x, y int) (confirm, cancel bool) {
	if l.ButtonsTop < 0 {
		return false, false
	}
	cx, cy, inside := l.Dialog.ContentCoords(x, y)
	if !inside || cx < 0 || cx >= l.InnerWidth {
		return false, false
	}
	relY := cy - l.ButtonsTop
	return l.Confirm.Contains(cx, relY), l.Cancel.Contains(cx, relY)
}

// HitHint resolves a clickable footer hint at page coordinate (x, y).
func (l ModalLayout) HitHint(x, y int) (tea.KeyMsg, bool) {
	if l.HintTop < 0 {
		return tea.KeyMsg{}, false
	}
	cx, cy, inside := l.Dialog.ContentCoords(x, y)
	if !inside || cx < 0 || cx >= l.InnerWidth {
		return tea.KeyMsg{}, false
	}
	row := cy - l.HintTop
	if row < 0 || row >= len(l.Hints) {
		return tea.KeyMsg{}, false
	}
	rowHints := l.Hints[row]
	startCol := max(0, l.InnerWidth-lipgloss.Width(common.FormatInlineHintRow(rowHints)))
	hint, ok := common.InlineHintAt(rowHints, cx-startCol, l.InnerWidth-startCol)
	if !ok {
		return tea.KeyMsg{}, false
	}
	return hint.KeyMsg()
}
