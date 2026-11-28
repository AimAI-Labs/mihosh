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
