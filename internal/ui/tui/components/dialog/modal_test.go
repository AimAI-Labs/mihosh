package dialog_test

import (
	"strings"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func TestDialogContainsAndContentCoords(t *testing.T) {
	d := dialog.Panel("Title", "row0\nrow1", dialog.PanelWidth(80, 40), 80, 24)
	left, top, right, bottom := d.Bounds()

	require.True(t, d.Contains(left, top))
	require.True(t, d.Contains(right-1, bottom-1))
	require.False(t, d.Contains(left-1, top))
	require.False(t, d.Contains(right, top))

	cx, cy, inside := d.ContentCoords(left+2, top+1)
	require.True(t, inside)
	require.Equal(t, 0, cx)
	require.Equal(t, 0, cy)

	_, _, insideOutside := d.ContentCoords(left-1, top)
	require.False(t, insideOutside)
}

func TestModalButtonsHintsAndBodyHit(t *testing.T) {
	i18n.Init()

	lay := dialog.Modal(dialog.ModalSpec{
		Title:       "Quick Action",
		Body:        []string{"row zero", "row one"},
		ShowButtons: true,
		FooterHints: []common.InlineHelpHint{
			{Key: "Enter", Desc: i18n.T("core.dialog.confirm")},
			{Key: "Esc", Desc: i18n.T("core.dialog.cancel")},
		},
		MaxWidth:      64,
		Width:         80,
		Height:        24,
		ReserveBottom: 1,
	})

	left, top, _, _ := lay.Dialog.Bounds()
	require.True(t, lay.ClickOutside(0, 0))
	require.False(t, lay.ClickOutside(left+2, top+1))

	row, ok := lay.BodyRowAt(left+3, top+1+1)
	require.True(t, ok)
	require.Equal(t, 1, row)

	_, okOutsideBody := lay.BodyRowAt(left+2, top+1+lay.ButtonsTop)
	require.False(t, okOutsideBody)

	confirmX := left + 2 + lay.Confirm.X
	confirmY := top + 1 + lay.ButtonsTop + lay.Confirm.Y
	require.Greater(t, lay.Confirm.X, lay.Cancel.X)
	require.Equal(t, lay.InnerWidth, lay.Confirm.X+lay.Confirm.Width)
	if lay.Cancel.X > 0 {
		hitLeadConfirm, hitLeadCancel := lay.HitButton(left+2, confirmY)
		require.False(t, hitLeadConfirm)
		require.False(t, hitLeadCancel)
	}

	viewLines := strings.Split(ansi.Strip(lay.Dialog.View()), "\n")
	buttonRow := viewLines[top+1+lay.ButtonsTop]
	require.Equal(t, i18n.T("core.dialog.confirm"), strings.TrimSpace(ansi.Cut(buttonRow, left+2+lay.Confirm.X, left+2+lay.Confirm.X+lay.Confirm.Width)))
	require.Equal(t, i18n.T("core.dialog.cancel"), strings.TrimSpace(ansi.Cut(buttonRow, left+2+lay.Cancel.X, left+2+lay.Cancel.X+lay.Cancel.Width)))

	hitConfirm, hitCancel := lay.HitButton(confirmX, confirmY)
	require.True(t, hitConfirm)
	require.False(t, hitCancel)

	cancelX := left + 2 + lay.Cancel.X
	cancelY := top + 1 + lay.ButtonsTop + lay.Cancel.Y
	hitConfirm, hitCancel = lay.HitButton(cancelX, cancelY)
	require.False(t, hitConfirm)
	require.True(t, hitCancel)

	hintY := top + 1 + lay.HintTop
	hintStart := lay.InnerWidth - lipgloss.Width(common.FormatInlineHintRow(lay.Hints[0]))
	require.Greater(t, hintStart, 0)
	_, hitPadding := lay.HitHint(left+2, hintY)
	require.False(t, hitPadding)

	keyMsg, hitHint := lay.HitHint(left+2+hintStart, hintY)
	require.True(t, hitHint)
	require.Equal(t, tea.KeyEnter, keyMsg.Type)

	escOffset := 0
	if len(lay.Hints) > 0 && len(lay.Hints[0]) > 1 {
		escOffset = lipgloss.Width(lay.Hints[0][0].Key+" "+lay.Hints[0][0].Desc) + 3
	}
	escKey, hitEsc := lay.HitHint(left+2+hintStart+escOffset, hintY)
	require.True(t, hitEsc)
	require.Equal(t, tea.KeyEsc, escKey.Type)
}

func TestChoiceButtonsRightAlignedAndOrder(t *testing.T) {
	i18n.Init()
	t.Cleanup(func() { i18n.SetLanguageOverride("") })

	style := lipgloss.NewStyle().Bold(true)
	for _, lang := range []string{"zh-CN", "en-US"} {
		i18n.SetLanguageOverride(lang)
		confirmText := i18n.T("core.dialog.confirm")
		cancelText := i18n.T("core.dialog.cancel")

		// Wide: padded labels on one line, right-aligned with Cancel left and Confirm right.
		// Medium-narrow: trimmed labels on one line, still right-aligned.
		trimmedW := lipgloss.Width(cancelText) + 2 + lipgloss.Width(confirmText)
		for _, w := range []int{40, trimmedW} {
			rows, confirm, cancel := dialog.ChoiceButtons(w, style)
			require.Len(t, rows, 1)
			require.Equal(t, 0, cancel.Y)
			require.Equal(t, 0, confirm.Y)
			require.Less(t, cancel.X, confirm.X)
			require.Equal(t, w, confirm.X+confirm.Width)

			plain := ansi.Strip(rows[0])
			require.Equal(t, w, lipgloss.Width(plain))
			require.Equal(t, cancelText, strings.TrimSpace(ansi.Cut(plain, cancel.X, cancel.X+cancel.Width)))
			require.Equal(t, confirmText, strings.TrimSpace(ansi.Cut(plain, confirm.X, confirm.X+confirm.Width)))
		}

		// Ultra-narrow: stacked 2 lines, Cancel on row 0, Confirm on row 1, both right-aligned.
		rows, confirm, cancel := dialog.ChoiceButtons(10, style)
		require.Len(t, rows, 2)
		require.Equal(t, 0, cancel.Y)
		require.Equal(t, 1, confirm.Y)
		require.Equal(t, 10, cancel.X+cancel.Width)
		require.Equal(t, 10, confirm.X+confirm.Width)
		require.Equal(t, ansi.Truncate(cancelText, 10, ""), ansi.Strip(ansi.Cut(ansi.Strip(rows[0]), cancel.X, cancel.X+cancel.Width)))
		require.Equal(t, ansi.Truncate(confirmText, 10, ""), ansi.Strip(ansi.Cut(ansi.Strip(rows[1]), confirm.X, confirm.X+confirm.Width)))

		// Zero width should not panic and should return empty hitboxes.
		zeroRows, zeroConfirm, zeroCancel := dialog.ChoiceButtons(0, style)
		require.Len(t, zeroRows, 2)
		require.False(t, zeroConfirm.Contains(0, 1))
		require.False(t, zeroCancel.Contains(0, 0))
	}
}

func TestModalFooterTextAndWrappedHintsRightAligned(t *testing.T) {
	i18n.Init()

	const footerText = "Enter run · Esc close"
	layText := dialog.Modal(dialog.ModalSpec{
		Title:         "Footer Text",
		Body:          []string{"body"},
		FooterText:    footerText,
		MaxWidth:      60,
		Width:         80,
		Height:        20,
		ReserveBottom: 1,
	})
	left, top, right, bottom := layText.Dialog.Bounds()
	textLines := strings.Split(ansi.Strip(layText.Dialog.View()), "\n")
	footerInner := ansi.Cut(textLines[bottom-2], left+2, right-2)
	require.Equal(t, layText.InnerWidth, lipgloss.Width(footerInner))
	require.True(t, strings.HasPrefix(footerInner, " "))
	require.True(t, strings.HasSuffix(footerInner, footerText))

	hints := []common.InlineHelpHint{
		{Key: "Tab", Desc: "Switch Field", Action: "tab"},
		{Key: "Space", Desc: "Toggle Option", Action: "space"},
		{Key: "Enter", Desc: "Confirm Action", Action: "enter"},
		{Key: "Esc", Desc: "Cancel", Action: "esc"},
	}
	layHints := dialog.Modal(dialog.ModalSpec{
		Title:         "Wrapped Hints",
		Body:          []string{"body"},
		FooterHints:   hints,
		MaxWidth:      40,
		Width:         80,
		Height:        20,
		ReserveBottom: 1,
	})
	require.GreaterOrEqual(t, len(layHints.Hints), 2)

	left, top, right, _ = layHints.Dialog.Bounds()
	hintLines := strings.Split(ansi.Strip(layHints.Dialog.View()), "\n")
	for i, rowHints := range layHints.Hints {
		rowStart := layHints.InnerWidth - lipgloss.Width(common.FormatInlineHintRow(rowHints))
		rowInner := ansi.Cut(hintLines[top+1+layHints.HintTop+i], left+2, right-2)
		require.Equal(t, layHints.InnerWidth, lipgloss.Width(rowInner))
		if rowStart > 0 {
			require.Equal(t, strings.Repeat(" ", rowStart), ansi.Cut(rowInner, 0, rowStart))
			_, hitPad := layHints.HitHint(left+2, top+1+layHints.HintTop+i)
			require.False(t, hitPad)
		}
		firstKey, ok := rowHints[0].KeyMsg()
		require.True(t, ok)
		gotKey, hit := layHints.HitHint(left+2+rowStart, top+1+layHints.HintTop+i)
		require.True(t, hit)
		require.Equal(t, firstKey.Type, gotKey.Type)
	}
}

func TestFormatInputRowAdaptsToNarrowWidth(t *testing.T) {
	in := textinput.New()
	in.Placeholder = "https://example.com/generate_204"
	in.Width = 60

	for _, w := range []int{20, 40, 62} {
		line := dialog.FormatInputRow("URL", in, w, true)
		require.LessOrEqual(t, lipgloss.Width(ansi.Strip(line)), w)
	}

	lay := dialog.Modal(dialog.ModalSpec{
		Title:         "Narrow Modal",
		Body:          []string{dialog.FormatInputRow("Target", in, 20, true)},
		ShowButtons:   true,
		FooterText:    "Enter run · Esc close",
		Width:         28,
		Height:        12,
		ReserveBottom: 1,
	})
	for _, line := range strings.Split(ansi.Strip(lay.Dialog.View()), "\n") {
		require.LessOrEqual(t, lipgloss.Width(line), 28)
	}
}

func TestModalPreservesButtonsOnShortViewports(t *testing.T) {
	i18n.Init()
	t.Cleanup(func() { i18n.SetLanguageOverride("") })

	hints := []common.InlineHelpHint{
		{Key: "Enter/y", Desc: "confirm", Tone: common.InlineHelpToneDanger},
		{Key: "Esc/n", Desc: "cancel", Tone: common.InlineHelpToneWarning},
	}

	for _, lang := range []string{"zh-CN", "en-US"} {
		i18n.SetLanguageOverride(lang)
		for _, vp := range []struct{ width, height int }{{20, 5}, {24, 8}} {
			t.Run(lang, func(t *testing.T) {
				lay := dialog.Modal(dialog.ModalSpec{
					Title:         "Delete",
					Body:          []string{"target", "warning line", "hint line 1", "hint line 2"},
					ShowButtons:   true,
					FooterHints:   hints,
					MaxWidth:      58,
					Width:         vp.width,
					Height:        vp.height,
					ReserveBottom: 1,
				})
				plain := ansi.Strip(lay.Dialog.View())
				lines := strings.Split(plain, "\n")
				require.LessOrEqual(t, len(lines), vp.height-1)
				for _, line := range lines {
					require.LessOrEqual(t, lipgloss.Width(line), vp.width)
				}

				left, top, right, bottom := lay.Dialog.Bounds()
				require.GreaterOrEqual(t, lay.ButtonsTop, 0)
				require.Equal(t, -1, lay.HintTop)
				require.Nil(t, lay.Hints)

				for _, btn := range []struct {
					hit   dialog.ButtonHit
					label string
				}{
					{lay.Cancel, i18n.T("core.dialog.cancel")},
					{lay.Confirm, i18n.T("core.dialog.confirm")},
				} {
					bx := left + 2 + btn.hit.X
					by := top + 1 + lay.ButtonsTop + btn.hit.Y
					require.GreaterOrEqual(t, by, top+1)
					require.Less(t, by, bottom-1)
					require.LessOrEqual(t, bx+btn.hit.Width, right-2)
					require.Equal(t, btn.label, strings.TrimSpace(ansi.Cut(lines[by], bx, bx+btn.hit.Width)))
					hitConfirm, hitCancel := lay.HitButton(bx, by)
					require.Equal(t, btn.label == i18n.T("core.dialog.confirm"), hitConfirm)
					require.Equal(t, btn.label == i18n.T("core.dialog.cancel"), hitCancel)
				}
				_, hitHint := lay.HitHint(left+2, bottom-2)
				require.False(t, hitHint)
			})
		}
	}

	// Tight viewport omits the blank separator so both buttons and footer hints fit cleanly.
	tight := dialog.Modal(dialog.ModalSpec{
		Title:         "Tight",
		Body:          []string{"line 1", "line 2"},
		ShowButtons:   true,
		FooterHints:   hints,
		MaxWidth:      60,
		Width:         60,
		Height:        7,
		ReserveBottom: 1,
	})
	require.Equal(t, 2, tight.ButtonsTop)
	require.Equal(t, 3, tight.HintTop)
	require.Len(t, tight.Hints, 1)
	tightLines := strings.Split(ansi.Strip(tight.Dialog.View()), "\n")
	require.Len(t, tightLines, 6)

	left, top, _, _ := tight.Dialog.Bounds()
	confirmHit, cancelHit := tight.HitButton(left+2+tight.Confirm.X, top+1+tight.ButtonsTop+tight.Confirm.Y)
	require.True(t, confirmHit)
	require.False(t, cancelHit)
	hintStart := tight.InnerWidth - lipgloss.Width(common.FormatInlineHintRow(tight.Hints[0]))
	keyMsg, hitHint := tight.HitHint(left+2+hintStart, top+1+tight.HintTop)
	require.True(t, hitHint)
	require.Equal(t, tea.KeyEnter, keyMsg.Type)
}
