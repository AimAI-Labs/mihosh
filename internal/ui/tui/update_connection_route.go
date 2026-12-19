package tui

import (
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
)

func (m Model) applyConnectionRoute(msg messages.ConnectionRouteMsg) (Model, tea.Cmd) {
	var active bool
	m.connsState, active = m.connsState.AcceptRoute(msg.ID)
	if m.currentPage != layout.PageConnections || !active {
		return m, nil
	}
	if msg.Reason != "" {
		m.publishNotice(i18n.T("connections.route."+msg.Reason), messages.NoticeWarning)
		return m, nil
	}

	var cmd tea.Cmd
	if msg.Group {
		m.nodesState = m.nodesState.ApplyGroups(msg.Groups, msg.GroupOrder)
		var found bool
		m.nodesState, found = m.nodesState.FocusConnectionGroup(msg.GroupName)
		if !found {
			m.publishNotice(i18n.T("connections.route.group_missing"), messages.NoticeWarning)
			return m, nil
		}
		m.onPageLeave()
		m.currentPage = layout.PageNodes
		cmd = m.onPageChange()
	} else {
		m.rulesState = m.rulesState.FocusConnectionRule(msg.Rules, msg.RuleIndex)
		m.onPageLeave()
		m.currentPage = layout.PageRules
		if msg.Provider != "" {
			m.rulesState, cmd = m.rulesState.Update(messages.OpenProvidersMsg{Kind: model.RuleProvider, Name: msg.Provider})
		}
	}
	m.connsState = m.connsState.FinishRouteNavigation()
	return m, cmd
}

func (m Model) applyLogRoute(msg messages.LogRouteMsg) (Model, tea.Cmd) {
	var active bool
	m.logsState, active = m.logsState.AcceptRoute(msg.ID)
	if m.currentPage != layout.PageLogs || !active {
		return m, nil
	}
	if msg.Reason != "" {
		m.publishNotice(i18n.T("connections.route."+msg.Reason), messages.NoticeWarning)
		return m, nil
	}

	var cmd tea.Cmd
	if msg.Group {
		m.nodesState = m.nodesState.ApplyGroups(msg.Groups, msg.GroupOrder)
		var found bool
		m.nodesState, found = m.nodesState.FocusConnectionGroup(msg.GroupName)
		if !found {
			m.publishNotice(i18n.T("connections.route.group_missing"), messages.NoticeWarning)
			return m, nil
		}
		m.onPageLeave()
		m.currentPage = layout.PageNodes
		cmd = m.onPageChange()
	} else {
		m.rulesState = m.rulesState.FocusConnectionRule(msg.Rules, msg.RuleIndex)
		m.onPageLeave()
		m.currentPage = layout.PageRules
		if msg.Provider != "" {
			m.rulesState, cmd = m.rulesState.Update(messages.OpenProvidersMsg{Kind: model.RuleProvider, Name: msg.Provider})
		}
	}
	m.logsState = m.logsState.FinishRouteNavigation()
	return m, cmd
}
