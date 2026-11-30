package connections

import (
	"context"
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
}
