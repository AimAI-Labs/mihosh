package connections

import (
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/connections/components"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
)

// PageState 连接页面状态
type PageState struct {
	Connections        *model.ConnectionsResponse
	Width              int
	Height             int
	SelectedIndex      int
	ScrollTop          int
	FilterText         string
	FilterInput        string // textinput.View() 渲染结果
	FilterMode         bool
	DetailMode         bool              // 是否显示详情
	SelectedConnection *model.Connection // 选中的连接
	detailGeo          components.ConnectionGeoDetail
	DetailLeftScroll   int // 详情左侧页面滚动偏移
	DetailRightScroll  int // 详情右侧页面滚动偏移
	DetailFocusPanel   int // 详情当前焦点面板
	detailJSON         string
	detailDuration     string
	detailSelection    components.ConnectionDetailSelection
	// 图表数据
	ChartData      *model.ChartData
	ChartStyle     components.TrafficChartStyle
	ChartTimeRange components.TrafficTimeRange
	ChartHideUp    bool
	ChartHideDown  bool
	// 视图模式
	ViewMode          int                // 0=流量监控, 1=活跃连接, 2=历史连接
	ClosedConnections []model.Connection // 已关闭的连接历史
	// 网站测速
	SiteTests        []model.SiteTest // 网站测试数据
	SelectedSiteTest int              // 选中的网站索引
	// Top N 排行榜
	TopNItems            []components.TopNItem
	TopNDim              components.TopNDimension
	TopNModalMode        bool
	TopNModalItems       []components.TopNItem
	TopNModalScroll      int
	InlineMode           bool // 是否开启内联详情模式
	InlineFocused        bool // 内联详情是否获取焦点
	InlineScroll         int  // 内联详情滚动偏移
	Paused               bool // 是否暂停实时刷新
	PausedUpdates        int  // 暂停期间收到的后台更新次数
	Query                ConnQuery
	queryCache           *connQueryCache
	connGen              uint64
	Unlock               unlockView
	DNS                  dnsQueryView
	CurrentIP            components.CurrentIPBarState
	CurrentIPModalOpen   bool
	CurrentIPModalScroll int
	ReadOnly             bool
	QuickRule            quickRuleModal
	SiteEditor           siteEditorState
}

// RenderConnectionsPage 渲染连接监控页面
func RenderConnectionsPage(state PageState) string {
	var page string
	switch {
	case state.DetailMode && state.SelectedConnection != nil:
		page = layoutConnectionDetail(state).content
	case state.TopNModalMode:
		page = components.RenderTopNModalForDim(state.TopNModalItems, state.TopNDim, state.Width, state.Height, state.TopNModalScroll)
	case state.ViewMode == ConnViewTraffic:
		modeSwitch := renderConnModeSwitch(state)
		content := []string{modeSwitch}
		if !state.ReadOnly {
			content = append(content, components.RenderCurrentIPBar(state.CurrentIP, state.Width))
		}
		page = renderTrafficTab(state, content)
	default:
		page = renderConnectionListTab(state)
	}
	if state.SiteEditor.open {
		return renderSiteEditorDialog(state.SiteEditor, state.Width, state.Height).Overlay(page, true)
	}
	if state.QuickRule.open {
		return renderQuickRuleDialog(state.QuickRule, state.Width, state.Height).Overlay(page, true)
	}
	if state.DetailMode && state.SelectedConnection != nil || state.TopNModalMode {
		return page
	}
	if state.DNS.open {
		popup, _ := state.DNS.popup(state.Width, state.Height)
		page = popup.Overlay(page, true)
	} else if state.Unlock.open {
		popup, _ := state.Unlock.popup(state.Width, state.Height)
		page = popup.Overlay(page, true)
	} else if state.CurrentIPModalOpen {
		modal := components.LayoutCurrentIPModal(state.CurrentIP, state.Width, state.Height, state.CurrentIPModalScroll)
		page = modal.Dialog.Overlay(page, true)
	}
	return page
}

// renderTrafficTab 渲染流量监控 tab
func renderTrafficTab(state PageState, content []string) string {
	maxChartHeight := calcMaxChartHeight(state)

	// 渲染监控图表区域
	chartsSection := components.RenderChartsSectionWithOptions(
		state.ChartData,
		state.Width,
		maxChartHeight,
		components.ChartRenderOptions{
			Style:        state.ChartStyle,
			TimeRange:    state.ChartTimeRange,
			HideUpload:   state.ChartHideUp,
			HideDownload: state.ChartHideDown,
		},
	)
	if chartsSection != "" {
		content = append(content, chartsSection)
		content = append(content, "")
	}

	// 渲染 Top N 大盘
	if len(state.TopNItems) > 0 {
		topNSection := components.RenderTopNSectionForDim(state.TopNItems, state.TopNDim, state.Width)
		if topNSection != "" {
			content = append(content, topNSection)
			content = append(content, "")
		}
	}

	// 渲染网站测速区域
	if len(state.SiteTests) > 0 {
		siteTestSection := components.RenderSiteTestSection(state.SiteTests, state.SelectedSiteTest, state.Width)
		content = append(content, siteTestSection)
	}

	return strings.Join(content, "\n")
}

// renderConnectionListTab 渲染活跃/历史连接 tab（表格独占）
func renderConnectionListTab(state PageState) string {
	if state.ViewMode == ConnViewActive && state.Connections == nil {
		return i18n.T("conns.loading")
	}
	layout := layoutConnectionList(state)
	normalStyle := lipgloss.NewStyle().Foreground(common.TokyoForeground())
	if state.ViewMode == ConnViewHistory {
		normalStyle = normalStyle.Foreground(common.TokyoMuted())
	}
	selectedStyle := lipgloss.NewStyle().Background(common.TokyoSelected()).Foreground(common.TokyoCyan()).Bold(true)
	dimStyle := lipgloss.NewStyle().Foreground(common.TokyoMuted())

	var rows []string
	if len(layout.connections) == 0 {
		rows = append(rows, dimStyle.Render(i18n.T("conns.empty_active")))
	} else {
		if layout.scrollTop > 0 {
			rows = append(rows, dimStyle.Render(i18n.Tf("conns.scroll_up", layout.scrollTop)))
		}
		for i := layout.scrollTop; i < layout.end; i++ {
			rowStyle, prefix := normalStyle, common.SymbolSelectInactive
			if i == layout.selected {
				rowStyle, prefix = selectedStyle, common.SymbolSelectActive
			}
			rows = append(rows, components.RenderConnectionRow(layout.connections[i], rowStyle, prefix, state.Width))
		}
		if layout.end < len(layout.connections) {
			rows = append(rows, dimStyle.Render(i18n.Tf("conns.scroll_down", len(layout.connections)-layout.end)))
		}
	}
	for len(rows) < layout.listHeight {
		rows = append(rows, "")
	}
	content := layout.header + "\n" + strings.Join(rows, "\n")
	if layout.detailHeight > 0 {
		content += "\n" + components.RenderConnectionDetailInline(
			&layout.connections[layout.selected], state.Width, layout.detailHeight, state.InlineFocused, state.InlineScroll,
		)
	}
	return content
}

// containsAnyLower 检查字符串切片中是否有包含子串的元素
func containsAnyLower(slice []string, sub string) bool {
	for _, s := range slice {
		if strings.Contains(strings.ToLower(s), sub) {
			return true
		}
	}
	return false
}
