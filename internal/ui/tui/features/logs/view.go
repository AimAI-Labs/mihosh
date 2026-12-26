package logs

import (
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
)

const (
	logsHeaderLines      = logsModeSwitchHeight + 3 // 顶部栏(3) + 空行(1) + 统计行(1) + 空行(1)
	logsFixedLines       = logsHeaderLines + 2
	logsMinHeight        = 5
	logsDefaultPadding   = 20
	logsLevelWidth       = 8
	logsModeSwitchHeight = 3 // 级别栏边框高度
)

// 日志级别列表
var logLevels = [...]string{"debug", "info", "warning", "error", "silent"}

// logLevelColors 返回日志级别颜色映射（动态构建，支持主题热切换）
func logLevelColors() map[string]lipgloss.Color {
	return map[string]lipgloss.Color{
		"debug":   common.TokyoMuted(),
		"info":    common.TokyoBlue(),
		"warning": common.TokyoYellow(),
		"error":   common.TokyoRed(),
		"silent":  common.TokyoPurple(),
	}
}

type logLevelTabStyle struct {
	Background lipgloss.Color
	Foreground lipgloss.Color
	Indicator  lipgloss.Color
	Bold       bool
}

// PageState 日志页面状态
type PageState struct {
	Logs               []model.LogEntry    // 日志列表
	FilteredLogIndices []int               // Logs 中匹配的有效索引
	LogLevel           int                 // 当前级别索引
	FilterText         string              // 搜索关键词
	FilterMode         bool                // 是否处于过滤输入模式
	FilterEngine       common.SearchEngine // 搜索匹配引擎
	SelectedLog        int                 // 选中的日志索引
	ScrollTop          int                 // 滚动偏移
	HScrollOffset      int                 // 水平滚动偏移
	Width              int                 // 页面宽度
	Height             int                 // 页面高度

	// 详情弹窗
	DetailMode          bool
	DetailLog           *model.LogEntry
	DetailParsed        *ParsedLog
	DetailResolved      *model.ResolvedIP
	DetailSourcePrivate bool
	DetailScroll        int
	ReadOnly            bool
	Remote              bool
	QuickRule           quickRuleModal
	Paused              bool
	PausedNewCount      int
	DroppedLogs         uint64
}

func RenderLogsPage(state PageState) string {
	var sections []string

	matched := len(state.FilteredLogIndices)

	// 顶部栏：级别/暂停栏与搜索栏互斥切换
	var topBar string
	if state.FilterMode || state.FilterText != "" {
		topBar = renderLogSearchBar(state, matched)
	} else {
		topBar = renderLevelBar(state.LogLevel, state.Width, state.Paused, state.PausedNewCount)
	}
	sections = append(sections, topBar)
	sections = append(sections, "")

	// 渲染统计信息
	stats := common.MutedStyle().Render(i18n.Tf("logs.stats", matched, logLevels[state.LogLevel]))
	if state.DroppedLogs != 0 {
		dropped := lipgloss.NewStyle().Foreground(theme.Resolve(theme.Current().Warning)).
			Render(i18n.Tf("logs.dropped", state.DroppedLogs))
		stats = dropped + "  " + stats
	}
	if state.Paused {
		badgeText := i18n.T("logs.paused_badge")
		if state.PausedNewCount > 0 {
			badgeText = i18n.Tf("logs.paused_badge_new", state.PausedNewCount)
		}
		badge := lipgloss.NewStyle().
			Foreground(theme.Resolve(theme.Current().Background)).
			Background(theme.Resolve(theme.Current().Warning)).
			Bold(true).
			Render(" " + common.SymbolPause + " " + badgeText + " ")
		stats += "  " + badge
	}
	sections = append(sections, stats)
	sections = append(sections, "")

	sections = append(sections, renderLogList(state))

	base := strings.Join(sections, "\n")

	// 详情模式：渲染日志详情弹窗
	if state.QuickRule.open {
		return layoutQuickRuleDialog(state.QuickRule, state.Width, state.Height).modal.Dialog.Overlay(base, true)
	}
	if state.DetailMode && state.DetailLog != nil {
		return layoutLogDetailPopup(
			state.DetailLog,
			state.DetailParsed,
			state.DetailResolved,
			state.DetailSourcePrivate,
			state.Width,
			state.Height,
			state.DetailScroll,
			state.ReadOnly,
			state.Remote,
		).Dialog.Overlay(base, true)
	}

	return base

}

// ============================================================
//  内联帮助提示面板（右下角浮层）
// ============================================================
//
// 渲染逻辑（InlineHelpHint / FormatInlineHintRow / OverlayHelpAtBottomRight）
// 共享自 components/common。

func (s State) InlineHelpHints() []common.InlineHelpHint {
	if s.quickRule.open {
		return []common.InlineHelpHint{
			{Key: "↑↓", Desc: i18n.T("core.inline.select")},
			{Key: "←→", Desc: i18n.T("conns.quick_rule.hint_policy")},
			{Key: "↵", Desc: i18n.T("conns.quick_rule.hint_apply"), Tone: common.InlineHelpTonePrimary},
			{Key: "Esc", Desc: i18n.T("core.dialog.cancel"), Tone: common.InlineHelpToneWarning},
		}
	}
	// 详情模式：滚动 + 快捷操作 + 关闭
	if s.detailMode {
		hints := []common.InlineHelpHint{
			{Key: "↑/↓", Desc: i18n.T("help.logs_detail.scroll")},
		}
		if s.detailParsed != nil && s.detailParsed.DestHost != "" && !s.readOnly && !s.remote {
			hints = append(hints, common.InlineHelpHint{Key: "a", Desc: i18n.T("logs.hint_quick_rule"), Tone: common.InlineHelpToneSuccess})
		}
		if s.detailParsed != nil && s.detailParsed.RuleType != "" {
			hints = append(hints, common.InlineHelpHint{Key: "r", Desc: i18n.T("logs.hint_jump_rule"), Tone: common.InlineHelpToneInfo})
		}
		if s.detailParsed != nil && len(s.detailParsed.Chains) > 0 {
			hints = append(hints, common.InlineHelpHint{Key: "g", Desc: i18n.T("logs.hint_jump_group"), Tone: common.InlineHelpToneInfo})
		}
		hints = append(hints,
			common.InlineHelpHint{Key: "c", Desc: i18n.T("logs.detail.hint_copy")},
			common.InlineHelpHint{Key: "Esc/q", Desc: i18n.T("help.logs_detail.close")},
		)
		return hints
	}

	// 过滤输入模式：确认 + 取消 + 删除 + 引擎切换
	if s.logFilterMode {
		return []common.InlineHelpHint{
			{Key: "↵", Desc: i18n.T("help.logs_search.confirm")},
			{Key: "Esc", Desc: i18n.T("help.logs_search.cancel")},
			{Key: "⌫", Desc: i18n.T("help.logs_search.backspace")},
			{Key: "Ctrl+R/F", Desc: i18n.T("help.rules_search.regex_fuzzy")},
		}
	}

	// 普通模式：核心操作
	pauseHint := common.InlineHelpHint{Key: "p", Desc: i18n.T("help.logs.hint_pause")}
	if s.paused {
		pauseHint = common.InlineHelpHint{Key: "p", Desc: i18n.T("help.logs.hint_resume"), Tone: common.InlineHelpToneWarning}
	}
	return []common.InlineHelpHint{
		{Key: "↑↓", Desc: i18n.T("help.logs.hint_select")},
		{Key: "←→", Desc: i18n.T("help.logs.hint_scroll")},
		{Key: "↵", Desc: i18n.T("help.logs.hint_detail")},
		{Key: "[/]", Desc: i18n.T("help.logs.hint_level")},
		pauseHint,
		{Key: "a", Desc: i18n.T("logs.hint_quick_rule"), Tone: common.InlineHelpToneSuccess},
		{Key: "r", Desc: i18n.T("logs.hint_jump_rule"), Tone: common.InlineHelpToneInfo},
		{Key: "g", Desc: i18n.T("logs.hint_jump_group"), Tone: common.InlineHelpToneInfo},
		{Key: "E", Desc: i18n.T("logs.hint_export"), Tone: common.InlineHelpToneInfo},
		{Key: "/", Desc: i18n.T("help.logs.hint_search")},
		{Key: "c", Desc: i18n.T("help.logs.hint_clear"), Tone: common.InlineHelpToneDanger},
		{Key: "?", Desc: i18n.T("core.inline.help")},
	}
}

func logPauseLabel(paused bool, pausedNewCount int) string {
	if paused {
		if pausedNewCount > 0 {
			return " " + common.SymbolPause + " " + i18n.Tf("logs.paused_badge_new", pausedNewCount) + " "
		}
		return " " + common.SymbolPause + " " + i18n.T("logs.paused_badge") + " "
	}
	return " " + common.SymbolPause + " " + i18n.T("logs.pause_btn") + " "
}

func renderLogPausePill(paused bool, pausedNewCount int) string {
	label := logPauseLabel(paused, pausedNewCount)
	if paused {
		return lipgloss.NewStyle().
			Background(theme.Resolve(theme.Current().Warning)).
			Foreground(theme.Resolve(theme.Current().Background)).
			Bold(true).
			Render(label)
	}
	return lipgloss.NewStyle().
		Foreground(common.TokyoMuted()).
		Render(label)
}

// renderLevelBar 渲染日志级别标签栏（带边框，右侧含暂停/恢复状态按钮）
func renderLevelBar(selectedLevel int, width int, paused bool, pausedNewCount int) string {
	// 渲染原始的级别标签
	var tabs []string
	for i, level := range logLevels {
		tabs = append(tabs, renderLogLevelTab(level, i == selectedLevel))
	}
	content := lipgloss.JoinHorizontal(lipgloss.Top, tabs...)

	// 计算内边框宽度
	innerWidth := width - 2
	if innerWidth < 1 {
		innerWidth = 1
	}

	pausePill := renderLogPausePill(paused, pausedNewCount)
	pauseWidth := lipgloss.Width(pausePill)

	// 填充内容到指定宽度（空间足够时右侧展示暂停/恢复按钮）
	contentWidth := lipgloss.Width(content)
	if contentWidth+1+pauseWidth <= innerWidth {
		content += strings.Repeat(" ", innerWidth-contentWidth-pauseWidth) + pausePill
	} else if contentWidth < innerWidth {
		content += strings.Repeat(" ", innerWidth-contentWidth)
	} else {
		content = ansi.Truncate(content, innerWidth, "")
	}

	// 渲染带边框的级别栏
	borderStyle := lipgloss.NewStyle().Foreground(common.TokyoBlue())
	topLine := borderStyle.Render(theme.Frame().TopLeft + strings.Repeat("─", innerWidth) + theme.Frame().TopRight)
	middleLine := borderStyle.Render("│") + content + borderStyle.Render("│")
	bottomLine := borderStyle.Render(theme.Frame().BottomLeft + strings.Repeat("─", innerWidth) + theme.Frame().BottomRight)

	return topLine + "\n" + middleLine + "\n" + bottomLine
}

func renderLogLevelTab(level string, active bool) string {
	style := resolveLogLevelTabStyle(level, active)
	indicator := lipgloss.NewStyle().Foreground(style.Indicator)
	label := lipgloss.NewStyle().Foreground(style.Foreground).Bold(style.Bold)
	if active {
		indicator = indicator.Background(style.Background)
		label = label.Background(style.Background)
	}
	return indicator.Render(" ●") + label.Render(" "+level+" ")
}

func resolveLogLevelTabStyle(level string, active bool) logLevelTabStyle {
	style := logLevelTabStyle{
		Background: common.TokyoSelected(),
		Foreground: common.TokyoMuted(),
		Indicator:  logLevelColors()[level],
	}
	if active {
		style.Background = common.TokyoSelected()
		style.Foreground = common.TokyoCyan()
		style.Bold = true
		if style.Indicator == style.Background {
			style.Indicator = common.TokyoCyan()
		}
	}
	return style
}

// ClickedPause 判断是否点击了级别栏右侧的暂停/恢复按钮
func ClickedPause(pageX, pageWidth, selectedLevel int, paused bool, pausedNewCount int) bool {
	innerWidth := pageWidth - 2
	if innerWidth < 1 || pageX < 1 || pageX >= pageWidth-1 {
		return false
	}
	leftWidth := 0
	for i, level := range logLevels {
		leftWidth += lipgloss.Width(renderLogLevelTab(level, i == selectedLevel))
	}
	pauseWidth := lipgloss.Width(logPauseLabel(paused, pausedNewCount))
	if leftWidth+1+pauseWidth > innerWidth {
		return false
	}
	startX := 1 + innerWidth - pauseWidth
	return pageX >= startX && pageX < startX+pauseWidth
}

// ClickedLevel 根据点击的 X 坐标返回对应的级别索引，未点击级别栏返回 -1
func ClickedLevel(pageX int, pageWidth int, selectedLevel int) int {
	if pageX < 1 || pageX >= pageWidth-1 {
		return -1
	}
	end := 1 // 左边框占一列。
	for i, level := range logLevels {
		end += lipgloss.Width(renderLogLevelTab(level, i == selectedLevel))
		if pageX < end {
			return i
		}
	}
	return -1
}

// ClickedSearch 判断是否点击了顶部搜索区域（含级别栏空白处或已激活的搜索栏）
func ClickedSearch(pageX, pageY, pageWidth, selectedLevel int, paused bool, pausedNewCount int, searchActive bool) bool {
	if searchActive {
		return common.HitSearchHeaderBar(pageX, pageY, pageWidth, 0)
	}
	leftWidth := 0
	for i, level := range logLevels {
		leftWidth += lipgloss.Width(renderLogLevelTab(level, i == selectedLevel))
	}
	pauseWidth := lipgloss.Width(logPauseLabel(paused, pausedNewCount))
	return common.HitBarBlankSpace(pageX, pageY, pageWidth, leftWidth, pauseWidth)
}

// renderLogSearchBar 渲染顶部搜索栏（与规则/订阅页样式一致）
func renderLogSearchBar(state PageState, matched int) string {
	searchBox := common.RenderSearchBox(common.SearchBoxOptions{
		Label:     i18n.T("logs.search"),
		Query:     common.SearchQuery{Text: state.FilterText, Engine: state.FilterEngine},
		Active:    state.FilterMode,
		Hint:      i18n.T("logs.search_hint"),
		HintRegex: i18n.T("logs.search_hint_regex"),
		HintFuzzy: i18n.T("logs.search_hint_fuzzy"),
	})
	stats := i18n.Tf("logs.search_stats", matched)
	if !state.FilterMode && state.FilterText != "" {
		stats += " · " + i18n.T("common.search_esc_clear")
	}
	return common.RenderSearchHeaderBar(searchBox, stats, "", state.Width)
}

func logListHeight(pageHeight int) int {
	return max(logsMinHeight, pageHeight-logsFixedLines)
}

// renderLogList 渲染日志列表
func renderLogList(state PageState) string {
	if len(state.FilteredLogIndices) == 0 {
		return common.MutedStyle().Render(i18n.T("logs.empty"))
	}

	window := common.ResolveListWindow(len(state.FilteredLogIndices), state.SelectedLog, state.ScrollTop, logListHeight(state.Height))
	lines := make([]string, 0, window.End-window.Start)

	var parts logEntryParts
	for i := window.Start; i < window.End; i++ {
		log := state.Logs[state.FilteredLogIndices[i]]
		line := parts.render(log, i == window.Selected, state.Width, state.HScrollOffset)
		lines = append(lines, line)
	}

	return strings.Join(lines, "\n")
}

// RenderLogEntry 渲染单条日志
func RenderLogEntry(log model.LogEntry, selected bool, maxWidth int, hOffset int) string {
	var parts logEntryParts
	return parts.render(log, selected, maxWidth, hOffset)
}

// 复用本次绘制中相同的时间和级别标签，下一帧自动采用最新主题。
type logEntryParts struct {
	levels          [len(logLevels)]string
	clock, timePart string
}

func (p *logEntryParts) level(label string) string {
	i := getLogLevelIndex(label)
	known := logLevels[i] == label
	if known && p.levels[i] != "" {
		return p.levels[i]
	}
	color := logLevelColors()[label]
	if color == "" {
		color = common.TokyoMuted()
	}
	part := lipgloss.NewStyle().Foreground(color).Width(logsLevelWidth).Render(strings.ToUpper(label))
	if known {
		p.levels[i] = part
	}
	return part
}

func (p *logEntryParts) render(log model.LogEntry, selected bool, maxWidth, hOffset int) string {
	timeStr := log.Timestamp.Format("15:04:05")
	if p.clock != timeStr {
		p.clock, p.timePart = timeStr, common.DimStyle().Render(timeStr)
	}
	contentStyle := lipgloss.NewStyle().Foreground(common.TokyoMuted())

	content := log.Payload
	if decoded, err := url.QueryUnescape(content); err == nil {
		content = decoded
	}

	// 符号 (2) + 时间 (8) + 空格 (1) + 级别 (logsLevelWidth) + 空格 (1) = 20
	prefixWidth := 2 + len(timeStr) + 1 + logsLevelWidth + 1
	usableWidth := maxWidth - prefixWidth
	if usableWidth < 1 {
		usableWidth = 1
	}

	if hOffset > 0 {
		start := len(content)
		for i, r := range content {
			hOffset -= runewidth.RuneWidth(r)
			if hOffset < 0 {
				start = i
				break
			}
		}
		content = content[start:]
		if !utf8.ValidString(content) {
			content = string([]rune(content))
		}
	}

	if len(content) > usableWidth {
		content = runewidth.Truncate(content, usableWidth, "")
	}
	line := p.timePart + " " + p.level(log.Type) + " " + contentStyle.Render(content)
	if selected {
		return lipgloss.NewStyle().Background(common.TokyoSelected()).Width(maxWidth).Render(common.SymbolSelectActive + line)
	}

	line = common.SymbolSelectInactive + line
	// 普通单行仅需补齐右侧空格。换行、制表符及需要折行的内容交给 Lip Gloss。
	if utf8.ValidString(line) && !strings.ContainsAny(line, "\r\n\t") && !strings.Contains(content, "\x1b") && !strings.Contains(log.Type, "\x1b") {
		if pad := maxWidth - ansi.StringWidth(line); pad >= 0 {
			return line + strings.Repeat(" ", pad)
		}
	}
	return lipgloss.NewStyle().Width(maxWidth).Render(line)
}
