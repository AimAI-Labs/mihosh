package connections

import (
	"fmt"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type unlockQuickLayout struct {
	rows, columns                    common.ListWindow
	rowTop, splitX, actionX, actionW int
	nodeWidth, siteWidth             int
}

func (q unlockQuickView) popup(width, height int) (dialog.Dialog, unlockQuickLayout) {
	panelWidth := unlockPanelWidth(width)
	inner := panelWidth - 2*unlockGridInset
	height = max(1, height-1)
	palette := theme.Current()
	accent := lipgloss.NewStyle().Foreground(theme.Resolve(palette.Primary)).Bold(true)
	muted := common.MutedStyle()
	layout := unlockQuickLayout{rowTop: 3}
	status := ""
	switch {
	case q.status == "node_limit":
		status = fmt.Sprintf(quickUnlockStatus(q.status), service.MaxUnlockBatchNodes)
	case q.status != "":
		status = quickUnlockStatus(q.status)
	case q.loading:
		status = quickUnlockStatus("loading")
	}
	var lines []string
	if q.pane == unlockQuickResults {
		layout.rowTop++
		layout.actionX, layout.actionW = inner-3, 3
		progress := fmt.Sprintf("%d/%d", q.done, len(q.results))
		title := quickUnlockStatus("title") + " " + progress
		if lipgloss.Width(title) > layout.actionX-1 {
			title = progress
		}
		lines = append(lines, common.CardHeading(inner, accent.Render(title), accent.Render("← →")))
		layout.nodeWidth = min(30, max(4, inner/3))
		layout.siteWidth = min(17, inner-layout.nodeWidth)
		layout.columns = common.ResolveListWindow(len(q.columns), q.column, 0, (inner-layout.nodeWidth)/layout.siteWidth)
		if status == "" && len(q.rows) > 0 && len(q.columns) > 0 {
			result := q.results[q.cursor*len(q.columns)+q.column]
			key := string(result.Status)
			if key == "" {
				key = "pending"
			}
			resultLabel := i18n.T("conns.unlock." + key)
			if result.Region != "" {
				resultLabel += " [" + result.Region + "]"
			}
			status = q.sites[q.columns[q.column]] + " · " + resultLabel
		}
		lines = append(lines, muted.Render(status))
		header := unlockQuickCell(quickUnlockStatus("nodes"), layout.nodeWidth)
		for j := layout.columns.Start; j < layout.columns.End; j++ {
			label := unlockQuickCell(q.sites[q.columns[j]], layout.siteWidth)
			if j == q.column {
				label = accent.Render(label)
			}
			header += label
		}
		lines = append(lines, header)
		if available := height - layout.rowTop - 1; available > 0 {
			layout.rows = common.ResolveListWindow(len(q.rows), q.cursor, 0, available)
			for i := layout.rows.Start; i < layout.rows.End; i++ {
				line := unlockQuickCell(unlockNodeLabel(q.rows[i]), layout.nodeWidth)
				if i == q.cursor {
					line = accent.Render(line)
				}
				for j := layout.columns.Start; j < layout.columns.End; j++ {
					result := q.results[i*len(q.columns)+j]
					line += renderUnlockQuickResult(result, layout.siteWidth, i == q.cursor && j == q.column, palette)
				}
				lines = append(lines, line)
			}
		}
	} else {
		action := "↵ " + i18n.T("conns.unlock.run_one")
		if inner < lipgloss.Width(action)+14 {
			action = "↵"
		}
		layout.actionW = lipgloss.Width(action)
		layout.actionX = inner - layout.actionW
		layout.splitX = (layout.actionX - 1) / 2
		nodes := unlockQuickCell(fmt.Sprintf("%s %d", quickUnlockStatus("nodes"), q.nodeCount), layout.splitX)
		sites := unlockQuickCell(fmt.Sprintf("%s %d", quickUnlockStatus("sites"), q.siteCount), layout.actionX-layout.splitX)
		if q.pane == unlockQuickNodes {
			nodes = accent.Render(nodes)
		} else {
			sites = accent.Render(sites)
		}
		lines = append(lines, nodes+sites+accent.Render(action), muted.Render(status))
		if available := height - layout.rowTop - 1; available > 0 {
			selection := q.selected()
			layout.rows = common.ResolveListWindow(len(selection), q.cursor, 0, available)
			for i := layout.rows.Start; i < layout.rows.End; i++ {
				marker := "○ "
				if selection[i] {
					marker = "✓ "
				}
				var label string
				if q.pane == unlockQuickNodes {
					label = unlockNodeLabel(q.nodes[i])
				} else {
					label = q.sites[i]
				}
				line := marker + label
				if i == q.cursor {
					line = accent.Render(line)
				}
				lines = append(lines, line)
			}
		}
	}
	lines = lines[:min(len(lines), max(1, height-2))]
	panel := common.RenderCard(panelWidth, palette.Primary, lines)
	return dialog.New(panel, width, height).Clipped(), layout
}

func unlockNodeLabel(node model.UnlockNode) string {
	label := node.Name
	if node.Provider != "" {
		label += " · " + node.Provider
	}
	return strings.Join(strings.Fields(ansi.Strip(label)), " ")
}

func unlockQuickCell(text string, width int) string {
	return common.PadString(ansi.Truncate(text, max(1, width-1), "…"), width)
}

func renderUnlockQuickResult(result model.UnlockResult, width int, focused bool, palette theme.Theme) string {
	symbol, color := "·", palette.Muted
	switch result.Status {
	case model.UnlockAvailable:
		symbol, color = "✓", palette.Success
	case model.UnlockRestricted:
		symbol, color = "×", palette.Danger
	case model.UnlockFailed:
		symbol, color = "!", palette.Danger
	case model.UnlockOriginals:
		symbol, color = "◐", palette.Warning
	case model.UnlockComingSoon:
		symbol, color = "◷", palette.Warning
	case model.UnlockInconclusive:
		symbol, color = "?", palette.Warning
	}
	if result.Region != "" {
		symbol += " " + result.Region
	}
	return lipgloss.NewStyle().Foreground(theme.Resolve(color)).Bold(focused).Underline(focused).Render(unlockQuickCell(symbol, width))
}

func (s State) clickQuickUnlock(x, y, width, height int) (State, tea.Cmd) {
	q := &s.unlock.quick
	popup, layout := q.popup(width, height)
	left, top, right, bottom := popup.Bounds()
	if x < left || x >= right || y < top || y >= bottom {
		s.closeUnlock()
		return s, nil
	}
	x, y = x-left-unlockGridInset, y-top
	if x < 0 || x >= right-left-2*unlockGridInset {
		return s, nil
	}
	if y == 1 && q.pane != unlockQuickResults {
		switch {
		case x >= layout.actionX:
			return s.startQuickUnlock()
		case x >= layout.splitX:
			q.selectPane(unlockQuickSites)
		default:
			q.selectPane(unlockQuickNodes)
		}
	}
	if q.pane == unlockQuickResults {
		if y == 1 && x >= layout.actionX {
			if x == layout.actionX {
				q.column = max(0, q.column-1)
			} else if x == layout.actionX+layout.actionW-1 {
				q.column = min(len(q.columns)-1, q.column+1)
			}
		} else if y >= layout.rowTop-1 && y < layout.rowTop+(layout.rows.End-layout.rows.Start) && x >= layout.nodeWidth {
			column := layout.columns.Start + (x-layout.nodeWidth)/layout.siteWidth
			if column < layout.columns.End {
				q.column = column
			}
		}
	}
	if i := layout.rows.Start + y - layout.rowTop; i >= layout.rows.Start && i < layout.rows.End {
		q.cursor = i
		if q.pane != unlockQuickResults {
			q.toggle()
		}
	}
	return s, nil
}

func (q unlockQuickView) helpHints() []common.InlineHelpHint {
	if q.pane == unlockQuickResults {
		back := "back"
		if q.running {
			back = "cancel"
		}
		return []common.InlineHelpHint{
			{Key: "↑↓←→", Desc: i18n.T("help.conns.hint_select")},
			{Key: "Esc", Desc: quickUnlockStatus(back)},
		}
	}
	hints := []common.InlineHelpHint{
		{Key: "↑↓", Desc: i18n.T("help.conns.hint_select")},
		{Key: "Tab", Desc: quickUnlockStatus("switch_list")},
		{Key: "Space", Desc: quickUnlockStatus("toggle")},
		{Key: "↵", Desc: i18n.T("conns.unlock.run_one")},
		{Key: "Esc", Desc: quickUnlockStatus("back")},
	}
	if q.pane == unlockQuickSites {
		hints = append(hints, common.InlineHelpHint{Key: "a", Desc: quickUnlockStatus("toggle_sites")})
	}
	return hints
}
