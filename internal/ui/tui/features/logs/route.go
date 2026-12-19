package logs

import (
	"slices"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	domainrules "github.com/AimAI-Labs/mihosh/internal/domain/rules"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
)

func (s State) locateRoute(parsed *ParsedLog, group bool) (State, tea.Cmd) {
	if s.routePending {
		return s, nil
	}
	if parsed == nil || (group && len(parsed.Chains) == 0) || (!group && parsed.RuleType == "") {
		return s, func() tea.Msg {
			reason := "connections.route.rule_missing"
			if group {
				reason = "connections.route.chain_missing"
			}
			return messages.NoticeMsg{Text: i18n.T(reason), Level: messages.NoticeWarning}
		}
	}
	s.routeRequest++
	s.routePending = true
	id := s.routeRequest
	synthetic := model.Connection{
		Rule:        parsed.RuleType,
		RulePayload: parsed.RulePayload,
		Chains:      append([]string(nil), parsed.Chains...),
	}
	return s, messages.CoreRequest(s.client, func(client *service.Client) tea.Msg {
		result := messages.LogRouteMsg{ID: id, Group: group, RuleIndex: -1}
		if client == nil {
			result.Reason = "unavailable"
			return result
		}
		var candidates []string
		if group {
			var err error
			result.Groups, result.GroupOrder, err = client.GetGroups()
			if err != nil {
				result.Reason = "unavailable"
				return result
			}
			candidates = domainrules.ConnectionGroupCandidates(synthetic, result.Groups)
			switch len(candidates) {
			case 0:
				result.Reason = "group_missing"
				return result
			case 1:
				result.GroupName = candidates[0]
				return result
			}
		}
		current, err := client.GetRules()
		if err != nil {
			result.Reason = "unavailable"
			return result
		}
		index, reason := domainrules.ConnectionRule(synthetic, current.Rules)
		if group {
			if reason != "" || !slices.Contains(candidates, current.Rules[index].Proxy) {
				result.Reason = "ambiguous"
			} else {
				result.GroupName = current.Rules[index].Proxy
			}
			return result
		}
		result.Reason, result.Rules, result.RuleIndex = reason, current.Rules, index
		if reason == "" {
			rule := current.Rules[index]
			if strings.EqualFold(rule.Type, "RuleSet") || strings.EqualFold(rule.Type, "RULE-SET") {
				result.Provider = rule.Payload
			}
		}
		return result
	})
}

func (s State) AcceptRoute(id uint64) (State, bool) {
	if s.routeRequest != id || !s.routePending {
		return s, false
	}
	s.routePending = false
	return s, true
}

func (s State) FinishRouteNavigation() State {
	s.detailMode = false
	s.detailLog = nil
	s.detailParsed = nil
	s.detailResolved = nil
	s.detailSourcePrivate = false
	s.detailScroll = 0
	return s
}
