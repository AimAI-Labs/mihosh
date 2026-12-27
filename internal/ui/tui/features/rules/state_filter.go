package rules

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"

	tea "github.com/charmbracelet/bubbletea"
)

// handleRuleFilterMode 规则过滤输入模式
func (s State) handleRuleFilterMode(msg tea.KeyMsg) (State, tea.Cmd) {
	query := common.SearchQuery{Text: s.ruleFilter, Engine: s.FilterEngine}
	switch query.HandleKey(msg) {
	case common.SearchActionCancel:
		s.ruleFilterMode = false
	case common.SearchActionConfirm:
		s.ruleFilterMode = false
		s.selectedRule = 0
		s.ruleScrollTop = 0
	case common.SearchActionChanged:
		s.ruleFilter, s.FilterEngine = query.Text, query.Engine
		s.updateFilteredRules()
		s.selectedRule = 0
		s.ruleScrollTop = 0
	}
	return s, nil
}

func (s *State) toggleType(name string) {
	if !slices.Contains(s.availableTypes, name) {
		return
	}
	if s.isTypeSelected(name) {
		s.selectedTypes = removeString(s.selectedTypes, name)
	} else {
		s.selectedTypes = append(slices.Clone(s.selectedTypes), name)
	}
	s.selectedRule, s.ruleScrollTop = 0, 0
	s.updateFilteredRules()
}

func (s *State) updateFilteredRules() {
	if len(s.rules) == 0 {
		s.filteredRuleIndices = s.filteredRuleIndices[:0]
		return
	}
	// 重置长度，保留底层数组
	s.filteredRuleIndices = s.filteredRuleIndices[:0]

	if s.ruleFilter == "" && len(s.selectedTypes) == 0 && s.hitSortMode == 0 {
		for i := range s.rules {
			s.filteredRuleIndices = append(s.filteredRuleIndices, i)
		}
		return
	}

	var hits []int
	if s.hitSortMode > 0 {
		hits = make([]int, len(s.rules))
	}
	var match func(string) bool
	var keywords []string
	if s.ruleFilter != "" {
		if s.FilterEngine == FilterEngineSubstring {
			keywords = strings.Fields(strings.ToLower(s.ruleFilter))
		} else {
			match = (common.SearchQuery{Text: s.ruleFilter, Engine: s.FilterEngine}).Matcher(common.MatchAllKeywords)
		}
	}
	var digits [20]byte
rules:
	for i := range s.rules {
		r := &s.rules[i]
		if len(s.selectedTypes) > 0 && !slices.Contains(s.selectedTypes, filterTypeName(r.Type)) {
			continue
		}
		if match != nil {
			suffix := ""
			if r.NoResolve {
				suffix = " no-resolve"
			}
			if !match(r.Type + " " + r.Payload + " " + r.Proxy + suffix + " " + strconv.Itoa(i+1)) {
				continue
			}
		}
		// 子串关键词不跨空格，可分字段匹配，省去每条规则拼接和转小写的开销。
		for _, word := range keywords {
			if !common.ContainsLower(r.Type, word) && !common.ContainsLower(r.Payload, word) && !common.ContainsLower(r.Proxy, word) &&
				(!r.NoResolve || !strings.Contains("no-resolve", word)) && !strings.Contains(string(strconv.AppendInt(digits[:0], int64(i+1), 10)), word) {
				continue rules
			}
		}
		if hits != nil {
			hits[i] = ruleHits(s.hitCounts, *r)
			if s.hitSortMode == 2 && hits[i] <= 0 {
				continue
			}
		}
		s.filteredRuleIndices = append(s.filteredRuleIndices, i)
	}
	if hits != nil {
		// 以原始行号作为次序，命中数相同的规则仍按配置顺序展示。
		slices.SortFunc(s.filteredRuleIndices, func(i, j int) int {
			if hits[i] == hits[j] {
				return i - j
			}
			return cmp.Compare(hits[j], hits[i])
		})
	}
}

// extractAvailableTypes 从规则中提取所有可用的规则类型
func (s *State) extractAvailableTypes() {
	rawTypes := make(map[string]struct{})
	for i := range s.rules {
		if name := s.rules[i].Type; name != "" {
			rawTypes[name] = struct{}{}
		}
	}
	typeSet := make(map[string]struct{}, len(rawTypes))
	for name := range rawTypes {
		typeSet[filterTypeName(name)] = struct{}{}
	}
	s.availableTypes = make([]string, 0, len(typeSet))
	for t := range typeSet {
		s.availableTypes = append(s.availableTypes, t)
	}
	slices.Sort(s.availableTypes)
	s.selectedTypes = slices.DeleteFunc(slices.Clone(s.selectedTypes), func(name string) bool {
		_, present := typeSet[name]
		return !present
	})
}

// isTypeSelected 检查类型是否已被选中
func (s State) isTypeSelected(typeName string) bool {
	for _, t := range s.selectedTypes {
		if t == typeName {
			return true
		}
	}
	return false
}

// removeString 从切片中移除指定字符串
func removeString(slice []string, target string) []string {
	result := make([]string, 0, len(slice))
	for _, s := range slice {
		if s != target {
			result = append(result, s)
		}
	}
	return result
}
