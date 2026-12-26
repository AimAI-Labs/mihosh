package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/notice"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/connections"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/help"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
)

func (m *Model) topNavStatus() layout.TopNavRefreshStatus {
	interval := m.autoRefreshInterval()
	return layout.TopNavRefreshStatus{
		Enabled:          interval > 0,
		SecondsRemaining: m.autoRefreshRemaining,
		Interval:         interval,
		Synced:           m.autoRefreshSynced,
		ShowBrand:        m.showTopNavBrand,
	}
}

// 只保留连续后台日志期间的一帧，不缓存带实时计时、弹窗或进程内存指标的画面。
type backgroundLogFrame struct {
	key  logFrameKey
	text string
}

type logFrameKey struct {
	page            layout.PageType
	width, height   int
	language        uint64
	palette, corner string
	profile         int
}

func (m *Model) canReuseLogFrame(batch messages.CoreWSBatchMsg) bool {
	if len(batch.Logs) == 0 || batch.Memory != nil || batch.Traffic != nil || batch.Connections != nil {
		return false
	}
	for _, status := range batch.Status {
		if status != nil {
			return false
		}
	}
	if m.statusMenu.kind != statusMenuClosed || m.controllers.Open || m.trace.Open || m.notice.DetailsOpen || m.showUpdateDialog || m.guideState.Active || m.showHelp ||
		m.pageInputCapture().Modal || m.config != nil && slices.Contains(m.config.StatusBarMetrics, "app_memory") {
		return false
	}
	switch m.currentPage {
	case layout.PageNodes, layout.PageRules, layout.PageSettings:
		return true
	case layout.PageConnections:
		// 列表显示连接时长，历史记录还会随时间移出 Top N 的统计窗口。
		return m.connsState.ViewMode() == connections.ConnViewTraffic && !m.connsState.DetailMode() && len(m.connsState.ClosedConnections()) == 0
	}
	return false
}

// View 渲染视图
func (m Model) View() string {
	if m.logFrame == nil {
		return m.renderFrame()
	}
	frame := m.logFrame
	key := logFrameKey{
		page: m.currentPage, width: m.width, height: m.height,
		language: i18n.Revision(), palette: theme.CurrentName(),
		corner: theme.Frame().TopLeft, profile: int(lipgloss.ColorProfile()),
	}
	if frame.text == "" || frame.key != key {
		*frame = backgroundLogFrame{key: key, text: m.renderFrame()}
	}
	return frame.text
}

func (m *Model) renderFrame() string {
	if m.width == 0 {
		return i18n.T("status.initializing")
	}

	if m.guideState.Active && !m.controllers.Open && !m.trace.Open {
		return m.guideState.Render(m.width, m.height)
	}

	// ── 布局参数 ──
	page := m.mainPageLayout()

	// ── 顶部导航 ──
	topNav := layout.RenderTopNav(m.currentPage, m.width, m.topNavStatus())

	// ── 渲染当前页面内容（固定高度，确保状态栏不崩塌）──
	pageContent := common.ClampHeight(m.renderPage(page.width, page.height), page.height)

	statusBar := m.statusBar()

	footer := strings.LastIndexByte(pageContent, '\n')
	bodyContent, footerContent := pageContent, ""
	if footer >= 0 {
		bodyContent = pageContent[:footer]
		footerContent = pageContent[footer+1:]
	}
	fullPage := common.JoinLines(topNav, bodyContent,
		notice.Render(m.visibleNotice(), m.width), page.renderFooter(footerContent), statusBar.Text)
	if m.statusMenu.kind != statusMenuClosed {
		popup := m.statusMenuLayout().popup
		if left, _, right, _ := popup.Bounds(); left < right {
			fullPage = popup.Overlay(fullPage, true)
		}
	}
	if m.controllers.Open {
		return m.controllers.Overlay(fullPage, m.width, m.height)
	}
	if m.trace.Open {
		return m.trace.Overlay(fullPage, m.width, m.height)
	}

	// ── 报错/消息详情弹窗叠加 ──
	if m.notice.DetailsOpen {
		fullPage = m.layoutNoticeDetail().modal.Overlay(fullPage)
	}

	// ── 更新弹窗叠加 ──
	if m.showUpdateDialog && m.updateInfo != nil {
		fullPage = overlayUpdateDialog(fullPage, m.width, m.height, m.updateInfo, m.isUpdating, m.updateError)
	}

	// ── 帮助弹窗叠加（lazygit 风格，叠加在完整页面之上）──
	// 节点页始终显示右下角内联帮助提示；按 ? 可叠加完整帮助弹窗
	if m.showHelp {
		return help.OverlayHelpPopup(fullPage, m.width, m.height, m.buildHelpContext())
	}

	return fullPage
}

// buildHelpContext 根据当前模型状态构建帮助弹窗上下文
func (m *Model) buildHelpContext() help.HelpContext {
	platform, asset := m.coreState.ReleaseHelpDetails()
	return help.HelpContext{
		CurrentPage:        int(m.currentPage),
		CoreReleases:       m.coreState.BrowsingReleases(),
		CorePlatform:       platform,
		CoreAsset:          asset,
		CoreReleaseNotes:   m.coreState.ReleaseHelpNotes(),
		ScrollOffset:       m.helpState.Offset(),
		ConnViewMode:       m.connsState.ViewMode(),
		ConnDetail:         m.connsState.DetailMode(),
		ConnTopN:           m.connsState.TopNModalMode(),
		ConnIPModal:        m.connsState.CurrentIPModalOpen(),
		ConnFilter:         m.connsState.FilterMode(),
		NodesTestDetail:    m.nodesState.ShowTestDetail,
		NodesFilterMode:    m.nodesState.NodeFilterMode,
		NodesChainModal:    m.nodesState.ChainModal.Open,
		LogsDetail:         m.logsState.DetailMode(),
		LogsFilter:         m.logsState.FilterMode(),
		RulesTypeFilter:    m.rulesState.ShowTypeFilter(),
		RulesFilter:        m.rulesState.FilterMode(),
		RulesDeleteConfirm: m.rulesState.ShowDeleteConfirm(),
		RulesEditForm:      m.rulesState.ShowEditForm(),
		SubMode:            m.subState.Mode(),
		SettingsEdit:       m.settingsState.IsEditing(),
		SettingsLanguage:   m.settingsState.IsLanguageSelected(),
		SettingsTheme:      m.settingsState.IsThemeSelected(),
	}
}

// overlayUpdateDialog 将更新弹窗完整弹窗居中叠加在 base 页面之上
func overlayUpdateDialog(base string, width, height int, info *model.UpdateInfo, isUpdating bool, err error) string {
	// ── 1. 弹窗尺寸计算 ──
	popupWidth := width * 60 / 100
	if popupWidth < 40 {
		popupWidth = 40
	}
	if popupWidth > 80 {
		popupWidth = 80
	}
	if popupWidth > width {
		popupWidth = max(1, width)
	}

	// ── 2. 构建弹窗内容 ──
	contentWidth := max(1, popupWidth-4) // border 2 + padding 2

	var body string
	if isUpdating {
		body = "\n" + lipgloss.NewStyle().Foreground(common.TokyoCyan()).Render("  "+i18n.T("update.downloading")) + "\n\n"
	} else if err != nil {
		body = "\n" + lipgloss.NewStyle().Foreground(common.TokyoRed()).Render("  "+i18n.Tf("update.failed", err.Error())) + "\n\n"
		body += lipgloss.NewStyle().Foreground(common.TokyoMuted()).Render("  " + i18n.T("update.close"))
	} else {
		verStr := fmt.Sprintf("%s  →  %s", info.CurrentVersion, info.Version)
		body = lipgloss.NewStyle().Foreground(common.TokyoCyan()).Bold(true).Render(verStr) + "\n\n"
		body += lipgloss.NewStyle().Foreground(common.TokyoMuted()).Render(i18n.T("update.release_page")+"\n"+info.ReleaseURL) + "\n\n"
		if info.HomebrewManaged {
			body += i18n.T("update.homebrew_install")
		} else if info.DownloadURL == "" {
			body += i18n.T("update.manual_install")
		} else {

			leftBtn := lipgloss.NewStyle().Foreground(common.TokyoGreen()).Render(i18n.T("update.apply_now"))
			rightBtn := lipgloss.NewStyle().Foreground(common.TokyoMuted()).Render(i18n.T("update.later"))

			halfWidth := max(1, contentWidth/2)
			leftHalf := lipgloss.NewStyle().Width(halfWidth).Align(lipgloss.Right).Render(leftBtn + "  ")
			rightHalf := lipgloss.NewStyle().Width(max(1, contentWidth-halfWidth)).Align(lipgloss.Left).Render("  " + rightBtn)
			buttons := lipgloss.JoinHorizontal(lipgloss.Top, leftHalf, rightHalf)

			body += buttons
		}
	}
	wrappedBody := lipgloss.NewStyle().Width(contentWidth).Render(body)
	bodyLines := strings.Split(wrappedBody, "\n")

	maxLines := height * 70 / 100
	if maxLines < 8 {
		maxLines = 8
	}
	if len(bodyLines) > maxLines {
		bodyLines = bodyLines[:maxLines]
		bodyLines = append(bodyLines, lipgloss.NewStyle().Foreground(common.TokyoMuted()).Render("..."))
	}

	finalBody := strings.Join(bodyLines, "\n")

	title := i18n.T("update.title")
	borderColor := common.TokyoCyan()
	if err != nil {
		borderColor = common.TokyoRed()
	}
	return dialog.PanelWithColors(title, finalBody, popupWidth, width, height, borderColor, borderColor).Overlay(base, true)
}
