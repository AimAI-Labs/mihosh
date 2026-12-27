package tui

import (
	"slices"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/connections"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/nodes"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/rules"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/sub"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/trace"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
)

// connRefreshInterval 连接刷新间隔
const connRefreshInterval = 1 * time.Second

const autoRefreshSyncedTicks = 1

// connTick 创建连接页面定时器
func connTick() tea.Cmd {
	return tea.Tick(connRefreshInterval, func(t time.Time) tea.Msg {
		return messages.ConnTickMsg(t)
	})
}

func (m *Model) ensureConnTick() tea.Cmd {
	if m.connTickActive {
		return nil
	}
	m.connTickActive = true
	return connTick()
}

func autoRefreshTick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg {
		return messages.AutoRefreshTickMsg(t)
	})
}

func subAutoUpdateTick() tea.Cmd {
	return tea.Tick(time.Minute, func(t time.Time) tea.Msg {
		return messages.SubAutoUpdateTickMsg(t)
	})
}

func (m Model) handleWSMessages(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.applyWSMessage(msg)
	if next.notice.ID != m.notice.ID {
		cmd = tea.Batch(cmd, next.notice.ExpiryCmd())
	}
	return next, cmd
}

func (m Model) applyWSMessage(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case messages.CoreHTTPMsg:
		if m.client == nil || msg.Generation != m.client.Generation() {
			return m, nil
		}
		return m.applyWSMessage(msg.Payload)

	case tea.BatchMsg:
		return m, tea.Batch(msg...)

	case messages.CoreWSBatchMsg:
		if m.wsClient != nil && msg.Generation == m.wsClient.Generation() {
			m.applyStreamBatch(msg)
		}
		return m, listenWSMessages(m.wsCtx, m.wsInbox)
	}

	if next, cmd, handled := m.applyControllerEvent(msg); handled {
		return next, cmd
	}
	if next, cmd, handled := m.applyCoreEvent(msg); handled {
		return next, cmd
	}
	if next, cmd, handled := m.applyConfigEvent(msg); handled {
		return next, cmd
	}
	if next, cmd, handled := m.applySubEvent(msg); handled {
		return next, cmd
	}

	switch msg := msg.(type) {
	case messages.ConnectionRouteMsg:
		return m.applyConnectionRoute(msg)

	case messages.LogRouteMsg:
		return m.applyLogRoute(msg)

	case messages.OpenTraceMsg:
		var cmd tea.Cmd
		m.trace, cmd = m.trace.Show(msg.Target)
		return m, cmd

	case trace.JumpGroupMsg:
		m.onPageLeave()
		m.currentPage = layout.PageNodes
		if next, found := m.nodesState.FocusConnectionGroup(msg.Group); found {
			m.nodesState = next
		}
		return m, m.onPageChange()

	case trace.QuickRuleMsg:
		m.onPageLeave()
		m.currentPage = layout.PageRules
		m.rulesState = m.rulesState.OpenAddRuleWithTarget(msg.Target)
		return m, m.onPageChange()

	case messages.ProviderResultMsg:
		if msg.Kind == model.ProxyProvider {
			m.nodesState, _ = m.nodesState.Update(msg)
		} else {
			m.rulesState, _ = m.rulesState.Update(msg)
		}

	case messages.GroupsMsg:
		prevProxy, _, _ := m.nodesState.GetActiveProxyAndDelay()
		m.nodesState = m.nodesState.ApplyGroups(msg.Groups, msg.OrderedNames)
		nextProxy, _, _ := m.nodesState.GetActiveProxyAndDelay()
		if prevProxy != "" && nextProxy != "" && nextProxy != prevProxy {
			m.connsState = m.connsState.MarkCurrentIPStale()
		}

	case messages.ProxiesMsg:
		m.nodesState = m.nodesState.ApplyProxies(msg)
		m.connsState = m.connsState.SetPolicyGroups(m.nodesState.GroupNames)
		m.logsState = m.logsState.SetPolicyGroups(m.nodesState.GroupNames)

	case messages.ConfigModeMsg:
		m.modeSequence = messages.NextNodeSequence()
		prevMode := m.nodesState.Mode
		m.nodesState = m.nodesState.ApplyConfigMode(msg.Mode)
		if prevMode != "" && msg.Mode != "" && !strings.EqualFold(prevMode, msg.Mode) {
			m.connsState = m.connsState.MarkCurrentIPStale()
			m.notice.Record(messages.NoticeMsg{Text: i18n.Tf("statusbar.mode_changed", layout.StatusModeLabel(msg.Mode)), Level: messages.NoticeSuccess})
		}

	case messages.NodeSnapshotMsg:
		if msg.Sequence != 0 {
			msg.HasMode = msg.HasMode && msg.Sequence >= m.modeSequence
			msg.HasProxies = msg.HasProxies && msg.Sequence >= m.proxySequence
			if msg.HasMode {
				m.modeSequence = msg.Sequence
			}
			if msg.HasProxies {
				m.proxySequence = msg.Sequence
			}
		}
		prevProxy, _, _ := m.nodesState.GetActiveProxyAndDelay()
		previousMode := m.nodesState.Mode
		if msg.HasProxies {
			m.nodesState = m.nodesState.ApplySnapshot(msg.Result)
			m.connsState = m.connsState.SetPolicyGroups(m.nodesState.GroupNames)
			m.logsState = m.logsState.SetPolicyGroups(m.nodesState.GroupNames)
		}
		if msg.HasMode {
			m.nodesState = m.nodesState.ApplyConfigMode(msg.Result.Mode)
		}
		nextProxy, _, _ := m.nodesState.GetActiveProxyAndDelay()
		if prevProxy != "" && nextProxy != prevProxy || !strings.EqualFold(previousMode, m.nodesState.Mode) {
			m.connsState = m.connsState.MarkCurrentIPStale()
		}
		m.publishError(msg.Err)

	case messages.ConnectionsMsg:
		m.connsState = m.connsState.ApplyConnections(msg.Resp)
		if msg.Resp != nil {
			m.rulesState = m.rulesState.RecordConnectionHits(msg.Resp.Connections)
			if m.chartData != nil {
				m.chartData.AddConnCountData(len(msg.Resp.Connections))
			}
		}

	case messages.MemoryWSMsg:
		m.applyStreamBatch(messages.CoreWSBatchMsg{Memory: &msg})

	case messages.TrafficWSMsg:
		m.applyStreamBatch(messages.CoreWSBatchMsg{Traffic: &msg})

	case messages.ConnectionsWSMsg:
		// 直接派发的消息可能仍被调用方持有，只有收件箱批次转移所有权。
		msg.Data.Connections = slices.Clone(msg.Data.Connections)
		m.applyStreamBatch(messages.CoreWSBatchMsg{Connections: &msg})

	case messages.LogsWSMsg:
		m.applyStreamLogs([]model.LogEntry{{Type: msg.LogType, Payload: msg.Payload, Timestamp: time.Now()}}, 0)

	case messages.LogIPResolvedMsg:
		m.logsState = m.logsState.ApplyIPResolved(msg.IP, msg.Resolved)

	case messages.RulesMsg:
		m.rulesState = m.rulesState.ApplyRules(msg)

	case messages.SiteTestMsg:
		var cmd tea.Cmd
		m.connsState, cmd = m.connsState.CompleteSiteTest(msg)
		return m, cmd

	case messages.UnlockTestMsg, messages.UnlockBatchNodesMsg, messages.UnlockBatchReadyMsg:
		var cmd tea.Cmd
		m.connsState, cmd = m.connsState.Update(msg)
		return m, cmd

	case messages.DNSQueryResultMsg:
		var cmd tea.Cmd
		m.connsState, cmd = m.connsState.Update(msg)
		return m, cmd

	case messages.TestDoneMsg:
		var cmd tea.Cmd
		testing := m.nodesState.Testing
		m.nodesState, cmd = m.nodesState.CompleteTest(msg)
		if testing && !m.nodesState.Testing {
			result := m.nodesState.TestResultsNotice()
			if result.Text == "" {
				result.Text = i18n.T("statusbar.test_completed")
			}
			m.notice.Record(result)
		}
		return m, cmd

	case messages.IPInfoMsg:
		m.connsState = m.connsState.ApplyIPInfoMsg(msg)

	case messages.CurrentIPInfoMsg, messages.CurrentIPProbesMsg:
		var cmd tea.Cmd
		m.connsState, cmd = m.connsState.Update(msg)
		return m, cmd

	case messages.FilteredConnectionsClosedMsg:
		if msg.Failed > 0 {
			m.publishNotice(i18n.Tf("conns.close_matched_partial", msg.Closed, msg.Failed), messages.NoticeWarning)
		} else if msg.Closed > 0 {
			m.publishNotice(i18n.Tf("conns.close_matched_done", msg.Closed), messages.NoticeSuccess)
		}

	case messages.PlaceholderTickMsg:
		m.placeholderTickActive = false
		if !m.coreUnavailable() {
			return m, nil
		}
		m.placeholderState = m.placeholderState.Advance()
		return m, m.placeholderTickCmd()

	case messages.BrandingTickMsg:
		cmd := m.settingsState.AdvanceBranding(m.currentPage == layout.PageSettings)
		return m, cmd

	case messages.ConnTickMsg:
		m.connTickActive = false
		if m.currentPage == layout.PageConnections {
			var cmd tea.Cmd
			m.connsState, cmd = m.connsState.Update(msg)
			return m, tea.Batch(m.ensureConnTick(), cmd)
		}

	case messages.AutoRefreshTickMsg:
		m.uiTickPending = false
		m.syncProcessLogs()
		var sysStatus tea.Cmd
		if m.showsExternalSystemStatus() {
			m.coreState, sysStatus = m.coreState.PollExternalSystemStatus()
		}
		interval := m.autoRefreshInterval()
		m.advanceAutoRefreshTransientState()
		if interval <= 0 {
			m.autoRefreshRemaining = 0
			m.autoRefreshSynced = false
			m.autoRefreshSyncedTTL = 0
			return m, sysStatus
		}
		if m.autoRefreshRemaining <= 0 || m.autoRefreshRemaining > interval {
			m.autoRefreshRemaining = interval
		}
		m.autoRefreshRemaining--
		if m.autoRefreshRemaining <= 0 {
			m.autoRefreshRemaining = interval
			if !m.connectionReady {
				return m, sysStatus
			}
			cmd := m.startAutoRefresh(false)
			return m, tea.Batch(sysStatus, cmd)
		}
		return m, sysStatus

	case messages.AutoRefreshMsg:
		if msg.Sequence != 0 && m.refreshPending == msg.Sequence {
			m.refreshPending = 0
			if m.refreshAgain {
				m.refreshAgain = false
				cmd := m.startAutoRefresh(false)
				return m, cmd
			}
		}
		if msg.Sequence < m.modeSequence || msg.Sequence < m.proxySequence {
			return m, nil
		}
		if msg.Err != nil {
			m.publishError(msg.Err)
			return m, nil
		}
		m.modeSequence, m.proxySequence = msg.Sequence, msg.Sequence
		m.nodesState = m.nodesState.ApplySnapshot(msg.Result)
		m.nodesState = m.nodesState.ApplyConfigMode(msg.Result.Mode)
		m.autoRefreshSynced = true
		m.autoRefreshSyncedTTL = autoRefreshSyncedTicks
		if msg.Changed {
			m.publishNotice(i18n.T("status.auto_refreshed"), messages.NoticeInfo)
			m.connsState = m.connsState.MarkCurrentIPStale()
			if m.currentPage == layout.PageConnections {
				var cmd tea.Cmd
				m.connsState, cmd = m.connsState.EnsureCurrentIP()
				return m, cmd
			}
		}

	case messages.ErrMsg:
		m.publishError(msg.Err)

	case messages.NoticeMsg:
		m.notice.Publish(msg)

	case messages.NoticeExpiredMsg:
		m.notice.Expire(msg.ID)
	}
	if m.controllers.Editing() {
		var cmd tea.Cmd
		m.controllers, cmd = m.controllers.UpdateEditor(msg)
		return m, cmd
	}
	if m.trace.Open {
		var cmd tea.Cmd
		m.trace, cmd = m.trace.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m *Model) applyStreamBatch(msg messages.CoreWSBatchMsg) {
	for _, status := range msg.Status {
		if status != nil {
			m.wsFailures[status.Stream] = status.Err
		}
	}
	if msg.Memory != nil && m.chartData != nil {
		m.chartData.AddMemorySample(msg.Memory.Memory, msg.Memory.OSLimit)
	}
	if msg.Traffic != nil && m.chartData != nil {
		m.chartData.AddSpeedData(msg.Traffic.Up, msg.Traffic.Down)
	}
	if msg.Connections != nil {
		m.connsState = m.connsState.ConsumeWSConnections(msg.Connections.Data)
		if m.chartData != nil {
			m.chartData.AddConnCountData(len(msg.Connections.Data.Connections))
		}
	}
	if len(msg.Logs) != 0 || msg.DroppedLogs != 0 {
		m.applyStreamLogs(msg.Logs, msg.DroppedLogs)
	}
}

func (m *Model) applyStreamLogs(entries []model.LogEntry, dropped uint64) {
	if !m.usesProcessLogs() {
		m.logsState = m.logsState.AppendLogs(entries, dropped)
	}

}

func (m *Model) advanceAutoRefreshTransientState() {
	if m.autoRefreshSyncedTTL > 0 {
		m.autoRefreshSyncedTTL--
		if m.autoRefreshSyncedTTL == 0 {
			m.autoRefreshSynced = false
		}
	}
}

func (m *Model) showsExternalSystemStatus() bool {
	return !m.usingSavedController() && m.currentPage == layout.PageCore && m.coreState.ShowsExternalSystemStatus() &&
		(m.config == nil || m.config.Core.ExternalController == "")
}

func (m *Model) ensureUITick() tea.Cmd {
	needTick := m.autoRefreshInterval() > 0 || m.autoRefreshSyncedTTL > 0 ||
		m.usesProcessLogs() || m.showsExternalSystemStatus()
	if m.uiTickPending || !needTick {
		return nil
	}
	m.uiTickPending = true
	return autoRefreshTick()
}

func (m *Model) autoRefreshInterval() int {
	if m.config == nil {
		return 0
	}
	return m.config.AutoRefreshInterval
}

// fetchNodes 批量拉取节点信息（用于端点切换后刷新）。
func (m *Model) fetchNodes() tea.Cmd {
	return nodes.FetchSnapshot(m.client, true)
}

func (m *Model) startAutoRefresh(force bool) tea.Cmd {
	if m.refreshPending != 0 {
		m.refreshAgain = m.refreshAgain || force
		return nil
	}
	m.refreshPending = messages.NextNodeSequence()
	return fetchAutoRefresh(m.client, m.nodesState, m.refreshPending)
}

// refreshOnConnect 每次连接就绪进入界面时自动触发一次全量刷新，避免部分页面或状态栏信息未及时展示。
func (m *Model) refreshOnConnect() tea.Cmd {
	var cmds []tea.Cmd
	if m.client != nil {
		cmds = append(cmds,
			m.startAutoRefresh(true),
			connections.FetchConnections(m.client),
			rules.FetchRules(m.client),
		)
		if m.usingSavedController() {
			cmds = append(cmds, fetchMemory(m.client))
		}
	}
	if !m.usingSavedController() {
		if m.profileSvc != nil {
			cmds = append(cmds, sub.FetchSubs(m.profileSvc))
		}
		if m.coreSvc != nil {
			cmds = append(cmds, m.coreState.Refresh())
		}
	}
	return tea.Batch(cmds...)
}

func (m *Model) requestStoredConfig(load func() (*service.Config, error)) tea.Cmd {
	m.storedConfigRequest++
	request := m.storedConfigRequest
	return func() tea.Msg {
		cfg, err := load()
		return messages.StoredConfigLoadedMsg{Request: request, Config: cfg, Err: err}
	}
}

func (m *Model) applyStoredConfig(cfg *service.Config) {
	m.storedConfigRequest++
	previousLanguage := ""
	previousTheme := ""
	if m.config != nil {
		previousLanguage = m.config.Language
		previousTheme = m.config.Theme
	}
	m.config = cfg
	m.settingsState.SetConfig(cfg)
	m.subState = m.subState.WithDiffOptions(cfg.FileDiffOptions)
	m.nodesState = m.nodesState.UpdateTestPreferences(cfg.TestURL, cfg.Timeout, cfg.AutoDisconnect, cfg.GroupTestURLs).ApplyGroupPrefs(cfg.PinnedGroups, cfg.HiddenGroups)
	m.connsState = m.connsState.UpdateTimeout(cfg.Timeout).SetDeviceAliases(cfg.DeviceAliases).SetCustomProbes(cfg.SiteTests, cfg.CustomUnlockProbes).SetServices(m.configSvc, m.coreSvc)
	if cfg.Language != previousLanguage {
		i18n.SetLanguageOverride(cfg.Language)
	}
	if cfg.Theme != "" && cfg.Theme != previousTheme {
		theme.SetTheme(cfg.Theme)
	}
	theme.SetBorderStyle(cfg.BorderStyle)
}
