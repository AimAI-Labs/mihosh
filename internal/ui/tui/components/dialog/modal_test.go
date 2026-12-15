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
	hitConfirm, hitCancel := lay.HitButton(confirmX, confirmY)
	require.True(t, hitConfirm)
	require.False(t, hitCancel)

	cancelX := left + 2 + lay.Cancel.X
	cancelY := top + 1 + lay.ButtonsTop + lay.Cancel.Y
	hitConfirm, hitCancel = lay.HitButton(cancelX, cancelY)
	require.False(t, hitConfirm)
	require.True(t, hitCancel)

	hintY := top + 1 + lay.HintTop
	keyMsg, hitHint := lay.HitHint(left+2, hintY)
	require.True(t, hitHint)
	require.Equal(t, tea.KeyEnter, keyMsg.Type)

	escStart := 0
	if len(lay.Hints) > 0 && len(lay.Hints[0]) > 1 {
		escStart = lipgloss.Width(lay.Hints[0][0].Key+" "+lay.Hints[0][0].Desc) + 3
	}
	escKey, hitEsc := lay.HitHint(left+2+escStart, hintY)
	require.True(t, hitEsc)
	require.Equal(t, tea.KeyEsc, escKey.Type)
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
