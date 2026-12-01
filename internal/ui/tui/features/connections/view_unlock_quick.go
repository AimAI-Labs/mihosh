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

type unlockQuickList struct {
	pane unlockQuickPane
	x, w int
	rows common.ListWindow
}

type unlockQuickLayout struct {
	rows, columns        common.ListWindow
	lists                []unlockQuickList
	rowTop, tabSplit     int
	runX, bulkX, bulkEnd int
	prevX, nextX         int
	nodeWidth, siteWidth int
}

const unlockQuickSelectionTop = 3

func unlockQuickSelectionCapacity(dialogHeight int) int {
	return max(0, dialogHeight-unlockQuickSelectionTop-1)
}

func (q unlockQuickView) popup(width, height int) (dialog.Dialog, unlockQuickLayout) {
	panelWidth := dialog.PanelWidth(width, 132)
	inner := panelWidth - 2*unlockGridInset
	height = max(1, height-1)
	var rows []string
	var layout unlockQuickLayout
	title := quickUnlockStatus("title")
	if q.pane == unlockQuickResults {
		title = quickUnlockStatus("results")
		rows, layout = q.resultRows(inner, height)
	} else {
		rows, layout = q.selectionRows(inner, height)
	}
	rows = rows[:min(len(rows), max(1, height-2))]
	return dialog.Panel(title, strings.Join(rows, "\n"), panelWidth, width, height), layout
}

func (q unlockQuickView) selectionRows(width, height int) ([]string, unlockQuickLayout) {
	accent := lipgloss.NewStyle().Foreground(theme.Resolve(common.Primary())).Bold(true)
	muted := common.MutedStyle()
	layout := unlockQuickLayout{rowTop: unlockQuickSelectionTop, tabSplit: width / 2, bulkX: -1}
	wide := width >= 66
	if wide {
		layout.tabSplit = width * 54 / 100
		layout.lists = []unlockQuickList{
			{pane: unlockQuickNodes, w: layout.tabSplit - 1},
			{pane: unlockQuickSites, x: layout.tabSplit + 2, w: width - layout.tabSplit - 2},
		}
	} else {
		layout.lists = []unlockQuickList{{pane: q.pane, w: width}}
	}

	run := "↵ " + quickUnlockStatus("run")
	if width < 32 {
		run = "↵"
	}
	runStyle := accent
	if q.loading || q.nodeCount == 0 || q.siteCount == 0 {
		runStyle = muted
	}
	layout.runX = width - lipgloss.Width(run)
	actions := runStyle.Render(run)
	if wide || q.pane == unlockQuickSites {
		bulk := quickUnlockStatus("select_sites")
		if q.siteCount == len(q.sites) {
			bulk = quickUnlockStatus("clear_sites")
		}
		if lipgloss.Width(bulk)+2 >= layout.runX {
			bulk = "a"
		}
		layout.bulkEnd = layout.runX - 2
		layout.bulkX = layout.bulkEnd - lipgloss.Width(bulk)
		if layout.bulkX >= 0 {
			actions = accent.Render(bulk) + "  " + actions
		}
	}

	nodeLabel := fmt.Sprintf("%s %d/%d", quickUnlockStatus("nodes"), q.nodeCount, min(len(q.nodes), service.MaxUnlockBatchNodes))
	siteLabel := fmt.Sprintf("%s %d/%d", quickUnlockStatus("sites"), q.siteCount, len(q.sites))
	if layout.tabSplit < lipgloss.Width(nodeLabel) || width-layout.tabSplit < lipgloss.Width(siteLabel) {
		nodeLabel = fmt.Sprintf("%s %d", quickUnlockStatus("nodes"), q.nodeCount)
		siteLabel = fmt.Sprintf("%s %d", quickUnlockStatus("sites"), q.siteCount)
	}
	nodeTab, siteTab := muted, muted
	if q.pane == unlockQuickNodes {
		nodeTab = accent
		nodeLabel = "▸ " + nodeLabel
	} else {
		siteTab = accent
		siteLabel = "▸ " + siteLabel
	}
	gap := ""
	if wide {
		gap = muted.Render(" │ ")
	}
	nodeTabWidth := layout.tabSplit
	if wide {
		nodeTabWidth = layout.lists[0].w
	}
	heading := nodeTab.Render(unlockQuickCell(nodeLabel, nodeTabWidth)) + gap +
		siteTab.Render(unlockQuickCell(siteLabel, width-nodeTabWidth-lipgloss.Width(gap)))
	control := common.CardHeading(width, muted.Render(q.statusText()), actions)
	rows := []string{control, heading}
	available := unlockQuickSelectionCapacity(height)
	if available == 0 {
		return rows, layout
	}
	left := q.selectionList(&layout.lists[0], available)
	if wide {
		right := q.selectionList(&layout.lists[1], available)
		for i := 0; i < max(len(left), len(right)); i++ {
			rows = append(rows, common.PadString(quickLine(left, i), layout.lists[0].w)+gap+quickLine(right, i))
		}
	} else {
		rows = append(rows, left...)
	}
	return rows, layout
}

func (q unlockQuickView) selectionList(list *unlockQuickList, available int) []string {
	selected := q.selected(list.pane)
	list.rows = q.selectionWindow(list.pane, available)
	focused := q.pane == list.pane
	highlight := common.HighlightStyle().Bold(true)
	checked := common.SuccessStyle()
	width := list.w
	scrollbar := common.BuildVerticalScrollbar(list.rows.End-list.rows.Start, len(selected), list.rows.Start, focused)
	bar := strings.Split(scrollbar, "\n")
	if scrollbar != "" {
		width--
	}
	if len(selected) == 0 && list.pane == unlockQuickNodes && !q.loading && q.status == "" {
		return []string{common.MutedStyle().Render(quickUnlockStatus("no_nodes"))}
	}
	rows := make([]string, 0, list.rows.End-list.rows.Start)
	for i := list.rows.Start; i < list.rows.End; i++ {
		marker := "○ "
		if selected[i] {
			marker = "✓ "
		}
		var label string
		if list.pane == unlockQuickNodes {
			label = unlockNodeLabel(q.nodes[i])
		} else {
			label = q.sites[i]
		}
		row := unlockQuickCell(marker+label, width)
		if focused && i == list.rows.Selected {
			row = highlight.Render(row)
		} else if selected[i] {
			row = checked.Render(marker) + unlockQuickCell(label, width-2)
		}
		rows = append(rows, row+quickLine(bar, i-list.rows.Start))
	}
	return rows
}

func (q unlockQuickView) selectionWindow(pane unlockQuickPane, capacity int) common.ListWindow {
	total := len(q.selected(pane))
	start := min(q.selectionScroll[pane], max(0, total-capacity))
	return common.ResolveListWindow(total, q.cursorFor(pane), start, capacity)
}

func quickLine(lines []string, i int) string {
	if i < len(lines) {
		return lines[i]
	}
	return ""
}

func (q unlockQuickView) statusText() string {
	switch {
	case q.status == "node_limit":
		return fmt.Sprintf(quickUnlockStatus(q.status), service.MaxUnlockBatchNodes)
	case q.status != "":
		return quickUnlockStatus(q.status)
	case q.loading:
		return quickUnlockStatus("loading")
	default:
		return ""
	}
}

func (q unlockQuickView) resultRows(width, height int) ([]string, unlockQuickLayout) {
	accent := lipgloss.NewStyle().Foreground(theme.Resolve(common.Primary())).Bold(true)
	muted := common.MutedStyle()
	layout := unlockQuickLayout{rowTop: 4, prevX: -1, nextX: -1}
	progress := fmt.Sprintf("%d/%d", q.done, len(q.results))
	if status := q.statusText(); status != "" {
		progress += "  " + status
	} else if q.running {
		progress += "  " + i18n.T("conns.unlock.checking")
	}
	pager := fmt.Sprintf("‹ %d/%d ›", q.column+1, len(q.columns))
	if width < lipgloss.Width(pager)+5 {
		pager = "‹ ›"
	}
	layout.prevX, layout.nextX = width-lipgloss.Width(pager), width-1
	rows := []string{common.CardHeading(width, muted.Render(progress), accent.Render(pager))}
	if height >= 7 && len(q.rows) > 0 && len(q.columns) > 0 {
		result := q.results[q.cursor*len(q.columns)+q.column]
		key := string(result.Status)
		if key == "" {
			key = "pending"
		}
		state := i18n.T("conns.unlock." + key)
		if result.Region != "" {
			state += " [" + result.Region + "]"
		}
		detail := q.sites[q.columns[q.column]] + " · " + state
		if width >= lipgloss.Width(detail)+10 {
			detail += "  │  " + unlockNodeLabel(q.rows[q.cursor])
		}
		rows = append(rows, detail)
	} else {
		layout.rowTop--
	}

	layout.nodeWidth = min(28, max(3, width/4))
	gap := muted.Render("│")
	room := max(1, width-layout.nodeWidth-1)
	cols := max(1, room/14)
	layout.siteWidth = room / cols
	layout.columns = common.ResolveListWindow(len(q.columns), q.column, 0, cols)
	header := unlockQuickCell(quickUnlockStatus("nodes"), layout.nodeWidth) + gap
	for j := layout.columns.Start; j < layout.columns.End; j++ {
		label := unlockQuickCell(" "+q.sites[q.columns[j]], layout.siteWidth)
		if j == q.column {
			label = accent.Render(label)
		}
		header += label
	}
	rows = append(rows, header)
	available := max(0, height-layout.rowTop-1)
	if available == 0 {
		return rows, layout
	}
	layout.rows = common.ResolveListWindow(len(q.rows), q.cursor, 0, available)
	palette := theme.Current()
	for i := layout.rows.Start; i < layout.rows.End; i++ {
		line := unlockQuickCell(unlockNodeLabel(q.rows[i]), layout.nodeWidth)
		if i == q.cursor {
			line = accent.Render(line)
		}
		line += gap
		for j := layout.columns.Start; j < layout.columns.End; j++ {
			result := q.results[i*len(q.columns)+j]
			line += renderUnlockQuickResult(result, layout.siteWidth, i == q.cursor && j == q.column, palette)
		}
		rows = append(rows, line)
	}
	return rows, layout
}

func unlockNodeLabel(node model.UnlockNode) string {
	label := node.Name
	if node.Provider != "" {
		label += " · " + node.Provider
	}
	return strings.Join(strings.Fields(ansi.Strip(label)), " ")
}

func unlockQuickCell(text string, width int) string {
	if width <= 0 {
		return ""
	}
	return common.PadString(ansi.Truncate(text, width, "…"), width)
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
	} else if result.Status != "" && width >= 12 {
		symbol += " " + i18n.T("conns.unlock."+string(result.Status))
	}
	if width > 5 {
		symbol = " " + symbol
	}
	style := lipgloss.NewStyle().Foreground(theme.Resolve(color)).Bold(focused)
	if focused {
		style = style.Background(theme.Resolve(palette.Selected)).Underline(true)
	}
	return style.Render(unlockQuickCell(symbol, width))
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
	if x < 0 || x >= right-left-2*unlockGridInset || y == 0 || y >= bottom-top-1 {
		return s, nil
	}
	if q.pane != unlockQuickResults {
		switch {
		case y == 1 && x >= layout.runX:
			return s.startQuickUnlock()
		case y == 1 && x >= layout.bulkX && x < layout.bulkEnd:
			q.selectPane(unlockQuickSites)
			q.toggleAllSites()
		case y == 2 && x < layout.tabSplit:
			q.selectPane(unlockQuickNodes)
		case y == 2:
			q.selectPane(unlockQuickSites)
		case y >= layout.rowTop:
			for _, list := range layout.lists {
				i := list.rows.Start + y - layout.rowTop
				if x >= list.x && x < list.x+list.w && i < list.rows.End {
					q.selectPane(list.pane)
					q.selectionScroll[list.pane] = list.rows.Start
					q.cursor = i
					q.toggle()
					break
				}
			}
		}
		return s, nil
	}

	switch {
	case y == 1 && x == layout.prevX:
		q.column = max(0, q.column-1)
	case y == 1 && x == layout.nextX:
		q.column = min(len(q.columns)-1, q.column+1)
	case y >= layout.rowTop-1 && y < layout.rowTop+layout.rows.End-layout.rows.Start:
		if x > layout.nodeWidth {
			column := layout.columns.Start + (x-layout.nodeWidth-1)/layout.siteWidth
			if column < layout.columns.End {
				q.column = column
			}
		}
		if y >= layout.rowTop {
			q.cursor = layout.rows.Start + y - layout.rowTop
		}
	}
	return s, nil
}

func (q *unlockQuickState) scroll(delta, x, y, width, height int) {
	popup, layout := q.popup(width, height)
	left, top, right, bottom := popup.Bounds()
	if x < left || x >= right || y < top+layout.rowTop || y >= bottom-1 {
		return
	}
	if q.pane != unlockQuickResults {
		x -= left + unlockGridInset
		for _, list := range layout.lists {
			if x >= list.x && x < list.x+list.w {
				q.selectPane(list.pane)
				q.move(delta, height)
				break
			}
		}
		return
	}
	q.move(delta, height)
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
		{Key: "↵", Desc: quickUnlockStatus("run")},
		{Key: "Esc", Desc: quickUnlockStatus("back")},
	}
	if q.pane == unlockQuickSites {
		hints = append(hints, common.InlineHelpHint{Key: "a", Desc: quickUnlockStatus("toggle_sites")})
	}
	return hints
}
