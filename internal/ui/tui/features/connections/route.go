package connections

import (
	"slices"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	domainrules "github.com/AimAI-Labs/mihosh/internal/domain/rules"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	tea "github.com/charmbracelet/bubbletea"
)

func (s State) locateRoute(group bool) (State, tea.Cmd) {
	if s.connDetailSnapshot == nil || s.routePending {
		return s, nil
	}
	s.routeRequest++
	s.routePending = true
	id, conn := s.routeRequest, *s.connDetailSnapshot
	return s, messages.CoreRequest(s.client, func(client *service.Client) tea.Msg {
		result := messages.ConnectionRouteMsg{ID: id, Group: group, RuleIndex: -1}
		if client == nil {
			result.Reason = "unavailable"
			return result
		}
		var candidates []string
		if group {
			if len(conn.Chains) == 0 {
				result.Reason = "chain_missing"
				return result
			}
			var err error
			result.Groups, result.GroupOrder, err = client.GetGroups()
			if err != nil {
				result.Reason = "unavailable"
				return result
			}
			candidates = domainrules.ConnectionGroupCandidates(conn, result.Groups)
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
		index, reason := domainrules.ConnectionRule(conn, current.Rules)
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
	if s.routeRequest != id || !s.routePending || !s.connDetailMode {
		return s, false
	}
	s.routePending = false
	return s, true
}

func (s State) FinishRouteNavigation() State {
	s.closeConnectionDetail()
	return s
}
