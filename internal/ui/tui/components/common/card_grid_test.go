package common

import (
	"strings"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
	"github.com/stretchr/testify/require"
)

func TestCardRestoresThemeForegroundAfterColoredSpan(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })

	palette := theme.Current()
	label := lipgloss.NewStyle().Foreground(theme.Resolve(palette.Success)).Render("Ready")
	card := RenderCard(32, palette.Border, []string{label + " text"})
	reset := ansi.SGR(0)
	bodyStyle := lipgloss.NewStyle().Foreground(theme.Resolve(palette.Foreground))
	prefix := strings.TrimSuffix(bodyStyle.Render(""), reset)
	require.NotEmpty(t, prefix)
	require.Contains(t, card, label+prefix+" text")
	require.NotContains(t, card, "48;2;")
	require.Equal(t, 32, lipgloss.Width(card))
}

func TestRenderCardWithBorderUsesCustomFrame(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })

	palette := theme.Current()
	label := lipgloss.NewStyle().Foreground(theme.Resolve(palette.Success)).Render("Ready")
	card := RenderCardWithBorder(32, lipgloss.DoubleBorder(), palette.Primary, []string{label + " text"})
	reset := ansi.SGR(0)
	bodyStyle := lipgloss.NewStyle().Foreground(theme.Resolve(palette.Foreground))
	prefix := strings.TrimSuffix(bodyStyle.Render(""), reset)
	require.NotEmpty(t, prefix)
	require.Contains(t, card, label+prefix+" text")
	require.NotContains(t, card, "48;2;")
	require.Equal(t, 32, lipgloss.Width(card))

	lines := strings.Split(ansi.Strip(card), "\n")
	require.GreaterOrEqual(t, len(lines), 3)
	require.True(t, strings.HasPrefix(lines[0], "╔") && strings.HasSuffix(lines[0], "╗"))
	require.True(t, strings.HasPrefix(lines[len(lines)-1], "╚") && strings.HasSuffix(lines[len(lines)-1], "╝"))
}

func TestRenderCardWithFlowingBorderMovesClockwiseAndKeepsDimensions(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })

	palette := theme.Current()
	rows := []string{"row-1", "row-2", "row-3", "row-4"}

	renderPlain := func(frame int) (string, []string) {
		raw := RenderCardWithFlowingBorder(20, lipgloss.RoundedBorder(), palette.Border, rows, frame)
		require.NotContains(t, raw, "48;2;")
		require.Contains(t, raw, "row-1")
		lines := strings.Split(ansi.Strip(raw), "\n")
		require.Len(t, lines, 6)
		for _, line := range lines {
			require.Equal(t, 20, DisplayWidth(line))
		}
		return raw, lines
	}

	// Perimeter of 20x6 is 48 with step 2.
	// Top edge moves left-to-right (frame 1 -> frame 4).
	raw1, lines1 := renderPlain(1)
	raw4, lines4 := renderPlain(4)
	require.NotEqual(t, raw1, raw4)
	top1 := strings.Index(lines1[0], "━")
	top4 := strings.Index(lines4[0], "━")
	require.NotEqual(t, -1, top1)
	require.Greater(t, top4, top1)

	// Right edge highlights around frame 11 (head=22).
	_, linesRight := renderPlain(11)
	require.True(t, strings.HasSuffix(linesRight[2], "┃"))

	// Bottom edge moves right-to-left (frame 14 -> frame 17).
	_, linesB14 := renderPlain(14)
	_, linesB17 := renderPlain(17)
	bot14 := strings.Index(linesB14[5], "━")
	bot17 := strings.Index(linesB17[5], "━")
	require.NotEqual(t, -1, bot14)
	require.NotEqual(t, -1, bot17)
	require.Less(t, bot17, bot14)

	// Left edge moves bottom-to-top (frame 22 -> frame 24).
	_, linesL22 := renderPlain(22)
	_, linesL24 := renderPlain(24)
	require.True(t, strings.HasPrefix(linesL22[4], "┃"))
	require.True(t, strings.HasPrefix(linesL24[1], "┃"))
	require.True(t, strings.HasPrefix(linesL24[4], "│"))

	// DoubleBorder preserves box corners and dimensions while animating colors.
	dbl0 := RenderCardWithFlowingBorder(20, lipgloss.DoubleBorder(), palette.Primary, rows, 0)
	dbl6 := RenderCardWithFlowingBorder(20, lipgloss.DoubleBorder(), palette.Primary, rows, 6)
	require.NotEqual(t, dbl0, dbl6)
	require.NotContains(t, dbl0, "48;2;")
	dblLines := strings.Split(ansi.Strip(dbl0), "\n")
	require.Len(t, dblLines, 6)
	require.True(t, strings.HasPrefix(dblLines[0], "╔") && strings.HasSuffix(dblLines[0], "╗"))
	require.True(t, strings.HasPrefix(dblLines[5], "╚") && strings.HasSuffix(dblLines[5], "╝"))
}
