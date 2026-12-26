package rules

import (
	"fmt"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// renderRuleSearchBox 渲染搜索框
func renderRuleSearchBox(filterText string, filterMode bool, engine FilterEngine, selectedTypes []string) string {
	var suffix string
	if len(selectedTypes) > 0 {
		typeNames := strings.Join(selectedTypes, ", ")
		suffix = lipgloss.NewStyle().
			Foreground(common.Success()).
			Render(fmt.Sprintf(" [%s]", typeNames))
	}
	return common.RenderSearchBox(common.SearchBoxOptions{
		Label:     i18n.T("rules.search"),
		Query:     common.SearchQuery{Text: filterText, Engine: engine},
		Active:    filterMode,
		Hint:      i18n.T("rules.search_hint"),
		HintRegex: i18n.T("rules.search_hint_regex"),
		HintFuzzy: i18n.T("rules.search_hint_fuzzy"),
		Suffix:    suffix,
	})
}

func renderRuleListWithStats(state PageState, maxLines int) string {
	total := len(state.FilteredRuleIndices)
	if total == 0 {
		return common.MutedStyle().Render(i18n.T("rules.empty"))
	}

	adjustedColors := detectAndAdjustDomainColors(state.ColorAdjustLight, state.ColorAdjustDark)
	window := common.ResolveListWindow(total, state.SelectedRule, state.ScrollTop, maxLines)
	listWidth := max(1, state.Width-rulesScrollWidth)
	lines := make([]string, 0, window.End-window.Start)
	for i := window.Start; i < window.End; i++ {
		index := state.FilteredRuleIndices[i]
		rule := state.Rules[index]
		disabled := rule.IsDisabled() || state.RuntimeDisabled[index]
		hits := ruleHits(state.HitCounts, rule)
		lines = append(lines, renderRuleEntryWithStats(rule, index, i == window.Selected, listWidth, adjustedColors, disabled, hits))
	}
	listStr := strings.Join(lines, "\n")
	if total <= maxLines {
		return listStr
	}

	thumbStart, thumbEnd := common.CalcThumbRange(maxLines, total, window.Start)
	track := common.DimStyle().Render(common.SymbolScrollbarTrack)
	thumb := common.MutedStyle().Foreground(common.Gray()).Render(common.SymbolScrollbarThumb)
	barLines := make([]string, maxLines)
	for i := range barLines {
		barLines[i] = track
		if i >= thumbStart && i < thumbEnd {
			barLines[i] = thumb
		}
	}
	barStr := strings.Join(barLines, "\n")
	// 将列表整体设置为固定宽度，确保每行等宽，避免滚动条因行宽不一致而坍缩
	fixedList := lipgloss.NewStyle().Width(listWidth).Render(listStr)
	return lipgloss.JoinHorizontal(lipgloss.Top, fixedList, barStr)
}

// renderRuleEntry 渲染单条规则
func renderRuleEntry(rule model.Rule, index int, selected bool, width int, adjustedColors map[string]lipgloss.Color) string {
	return renderRuleEntryWithStats(rule, index, selected, width, adjustedColors, rule.IsDisabled(), 0)
}

func renderRuleEntryWithStats(rule model.Rule, index int, selected bool, width int, adjustedColors map[string]lipgloss.Color, disabled bool, hits int) string {
	// 获取规则类型颜色（可能已被调整）
	color := getAdjustedRuleTypeColor(rule.Type, adjustedColors)
	prefixWidth := common.DisplayWidth(common.SymbolSelectInactive)

	indexColWidth := 6
	typeColWidth := 16
	noResolveColWidth := 12
	payloadWidth := max(20, width-65)
	if width < 65 {
		indexColWidth = 4
		typeColWidth = 10
		noResolveColWidth = 0
		if rule.NoResolve {
			noResolveColWidth = 10
		}
		gaps := 3
		if noResolveColWidth > 0 {
			gaps = 4
		}
		proxyBudget := min(common.DisplayWidth(rule.Proxy), max(6, width/5))
		payloadWidth = max(4, width-prefixWidth-indexColWidth-typeColWidth-noResolveColWidth-proxyBudget-gaps)
	}

	// 序号
	indexStyle := lipgloss.NewStyle().Foreground(common.Success()).Width(indexColWidth)
	indexStr := indexStyle.Render(fmt.Sprintf("%d.", index+1))

	// 类型标签
	typeStyle := lipgloss.NewStyle().Foreground(color).Bold(true).Width(typeColWidth)
	typeStr := typeStyle.Render(common.TruncateDisplay(rule.Type, typeColWidth))

	// no-resolve 标签
	var noResolveStr string
	if noResolveColWidth > 0 {
		noResolveStyle := lipgloss.NewStyle().Width(noResolveColWidth)
		if rule.NoResolve {
			noResolveStr = noResolveStyle.Foreground(common.Warning()).Render("no-resolve")
		} else {
			noResolveStr = noResolveStyle.Render("")
		}
	}

	// Payload
	payloadStyle := lipgloss.NewStyle().Foreground(common.Secondary())
	payload := common.TruncateDisplay(rule.Payload, payloadWidth)
	payloadStr := payloadStyle.Width(payloadWidth).Render(payload)

	// 代理
	proxyStyle := lipgloss.NewStyle().Foreground(common.Bright())
	if disabled {
		proxyStyle = common.MutedStyle()
	}
	proxyStr := proxyStyle.Render(rule.Proxy)
	badge := formatRuleHitBadge(hits, disabled)
	if badge != "" {
		badgeStyle := common.MutedStyle()
		if !disabled && hits > 0 {
			badgeStyle = lipgloss.NewStyle().Foreground(common.TokyoCyan())
		}
		proxyStr += " " + badgeStyle.Render(badge)
	}

	// 构建行 (顺序: 序号 类型 Payload [no-resolve] 代理)
	var line string
	if noResolveColWidth > 0 {
		line = fmt.Sprintf("%s %s %s %s %s", indexStr, typeStr, payloadStr, noResolveStr, proxyStr)
	} else {
		line = fmt.Sprintf("%s %s %s %s", indexStr, typeStr, payloadStr, proxyStr)
	}
	line = ansi.Truncate(line, max(1, width-prefixWidth), "")

	// 选中样式
	if selected {
		line = lipgloss.NewStyle().
			Background(common.Highlight()).
			Render(ansi.Truncate(common.SymbolSelectActive+line, max(1, width), ""))
	} else {
		line = ansi.Truncate(common.SymbolSelectInactive+line, max(1, width), "")
	}

	return line
}
