package connections

import (
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/connections/components"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const (
	connectionsSiteCardsTopLine = 1
	connectionsSiteCardHeight   = 5
	connectionsSiteCardMinWidth = 12
	connectionsSiteCardMaxWidth = 20
	connectionsSiteCardOuterPad = 3
	connectionsModeSwitchHeight = 3 // 模式切换栏边框高度
)

// MouseTarget 表示 connections 页面鼠标命中的组件
type MouseTarget int

const (
	ConnectionsMouseTargetNone MouseTarget = iota
	MouseTargetConnection
	MouseTargetSiteTest
	MouseTargetViewTraffic
	MouseTargetViewActive
	MouseTargetViewHistory
	MouseTargetChart
	MouseTargetTopN
	MouseTargetTopNModalItem
	MouseTargetInlineToggle
	MouseTargetInlineDetail
	MouseTargetPauseToggle
	MouseTargetIPMaskToggle
	MouseTargetIPRefresh
	MouseTargetIPDetail
	MouseTargetChartStyle
	MouseTargetChartTimeRange
	MouseTargetChartToggleUp
	MouseTargetChartToggleDown
)

// MouseHit 是 connections 页面鼠标命中结果
type MouseHit struct {
	Target MouseTarget
	Index  int
}

// ResolveMouseHit 根据 pageContent 内的坐标定位命中的连接行/网站卡片。
func ResolveMouseHit(state PageState, pageX, pageY int) MouseHit {
	if pageX < 0 || pageX >= state.Width || pageY < 0 {
		return MouseHit{Target: ConnectionsMouseTargetNone, Index: -1}
	}

	// 详情模式优先级最高：只有模式切换栏和详情区域
	if state.DetailMode && state.SelectedConnection != nil {
		if detailShowsModeSwitch(state.Height) {
			if hit, ok := resolveViewModeHit(state, pageX, pageY); ok {
				return hit
			}
		}
		return MouseHit{Target: ConnectionsMouseTargetNone, Index: -1}
	}

	if state.TopNModalMode {
		left, top, right, bottom := components.ResolveTopNModalBoundsForDim(state.TopNModalItems, state.TopNDim, state.Width, state.Height, state.TopNModalScroll)
		if pageX >= left && pageX < right && pageY >= top && pageY < bottom {
			// 点击在弹窗内：1(border) + 1(headerLine) + 1(blank line) = 3
			localY := pageY - top - 3
			if localY < 0 {
				return MouseHit{Target: ConnectionsMouseTargetNone, Index: -1}
			}

			clampedScroll, visibleCount := components.TopNModalVisibleRange(len(state.TopNModalItems), state.Height, state.TopNModalScroll)
			// 处理向上滚动提示行
			if clampedScroll > 0 {
				if localY == 0 {
					return MouseHit{Target: ConnectionsMouseTargetNone, Index: -1} // 点击了提示行
				}
				localY--
			}

			if localY >= 0 && localY < visibleCount && clampedScroll+localY < len(state.TopNModalItems) {
				return MouseHit{
					Target: MouseTargetTopNModalItem,
					Index:  clampedScroll + localY,
				}
			}
		}
		return MouseHit{Target: ConnectionsMouseTargetNone, Index: -1}
	}

	if hit, ok := resolveViewModeHit(state, pageX, pageY); ok {
		return hit
	}

	line := connectionsModeSwitchHeight
	if !state.ReadOnly {
		line++ // ipBar(1)
	}

	if state.ViewMode == ConnViewTraffic {
		if !state.ReadOnly && pageY == connectionsModeSwitchHeight {
			if pageX >= 0 && pageX < state.Width {
				ipLayout := components.LayoutCurrentIPBar(state.CurrentIP, state.Width)
				if ipLayout.IPStartX >= 0 && pageX >= ipLayout.IPStartX && pageX < ipLayout.IPEndX {
					return MouseHit{Target: MouseTargetIPMaskToggle, Index: -1}
				}
				if ipLayout.RefreshStart >= 0 && pageX >= ipLayout.RefreshStart && pageX < ipLayout.RefreshEnd {
					return MouseHit{Target: MouseTargetIPRefresh, Index: -1}
				}
				return MouseHit{Target: MouseTargetIPDetail, Index: -1}
			}
			return MouseHit{Target: ConnectionsMouseTargetNone, Index: -1}
		}
		if h := components.ComputeChartSectionHeight(calcMaxChartHeight(state)); h > 0 {
			if pageY >= line && pageY < line+h {
				return MouseHit{Target: MouseTargetChart}
			}
			line += h + 1
		}
		if h := components.TopNSectionHeight(len(state.TopNItems)); h > 0 {
			if pageY >= line && pageY < line+h {
				return MouseHit{Target: MouseTargetTopN}
			}
			line += h + 1
		}
		if len(state.SiteTests) > 0 {
			siteStart := line
			if idx := resolveSiteTestMouseHit(state, pageX, pageY-siteStart); idx >= 0 {
				return MouseHit{
					Target: MouseTargetSiteTest,
					Index:  idx,
				}
			}
		}
		return MouseHit{Target: ConnectionsMouseTargetNone, Index: -1}
	}

	if state.ViewMode == ConnViewActive && state.Connections == nil {
		return MouseHit{Target: ConnectionsMouseTargetNone, Index: -1}
	}
	conns, q := connectionsByViewMode(state), resolvePageQuery(state)
	count := len(conns)
	if q.HasEffectiveFilter() {
		count = state.queryCache.results(conns, state.connGen, q, time.Now()).Len()
	}
	return resolveConnectionListLayout(state, count).hit(pageX, pageY, state.Width)
}

func resolveViewModeHit(state PageState, pageX, pageY int) (MouseHit, bool) {
	// 模式切换菜单位于最顶部，占据第 0-2 行（带边框）。
	if pageY >= 0 && pageY < connectionsModeSwitchHeight && pageX >= 0 {
		// 只检测中间行（Y=1）的按钮点击
		if pageY == 1 {
			buttonWidths := []int{
				lipgloss.Width(" " + i18n.T("conns.tab_traffic") + " "),
				lipgloss.Width(" " + i18n.T("conns.tab_active") + " "),
				lipgloss.Width(" " + i18n.T("conns.tab_history") + " "),
			}
			targets := []MouseTarget{
				MouseTargetViewTraffic,
				MouseTargetViewActive,
				MouseTargetViewHistory,
			}
			separatorWidth := 1

			x := 1 // 跳过左边框
			for i, bw := range buttonWidths {
				if pageX >= x && pageX < x+bw {
					return MouseHit{Target: targets[i], Index: -1}, true
				}
				x += bw
				if i < len(buttonWidths)-1 {
					x += separatorWidth
				}
			}

			if state.ViewMode == ConnViewTraffic {
				leftWidth := x - 1
				innerWidth := max(1, state.Width-2)
				_, spans := layoutTrafficModeControls(innerWidth, leftWidth, components.ChartRenderOptions{
					Style:        state.ChartStyle,
					TimeRange:    state.ChartTimeRange,
					HideUpload:   state.ChartHideUp,
					HideDownload: state.ChartHideDown,
				})
				for _, sp := range spans {
					if pageX >= sp.startX && pageX < sp.endX {
						return MouseHit{Target: sp.target, Index: sp.index}, true
					}
				}
			} else if state.ViewMode == ConnViewActive || state.ViewMode == ConnViewHistory {
				toggleLabel := " Inline ◫ "
				toggleWidth := lipgloss.Width(toggleLabel)
				innerWidth := state.Width - 2
				if innerWidth < 1 {
					innerWidth = 1
				}
				leftWidth := x - 1
				toggleStartX := 1 + innerWidth - toggleWidth
				if leftWidth+toggleWidth <= innerWidth {
					if pageX >= toggleStartX && pageX < toggleStartX+toggleWidth {
						return MouseHit{Target: MouseTargetInlineToggle, Index: -1}, true
					}
					pauseWidth := lipgloss.Width(connPauseLabel(state.Paused, state.PausedUpdates))
					if leftWidth+pauseWidth+1+toggleWidth <= innerWidth {
						pauseStartX := toggleStartX - 1 - pauseWidth
						if pageX >= pauseStartX && pageX < pauseStartX+pauseWidth {
							return MouseHit{Target: MouseTargetPauseToggle, Index: -1}, true
						}
					}
				}
			}
		}
		return MouseHit{Target: ConnectionsMouseTargetNone, Index: -1}, true
	}

	return MouseHit{Target: ConnectionsMouseTargetNone, Index: -1}, false
}

func connPauseLabel(paused bool, pausedUpdates int) string {
	if paused {
		if pausedUpdates > 0 {
			return " " + common.SymbolPause + " " + i18n.Tf("conns.paused_badge_new", pausedUpdates) + " "
		}
		return " " + common.SymbolPause + " " + i18n.T("conns.paused_badge") + " "
	}
	return " " + common.SymbolPause + " " + i18n.T("conns.pause_btn") + " "
}

type modeControlSpan struct {
	startX int
	endX   int
	target MouseTarget
	index  int
}

func trafficChartRangeLabel(r components.TrafficTimeRange) string {
	switch r {
	case components.ChartRange5m:
		return i18n.T("conns.chart_range_5m")
	case components.ChartRange10m:
		return i18n.T("conns.chart_range_10m")
	default:
		return i18n.T("conns.chart_range_1m")
	}
}

const (
	chartStyleIconSmooth = "∿"
	chartStyleIconLinear = "╱╲"
	chartStyleIconBar    = "▂▆▄"
)

func trafficChartStyleLabel(s components.TrafficChartStyle) string {
	switch s {
	case components.ChartStyleLinear:
		return chartStyleIconLinear
	case components.ChartStyleBar:
		return chartStyleIconBar
	default:
		return chartStyleIconSmooth
	}
}

func layoutTrafficModeControls(innerWidth, leftWidth int, opts components.ChartRenderOptions) (string, []modeControlSpan) {
	opts = components.NormalizeChartOptions(opts)

	activeStyle := lipgloss.NewStyle().
		Background(theme.Resolve(common.TokyoSelected())).
		Foreground(theme.Resolve(common.TokyoCyan())).
		Bold(true)
	inactiveStyle := lipgloss.NewStyle().
		Foreground(theme.Resolve(common.TokyoBlue()))
	separatorStyle := lipgloss.NewStyle().Foreground(theme.Resolve(common.TokyoMuted()))

	ranges := components.TrafficTimeRanges()
	styles := []components.TrafficChartStyle{
		components.ChartStyleSmooth,
		components.ChartStyleLinear,
		components.ChartStyleBar,
	}

	type segment struct {
		rendered  string
		width     int
		target    MouseTarget
		index     int
		clickable bool
	}

	var fullSegs []segment
	for i, r := range ranges {
		label := " " + trafficChartRangeLabel(r) + " "
		rendered := inactiveStyle.Render(label)
		if r == opts.TimeRange {
			rendered = activeStyle.Render(label)
		}
		fullSegs = append(fullSegs, segment{
			rendered:  rendered,
			width:     lipgloss.Width(rendered),
			target:    MouseTargetChartTimeRange,
			index:     int(r),
			clickable: true,
		})
		if i < len(ranges)-1 {
			sep := separatorStyle.Render("│")
			fullSegs = append(fullSegs, segment{rendered: sep, width: lipgloss.Width(sep)})
		}
	}

	fullSegs = append(fullSegs, segment{rendered: "  ", width: 2})

	for i, st := range styles {
		label := " " + trafficChartStyleLabel(st) + " "
		rendered := inactiveStyle.Render(label)
		if st == opts.Style {
			rendered = activeStyle.Render(label)
		}
		fullSegs = append(fullSegs, segment{
			rendered:  rendered,
			width:     lipgloss.Width(rendered),
			target:    MouseTargetChartStyle,
			index:     int(st),
			clickable: true,
		})
		if i < len(styles)-1 {
			sep := separatorStyle.Render("│")
			fullSegs = append(fullSegs, segment{rendered: sep, width: lipgloss.Width(sep)})
		}
	}

	upColor := theme.Resolve(common.Success())
	downColor := theme.Resolve(common.Primary())
	if opts.Style == components.ChartStyleBar {
		upColor = theme.Resolve(common.TokyoBlue())
		downColor = theme.Resolve(common.TokyoPurple())
	}
	upStyle := lipgloss.NewStyle().
		Background(theme.Resolve(common.TokyoSelected())).
		Foreground(upColor).
		Bold(true)
	if opts.HideUpload {
		upStyle = lipgloss.NewStyle().Foreground(theme.Resolve(common.TokyoMuted())).Faint(true)
	}
	downStyle := lipgloss.NewStyle().
		Background(theme.Resolve(common.TokyoSelected())).
		Foreground(downColor).
		Bold(true)
	if opts.HideDownload {
		downStyle = lipgloss.NewStyle().Foreground(theme.Resolve(common.TokyoMuted())).Faint(true)
	}

	upRendered := upStyle.Render(" ↑ ")
	downRendered := downStyle.Render(" ↓ ")
	seriesSep := separatorStyle.Render("│")
	upW := lipgloss.Width(upRendered)
	downW := lipgloss.Width(downRendered)
	seriesSepW := lipgloss.Width(seriesSep)

	fullSegs = append(fullSegs,
		segment{rendered: "  ", width: 2},
		segment{
			rendered:  upRendered,
			width:     upW,
			target:    MouseTargetChartToggleUp,
			index:     -1,
			clickable: true,
		},
		segment{rendered: seriesSep, width: seriesSepW},
		segment{
			rendered:  downRendered,
			width:     downW,
			target:    MouseTargetChartToggleDown,
			index:     -1,
			clickable: true,
		},
	)

	fullWidth := 0
	for _, seg := range fullSegs {
		fullWidth += seg.width
	}

	if leftWidth+1+fullWidth <= innerWidth {
		rightStartX := 1 + innerWidth - fullWidth
		curX := rightStartX
		var b strings.Builder
		var spans []modeControlSpan
		for _, seg := range fullSegs {
			b.WriteString(seg.rendered)
			if seg.clickable {
				spans = append(spans, modeControlSpan{
					startX: curX,
					endX:   curX + seg.width,
					target: seg.target,
					index:  seg.index,
				})
			}
			curX += seg.width
		}
		return b.String(), spans
	}

	rangePill := activeStyle.Render(" " + trafficChartRangeLabel(opts.TimeRange) + " ")
	stylePill := activeStyle.Render(" " + trafficChartStyleLabel(opts.Style) + " ")
	rangeW := lipgloss.Width(rangePill)
	styleW := lipgloss.Width(stylePill)
	seriesWidth := upW + seriesSepW + downW
	compactWithSeries := rangeW + 1 + styleW + 1 + seriesWidth
	if leftWidth+1+compactWithSeries <= innerWidth {
		rightStartX := 1 + innerWidth - compactWithSeries
		upStartX := rightStartX + rangeW + 1 + styleW + 1
		downStartX := upStartX + upW + seriesSepW
		return rangePill + " " + stylePill + " " + upRendered + seriesSep + downRendered, []modeControlSpan{
			{
				startX: rightStartX,
				endX:   rightStartX + rangeW,
				target: MouseTargetChartTimeRange,
				index:  -1,
			},
			{
				startX: rightStartX + rangeW + 1,
				endX:   rightStartX + rangeW + 1 + styleW,
				target: MouseTargetChartStyle,
				index:  -1,
			},
			{
				startX: upStartX,
				endX:   upStartX + upW,
				target: MouseTargetChartToggleUp,
				index:  -1,
			},
			{
				startX: downStartX,
				endX:   downStartX + downW,
				target: MouseTargetChartToggleDown,
				index:  -1,
			},
		}
	}
	compactWidth := rangeW + 1 + styleW
	if leftWidth+1+compactWidth <= innerWidth {
		rightStartX := 1 + innerWidth - compactWidth
		return rangePill + " " + stylePill, []modeControlSpan{
			{
				startX: rightStartX,
				endX:   rightStartX + rangeW,
				target: MouseTargetChartTimeRange,
				index:  -1,
			},
			{
				startX: rightStartX + rangeW + 1,
				endX:   rightStartX + rangeW + 1 + styleW,
				target: MouseTargetChartStyle,
				index:  -1,
			},
		}
	}

	return "", nil
}

// RenderConnModeSwitchComponent 渲染连接页面模式切换按钮（带边框，与节点模式切换风格一致）
func RenderConnModeSwitchComponent(viewMode int, width int, inlineMode bool, pauseArgs ...any) string {
	paused := false
	pausedUpdates := 0
	if len(pauseArgs) > 0 {
		if v, ok := pauseArgs[0].(bool); ok {
			paused = v
		}
	}
	if len(pauseArgs) > 1 {
		if v, ok := pauseArgs[1].(int); ok {
			pausedUpdates = v
		}
	}
	return renderConnModeSwitch(PageState{
		ViewMode:       viewMode,
		Width:          width,
		InlineMode:     inlineMode,
		Paused:         paused,
		PausedUpdates:  pausedUpdates,
		ChartStyle:     components.ChartStyleSmooth,
		ChartTimeRange: components.ChartRange1m,
	})
}

func renderConnModeSwitch(state PageState) string {
	modes := []struct {
		Label string
		Value int
	}{
		{i18n.T("conns.tab_traffic"), ConnViewTraffic},
		{i18n.T("conns.tab_active"), ConnViewActive},
		{i18n.T("conns.tab_history"), ConnViewHistory},
	}

	activeStyle := lipgloss.NewStyle().
		Background(theme.Resolve(common.TokyoSelected())).
		Foreground(theme.Resolve(common.TokyoCyan())).
		Bold(true)
	inactiveStyle := lipgloss.NewStyle().
		Foreground(theme.Resolve(common.TokyoBlue()))
	separatorStyle := lipgloss.NewStyle().Foreground(theme.Resolve(common.TokyoMuted()))

	var parts []string
	for i, m := range modes {
		label := " " + m.Label + " "
		if state.ViewMode == m.Value {
			parts = append(parts, activeStyle.Render(label))
		} else {
			parts = append(parts, inactiveStyle.Render(label))
		}
		if i < len(modes)-1 {
			parts = append(parts, separatorStyle.Render("│"))
		}
	}

	content := lipgloss.JoinHorizontal(lipgloss.Left, parts...)

	// 计算内边框宽度
	innerWidth := state.Width - 2
	if innerWidth < 1 {
		innerWidth = 1
	}

	contentWidth := lipgloss.Width(content)

	if state.ViewMode == ConnViewTraffic {
		rightStr, _ := layoutTrafficModeControls(innerWidth, contentWidth, components.ChartRenderOptions{
			Style:        state.ChartStyle,
			TimeRange:    state.ChartTimeRange,
			HideUpload:   state.ChartHideUp,
			HideDownload: state.ChartHideDown,
		})
		if rightStr != "" {
			rightWidth := lipgloss.Width(rightStr)
			if contentWidth+rightWidth <= innerWidth {
				content += strings.Repeat(" ", innerWidth-contentWidth-rightWidth) + rightStr
			} else {
				content = common.PadString(ansi.Truncate(content, innerWidth, ""), innerWidth)
			}
		} else {
			content = common.PadString(ansi.Truncate(content, innerWidth, ""), innerWidth)
		}
	} else {
		var toggleStr string
		var pauseStr string
		if state.ViewMode == ConnViewActive || state.ViewMode == ConnViewHistory {
			label := " Inline ◫ "
			if state.InlineMode {
				toggleStr = activeStyle.Render(label)
			} else {
				toggleStr = inactiveStyle.Render(label)
			}
			pauseLabel := connPauseLabel(state.Paused, state.PausedUpdates)
			if state.Paused {
				pauseStr = lipgloss.NewStyle().
					Background(theme.Resolve(theme.Current().Warning)).
					Foreground(theme.Resolve(theme.Current().Background)).
					Bold(true).
					Render(pauseLabel)
			} else {
				pauseStr = lipgloss.NewStyle().
					Foreground(theme.Resolve(common.TokyoMuted())).
					Render(pauseLabel)
			}
		}

		// 填充内容到指定宽度，并将 pauseStr + toggleStr 放在最右侧
		toggleWidth := lipgloss.Width(toggleStr)
		pauseWidth := lipgloss.Width(pauseStr)
		if pauseWidth > 0 && contentWidth+pauseWidth+1+toggleWidth <= innerWidth {
			content += strings.Repeat(" ", innerWidth-contentWidth-pauseWidth-1-toggleWidth) + pauseStr + " " + toggleStr
		} else if contentWidth+toggleWidth <= innerWidth {
			content += strings.Repeat(" ", innerWidth-contentWidth-toggleWidth) + toggleStr
		} else {
			content = common.PadString(ansi.Truncate(content, innerWidth, ""), innerWidth)
		}
	}

	// 渲染带边框的模式切换栏
	borderStyle := lipgloss.NewStyle().Foreground(theme.Resolve(common.TokyoBlue()))
	topLine := borderStyle.Render(theme.Frame().TopLeft + strings.Repeat("─", innerWidth) + theme.Frame().TopRight)
	middleLine := borderStyle.Render("│") + content + borderStyle.Render("│")
	bottomLine := borderStyle.Render(theme.Frame().BottomLeft + strings.Repeat("─", innerWidth) + theme.Frame().BottomRight)

	return topLine + "\n" + middleLine + "\n" + bottomLine
}

func resolveSiteTestMouseHit(state PageState, pageX int, siteSectionY int) int {
	if siteSectionY < connectionsSiteCardsTopLine {
		return -1
	}

	numCards := len(state.SiteTests)
	if numCards == 0 {
		return -1
	}

	cols, cardWidth := components.GetSiteTestLayout(state.Width, numCards)
	cardOuterWidth := cardWidth + connectionsSiteCardOuterPad
	if cardOuterWidth <= 0 {
		return -1
	}

	relativeY := siteSectionY - connectionsSiteCardsTopLine
	rowIdx := relativeY / connectionsSiteCardHeight

	rows := (numCards + cols - 1) / cols
	if rowIdx >= rows {
		return -1
	}

	colIdx := pageX / cardOuterWidth
	if colIdx >= cols {
		return -1
	}

	idx := rowIdx*cols + colIdx
	if idx < 0 || idx >= numCards {
		return -1
	}
	return idx
}

// calcMaxChartHeight 计算图表区域可用的最大高度。
// 扣除基础布局、TopN、网站测速、过滤器和连接列表最小行数后，剩余空间给图表。
func calcMaxChartHeight(state PageState) int {
	if state.ChartData == nil {
		return 0
	}
	// 流量监控 tab：图表可使用更多空间（不需要为连接列表预留行数）
	if state.ViewMode == ConnViewTraffic {
		otherUsed := connectionsModeSwitchHeight + 1 // 模式切换(3) + 底部留白(1)
		if !state.ReadOnly {
			otherUsed++ // IP 栏(1)
		}
		if len(state.SiteTests) > 0 {
			layoutCols, _ := components.GetSiteTestLayout(state.Width, len(state.SiteTests))
			cardRows := (len(state.SiteTests) + layoutCols - 1) / layoutCols
			otherUsed += 2 + cardRows*connectionsSiteCardHeight + 1
		}
		otherUsed += components.TopNSectionHeight(len(state.TopNItems))
		return state.Height - otherUsed
	}
	// 活跃/历史 tab：不渲染图表
	return 0
}

func connectionsByViewMode(state PageState) []model.Connection {
	switch state.ViewMode {
	case ConnViewActive:
		if state.Connections == nil {
			return nil
		}
		return state.Connections.Connections
	case ConnViewHistory:
		return state.ClosedConnections
	default:
		return nil
	}
}

// ============================================================
//  内联帮助提示面板（右下角浮层）
// ============================================================
//
// 渲染逻辑（InlineHelpHint / FormatInlineHintRow / OverlayHelpAtBottomRight）
// 共享自 components/common。

func (s State) InlineHelpHints(width int) []common.InlineHelpHint {
	if s.siteEditor.open {
		if s.siteEditor.adding {
			return []common.InlineHelpHint{
				{Key: "Tab", Desc: i18n.T("help.conns.hint_field")},
				{Key: "↵", Desc: i18n.T("help.conns_search.confirm"), Tone: common.InlineHelpToneSuccess},
				{Key: "Esc", Desc: i18n.T("help.conns_search.cancel")},
			}
		}
		return []common.InlineHelpHint{
			{Key: "↑↓/KJ", Desc: i18n.T("help.conns.hint_select")},
			{Key: "n/d/R", Desc: i18n.T("conns.site_editor.hint_edit")},
			{Key: "↵", Desc: i18n.T("help.conns_search.confirm"), Tone: common.InlineHelpToneSuccess},
			{Key: "Esc", Desc: i18n.T("help.conns_search.cancel")},
		}
	}
	if s.quickRule.open {
		hints := []common.InlineHelpHint{
			{Key: "↑↓", Desc: i18n.T("help.conns.hint_select")},
			{Key: "←→/Tab", Desc: i18n.T("conns.quick_rule.hint_policy")},
		}
		if s.quickRule.canClose {
			hints = append(hints, common.InlineHelpHint{Key: "Space", Desc: i18n.T("conns.quick_rule.hint_close_conn")})
		}
		return append(hints,
			common.InlineHelpHint{Key: "↵", Desc: i18n.T("conns.quick_rule.hint_apply"), Tone: common.InlineHelpToneSuccess},
			common.InlineHelpHint{Key: "Esc", Desc: i18n.T("help.conns_search.cancel")},
		)
	}
	if s.dns.open {
		return []common.InlineHelpHint{
			{Key: "↑↓", Desc: i18n.T("conns.dns.hint_scroll")},
			{Key: "↵", Desc: i18n.T("conns.dns.hint_query")},
			{Key: "Tab", Desc: i18n.T("conns.dns.hint_type")},
			{Key: "Esc", Desc: i18n.T("conns.dns.hint_close")},
		}
	}
	if s.unlock.open {
		if quick := s.unlock.quick; quick.pane != unlockQuickClosed {
			return quick.helpHints()
		}
		arrows := "↑↓"
		if unlockColumns(width) > 1 {
			arrows = "↑↓←→"
		}
		return []common.InlineHelpHint{
			{Key: arrows, Desc: i18n.T("help.conns.hint_select")},
			{Key: "↵", Desc: i18n.T("conns.unlock.run_one")},
			{Key: "B", Desc: quickUnlockStatus("title")},
			{Key: "Esc", Desc: i18n.T("conns.unlock.close")},
		}
	}
	if s.currentIP.modalOpen {
		return []common.InlineHelpHint{
			{Key: "i", Desc: i18n.T("help.conns.hint_ip_mask")},
			{Key: "r", Desc: i18n.T("help.conns.hint_refresh")},
			{Key: "Esc/q", Desc: i18n.T("help.conns_detail.close")},
		}
	}
	if s.connDetailMode {
		panelKey := "←/→"
		if width < components.ConnectionDetailWideWidth {
			panelKey = "Tab"
		}
		hints := []common.InlineHelpHint{
			{Key: "↑/↓", Desc: i18n.T("help.conns_detail.scroll")},
			{Key: panelKey, Desc: i18n.T("help.conns_detail.switch_panel")},
			{Key: i18n.T("help.conns_detail.mouse"), Desc: i18n.T("help.conns_detail.drag_copy")},
			{Key: "r", Desc: i18n.T("connections.route.rule")},
			{Key: "g", Desc: i18n.T("connections.route.group")},
		}
		if !s.readOnly && !s.remote {
			hints = append(hints, common.InlineHelpHint{Key: "a", Desc: i18n.T("help.conns.hint_add_rule"), Tone: common.InlineHelpToneSuccess})
		}
		return append(hints, common.InlineHelpHint{Key: "Esc/q", Desc: i18n.T("help.conns_detail.close")})
	}

	// TopN 弹窗：滚动 + 关闭
	if s.topNModalMode {
		return []common.InlineHelpHint{
			{Key: "↑/↓", Desc: i18n.T("help.conns_topn.scroll")},
			{Key: "Tab/←→", Desc: i18n.T("conns.topn.hint_dim")},
			{Key: "Esc/q", Desc: i18n.T("help.conns_topn.close")},
		}
	}

	// 过滤输入模式：确认 + 取消
	if s.filterList.FilterMode() {
		return []common.InlineHelpHint{
			{Key: "↵", Desc: i18n.T("help.conns_search.confirm")},
			{Key: "Esc", Desc: i18n.T("help.conns_search.cancel")},
		}
	}

	unlock := common.InlineHelpHint{Key: "U", Desc: i18n.T("conns.unlock.title")}
	dnsHint := common.InlineHelpHint{Key: "D", Desc: i18n.T("conns.dns.title"), Tone: common.InlineHelpToneInfo}
	// 按 tab 分流
	switch s.connViewMode {
	case ConnViewTraffic:
		var hints []common.InlineHelpHint
		if !s.readOnly && len(s.siteTests) > 0 {
			hints = append(hints,
				common.InlineHelpHint{Key: "←→", Desc: i18n.T("help.conns.hint_site")},
				common.InlineHelpHint{Key: "S", Desc: i18n.T("help.conns.hint_test_all"), Tone: common.InlineHelpToneSuccess},
				common.InlineHelpHint{Key: "s", Desc: i18n.T("help.conns.hint_test"), Tone: common.InlineHelpToneSuccess},
			)
		}
		if !s.readOnly {
			hints = append(hints, common.InlineHelpHint{Key: "e", Desc: i18n.T("conns.site_editor.hint_sites"), Tone: common.InlineHelpToneInfo})
		}
		hints = append(hints,
			common.InlineHelpHint{Key: "v", Desc: i18n.T("help.conns.hint_chart_style"), Tone: common.InlineHelpToneInfo},
			common.InlineHelpHint{Key: "t", Desc: i18n.T("help.conns.hint_chart_range"), Tone: common.InlineHelpToneInfo},
			common.InlineHelpHint{Key: "u", Desc: i18n.T("help.conns.hint_chart_up"), Tone: common.InlineHelpToneSuccess},
			common.InlineHelpHint{Key: "d", Desc: i18n.T("help.conns.hint_chart_down"), Tone: common.InlineHelpToneInfo},
			common.InlineHelpHint{Key: "g", Desc: i18n.T("conns.topn.hint_dim"), Tone: common.InlineHelpToneInfo},
		)
		if !s.readOnly {
			hints = append(hints,
				common.InlineHelpHint{Key: "i", Desc: i18n.T("help.conns.hint_ip_mask")},
				common.InlineHelpHint{Key: "I", Desc: i18n.T("help.conns.hint_ip_detail"), Tone: common.InlineHelpToneInfo},
			)
		}
		hints = append(hints,
			common.InlineHelpHint{Key: "h", Desc: i18n.T("help.conns.hint_switch")},
			common.InlineHelpHint{Key: "?", Desc: i18n.T("core.inline.help")},
		)
		if !s.readOnly {
			hints = append(hints, dnsHint, unlock)
		}
		return hints

	case ConnViewActive:
		pauseHint := common.InlineHelpHint{Key: "p", Desc: i18n.T("help.conns.hint_pause")}
		if s.paused {
			pauseHint = common.InlineHelpHint{Key: "p", Desc: i18n.T("help.conns.hint_resume"), Tone: common.InlineHelpToneWarning}
		}
		hints := []common.InlineHelpHint{
			{Key: "↑↓", Desc: i18n.T("help.conns.hint_select")},
			{Key: "↵", Desc: i18n.T("help.conns.hint_detail")},
			pauseHint,
			{Key: "s", Desc: i18n.T("help.conns.hint_sort"), Tone: common.InlineHelpToneInfo},
			{Key: "t", Desc: i18n.T("help.conns.hint_proto"), Tone: common.InlineHelpToneInfo},
			{Key: "f", Desc: i18n.T("help.conns.hint_field"), Tone: common.InlineHelpToneInfo},
			{Key: "i", Desc: i18n.T("help.conns.hint_inline")},
		}
		if !s.readOnly && !s.remote {
			hints = append(hints, common.InlineHelpHint{Key: "a", Desc: i18n.T("help.conns.hint_add_rule"), Tone: common.InlineHelpToneSuccess})
		}
		if !s.readOnly {
			closeHint := common.InlineHelpHint{Key: "x/X", Desc: i18n.T("help.conns.hint_close")}
			if s.currentQuery().HasEffectiveFilter() {
				closeHint = common.InlineHelpHint{Key: "X", Desc: i18n.T("help.conns.hint_close_matched"), Tone: common.InlineHelpToneDanger}
			}
			hints = append(hints, closeHint)
		}
		hints = append(hints,
			common.InlineHelpHint{Key: "/", Desc: i18n.T("help.conns.hint_search")},
			common.InlineHelpHint{Key: "h", Desc: i18n.T("help.conns.hint_switch")},
		)
		if s.inlineDetailFocused {
			hints[0] = common.InlineHelpHint{Key: "↑↓", Desc: i18n.T("help.conns_detail.scroll")}
			hints = append(hints, common.InlineHelpHint{Key: "Esc", Desc: i18n.T("help.conns_search.cancel")})
		} else {
			hints = append(hints, common.InlineHelpHint{Key: "?", Desc: i18n.T("core.inline.help")})
		}
		if !s.readOnly {
			hints = append(hints, dnsHint, unlock)
		}
		return hints

	case ConnViewHistory:
		pauseHint := common.InlineHelpHint{Key: "p", Desc: i18n.T("help.conns.hint_pause")}
		if s.paused {
			pauseHint = common.InlineHelpHint{Key: "p", Desc: i18n.T("help.conns.hint_resume"), Tone: common.InlineHelpToneWarning}
		}
		hints := []common.InlineHelpHint{
			{Key: "↑↓", Desc: i18n.T("help.conns.hint_select")},
			{Key: "↵", Desc: i18n.T("help.conns.hint_detail")},
			pauseHint,
			{Key: "s", Desc: i18n.T("help.conns.hint_sort"), Tone: common.InlineHelpToneInfo},
			{Key: "t", Desc: i18n.T("help.conns.hint_proto"), Tone: common.InlineHelpToneInfo},
			{Key: "f", Desc: i18n.T("help.conns.hint_field"), Tone: common.InlineHelpToneInfo},
			{Key: "i", Desc: i18n.T("help.conns.hint_inline")},
			{Key: "/", Desc: i18n.T("help.conns.hint_search")},
			{Key: "h", Desc: i18n.T("help.conns.hint_switch")},
		}
		if !s.readOnly && !s.remote {
			hints = append(hints, common.InlineHelpHint{Key: "a", Desc: i18n.T("help.conns.hint_add_rule"), Tone: common.InlineHelpToneSuccess})
		}
		if s.inlineDetailFocused {
			hints[0] = common.InlineHelpHint{Key: "↑↓", Desc: i18n.T("help.conns_detail.scroll")}
			hints = append(hints, common.InlineHelpHint{Key: "Esc", Desc: i18n.T("help.conns_search.cancel")})
		} else {
			hints = append(hints, common.InlineHelpHint{Key: "?", Desc: i18n.T("core.inline.help")})
		}
		if !s.readOnly {
			hints = append(hints, dnsHint, unlock)
		}
		return hints
	}

	return nil
}
