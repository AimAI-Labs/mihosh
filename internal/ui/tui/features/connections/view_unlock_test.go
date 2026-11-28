package connections

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
	"github.com/stretchr/testify/require"
)

func TestUnlockMouseWheelMovesOneCardAtATime(t *testing.T) {
	const height = 10 // Only one card row fits, so crossing a row must scroll the grid.
	for _, width := range []int{38, 80, 120} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			s := State{unlock: unlockState{unlockView: unlockView{
				open: true,
				items: []unlockItem{
					{name: "A"}, {name: "B"}, {name: "C"}, {name: "D"},
					{name: "E"}, {name: "F"}, {name: "G"},
				},
			}}}
			scroll := func(up bool, want int) {
				t.Helper()
				popup, _ := s.unlock.popup(width, height)
				x, y, _, _ := popup.Bounds()
				next, cmd := s.Update(messages.PageMouseScrollMsg{
					Up: up, X: x + unlockGridInset, Y: y + unlockGridTop, Width: width, Height: height,
				})
				s = next
				require.Nil(t, cmd)
				require.Equal(t, want, s.unlock.cursor)
				_, layout := s.unlock.popup(width, height)
				require.GreaterOrEqual(t, want, layout.grid.Window.Start)
				require.Less(t, want, layout.grid.Window.End)
			}
			scroll(true, 0)
			last := len(s.unlock.items) - 1
			for want := 1; want <= last; want++ {
				scroll(false, want)
			}
			scroll(false, last)
			for want := last - 1; want >= 0; want-- {
				scroll(true, want)
			}
		})
	}
}

func TestUnlockCardsFitNarrowAndWideViews(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })

	timestamp := time.Date(2026, 6, 1, 20, 30, 15, 0, time.Local)
	view := unlockView{items: []unlockItem{
		{name: "Netflix", result: model.UnlockResult{Status: model.UnlockAvailable, Region: "JP", CheckedAt: timestamp}},
		{name: "Spotify"},
		{name: "YouTube Premium"},
	}}
	frame := theme.Frame()
	for _, viewport := range []struct{ width, height, columns int }{{20, 5, 0}, {38, 24, 1}, {80, 24, 2}, {120, 24, 3}} {
		popup, layout := view.popup(viewport.width, viewport.height)
		require.Len(t, layout.grid.Widths, viewport.columns)
		rendered := popup.Overlay("", true)
		require.Contains(t, rendered, "38;2;")
		require.NotContains(t, rendered, "48;2;")
		screen := ansi.Strip(rendered)
		if viewport.columns > 0 {
			require.Contains(t, screen, i18n.T("conns.unlock.available"))
			require.Contains(t, screen, "[JP]")
			require.Contains(t, screen, "2026-06-01 20:30:15")
		}
		rows := strings.Split(screen, "\n")
		left, top, right, bottom := popup.Bounds()
		require.True(t, strings.HasPrefix(ansi.Cut(rows[top], left, right), frame.TopLeft))
		require.True(t, strings.HasSuffix(ansi.Cut(rows[bottom-1], left, right), frame.BottomRight))
		for y := top + 1; y < bottom-1; y++ {
			line := ansi.Cut(rows[y], left, right)
			require.True(t, strings.HasPrefix(line, frame.Left), line)
			require.True(t, strings.HasSuffix(line, frame.Right), line)
		}
		for _, row := range rows {
			require.LessOrEqual(t, lipgloss.Width(row), viewport.width)
		}
	}
}
