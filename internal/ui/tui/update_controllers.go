package tui

import (
	"context"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/bootstrap"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/controllers"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/sub"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
)

func (m Model) usingSavedController() bool {
	return m.controllers.Current.Name != ""
}

func (m Model) controllerReadOnly() bool {
	return m.usingSavedController() && !m.controllers.Current.AllowsRuntimeControl()
}

func (m Model) openControllers() (tea.Model, tea.Cmd) {
	m.closeStatusMenu(true)
	var cmd tea.Cmd
	m.controllers, cmd = m.controllers.Show()
	return m, cmd
}

func (m Model) applyControllerEvent(msg tea.Msg) (Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case messages.ControllersListedMsg:
		prevAccess := m.controllers.Current.AccessMode()
		m.controllers = m.controllers.Listed(msg)
		if m.usingSavedController() && m.controllers.Current.AccessMode() != prevAccess {
			if m.client != nil {
				m.client.UpdateAccess(m.controllers.Current.Address, m.controllers.Current.Secret, m.controllers.Current.AccessMode())
			}
			changed := messages.CoreTargetChangedMsg{
				ReadOnly: m.controllerReadOnly(),
				Remote:   true,
			}
			m.coreState, _ = m.coreState.Update(changed)
			m.rulesState, _ = m.rulesState.Update(changed)
			m.connsState, _ = m.connsState.Update(changed)
			m.nodesState, _ = m.nodesState.Update(changed)
			m.logsState, _ = m.logsState.Update(changed)
		}
		return m, nil, true

	case messages.ControllerPickedMsg:
		if !m.controllers.Accepts(msg.ID) {
			return m, nil, true
		}
		ctx := m.wsCtx
		if ctx == nil {
			ctx = context.Background()
		}
		entry := msg.Entry
		id := msg.ID
		return m, func() tea.Msg {
			if entry.Name == "" {
				cfg, target, err := bootstrap.DiscoverTarget()
				if err != nil {
					cfg = nil
				}
				version, checkErr := service.CheckController(ctx, target.Endpoint)
				return messages.ControllerVerifiedMsg{
					ID:      id,
					Entry:   entry,
					Target:  target,
					Config:  cfg,
					Version: version,
					Err:     checkErr,
				}
			}
			endpoint := service.MihomoEndpoint{ExternalController: entry.Address, Secret: entry.Secret}
			version, err := service.CheckController(ctx, endpoint)
			return messages.ControllerVerifiedMsg{
				ID:      id,
				Entry:   entry,
				Target:  service.MihomoTarget{Endpoint: endpoint},
				Version: version,
				Err:     err,
			}
		}, true

	case messages.ControllerVerifiedMsg:
		if !m.controllers.Accepts(msg.ID) {
			return m, nil, true
		}
		m.controllers = m.controllers.Verified(msg)
		if msg.Entry.Name != "" && msg.Err != nil {
			return m, nil, true
		}
		m.targetRequest++
		m.targetPending = nil
		if msg.Entry.Name == "" && msg.Config != nil {
			m.applyStoredConfig(msg.Config)
		}
		m.updateCoreTarget(msg.Target, coreTargetSwitch)
		m.guideState = m.guideState.Dismiss()
		m.clearErrorNotice()
		m.connectionChecked = true
		m.connectionChecking = false
		m.connectionReady = msg.Err == nil
		if msg.Entry.Name == "" {
			m.coreState, _ = m.coreState.Update(messages.CoreConnectionMsg{
				Epoch:   m.connectionEpoch,
				Version: msg.Version,
				Err:     msg.Err,
			})
			m.syncProcessLogs()
		}
		m.publishNotice(i18n.Tf("controllers.switched", m.controllers.Label()), messages.NoticeSuccess)
		if msg.Err != nil {
			cmds := []tea.Cmd{m.placeholderTickCmd()}
			if m.coreSvc != nil {
				cmds = append(cmds, m.coreState.Refresh())
			}
			if m.profileSvc != nil {
				cmds = append(cmds, sub.FetchSubs(m.profileSvc))
			}
			return m, tea.Batch(cmds...), true
		}
		var stream tea.Cmd
		if !m.wsStarted && m.wsClient != nil && m.wsInbox != nil {
			m.wsStarted = true
			stream = startWSStreams(m.wsCtx, m.wsClient, m.wsInbox)
		}
		if m.autoRefreshInterval() > 0 {
			m.autoRefreshRemaining = m.autoRefreshInterval()
		}
		return m, tea.Batch(stream, m.refreshOnConnect()), true
	}
	return m, nil, false
}

func (m Model) remoteStatusSnapshot() controllers.StatusSnapshot {
	group := m.nodesState.ResolveActiveGroupName()
	node, delay, _ := m.nodesState.GetActiveProxyAndDelay()
	var conns int
	var hasConns bool
	if m.connsState.Connections != nil {
		conns = len(m.connsState.Connections.Connections)
		hasConns = true
	}
	var mem int64
	var hasMem bool
	if m.chartData != nil && len(m.chartData.MemoryHistory) > 0 {
		mem = m.chartData.MemoryHistory[len(m.chartData.MemoryHistory)-1]
		hasMem = true
	}
	return controllers.StatusSnapshot{
		Instance:       m.controllers.Label(),
		Address:        m.controllers.Current.Address,
		Version:        m.controllers.Version,
		Mode:           layout.StatusModeLabel(m.nodesState.Mode),
		ActiveGroup:    group,
		ActiveNode:     node,
		ActiveDelay:    delay,
		Connections:    conns,
		HasConns:       hasConns,
		Memory:         mem,
		HasMemory:      hasMem,
		Connected:      m.connectionReady,
		Connecting:     m.connectionChecking,
		RuntimeControl: m.controllers.Current.AllowsRuntimeControl(),
	}
}
