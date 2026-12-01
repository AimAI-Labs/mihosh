package connections

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func TestUnlockQuickSelectionProgressAndCancellation(t *testing.T) {
	i18n.Init()
	s := State{unlock: unlockState{unlockView: unlockView{open: true}}}
	press := func(key tea.KeyMsg) tea.Cmd {
		var cmd tea.Cmd
		s, cmd = s.Update(key)
		return cmd
	}
	require.NotNil(t, press(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}}))
	s, _ = s.Update(messages.UnlockBatchNodesMsg{Context: s.unlock.quick.ctx, Nodes: []model.UnlockNode{
		{Name: "东京 A"}, {Name: "New York B", Provider: "provider"}, {Name: "Other"},
	}})
	require.Nil(t, press(tea.KeyMsg{Type: tea.KeyEnter}))
	require.Equal(t, "select_required", s.unlock.quick.status)
	press(tea.KeyMsg{Type: tea.KeySpace})
	popup, layout := s.unlock.quick.popup(60, 16)
	left, top, _, _ := popup.Bounds()
	s, _ = s.clickUnlock(left+unlockGridInset, top+layout.rowTop+1, 60, 16)
	require.Equal(t, 2, s.unlock.quick.nodeCount)
	press(tea.KeyMsg{Type: tea.KeyTab})
	press(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	press(tea.KeyMsg{Type: tea.KeySpace})
	press(tea.KeyMsg{Type: tea.KeyDown})
	press(tea.KeyMsg{Type: tea.KeySpace})
	require.NotNil(t, press(tea.KeyMsg{Type: tea.KeyEnter}))
	require.Equal(t, []int{0, 1}, s.unlock.quick.columns)
	require.Equal(t, 4, len(s.unlock.quick.results))
	ctx := s.unlock.quick.ctx
	var commands tea.Cmd
	s, commands = s.Update(messages.UnlockBatchReadyMsg{Context: ctx, Proxies: []string{"proxy-0", "proxy-1"}})
	require.NotNil(t, commands)
	require.True(t, s.unlock.quick.batch.Active())
	finished := commands().(tea.BatchMsg)[1]().(messages.UnlockTestMsg)
	finished.Result = model.UnlockResult{Status: model.UnlockAvailable, Region: "JP"}
	s, _ = s.Update(finished)
	require.Equal(t, 1, s.unlock.quick.done)
	require.Equal(t, finished.Result, s.unlock.quick.results[1])
	press(tea.KeyMsg{Type: tea.KeyEsc})
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	require.False(t, s.unlock.quick.batch.Active())
	s, commands = s.Update(messages.UnlockBatchReadyMsg{Context: ctx, Proxies: []string{"late-0", "late-1"}})
	require.Nil(t, commands)
	require.Equal(t, "canceled", s.unlock.quick.status)
	s, _ = s.Update(finished)
	require.Equal(t, 1, s.unlock.quick.done)
	press(tea.KeyMsg{Type: tea.KeyEsc})
	require.Equal(t, unlockQuickNodes, s.unlock.quick.pane)
	require.Equal(t, 2, s.unlock.quick.nodeCount)
}

func TestUnlockQuickWideSelectionMouseAndCompactTabsPreserveFocus(t *testing.T) {
	i18n.Init()
	t.Cleanup(func() { i18n.SetLanguageOverride("") })
	for _, language := range []string{"en-US", "zh-CN"} {
		t.Run(language, func(t *testing.T) {
			i18n.SetLanguageOverride(language)
			s := State{unlock: unlockState{unlockView: unlockView{open: true}}}
			s, _ = s.openQuickUnlock()
			nodes := make([]model.UnlockNode, 24)
			for i := range nodes {
				nodes[i].Name = fmt.Sprintf("测试节点 %02d", i)
			}
			s = s.applyQuickNodes(messages.UnlockBatchNodesMsg{Context: s.unlock.quick.ctx, Nodes: nodes})
			const width, height = 92, 12
			popup, layout := s.unlock.quick.popup(width, height)
			left, top, _, _ := popup.Bounds()
			view := ansi.Strip(popup.View())
			require.Len(t, layout.lists, 2)
			require.Contains(t, view, nodes[0].Name)
			require.Contains(t, view, "Bilibili (CN)")
			require.Contains(t, view, quickUnlockStatus("run"))
			s, _ = s.clickUnlock(left+unlockGridInset+layout.bulkX, top+1, width, height)
			require.Zero(t, s.unlock.quick.siteCount)
			require.Equal(t, unlockQuickSites, s.unlock.quick.pane)

			x := left + unlockGridInset + layout.lists[0].x
			y := top + layout.rowTop
			s, _ = s.HandleMouseScroll(false, x, y, width, height)
			require.Equal(t, unlockQuickNodes, s.unlock.quick.pane)
			require.Equal(t, 1, s.unlock.quick.cursor)
			s, _ = s.clickUnlock(x, y+1, width, height)
			require.True(t, s.unlock.quick.selectedNodes[1])
			s, _ = s.clickUnlock(left+unlockGridInset+layout.lists[1].x, y+2, width, height)
			require.True(t, s.unlock.quick.selectedSites[2])
			require.Equal(t, 2, s.unlock.quick.cursor)

			compact, compactLayout := s.unlock.quick.popup(40, height)
			require.Len(t, compactLayout.lists, 1)
			require.Contains(t, ansi.Strip(compact.View()), "ChatGPT Web")
			s, _ = s.Update(tea.KeyMsg{Type: tea.KeyTab})
			require.Equal(t, 1, s.unlock.quick.cursor)
			s, _ = s.Update(tea.KeyMsg{Type: tea.KeyTab})
			require.Equal(t, 2, s.unlock.quick.cursor)
		})
	}
}

func TestUnlockQuickClickKeepsScrolledNodesInPlace(t *testing.T) {
	i18n.Init()
	for _, width := range []int{40, 92} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			const height = 12
			s := State{unlock: unlockState{unlockView: unlockView{open: true}}}
			s, _ = s.Update(messages.PageResizeMsg{Width: width, Height: height})
			s, _ = s.openQuickUnlock()
			nodes := make([]model.UnlockNode, 24)
			for i := range nodes {
				nodes[i].Name = fmt.Sprintf("节点 %02d", i)
			}
			s = s.applyQuickNodes(messages.UnlockBatchNodesMsg{Context: s.unlock.quick.ctx, Nodes: nodes})
			popup, layout := s.unlock.quick.popup(width, height)
			left, top, _, _ := popup.Bounds()
			x, y := left+unlockGridInset, top+layout.rowTop
			for range 12 {
				s, _ = s.Update(messages.PageMouseScrollMsg{X: x, Y: y, Width: width, Height: height})
			}
			_, layout = s.unlock.quick.popup(width, height)
			before := layout.lists[0].rows
			require.Positive(t, before.Start)

			for _, row := range []int{1, 0} {
				s, _ = s.Update(messages.PageMouseClickMsg{X: x, Y: y + row, Width: width, Height: height})
				_, layout = s.unlock.quick.popup(width, height)
				after := layout.lists[0].rows
				require.Equal(t, before.Start+row, after.Selected)
				require.True(t, s.unlock.quick.selectedNodes[after.Selected])
				require.Equal(t, before.Start, after.Start)
				require.Equal(t, before.End, after.End)
			}

			s, _ = s.Update(tea.KeyMsg{Type: tea.KeyUp})
			_, layout = s.unlock.quick.popup(width, height)
			require.Equal(t, before.Start-1, layout.lists[0].rows.Start)
		})
	}
}

func TestUnlockQuickMatrixFitsAndScrollsToSelectedWebsite(t *testing.T) {
	i18n.Init()
	q := unlockQuickView{
		pane: unlockQuickResults, cursor: 1, column: 2, done: 6,
		rows:    []model.UnlockNode{{Name: "东京"}, {Name: "香港"}},
		columns: []int{0, 1, 2}, sites: []string{"Netflix", "Hulu", "Spotify"},
		results: []model.UnlockResult{{Status: model.UnlockRestricted}, {}, {}, {}, {}, {Status: model.UnlockAvailable, Region: "JP"}},
	}
	for _, width := range []int{14, 38, 100} {
		popup, layout := q.popup(width, 10)
		require.Greater(t, layout.columns.End, q.column)
		require.LessOrEqual(t, layout.columns.Start, q.column)
		rendered := ansi.Strip(popup.Overlay("", true))
		require.Contains(t, rendered, "✓")
		for _, line := range strings.Split(rendered, "\n") {
			require.LessOrEqual(t, lipgloss.Width(line), width)
		}
		if width >= 38 {
			require.Contains(t, rendered, "Spotify")
			require.Contains(t, rendered, "JP")
		}
	}
	q.status = "canceled"
	popup, layout := q.popup(100, 10)
	view := ansi.Strip(popup.View())
	require.Contains(t, view, quickUnlockStatus("canceled"))
	require.Contains(t, view, "Spotify · "+i18n.T("conns.unlock.available")+" [JP]")
	require.Equal(t, 0, layout.columns.Start)
	require.Equal(t, 3, layout.columns.End)

	s := State{unlock: unlockState{unlockView: unlockView{open: true}, quick: unlockQuickState{unlockQuickView: q}}}
	left, top, _, _ := popup.Bounds()
	x := left + unlockGridInset + layout.nodeWidth + 1
	s, _ = s.clickUnlock(x, top+layout.rowTop, 100, 10)
	require.Zero(t, s.unlock.quick.cursor)
	require.Zero(t, s.unlock.quick.column)
}
