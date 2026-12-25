package tui

import (
	"slices"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/ui/styles"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/notice"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/palette"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/nodes"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type statusMenuKind uint8

const (
	statusMenuClosed statusMenuKind = iota
	statusMenuMode
	statusMenuMetrics
	statusMenuMetricDetail
	statusMenuHistory
	statusMenuPalette
)

var statusModes = [...]string{"rule", "global", "direct"}

type pendingStatusMetricClick struct {
	id     uint64
	metric string
	anchor int
	active bool
}

type statusMetricClickTimeoutMsg struct {
	id uint64
}

type statusMenuState struct {
	kind                  statusMenuKind
	metric                string
	anchor, focus, offset int
	draft                 []string
	saving                bool
	metricClicks          common.DoubleClickDetector[string]
	pending               pendingStatusMetricClick
	nextClickID           uint64
	now                   func() time.Time
	clickDelay            time.Duration
	connectionCache       *detailConnectionCache
	palette               palette.State
}

func (s statusMenuState) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (s statusMenuState) singleClickDelay() time.Duration {
	if s.clickDelay > 0 {
		return s.clickDelay
	}
	return common.DefaultDoubleClickThreshold
}

type statusMetricsSavedMsg struct {
	selection []string
	err       error
}

func (m Model) selectedStatusMetrics() []string {
	if m.config == nil {
		return layout.StatusMetrics(nil)
	}
	return layout.StatusMetrics(m.config.StatusBarMetrics)
}

func (m Model) statusBar() layout.StatusBarLayout {
	data := layout.StatusBarData{
		Chart: m.chartData, Connections: m.connsState.Connections, Metrics: m.selectedStatusMetrics(),
		Mode: m.nodesState.Mode, Instance: m.controllers.Label(), ReadOnly: m.controllerReadOnly(), Remote: m.usingSavedController(),
		LinkStatus: m.linkStatusText(),
	}
	if data.LinkStatus == "" {
		data.Node, data.Delay, _ = m.nodesState.GetActiveProxyAndDelay()
		if data.Node != "" {
			data.Group = m.nodesState.ResolveActiveGroupName()
		}
	}
	if slices.Contains(data.Metrics, "app_memory") {
		data.AppMemory = readAppMemoryStats().Net
	}
	return layout.LayoutStatusBar(m.width, data)
}

func (m *Model) cancelPendingMetricClick() {
	m.statusMenu.pending = pendingStatusMetricClick{}
}

func (m *Model) scheduleMetricDetail(metric string, anchor int) tea.Cmd {
	m.statusMenu.nextClickID++
	id := m.statusMenu.nextClickID
	m.statusMenu.pending = pendingStatusMetricClick{
		id:     id,
		metric: metric,
		anchor: anchor,
		active: true,
	}
	return tea.Tick(m.statusMenu.singleClickDelay(), func(time.Time) tea.Msg {
		return statusMetricClickTimeoutMsg{id: id}
	})
}

func (m *Model) closeStatusMenu(resetClicks bool) {
	clicks := m.statusMenu.metricClicks
	if resetClicks {
		clicks = common.DoubleClickDetector[string]{}
	}
	m.statusMenu = statusMenuState{
		metricClicks: clicks,
		nextClickID:  m.statusMenu.nextClickID,
		now:          m.statusMenu.now,
		clickDelay:   m.statusMenu.clickDelay,
	}
}

func (m *Model) openMetricDetail(metric string, anchor int) {
	m.statusMenu = statusMenuState{
		kind:            statusMenuMetricDetail,
		connectionCache: &detailConnectionCache{},
		metric:          metric,
		anchor:          anchor,
		metricClicks:    m.statusMenu.metricClicks,
		nextClickID:     m.statusMenu.nextClickID,
		now:             m.statusMenu.now,
		clickDelay:      m.statusMenu.clickDelay,
	}
}

func (m *Model) openStatusMenu(kind statusMenuKind, anchor int) {
	menu := statusMenuState{
		kind:        kind,
		anchor:      anchor,
		nextClickID: m.statusMenu.nextClickID,
		now:         m.statusMenu.now,
		clickDelay:  m.statusMenu.clickDelay,
	}
	switch kind {
	case statusMenuMode:
		if !m.connectionReady || m.client == nil || m.controllerReadOnly() {
			return
		}
		menu.focus = max(0, slices.Index(statusModes[:], strings.ToLower(m.nodesState.Mode)))
	case statusMenuMetrics:
		menu.draft = m.selectedStatusMetrics()
	}
	m.statusMenu = menu
}

func (s statusMenuState) metricRows() []string {
	rows := slices.Clone(s.draft)
	for _, metric := range layout.StatusMetricKeys() {
		if !slices.Contains(s.draft, metric) {
			rows = append(rows, metric)
		}
	}
	return rows
}

type statusMenuView struct {
	popup                 dialog.Dialog
	first, visible, count int
	rowTop                int
}

func (m Model) statusMenuLayout() statusMenuView {
	s := m.statusMenu
	if s.kind == statusMenuPalette {
		return statusMenuView{popup: m.renderCommandPalette()}
	}
	title, footer, width := "", "Esc", 22
	switch s.kind {
	case statusMenuMetrics:
		title, footer, width = i18n.T("statusbar.metric_title"), i18n.T("statusbar.metric_help"), 54
		if s.saving {
			footer = i18n.T("statusbar.saving")
		}
	case statusMenuMetricDetail:
		title, footer, width = i18n.T("statusbar.metric."+s.metric), i18n.T("statusbar.metric_detail_help"), 56
	case statusMenuHistory:
		footer, width = i18n.T("statusbar.history_help"), min(96, max(72, m.width*72/100))
	}
	width = min(width, m.width)
	inner := max(0, width-4)
	var rows []string
	switch s.kind {
	case statusMenuMode:
		for _, mode := range statusModes {
			marker := "  "
			if strings.EqualFold(mode, m.nodesState.Mode) {
				marker = "✓ "
			}
			rows = append(rows, marker+layout.StatusModeLabel(mode))
		}
	case statusMenuMetrics:
		for i, metric := range s.metricRows() {
			marker := "○ "
			up, down := " ", " "
			if i < len(s.draft) {
				marker = "✓ "
				if i > 0 {
					up = "↑"
				}
				if i+1 < len(s.draft) {
					down = "↓"
				}
			}
			label := marker + i18n.T("statusbar.metric."+metric)
			if inner >= 6 {
				label = common.PadString(ansi.Truncate(label, inner-4, "…"), inner-4) + " " + up + " " + down
			}
			rows = append(rows, label)
		}
	case statusMenuMetricDetail:
		rows = m.metricDetailRows(s.metric, inner)
	}
	count := len(rows)
	if s.kind == statusMenuHistory {
		count = max(1, m.notice.HistoryLen())
	}
	barTop := max(0, min(m.height-common.StatusBarHeight, m.mainPageLayout().statusRow()))
	rowTop := 1
	if title != "" {
		rowTop++
	}
	scrollable := s.kind == statusMenuMetricDetail
	visible := min(count, max(0, barTop-rowTop-2))
	focus := max(0, min(s.focus, max(0, count-1)))
	first := max(0, min(s.offset, count-visible))
	if !scrollable {
		first = max(0, min(first, focus))
		first = max(first, focus-visible+1)
	}
	palette := theme.Current()
	focusStyle := lipgloss.NewStyle().Foreground(theme.Resolve(palette.Primary)).Bold(true)
	muted := lipgloss.NewStyle().Foreground(theme.Resolve(styles.Gray()))
	var lines []string
	border := palette.Primary
	if title != "" {
		lines = append(lines, focusStyle.Render(title))
		if s.kind == statusMenuMetrics {
			border = palette.Border
		}
	}
	var scrollbarLines []string
	rowW := inner
	if s.kind == statusMenuHistory && m.notice.HistoryLen() > 0 && count > visible && inner >= 20 {
		rowW = inner - 2
		scrollbarLines = strings.Split(common.BuildVerticalScrollbar(visible, count, first, true), "\n")
	}
	for i := first; i < first+visible; i++ {
		if s.kind == statusMenuHistory {
			if m.notice.HistoryLen() == 0 {
				lines = append(lines, muted.Render(i18n.T("statusbar.history_empty")))
			} else {
				row := renderHistoryRow(m.notice.HistoryAt(i), rowW, i == focus)
				if len(scrollbarLines) > i-first {
					row = common.PadString(row, rowW) + " " + scrollbarLines[i-first]
				}
				lines = append(lines, row)
			}
		} else if !scrollable && i == focus {
			lines = append(lines, focusStyle.Render(rows[i]))
		} else {
			lines = append(lines, rows[i])
		}
	}
	popup := dialog.Popup(lines, muted.Render(footer), width, m.width, m.height, s.anchor, barTop, border)
	return statusMenuView{popup: popup, first: first, visible: visible, count: count, rowTop: rowTop}
}

func renderHistoryRow(entry service.NoticeHistoryEntry, width int, focused bool) string {
	if width <= 0 {
		return ""
	}
	palette := theme.Current()
	text := strings.Join(strings.Fields(ansi.Strip(entry.Text)), " ")
	levelColor := theme.Resolve(notice.LevelColor(messages.NoticeLevel(entry.Level)))
	if width < 6 {
		truncated := ansi.Truncate(text, width, "…")
		bodyStyle := lipgloss.NewStyle().Foreground(levelColor)
		if focused {
			bodyStyle = bodyStyle.Background(theme.Resolve(palette.Selected)).Bold(true)
			return bodyStyle.Render(common.PadString(truncated, width))
		}
		return bodyStyle.Render(truncated)
	}
	prefix := common.SymbolSelectInactive
	if focused {
		prefix = common.SymbolSelectActive
	}
	stamp := ""
	switch {
	case width >= 30:
		stamp = entry.Time.Local().Format("01-02 15:04:05")
	case width >= 20:
		stamp = entry.Time.Local().Format("15:04:05")
	}
	stampPart := ""
	if stamp != "" {
		stampPart = stamp + " "
	}
	dot := "● "
	prefixW := lipgloss.Width(prefix)
	stampW := lipgloss.Width(stampPart)
	dotW := lipgloss.Width(dot)
	body := ansi.Truncate(text, max(0, width-prefixW-stampW-dotW), "…")
	prefixStyle := lipgloss.NewStyle().Foreground(theme.Resolve(palette.Primary))
	stampStyle := lipgloss.NewStyle().Foreground(theme.Resolve(palette.Muted))
	bodyStyle := lipgloss.NewStyle().Foreground(levelColor)
	if focused {
		bg := theme.Resolve(palette.Selected)
		prefixStyle = prefixStyle.Background(bg).Bold(true)
		stampStyle = stampStyle.Background(bg)
		bodyStyle = bodyStyle.Background(bg).Bold(true)
		used := prefixW + stampW + dotW + lipgloss.Width(body)
		pad := ""
		if used < width {
			pad = lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", width-used))
		}
		return prefixStyle.Render(prefix) + stampStyle.Render(stampPart) + bodyStyle.Render(dot+body) + pad
	}
	return prefixStyle.Render(prefix) + stampStyle.Render(stampPart) + bodyStyle.Render(dot+body)
}

func (m Model) handleStatusMenuKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	s := &m.statusMenu
	if s.kind == statusMenuPalette {
		return m.handleCommandPaletteKey(msg)
	}
	if s.saving {
		return m, nil
	}
	if s.kind == statusMenuMetricDetail {
		switch msg.String() {
		case "esc", "q", "alt+m", "alt+n":
			m.closeStatusMenu(true)
		case "alt+i":
			m.openStatusMenu(statusMenuMetrics, m.statusBar().Metrics.Start)
		case "alt+c":
			return m.openControllers()
		case "left", "h":
			m.switchMetricDetail(-1)
		case "right", "l":
			m.switchMetricDetail(1)
		case "up", "k":
			m.moveStatusMenu(-1)
		case "down", "j":
			m.moveStatusMenu(1)
		case "pgup":
			m.moveStatusMenu(-m.statusMenuLayout().visible)
		case "pgdown":
			m.moveStatusMenu(m.statusMenuLayout().visible)
		case "ctrl+c":
			m.onAppQuit()
			return m, tea.Quit
		}
		return m, nil
	}
	switch msg.String() {
	case "esc", "q", "alt+m", "alt+i", "alt+n":
		m.closeStatusMenu(true)
	case "alt+c":
		return m.openControllers()
	case "up", "k":
		m.moveStatusMenu(-1)
	case "down", "j":
		m.moveStatusMenu(1)
	case "pgup":
		m.moveStatusMenu(-m.statusMenuLayout().visible)
	case "pgdown":
		m.moveStatusMenu(m.statusMenuLayout().visible)
	case "left", "h":
		return m.changeStatusMenu(-1)
	case "right", "l":
		return m.changeStatusMenu(1)
	case "enter", " ":
		return m.changeStatusMenu(0)
	case "s":
		return m.saveStatusMenu()
	case "ctrl+c":
		m.onAppQuit()
		return m, tea.Quit
	}
	return m, nil
}

func (m *Model) switchMetricDetail(delta int) {
	items := m.statusBar().MetricItems
	if len(items) <= 1 {
		return
	}
	idx := 0
	for i, item := range items {
		if item.Key == m.statusMenu.metric {
			idx = i
			break
		}
	}
	next := items[(idx+delta+len(items))%len(items)]
	m.statusMenu.metric = next.Key
	m.statusMenu.anchor = next.Span.Start
	m.statusMenu.offset = 0
}

func (m *Model) moveStatusMenu(delta int) {
	if m.statusMenu.kind == statusMenuPalette {
		m.statusMenu.palette = m.statusMenu.palette.Move(delta)
		return
	}
	view := m.statusMenuLayout()
	if m.statusMenu.kind == statusMenuMetricDetail {
		m.statusMenu.offset = max(0, min(view.first+delta, view.count-view.visible))
		return
	}
	m.statusMenu.focus = max(0, min(m.statusMenu.focus+delta, max(0, view.count-1)))
	if m.statusMenu.kind == statusMenuHistory {
		first := view.first
		if m.statusMenu.focus < first {
			first = m.statusMenu.focus
		} else if view.visible > 0 && m.statusMenu.focus >= first+view.visible {
			first = m.statusMenu.focus - view.visible + 1
		}
		m.statusMenu.offset = max(0, min(first, max(0, view.count-view.visible)))
	}
}

func (m *Model) scrollStatusMenuHistory(delta int) {
	view := m.statusMenuLayout()
	if view.count <= view.visible {
		m.moveStatusMenu(delta)
		return
	}
	offset := max(0, min(view.first+delta, view.count-view.visible))
	m.statusMenu.offset = offset
	focus := max(0, min(m.statusMenu.focus, view.count-1))
	if focus < offset {
		focus = offset
	} else if view.visible > 0 && focus >= offset+view.visible {
		focus = offset + view.visible - 1
	}
	m.statusMenu.focus = focus
}

func (m Model) handleStatusMenuMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	s := &m.statusMenu
	if s.saving {
		return m, nil
	}
	view := m.statusMenuLayout()
	left, top, right, bottom := view.popup.Bounds()
	switch {
	case isMouseWheelUp(msg):
		if s.kind == statusMenuPalette {
			m.statusMenu.palette = m.statusMenu.palette.Move(-1)
			return m, nil
		}
		if s.kind == statusMenuHistory {
			m.scrollStatusMenuHistory(-1)
			return m, nil
		}
		m.moveStatusMenu(-1)
	case isMouseWheelDown(msg):
		if s.kind == statusMenuPalette {
			m.statusMenu.palette = m.statusMenu.palette.Move(1)
			return m, nil
		}
		if s.kind == statusMenuHistory {
			m.scrollStatusMenuHistory(1)
			return m, nil
		}
		m.moveStatusMenu(1)
	case isMouseLeftPress(msg):
		if s.kind == statusMenuPalette {
			lay := m.commandPaletteLayout()
			if lay.Modal.ClickOutside(msg.X, msg.Y) {
				m.closeStatusMenu(false)
				return m, nil
			}
			if keyMsg, ok := lay.Modal.HitHint(msg.X, msg.Y); ok {
				return m.handleCommandPaletteKey(keyMsg)
			}
			if bodyRow, ok := lay.Modal.BodyRowAt(msg.X, msg.Y); ok {
				row := bodyRow - lay.ListStart
				if row >= 0 && row < lay.Visible && m.statusMenu.palette.SelectVisibleIndex(lay.Scroll+row) {
					cmd, ok := m.statusMenu.palette.Selected()
					m.closeStatusMenu(false)
					if ok && !cmd.Disabled {
						return m.executePaletteCommand(cmd.ID)
					}
				}
			}
			return m, nil
		}
		if msg.X < left || msg.X >= right || msg.Y < top || msg.Y >= bottom {
			if s.kind == statusMenuMetricDetail && msg.Y == m.mainPageLayout().statusRow()+1 {
				bar := m.statusBar()
				if item, ok := bar.MetricAt(msg.X); ok {
					return m, m.handleStatusMetricClick(item.Key, msg.X, item.Span.Start)
				}
				if bar.Metrics.Contains(msg.X) {
					m.handleStatusMetricsAreaClick(msg.X)
					return m, nil
				}
			}
			m.closeStatusMenu(true)
			return m, nil
		}
		if s.kind == statusMenuMetricDetail {
			return m, nil
		}
		row := msg.Y - top - view.rowTop
		if row >= 0 && row < view.visible {
			if s.kind == statusMenuHistory {
				if m.notice.HistoryLen() > 0 {
					idx := view.first + row
					s.focus = idx
					m.notice.OpenHistoryDetails(idx)
				}
				return m, nil
			}
			s.focus = view.first + row
			if s.kind == statusMenuMetrics {
				switch msg.X {
				case right - 5:
					return m.changeStatusMenu(-1)
				case right - 3:
					return m.changeStatusMenu(1)
				}
			}
			return m.changeStatusMenu(0)
		}
		if row == view.visible {
			if s.kind == statusMenuHistory {
				return m, nil
			}
			return m.saveStatusMenu()
		}
	}
	return m, nil
}

func (m Model) changeStatusMenu(direction int) (tea.Model, tea.Cmd) {
	s := &m.statusMenu
	switch s.kind {
	case statusMenuMode:
		if direction == 0 {
			mode := statusModes[s.focus]
			m.closeStatusMenu(true)
			if m.connectionReady && !strings.EqualFold(mode, m.nodesState.Mode) {
				return m, nodes.UpdateConfigModeWithDisconnect(m.client, mode, currentAutoDisconnectLabel(m.config))
			}
		}
	case statusMenuMetrics:
		metric := s.metricRows()[s.focus]
		index := slices.Index(s.draft, metric)
		draft := slices.Clone(s.draft)
		switch {
		case direction == 0 && index >= 0:
			draft = slices.Delete(draft, index, index+1)
		case direction == 0 && len(draft) < layout.MaxStatusMetrics:
			draft = append(draft, metric)
		case direction != 0 && index >= 0 && index+direction >= 0 && index+direction < len(draft):
			draft[index], draft[index+direction] = draft[index+direction], draft[index]
		}
		s.draft = draft
		s.focus = slices.Index(s.metricRows(), metric)
	case statusMenuHistory:
		if direction == 0 && m.notice.HistoryLen() > 0 {
			idx := max(0, min(s.focus, m.notice.HistoryLen()-1))
			s.focus = idx
			m.notice.OpenHistoryDetails(idx)
		}
	}
	return m, nil
}

func (m Model) saveStatusMenu() (tea.Model, tea.Cmd) {
	if m.statusMenu.kind != statusMenuMetrics || m.configSvc == nil {
		return m, nil
	}
	selection := m.statusMenu.draft
	if slices.Equal(selection, m.selectedStatusMetrics()) {
		m.closeStatusMenu(true)
		return m, nil
	}
	m.statusMenu.saving = true
	return m, func() tea.Msg {
		return statusMetricsSavedMsg{selection: selection, err: m.configSvc.SaveStatusBarMetrics(selection)}
	}
}

func (m *Model) handleStatusMetricClick(metric string, clickX, spanStart int) tea.Cmd {
	now := m.statusMenu.clock()
	if m.statusMenu.metricClicks.IsDoubleClickWithThreshold(metric, 0, now, m.statusMenu.singleClickDelay()) {
		m.openStatusMenu(statusMenuMetrics, clickX)
		return nil
	}
	if m.statusMenu.kind == statusMenuMetricDetail && m.statusMenu.metric == metric {
		m.closeStatusMenu(false)
		return nil
	}
	return m.scheduleMetricDetail(metric, spanStart)
}

func (m *Model) handleStatusMetricsAreaClick(clickX int) {
	m.cancelPendingMetricClick()
	now := m.statusMenu.clock()
	if m.statusMenu.metricClicks.IsDoubleClickWithThreshold("_metrics", 0, now, m.statusMenu.singleClickDelay()) {
		m.openStatusMenu(statusMenuMetrics, clickX)
		return
	}
	if m.statusMenu.kind == statusMenuMetricDetail {
		m.closeStatusMenu(false)
	}
}

func (m Model) applyStatusMetricClickTimeout(msg statusMetricClickTimeoutMsg) (tea.Model, tea.Cmd) {
	if !m.statusMenu.pending.active || m.statusMenu.pending.id != msg.id {
		return m, nil
	}
	pending := m.statusMenu.pending
	m.cancelPendingMetricClick()
	if m.controllers.Open || m.showHelp || m.notice.DetailsOpen || m.showUpdateDialog || m.guideState.Active {
		return m, nil
	}
	if m.statusMenu.kind != statusMenuClosed && m.statusMenu.kind != statusMenuMetricDetail {
		return m, nil
	}
	m.statusMenu.metricClicks = common.DoubleClickDetector[string]{}
	m.openMetricDetail(pending.metric, pending.anchor)
	return m, nil
}

func (m Model) handleStatusBarClick(x int) (tea.Model, tea.Cmd) {
	bar := m.statusBar()
	if item, ok := bar.MetricAt(x); ok {
		return m, m.handleStatusMetricClick(item.Key, x, item.Span.Start)
	}
	if bar.Metrics.Contains(x) {
		m.handleStatusMetricsAreaClick(x)
		return m, nil
	}
	m.cancelPendingMetricClick()
	m.statusMenu.metricClicks = common.DoubleClickDetector[string]{}
	switch {
	case bar.Instance.Contains(x):
		return m.openControllers()
	case bar.Mode.Contains(x):
		m.openStatusMenu(statusMenuMode, bar.Mode.Start)
	case bar.History.Contains(x):
		m.openStatusMenu(statusMenuHistory, bar.History.Start)
	case bar.Node.Contains(x) && m.connectionReady:
		var navigation, locate tea.Cmd
		if m.currentPage != layout.PageNodes {
			m.onPageLeave()
			m.currentPage = layout.PageNodes
			navigation = m.onPageChange()
		}
		m.nodesState, locate = m.nodesState.LocateActiveProxy()
		return m, tea.Batch(navigation, locate)
	case bar.Delay.Contains(x) && m.connectionReady && !m.nodesState.Testing && !m.controllerReadOnly():
		if proxy, _, ok := m.nodesState.GetActiveProxyAndDelay(); ok {
			var cmd tea.Cmd
			m.nodesState, cmd = m.nodesState.StartSingleTest(proxy)
			return m, cmd
		}
	}
	return m, nil
}

func (m Model) applyStatusMetricsSaved(msg statusMetricsSavedMsg) (tea.Model, tea.Cmd) {
	m.statusMenu.saving = false
	if msg.err != nil {
		m.closeStatusMenu(true)
		return m.handleWSMessages(messages.ErrMsg{Err: msg.err})
	}
	cfg := service.Config{}
	if m.config != nil {
		cfg = *m.config
	}
	cfg.StatusBarMetrics = msg.selection
	m.storedConfigRequest++
	m.config = &cfg
	m.closeStatusMenu(true)
	return m, nil
}
