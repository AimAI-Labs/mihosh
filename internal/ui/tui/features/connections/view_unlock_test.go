package connections

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
	"github.com/stretchr/testify/require"
)

func TestUnlockSelectionFrameAndRetryHit(t *testing.T) {
	i18n.Init()
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })
	palette := theme.Current()
	statusColors := []lipgloss.Color{palette.Success, palette.Danger}
	selFrame := lipgloss.DoubleBorder()
	unselectedFrame := theme.Frame()
	for _, viewport := range []struct {
		name                      string
		width, height, cardHeight int
	}{
		{name: "short", width: 80, height: 10, cardHeight: 5},
		{name: "narrow", width: 14, height: 24, cardHeight: 5},
		{name: "full", width: 80, height: 24, cardHeight: 5},
	} {
		t.Run(viewport.name, func(t *testing.T) {
			width, height := viewport.width, viewport.height
			view := unlockView{open: true, items: []unlockItem{
				{name: "Netflix", result: model.UnlockResult{Status: model.UnlockAvailable}},
				{name: "Spotify", result: model.UnlockResult{Status: model.UnlockRestricted}},
			}}
			for index := range view.items {
				view.cursor = index
				popup, layout := view.popup(width, height)
				require.Equal(t, viewport.cardHeight, layout.grid.CardHeight)
				rendered := popup.Overlay("", true)
				screen := ansi.Strip(rendered)
				require.NotContains(t, screen, common.SymbolSelectActive)
				require.NotContains(t, rendered, "48;2;")
				require.False(t, strings.ContainsAny(screen, "▄▀▐▌▁▔▕▏"), "block glyphs should not appear in selection frame")
				rows := strings.Split(screen, "\n")
				renderedRows := strings.Split(rendered, "\n")
				left, top, _, _ := popup.Bounds()
				x, y, cardWidth := layout.grid.CardOrigin(index)
				x, y = x+left+unlockGridInset, y+top+unlockGridTop

				selTop := selFrame.TopLeft + strings.Repeat(selFrame.Top, cardWidth-2) + selFrame.TopRight
				selBottom := selFrame.BottomLeft + strings.Repeat(selFrame.Bottom, cardWidth-2) + selFrame.BottomRight
				require.Equal(t, selTop, ansi.Cut(rows[y], x, x+cardWidth))
				require.Equal(t, selBottom, ansi.Cut(rows[y+layout.grid.CardHeight-1], x, x+cardWidth))
				require.Contains(t, renderedRows[y],
					lipgloss.NewStyle().Foreground(theme.Resolve(palette.Primary)).Render(selTop))
				require.Contains(t, renderedRows[y+layout.grid.CardHeight-1],
					lipgloss.NewStyle().Foreground(theme.Resolve(palette.Primary)).Render(selBottom))
				for rowY := y + 1; rowY <= y+layout.grid.CardHeight-2; rowY++ {
					require.Equal(t, selFrame.Left, ansi.Cut(rows[rowY], x, x+1))
					require.Equal(t, selFrame.Right, ansi.Cut(rows[rowY], x+cardWidth-1, x+cardWidth))
				}

				statusText := i18n.T("conns.unlock." + string(view.items[index].result.Status))
				if cardWidth-4 >= lipgloss.Width(statusText) {
					require.Contains(t, renderedRows[y+2],
						lipgloss.NewStyle().Foreground(theme.Resolve(statusColors[index])).Render(statusText))
				}

				other := 1 - index
				ox, oy, ow := layout.grid.CardOrigin(other)
				ox, oy = ox+left+unlockGridInset, oy+top+unlockGridTop
				otherTop := unselectedFrame.TopLeft + strings.Repeat(unselectedFrame.Top, ow-2) + unselectedFrame.TopRight
				require.Equal(t, otherTop, ansi.Cut(rows[oy], ox, ox+ow))
				require.Contains(t, renderedRows[oy],
					lipgloss.NewStyle().Foreground(theme.Resolve(statusColors[other])).Render(otherTop))

				retryX, retryY := x+cardWidth-3, y+1
				require.Equal(t, "↻", ansi.Cut(rows[retryY], retryX, retryX+1))
				s := State{unlock: unlockState{unlockView: view}}
				_, cmd := s.clickUnlock(retryX, retryY, width, height)
				require.NotNil(t, cmd)
				require.Equal(t, i18n.T("conns.unlock.no_proxy"), cmd().(messages.NoticeMsg).Text)
			}
		})
	}

	t.Run("ultra_short", func(t *testing.T) {
		view := unlockView{open: true, cursor: 0, items: []unlockItem{
			{name: "Netflix", result: model.UnlockResult{Status: model.UnlockAvailable}},
		}}
		popup, layout := view.popup(80, 7)
		require.Equal(t, 2, layout.grid.CardHeight)
		rendered := popup.Overlay("", true)
		screen := ansi.Strip(rendered)
		require.False(t, strings.ContainsAny(screen, "╔╗╚╝═║"))
		require.Contains(t, rendered,
			lipgloss.NewStyle().Foreground(theme.Resolve(palette.Primary)).Bold(true).Render("Netflix"))
	})
}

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
	i18n.Init()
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
