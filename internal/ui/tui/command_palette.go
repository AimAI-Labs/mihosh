package tui

import (
	"fmt"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/palette"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/preferences"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/help"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/nodes"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
)

func (m *Model) openCommandPalette() {
	m.cancelPendingMetricClick()
	m.statusMenu = statusMenuState{
		kind:         statusMenuPalette,
		palette:      palette.New(m.buildCommandPaletteItems()),
		metricClicks: m.statusMenu.metricClicks,
		nextClickID:  m.statusMenu.nextClickID,
		now:          m.statusMenu.now,
		clickDelay:   m.statusMenu.clickDelay,
	}
}

func (m Model) handleCommandPaletteKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		m.onAppQuit()
		return m, tea.Quit
	case "ctrl+k":
		m.closeStatusMenu(false)
		return m, nil
	}
	next, action := m.statusMenu.palette.HandleKey(msg)
	m.statusMenu.palette = next
	switch action {
	case palette.ActionClose:
		m.closeStatusMenu(false)
		return m, nil
	case palette.ActionExecute:
		cmd, ok := next.Selected()
		m.closeStatusMenu(false)
		if !ok {
			return m, nil
		}
		return m.executePaletteCommand(cmd.ID)
	}
	return m, nil
}

func (m *Model) commandPaletteLayout() palette.Layout {
	hints := []common.InlineHelpHint{
		{Key: "↑↓", Desc: i18n.T("core.inline.select")},
		{Key: "Enter", Desc: i18n.T("core.inline.run"), Tone: common.InlineHelpTonePrimary},
		{Key: "Esc", Desc: i18n.T("settings.sync.close"), Tone: common.InlineHelpToneWarning},
	}
	return m.statusMenu.palette.Layout(
		i18n.T("palette.title"),
		i18n.T("palette.placeholder"),
		i18n.T("palette.empty"),
		hints,
		m.width,
		m.height,
	)
}

func (m Model) renderCommandPalette() dialog.Dialog {
	return m.commandPaletteLayout().Modal.Dialog
}

func (m Model) buildCommandPaletteItems() []palette.Command {
	catPage := i18n.T("palette.cat.page")
	catMode := i18n.T("palette.cat.mode")
	catGroup := i18n.T("palette.cat.group")
	catAction := i18n.T("palette.cat.action")

	items := []palette.Command{
		{ID: "page:core", Category: catPage, Title: i18n.T("title.core"), Keywords: "core overview status"},
		{ID: "page:nodes", Category: catPage, Title: i18n.T("title.nodes"), Keywords: "nodes proxy group"},
		{ID: "page:connections", Category: catPage, Title: i18n.T("title.connections"), Keywords: "connections traffic topn"},
		{ID: "page:rules", Category: catPage, Title: i18n.T("title.rules"), Keywords: "rules match policy"},
		{ID: "page:logs", Category: catPage, Title: i18n.T("title.logs"), Keywords: "logs debug"},
		{ID: "page:sub", Category: catPage, Title: i18n.T("title.sub"), Keywords: "subscriptions profiles"},
		{ID: "page:settings", Category: catPage, Title: i18n.T("title.settings"), Keywords: "settings theme sync"},
	}

	readOnly := m.controllerReadOnly()
	if m.connectionReady && m.client != nil && !readOnly {
		for _, mode := range statusModes {
			sub := ""
			if strings.EqualFold(mode, m.nodesState.Mode) {
				sub = i18n.T("palette.current")
			}
			items = append(items, palette.Command{
				ID:       "mode:" + mode,
				Category: catMode,
				Title:    fmt.Sprintf("%s (%s)", layout.StatusModeLabel(mode), mode),
				Subtitle: sub,
				Keywords: "mode " + mode,
			})
		}
	}

	for _, groupName := range m.nodesState.GroupNames {
		sub := ""
		if g, ok := m.nodesState.Groups[groupName]; ok && g.Now != "" {
			sub = g.Now
		}
		items = append(items, palette.Command{
			ID:       "group:" + groupName,
			Category: catGroup,
			Title:    groupName,
			Subtitle: sub,
			Keywords: "group proxy " + groupName,
		})
	}

	items = append(items,
		palette.Command{ID: "action:refresh", Category: catAction, Title: i18n.T("palette.action.refresh"), Keywords: "refresh reload r"},
		palette.Command{ID: "action:trace", Category: catAction, Title: i18n.T("trace.title"), Keywords: "trace xray route diagnose dns rule chain"},
		palette.Command{ID: "action:doctor", Category: catAction, Title: i18n.T("cli.doctor.short"), Keywords: "doctor health diagnose check"},
		palette.Command{ID: "action:check_update", Category: catAction, Title: i18n.T("palette.action.check_update"), Keywords: "update upgrade version release check"},
		palette.Command{ID: "action:controllers", Category: catAction, Title: i18n.T("palette.action.controllers"), Keywords: "controllers switch remote alt+c"},
		palette.Command{ID: "action:help", Category: catAction, Title: i18n.T("palette.action.help"), Keywords: "help keybindings ?"},
	)

	if m.connectionReady && m.client != nil && !readOnly {
		if proxy, _, ok := m.nodesState.GetActiveProxyAndDelay(); ok {
			items = append(items, palette.Command{
				ID:       "action:test_active",
				Category: catAction,
				Title:    i18n.T("palette.action.test_active"),
				Subtitle: proxy,
				Keywords: "test delay latency benchmark",
			})
		}
		items = append(items,
			palette.Command{ID: "action:flush_dns", Category: catAction, Title: i18n.T("settings.action.flush_dns"), Keywords: "flush dns cache"},
			palette.Command{ID: "action:flush_fakeip", Category: catAction, Title: i18n.T("settings.action.flush_fakeip"), Keywords: "flush fakeip cache"},
			palette.Command{
				ID:       "action:cycle_auto_disconnect",
				Category: catAction,
				Title:    i18n.T("palette.action.auto_disconnect"),
				Subtitle: currentAutoDisconnectLabel(m.config),
				Keywords: "disconnect switch stale connections",
			},
		)
	}

	items = append(items, palette.Command{
		ID:       "action:quit",
		Category: catAction,
		Title:    i18n.T("palette.action.quit"),
		Keywords: "quit exit",
	})
	return items
}

func (m Model) executePaletteCommand(id string) (tea.Model, tea.Cmd) {
	switch {
	case strings.HasPrefix(id, "page:"):
		target, ok := palettePageTarget(strings.TrimPrefix(id, "page:"))
		if !ok {
			return m, nil
		}
		if m.currentPage != target {
			m.onPageLeave()
			m.currentPage = target
			return m, m.onPageChange()
		}
		return m, nil

	case strings.HasPrefix(id, "mode:"):
		mode := strings.TrimPrefix(id, "mode:")
		if m.connectionReady && m.client != nil && !m.controllerReadOnly() && !strings.EqualFold(mode, m.nodesState.Mode) {
			return m, nodes.UpdateConfigModeWithDisconnect(m.client, mode, currentAutoDisconnectLabel(m.config))
		}
		return m, nil

	case strings.HasPrefix(id, "group:"):
		groupName := strings.TrimPrefix(id, "group:")
		var nav tea.Cmd
		if m.currentPage != layout.PageNodes {
			m.onPageLeave()
			m.currentPage = layout.PageNodes
			nav = m.onPageChange()
		}
		if next, focused := m.nodesState.FocusConnectionGroup(groupName); focused {
			m.nodesState = next
		}
		return m, nav

	case id == "action:refresh":
		return m, m.refreshCurrentPage()

	case id == "action:trace":
		var cmd tea.Cmd
		m.trace, cmd = m.trace.Show("")
		return m, cmd

	case id == "action:doctor":
		return m.openCoreDoctor()

	case id == "action:check_update":
		return m, func() tea.Msg { return updateCheckRequestedMsg{manual: true} }

	case id == "action:controllers":
		return m.openControllers()

	case id == "action:help":
		m.helpState = help.State{}
		m.showHelp = true
		return m, nil

	case id == "action:test_active":
		if m.connectionReady && !m.nodesState.Testing && !m.controllerReadOnly() {
			if proxy, _, ok := m.nodesState.GetActiveProxyAndDelay(); ok {
				var cmd tea.Cmd
				m.nodesState, cmd = m.nodesState.StartSingleTest(proxy)
				return m, cmd
			}
		}
		return m, nil

	case id == "action:flush_dns":
		if m.client != nil && !m.controllerReadOnly() {
			return m, preferences.FlushDNSCacheCmd(m.client)
		}
		return m, nil

	case id == "action:flush_fakeip":
		if m.client != nil && !m.controllerReadOnly() {
			return m, preferences.FlushFakeIPCmd(m.client)
		}
		return m, nil

	case id == "action:cycle_auto_disconnect":
		return m.cycleAutoDisconnectStrategy()

	case id == "action:quit":
		m.onAppQuit()
		return m, tea.Quit
	}
	return m, nil
}

func palettePageTarget(key string) (layout.PageType, bool) {
	switch key {
	case "core":
		return layout.PageCore, true
	case "nodes":
		return layout.PageNodes, true
	case "connections":
		return layout.PageConnections, true
	case "rules":
		return layout.PageRules, true
	case "logs":
		return layout.PageLogs, true
	case "sub":
		return layout.PageSub, true
	case "settings":
		return layout.PageSettings, true
	default:
		return layout.PageCore, false
	}
}

func currentAutoDisconnectLabel(cfg *service.Config) string {
	if cfg == nil || cfg.AutoDisconnect == "" {
		return "none"
	}
	return cfg.AutoDisconnect
}

func (m Model) cycleAutoDisconnectStrategy() (tea.Model, tea.Cmd) {
	modes := []string{"none", "group", "all"}
	cur := currentAutoDisconnectLabel(m.config)
	nextMode := "group"
	for i, mode := range modes {
		if cur == mode {
			nextMode = modes[(i+1)%len(modes)]
			break
		}
	}
	if m.config != nil {
		cp := *m.config
		if nextMode == "none" {
			cp.AutoDisconnect = ""
		} else {
			cp.AutoDisconnect = nextMode
		}
		m.config = &cp
		m.nodesState = m.nodesState.UpdateTestPreferences(cp.TestURL, cp.Timeout, nextMode, cp.GroupTestURLs)
	}
	cfgSvc := m.configSvc
	return m, func() tea.Msg {
		if cfgSvc != nil {
			if err := cfgSvc.SetAutoDisconnect(nextMode); err != nil {
				return messages.ErrMsg{Err: err}
			}
		}
		return messages.NoticeMsg{
			Text:  i18n.Tf("nodes.disconnect.strategy_changed", nextMode),
			Level: messages.NoticeInfo,
		}
	}
}
