package connections

import (
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/connections/components"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type connectionDetailLayout struct {
	content string
	detail  components.ConnectionDetailLayout
	detailY int
	tabs    [2][2]int
}

func (l connectionDetailLayout) tabAt(x, y int) int {
	if y == l.detailY-1 {
		for tab, bounds := range l.tabs {
			if x >= bounds[0] && x < bounds[1] {
				return tab
			}
		}
	}
	return -1
}

func detailShowsModeSwitch(height int) bool {
	// Reserve one row for the tabs or gap, three for the panel, and one for help.
	return height >= connectionsModeSwitchHeight+5
}

func layoutConnectionDetail(state PageState) connectionDetailLayout {
	var layout connectionDetailLayout
	var rows []string
	if detailShowsModeSwitch(state.Height) {
		modeSwitch := RenderConnModeSwitchComponent(state.ViewMode, state.Width, state.InlineMode, state.Paused, state.PausedUpdates)
		rows = append(rows, modeSwitch)
		layout.detailY = lipgloss.Height(modeSwitch)
	}
	if state.Width < components.ConnectionDetailWideWidth {
		tabs := make([]string, len(layout.tabs))
		x := 0
		for tab, label := range []string{i18n.T("conns.detail.tab_overview"), "JSON"} {
			style := common.TabInactiveStyle()
			if state.DetailFocusPanel == tab {
				style = common.TabActiveStyle()
			}
			tabs[tab] = style.Render(label)
			end := x + lipgloss.Width(tabs[tab])
			layout.tabs[tab] = [2]int{x, min(end, state.Width)}
			x = end + 1
		}
		rows = append(rows, ansi.Truncate(strings.Join(tabs, common.MutedStyle().Render("│")), state.Width, ""))
		layout.detailY++
	} else if len(rows) > 0 {
		rows = append(rows, "")
		layout.detailY++
	}
	height := state.Height - layout.detailY - 1
	layout.detail = components.LayoutConnectionDetailImmersive(
		state.SelectedConnection, state.detailGeo, state.Width, height,
		state.DetailLeftScroll, state.DetailRightScroll, state.DetailFocusPanel,
		state.detailJSON, state.detailDuration, state.detailSelection,
	)
	rows = append(rows, layout.detail.Content, "")
	layout.content = lipgloss.JoinVertical(lipgloss.Left, rows...)
	return layout
}
