package sub

import "github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"

const subCardHeight = 9

func subCardColumns(width int) int {
	switch {
	case width >= 150:
		return 3
	case width >= 100:
		return 2
	default:
		return 1
	}
}

func subCardWidths(width int) []int {
	columns := subCardColumns(width)
	available := max(1, width-common.CardGap*(columns-1))
	widths := make([]int, columns)
	// 余数从右侧分配，显示滚动条时再从最右列扣除一格。
	for i := range widths {
		widths[i] = (available + i) / columns
	}
	return widths
}

func layoutSubList(state PageState) common.CardGrid {
	return subListGrid(len(state.FilteredIdx), state.Selected, state.ScrollTop, state.Width, state.Height, state.ListMode)
}

func subListGrid(total, selected, scrollTop, width, height int, list bool) common.CardGrid {
	available := height - subFixedLines - 1
	if list {
		return common.LayoutCardGrid(total, selected, scrollTop, available, 1, max(1, width-subScrollWidth))
	}
	grid := common.LayoutCardGrid(total, selected, scrollTop, available, subCardHeight, subCardWidths(width)...)
	if grid.TotalRows > grid.Rows.End-grid.Rows.Start && grid.Width > subScrollWidth {
		grid.Widths[len(grid.Widths)-1] -= subScrollWidth
		grid.Width -= subScrollWidth
	}
	return grid
}
