package rules

import (
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/providers"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
)

const (
	rulesFixedLines   = rulesHeaderHeight + 1 // 头部组件和底部
	rulesMinHeight    = 5
	rulesScrollWidth  = 1
	colorAnimationMs  = 250
	rulesHeaderHeight = 3 // 头部组件边框高度（搜索+统计行 + 上下边框）
)

// filteredRule 带原始索引的规则
type filteredRule struct {
	Index int        // 原始索引
	Rule  model.Rule // 规则数据
}

// PageState 规则页面状态
type PageState struct {
	ProviderPanel       providers.State
	Rules               []model.Rule // 规则列表
	FilteredRuleIndices []int        // 过滤后的规则索引
	FilterText          string       // 搜索关键词
	FilterMode          bool         // 是否处于过滤输入模式
	FilterEngine        FilterEngine // 搜索匹配引擎
	SelectedRule        int          // 选中的规则索引
	ScrollTop           int          // 滚动偏移
	Width               int          // 页面宽度
	Height              int          // 页面高度
	ColorAdjustLight    float64      // 较浅色调明度增加比例
	ColorAdjustDark     float64      // 较深色调明度降低比例

	// 类型筛选栏状态
	ShowTypeFilter   bool     // 是否显示类型筛选栏
	SelectedTypes    []string // 已选择的规则类型
	AvailableTypes   []string // 可用规则类型列表
	TypeFilterCursor int      // 光标位置

	// 添加规则弹窗状态
	ShowAddForm bool    // 是否显示添加规则弹窗
	AddForm     addForm // 表单状态快照

	// 删除确认弹窗状态
	ShowDeleteConfirm bool       // 是否显示删除确认弹窗
	DeleteTarget      model.Rule // 待删除规则快照
	DeleteTargetIndex int        // 待删除规则原始索引（用于显示序号）

	// 编辑规则弹窗状态
	ShowEditForm    bool // 是否显示编辑规则弹窗
	EditOriginIndex int  // 原始规则在 rules 列表中的原始索引
	ReadOnly        bool
	APIReadOnly     bool
	RuntimeDisabled map[int]bool
	HitCounts       map[string]int
	HitSortMode     int
	MatchModal      ruleMatchModal
}

// RenderRulesPage 渲染规则页面
func RenderRulesPage(state PageState) string {
	var sections []string

	// 过滤规则 (使用缓存的索引)
	var filteredRules []filteredRule
	for _, idx := range state.FilteredRuleIndices {
		if idx >= 0 && idx < len(state.Rules) {
			filteredRules = append(filteredRules, filteredRule{Index: idx, Rule: state.Rules[idx]})
		}
	}

	// 渲染统计信息
	stats := i18n.Tf("rules.stats", len(filteredRules))
	if state.FilterText != "" || len(state.SelectedTypes) > 0 || state.HitSortMode == 2 {
		stats += i18n.Tf("rules.stats_filtered", len(state.Rules))
	}
	switch state.HitSortMode {
	case 1:
		stats += " · " + i18n.T("rules.hits.sort_desc")
	case 2:
		stats += " · " + i18n.T("rules.hits.only")
	}

	// 渲染带边框的头部组件（包含标题、统计和搜索框）
	searchBox := renderRuleSearchBox(state.FilterText, state.FilterMode, state.FilterEngine, state.SelectedTypes)
	header := RenderRulesHeaderComponent(stats, searchBox, state.Width)
	sections = append(sections, header)
	typeRows, _ := typeFilterLayout(state)
	if len(typeRows) == 0 {
		typeRows = []string{""}
	}
	sections = append(sections, typeRows...)

	// 计算可显示的规则行数
	availableHeight := ruleListHeight(state)

	// 渲染规则列表（传入颜色调整参数）
	ruleList := renderRuleListWithStats(filteredRules, state.SelectedRule, state.ScrollTop, availableHeight, state.Width, state.ColorAdjustLight, state.ColorAdjustDark, state.RuntimeDisabled, state.HitCounts)
	sections = append(sections, ruleList)

	mainContent := strings.Join(sections, "\n")
	result := mainContent

	// 如果显示添加规则弹窗，叠加在页面之上
	if state.ShowAddForm {
		result = renderAddRuleOverlay(result, state, state.Width, state.Height)
	}

	// 如果策略选择二级弹窗已打开，叠加在添加规则弹窗之上
	if state.ShowAddForm && state.AddForm.isProxyPickerOpen() {
		result = renderProxyPickerOverlay(result, state, state.Width, state.Height)
	}

	// 如果显示删除确认弹窗，叠加在所有弹窗之上
	if state.ShowDeleteConfirm {
		result = renderDeleteConfirmOverlay(result, state, state.Width, state.Height)
	}

	// 如果显示编辑规则弹窗，叠加在所有弹窗之上
	if state.ShowEditForm {
		result = renderEditRuleOverlay(result, state, state.Width, state.Height)
	}

	// 如果策略选择二级弹窗已打开（编辑模式），叠加在编辑弹窗之上
	if state.ShowEditForm && state.AddForm.isProxyPickerOpen() {
		result = renderProxyPickerOverlay(result, state, state.Width, state.Height)
	}

	if state.AddForm.typePickerOpen {
		picker, _ := typePickerDialog(state)
		result = picker.Overlay(result, true)
	}
	if state.ProviderPanel.Open {
		result = state.ProviderPanel.Overlay(result, state.Width, state.Height)
	}
	if state.MatchModal.open {
		result = renderRuleMatchDialog(state.MatchModal, state.Width, state.Height).Overlay(result, true)
	}

	return result
}

// ============================================================
//  内联帮助提示面板（右下角浮层）
// ============================================================
//
// 渲染逻辑（InlineHelpHint / FormatInlineHintRow / OverlayHelpAtBottomRight）
// 共享自 components/common。

// buildRulesInlineHelpHints 根据规则页上下文构建内联帮助条目
func buildRulesInlineHelpHints(state PageState) []common.InlineHelpHint {
	if state.MatchModal.open {
		return []common.InlineHelpHint{
			{Key: "↵", Desc: i18n.T("rules.match.hint_test"), Tone: common.InlineHelpToneSuccess},
			{Key: "Esc", Desc: i18n.T("help.rules_search.cancel")},
		}
	}
	if state.AddForm.typePickerOpen {
		return []common.InlineHelpHint{
			{Key: "↑/↓", Desc: i18n.T("help.rules_add.picker_pick")},
			{Key: "↵", Desc: i18n.T("help.rules_add.confirm")},
			{Key: "Esc", Desc: i18n.T("help.rules_add.picker_back")},
		}
	}
	// 策略选择二级弹窗：↑↓ 移动 + Tab 切分类 + Enter 选中 + Esc 返回
	if state.ShowAddForm && state.AddForm.isProxyPickerOpen() {
		return []common.InlineHelpHint{
			{Key: "↑/↓", Desc: i18n.T("help.rules_add.picker_pick")},
			{Key: "Tab", Desc: i18n.T("help.rules_add.picker_tab")},
			{Key: "↵", Desc: i18n.T("help.rules_add.confirm")},
			{Key: "Esc", Desc: i18n.T("help.rules_add.picker_back")},
		}
	}

	// 策略选择二级弹窗（编辑模式）：与添加模式共用相同的提示
	if state.ShowEditForm && state.AddForm.isProxyPickerOpen() {
		return []common.InlineHelpHint{
			{Key: "↑/↓", Desc: i18n.T("help.rules_add.picker_pick")},
			{Key: "Tab", Desc: i18n.T("help.rules_add.picker_tab")},
			{Key: "↵", Desc: i18n.T("help.rules_add.confirm")},
			{Key: "Esc", Desc: i18n.T("help.rules_add.picker_back")},
		}
	}

	// 删除确认弹窗：确认删除 + 取消
	if state.ShowDeleteConfirm {
		return []common.InlineHelpHint{
			{Key: "Enter/y", Desc: i18n.T("help.rules_delete.confirm"), Tone: common.InlineHelpToneDanger},
			{Key: "Esc/n", Desc: i18n.T("help.rules_delete.cancel")},
		}
	}

	// 添加规则弹窗：字段切换（纵向）+ 类型切换（横向 ◀▶）+ 确认 + 取消
	if state.ShowAddForm {
		return []common.InlineHelpHint{
			{Key: "↑/↓", Desc: i18n.T("help.rules_add.field")},
			{Key: "←/→", Desc: i18n.T("help.rules_add.type")},
			{Key: "Space", Desc: i18n.T("help.rules_add.type_input")},
			{Key: "↵", Desc: i18n.T("help.rules_add.confirm"), Tone: common.InlineHelpToneSuccess},
			{Key: "Esc", Desc: i18n.T("help.rules_add.cancel")},
		}
	}

	// 编辑规则弹窗：字段切换（纵向）+ 类型切换（横向 ◀▶）+ 确认 + 取消
	if state.ShowEditForm {
		return []common.InlineHelpHint{
			{Key: "↑/↓", Desc: i18n.T("help.rules_add.field")},
			{Key: "←/→", Desc: i18n.T("help.rules_add.type")},
			{Key: "Space", Desc: i18n.T("help.rules_add.type_input")},
			{Key: "↵", Desc: i18n.T("help.rules_add.confirm"), Tone: common.InlineHelpToneSuccess},
			{Key: "Esc", Desc: i18n.T("help.rules_add.cancel")},
		}
	}

	if state.ShowTypeFilter && !state.FilterMode {
		return []common.InlineHelpHint{
			{Key: "←/→", Desc: i18n.T("help.rules_filter.select")},
			{Key: "Space", Desc: i18n.T("help.rules_filter.toggle")},
			{Key: "t", Desc: i18n.T("help.rules.hint_type")},
			{Key: "/", Desc: i18n.T("help.rules.hint_search")},
			{Key: "?", Desc: i18n.T("core.inline.help")},
		}
	}

	// 过滤输入模式：确认 + 取消 + 删除 + 引擎切换
	if state.FilterMode {
		return []common.InlineHelpHint{
			{Key: "↵", Desc: i18n.T("help.rules_search.confirm")},
			{Key: "Esc", Desc: i18n.T("help.rules_search.cancel")},
			{Key: "⌫", Desc: i18n.T("help.rules_search.backspace")},
			{Key: "Ctrl+R/F", Desc: i18n.T("help.rules_search.regex_fuzzy")},
		}
	}

	if state.ReadOnly {
		hints := []common.InlineHelpHint{
			{Key: "↑↓", Desc: i18n.T("help.rules.hint_select")},
			{Key: "/", Desc: i18n.T("help.rules.hint_search")},
			{Key: "t", Desc: i18n.T("help.rules.hint_type"), Tone: common.InlineHelpToneInfo},
			{Key: "s", Desc: i18n.T("rules.hits.hint_sort"), Tone: common.InlineHelpToneInfo},
			{Key: "m", Desc: i18n.T("rules.match.hint_match"), Tone: common.InlineHelpToneInfo},
			{Key: "p", Desc: i18n.T("providers.rules"), Tone: common.InlineHelpToneInfo},
		}
		if !state.APIReadOnly {
			hints = append(hints, common.InlineHelpHint{Key: "x", Desc: i18n.T("rules.disable.hint_toggle"), Tone: common.InlineHelpToneWarning})
		}
		hints = append(hints,
			common.InlineHelpHint{Key: "r", Desc: i18n.T("help.rules.hint_refresh")},
			common.InlineHelpHint{Key: "?", Desc: i18n.T("core.inline.help")},
		)
		return hints
	}

	// 普通模式：核心操作
	return []common.InlineHelpHint{
		{Key: "↑↓", Desc: i18n.T("help.rules.hint_select")},
		{Key: "↵", Desc: i18n.T("help.rules.hint_modify")},
		{Key: "/", Desc: i18n.T("help.rules.hint_search")},
		{Key: "t", Desc: i18n.T("help.rules.hint_type"), Tone: common.InlineHelpToneInfo},
		{Key: "s", Desc: i18n.T("rules.hits.hint_sort"), Tone: common.InlineHelpToneInfo},
		{Key: "m", Desc: i18n.T("rules.match.hint_match"), Tone: common.InlineHelpToneInfo},
		{Key: "x", Desc: i18n.T("rules.disable.hint_toggle"), Tone: common.InlineHelpToneWarning},
		{Key: "p", Desc: i18n.T("providers.rules"), Tone: common.InlineHelpToneInfo},
		{Key: "n", Desc: i18n.T("help.rules.hint_add")},
		{Key: "d", Desc: i18n.T("help.rules.hint_delete")},
		{Key: "e", Desc: i18n.T("help.rules.hint_edit")},
		{Key: "r", Desc: i18n.T("help.rules.hint_refresh")},
		{Key: "?", Desc: i18n.T("core.inline.help")},
	}
}

func (s State) InlineHelpHints() []common.InlineHelpHint {
	if s.providerPanel.Open {
		return s.providerPanel.Hints()
	}
	return buildRulesInlineHelpHints(s.ToPageState(0, 0))
}

// RenderRulesHeaderComponent 渲染规则页面头部组件（带边框，包含统计和搜索框）
// 统计信息右对齐显示在搜索行右侧
func RenderRulesHeaderComponent(stats string, searchBox string, width int) string {
	return common.RenderSearchHeaderBar(searchBox, stats, "", width)
}

// ResolveMouseHit 根据 pageContent 内的 Y 坐标定位命中的规则行。
func ResolveMouseHit(state PageState, pageY int) int {
	typeRows, _ := typeFilterLayout(state)
	offset := pageY - rulesHeaderHeight - max(1, len(typeRows))
	if offset < 0 || pageY >= state.Height {
		return -1
	}
	window := ruleListWindow(state)
	index := window.Start + offset
	if index >= window.End {
		return -1
	}
	return index
}

func ruleListWindow(state PageState) common.ListWindow {
	return common.ResolveListWindow(len(state.FilteredRuleIndices), state.SelectedRule, state.ScrollTop, ruleListHeight(state))
}

func ruleListHeight(state PageState) int {
	typeRows, _ := typeFilterLayout(state)
	return max(rulesMinHeight, state.Height-rulesFixedLines-max(1, len(typeRows)))
}
