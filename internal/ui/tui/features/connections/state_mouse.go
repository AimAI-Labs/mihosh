package connections

import (
	"time"

	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/connections/components"
	tea "github.com/charmbracelet/bubbletea"
)

// HandleMouseLeft 处理 connections 页面左键单击/双击
func (s State) HandleMouseLeft(
	pageX, pageY, pageWidth, pageHeight int,
) (State, tea.Cmd) {
	if s.siteEditor.open {
		return s.clickSiteEditor(pageX, pageY, pageWidth, pageHeight)
	}
	if s.quickRule.open {
		return s.clickQuickRule(pageX, pageY, pageWidth, pageHeight)
	}
	if s.dns.open {
		return s.clickDNS(pageX, pageY, pageWidth, pageHeight)
	}
	if s.unlock.open {
		return s.clickUnlock(pageX, pageY, pageWidth, pageHeight)
	}
	if s.currentIP.modalOpen {
		return s.clickCurrentIPModal(pageX, pageY, pageWidth, pageHeight)
	}
	chartData := s.chartData
	timeout := s.timeout

	if s.connDetailMode {
		if s.connDetailSnapshot == nil {
			s.closeConnectionDetail()
			return s, nil
		}

		page := s.ToPageState(chartData, pageWidth, pageHeight)
		hit := ResolveMouseHit(page, pageX, pageY)
		if hit.Target == MouseTargetViewTraffic || hit.Target == MouseTargetViewActive || hit.Target == MouseTargetViewHistory {
			s.closeConnectionDetail()
			// 落下到下方的 switch hit.Target 中处理模式切换
		} else {
			layout := layoutConnectionDetail(page)
			if tab := layout.tabAt(pageX, pageY); tab >= 0 {
				s.setDetailPanel(tab)
				return s, nil
			}
			if pageWidth < components.ConnectionDetailWideWidth && pageY == layout.detailY-1 {
				return s, nil
			}
			s.connDetailSelection = detailTextSelection{}
			panel, start, end, ok := layout.detail.TextCellAt(pageX, pageY-layout.detailY)
			if ok && (panel == 1 || start < end) {
				if panel == 0 && s.doubleClickDetector.IsDoubleClick(ConnectionsMouseTargetNone, pageY*pageWidth+pageX+1, time.Now()) {
					s.closeConnectionDetail()
					return s, nil
				}
				s.setDetailPanel(panel)
				s.connDetailSelection = detailTextSelection{
					ConnectionDetailSelection: components.ConnectionDetailSelection{Panel: panel, Text: layout.detail.Text(panel)},
					anchor:                    [2]int{start, end}, dragging: true,
				}
				if panel == 0 {
					// Keep text offsets stable while the connection duration changes.
					s.connDetailSelection.duration = page.detailDuration
				}
				return s, nil
			}
			now := time.Now()
			// 在详情页区域双击则退出
			if s.doubleClickDetector.IsDoubleClick(ConnectionsMouseTargetNone, 0, now) {
				s.closeConnectionDetail()
			}
			return s, nil
		}
	}

	if s.topNModalMode {
		// 先尝试 ResolveMouseHit
		hit := ResolveMouseHit(s.ToPageState(chartData, pageWidth, pageHeight), pageX, pageY)
		now := time.Now()

		if hit.Target == MouseTargetTopNModalItem {
			if s.doubleClickDetector.IsDoubleClick(MouseTargetTopNModalItem, hit.Index, now) {
				items := s.CalculateTopN(0, 5*time.Minute)
				if hit.Index >= 0 && hit.Index < len(items) {
					item := items[hit.Index]
					// 查找匹配的连接
					if conn := s.findConnectionByName(item.Name); conn != nil {
						// 不要关闭 topNModalMode，详情渲染优先级更高
						return s.openConnectionDetail(conn)
					}
				}
			}
			return s, nil
		}

		// 点击在弹窗外则关闭
		items := s.CalculateTopN(0, 5*time.Minute)
		left, top, right, bottom := components.ResolveTopNModalBoundsForDim(items, s.topNDim, pageWidth, pageHeight, s.topNModalPanel.ScrollTop)
		insideModal := pageX >= left && pageX < right && pageY >= top && pageY < bottom
		if !insideModal {
			s.closeTopNModal()
		}
		return s, nil
	}

	if s.filterList.FilterMode() {
		return s, nil
	}

	hit := ResolveMouseHit(s.ToPageState(chartData, pageWidth, pageHeight), pageX, pageY)
	now := time.Now()

	if s.inlineDetailFocused && hit.Target != MouseTargetInlineDetail {
		s.inlineDetailFocused = false
	}

	switch hit.Target {
	case MouseTargetChart, MouseTargetTopN:
		if s.doubleClickDetector.IsDoubleClickWithThreshold(hit.Target, 0, now, connsChartDoubleClickMax) {
			s.topNModalMode = true
			s.topNModalPanel.Reset()
			items := s.CalculateTopN(0, 5*time.Minute)
			s.topNModalPanel.SetMaxScroll(max(0, len(items)-5))
		}
		return s, nil

	case MouseTargetChartStyle:
		if hit.Index >= 0 && hit.Index < int(components.ChartStyleCount) {
			s.chartStyle = components.TrafficChartStyle(hit.Index)
		} else {
			s.chartStyle = (s.ChartStyle() + 1) % components.ChartStyleCount
		}
		return s, nil

	case MouseTargetChartTimeRange:
		switch components.TrafficTimeRange(hit.Index) {
		case components.ChartRange1m, components.ChartRange5m, components.ChartRange10m:
			s.chartTimeRange = components.TrafficTimeRange(hit.Index)
		default:
			s.chartTimeRange = components.NextTrafficTimeRange(s.ChartTimeRange())
		}
		return s, nil

	case MouseTargetChartToggleUp:
		s.chartHideUp = !s.chartHideUp
		return s, nil

	case MouseTargetChartToggleDown:
		s.chartHideDown = !s.chartHideDown
		return s, nil

	case MouseTargetViewTraffic:
		s.setConnViewMode(ConnViewTraffic)
		return s.EnsureCurrentIP()

	case MouseTargetIPMaskToggle:
		if s.readOnly {
			return s, nil
		}
		return s.ToggleCurrentIPMask(), nil

	case MouseTargetIPRefresh:
		if s.readOnly {
			return s, nil
		}
		return s.RefreshCurrentIP()

	case MouseTargetIPDetail:
		if s.readOnly {
			return s, nil
		}
		s.currentIP.width = pageWidth
		s.currentIP.height = pageHeight
		s.openCurrentIPModal()
		return s, nil

	case MouseTargetViewActive:
		s.setConnViewMode(ConnViewActive)
		return s, nil

	case MouseTargetViewHistory:
		s.setConnViewMode(ConnViewHistory)
		return s, nil

	case MouseTargetPauseToggle:
		if s.connViewMode == ConnViewActive || s.connViewMode == ConnViewHistory {
			s = s.TogglePause()
		}
		return s, nil

	case MouseTargetInlineToggle:
		if s.connViewMode == ConnViewActive || s.connViewMode == ConnViewHistory {
			s.inlineDetailMode = !s.inlineDetailMode
		}
		if s.inlineDetailFocused {
			s.inlineDetailFocused = false
		}
		return s, nil

	case MouseTargetInlineDetail:
		s.inlineDetailFocused = true
		return s, nil

	case MouseTargetConnection:
		if s.inlineDetailFocused {
			s.inlineDetailFocused = false
		}
		if hit.Index < 0 {
			return s, nil
		}
		s.filterList.SetItemCount(s.filteredConnCount())
		s.selectionCleared = false
		if s.filterList.Cursor != hit.Index {
			s.filterList.SetCursor(hit.Index)
			s.inlineDetailPanel.Reset()
		}
		conn := s.selectedConnection()
		if conn == nil {
			return s, nil
		}
		double := s.doubleClickDetector.IsDoubleClick(MouseTargetConnection, 0, now) && s.lastConnectionClick == conn.ID
		s.lastConnectionClick = conn.ID
		if !double {
			return s, nil
		}
		return s.openSelectedConnectionDetail()

	case MouseTargetSiteTest:
		if s.readOnly {
			return s, nil
		}
		idx := hit.Index
		if idx < 0 || idx >= len(s.siteTests) {
			return s, nil
		}
		s.selectedSiteTest = idx
		if s.doubleClickDetector.IsDoubleClick(MouseTargetSiteTest, idx, now) {
			s.selectedSiteTest = idx
			return s.triggerSiteTestByIndex(idx, timeout)
		}
	}

	return s, nil
}

// HandleMouseScroll 鼠标滚轮处理
func (s State) HandleMouseScroll(up bool, mainX, mainY, mainWidth, mainHeight int) (State, tea.Cmd) {
	if s.siteEditor.open {
		return s.scrollSiteEditor(up), nil
	}
	if s.quickRule.open {
		return s, nil
	}
	if s.dns.open {
		delta := 1
		if up {
			delta = -1
		}
		s.dns.scrollBy(delta, mainWidth, mainHeight)
		return s, nil
	}
	if s.unlock.open {
		s.unlock.width, s.unlock.height = mainWidth, mainHeight
		// 与订阅卡片一致，滚轮按每行从左到右的顺序逐项移动。
		delta := 1
		if up {
			delta = -delta
		}
		if s.unlock.quick.pane != unlockQuickClosed {
			s.unlock.quick.scroll(delta, mainX, mainY, mainWidth, mainHeight)
		} else {
			s.unlock.move(delta)
		}
		return s, nil
	}
	if s.currentIP.modalOpen {
		return s.scrollCurrentIPModal(up, mainWidth, mainHeight), nil
	}
	if s.connDetailMode {
		layout := layoutConnectionDetail(s.ToPageState(s.chartData, mainWidth, mainHeight))
		panel := layout.detail.PanelAt(mainX, mainY-layout.detailY)
		if panel < 0 {
			return s, nil
		}
		scroll := s.detailScrollPanel(panel)
		scroll.SetMaxScroll(layout.detail.MaxScroll(panel))
		scroll.HandleMouseScroll(up)
		s.setDetailPanel(panel)

		return s, nil
	}

	if s.topNModalMode {
		items := s.CalculateTopN(0, 5*time.Minute)
		s.topNModalPanel.SetMaxScroll(max(0, len(items)-5))
		s.topNModalPanel.HandleMouseScroll(up)
		return s, nil
	}
	if s.FilterMode() {
		return s, nil
	}

	if s.connViewMode == ConnViewTraffic {
		return s, nil
	}
	count := s.filteredConnCount()
	layout := resolveConnectionListLayout(s.ToPageState(s.chartData, mainWidth, mainHeight), count)
	if layout.hit(mainX, mainY, mainWidth).Target == MouseTargetInlineDetail {
		s.inlineDetailFocused = true
		s.inlineDetailPanel.SetMaxScroll(50)
		s.inlineDetailPanel.HandleMouseScroll(up)
		return s, nil
	}
	if mainX < 0 || mainX >= mainWidth || mainY < layout.rowsY || mainY >= layout.rowsY+layout.listHeight {
		return s, nil
	}
	s.inlineDetailFocused = false

	s.filterList.SetItemCount(count)
	if s.selectionCleared && count > 0 {
		s.selectionCleared = false
		return s, nil
	}
	if up {
		if s.filterList.Cursor > 0 {
			s.filterList.SetCursor(s.filterList.Cursor - 1)
			s.inlineDetailPanel.Reset()
		}
	} else {
		if s.filterList.Cursor < count-1 {
			s.filterList.SetCursor(s.filterList.Cursor + 1)
			s.inlineDetailPanel.Reset()
		}
	}

	return s, nil
}
