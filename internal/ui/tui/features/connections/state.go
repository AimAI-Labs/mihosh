package connections

import (
	"context"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/connections/components"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/AimAI-Labs/mihosh/pkg/utils"
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
)

const (
	ConnViewTraffic = 0 // 流量监控（默认）
	ConnViewActive  = 1 // 活跃连接
	ConnViewHistory = 2 // 历史连接

	connsChartDoubleClickMax = 650 * time.Millisecond
	connsTopNDefaultCount    = 5
)

// BindTarget cancels outstanding batch work before changing controllers.
func (s State) BindTarget(parent context.Context) State {
	if s.cancelTarget != nil {
		s.cancelTarget()
	}
	if parent == nil {
		parent = context.Background()
	}
	s.targetCtx, s.cancelTarget = context.WithCancel(parent)
	return s
}

// State 连接页面完整状态
type State struct {
	targetCtx    context.Context
	cancelTarget context.CancelFunc
	Connections  *model.ConnectionsResponse
	prevConnIDs  map[string]int
	prevWS       []model.Connection
	lastWSAt     time.Time
	// Ring Buffer for closed connections (bounded at common.ClosedConnCap)
	closedConns       []model.Connection
	closedTimes       []time.Time        // 新增：记录关闭时间
	closedHead        int                // 写入位置（下一条写入的索引）
	closedCount       int                // 已写入的总条数（上限 ClosedConnCap）
	cachedClosedConns []model.Connection // 缓存的已关闭连接列表

	// 暂停实时刷新：冻结可见快照（独立拷贝），后台 WS 继续更新实时状态
	paused            bool
	frozenConnections *model.ConnectionsResponse
	frozenClosedConns []model.Connection
	pausedUpdates     int

	// 排序与筛选条件（与视图/鼠标/键盘/批量关闭共用）
	sortField   ConnSortField
	sortDesc    bool
	filterField ConnFilterField
	protoFilter string

	filterList           common.FilterList
	selectionCleared     bool
	pageHidden           bool
	hiddenSelectionID    string
	connDetailMode       bool
	connDetailSnapshot   *model.Connection
	routeRequest         uint64
	routePending         bool
	connDetailGeo        components.ConnectionGeoDetail
	connIPRequestID      uint64
	connDetailLeftPanel  common.ScrollablePanel
	connDetailRightPanel common.ScrollablePanel
	connDetailFocusPanel int // 0=左侧(基础+地理), 1=右侧(JSON)
	connDetailWidth      int
	connDetailHeight     int
	connDetailJSON       string
	connDetailSelection  detailTextSelection
	connViewMode         int  // 0=流量监控, 1=活跃, 2=历史
	inlineDetailMode     bool // 新增：内联详情模式
	inlineDetailFocused  bool
	inlineDetailPanel    common.ScrollablePanel

	siteTests        []model.SiteTest
	selectedSiteTest int
	proxyAddr        string
	topNModalMode    bool
	topNModalPanel   common.ScrollablePanel

	doubleClickDetector common.DoubleClickDetector[MouseTarget]
	lastConnectionClick string

	connGen       uint64
	topNCache     *topNCache
	topNDim       components.TopNDimension
	deviceAliases map[string]string
	queryCache    *connQueryCache

	client             *service.Client
	coreSvc            *service.CoreService
	configSvc          *service.ConfigService
	readOnly           bool
	remote             bool
	timeout            int
	chartData          *model.ChartData
	chartStyle         components.TrafficChartStyle
	chartTimeRange     components.TrafficTimeRange
	chartHideUp        bool
	chartHideDown      bool
	policyGroups       []string
	quickRule          quickRuleModal
	customSites        []model.SiteTestConfig
	customUnlockProbes []model.CustomUnlockProbe
	siteEditor         siteEditorState

	siteBatch        service.TestBatch
	siteTestIndices  []int
	testCtx          context.Context
	testCancel       context.CancelFunc
	unlock           unlockState
	dns              dnsQueryView
	currentIP        currentIPState
	currentIPFetcher func(context.Context, string) (*model.IPInfo, error)
}

// NewState 初始化连接状态
func NewState(proxyAddr string, siteTests []model.SiteTest, client *service.Client, timeout int, chartData *model.ChartData) State {
	fl := common.NewFilterList()
	return State{
		closedConns:    make([]model.Connection, common.ClosedConnCap),
		closedTimes:    make([]time.Time, common.ClosedConnCap),
		sortDesc:       true,
		proxyAddr:      proxyAddr,
		siteTests:      siteTests,
		filterList:     fl,
		topNCache:      &topNCache{},
		queryCache:     &connQueryCache{},
		client:         client,
		timeout:        timeout,
		chartData:      chartData,
		chartStyle:     components.ChartStyleSmooth,
		chartTimeRange: components.ChartRange1m,
	}
}

// ChartStyle 返回当前流量监控图表样式
func (s State) ChartStyle() components.TrafficChartStyle {
	return components.NormalizeChartOptions(components.ChartRenderOptions{
		Style:     s.chartStyle,
		TimeRange: s.chartTimeRange,
	}).Style
}

// ChartTimeRange 返回当前流量监控图表时间窗口
func (s State) ChartTimeRange() components.TrafficTimeRange {
	return components.NormalizeChartOptions(components.ChartRenderOptions{
		Style:     s.chartStyle,
		TimeRange: s.chartTimeRange,
	}).TimeRange
}

// ChartHideUp 返回是否隐藏上传曲线
func (s State) ChartHideUp() bool { return s.chartHideUp }

// ChartHideDown 返回是否隐藏下载曲线
func (s State) ChartHideDown() bool { return s.chartHideDown }

func (s *State) ensureClosedRing() {
	if len(s.closedConns) != common.ClosedConnCap {
		s.closedConns = make([]model.Connection, common.ClosedConnCap)
	}
	if len(s.closedTimes) != common.ClosedConnCap {
		s.closedTimes = make([]time.Time, common.ClosedConnCap)
	}
}

// SetServices attaches ConfigService and CoreService references used by quick-rule edits.
func (s State) SetServices(configSvc *service.ConfigService, coreSvc *service.CoreService) State {
	s.configSvc = configSvc
	s.coreSvc = coreSvc
	return s
}

// SetPolicyGroups caches available proxy policy group names for quick-rule suggestions.
func (s State) SetPolicyGroups(groups []string) State {
	if len(groups) == 0 {
		s.policyGroups = nil
		return s
	}
	s.policyGroups = append([]string(nil), groups...)
	return s
}

// SetCustomProbes applies custom traffic site tests and custom unlock endpoints.
func (s State) SetCustomProbes(sites []model.SiteTestConfig, probes []model.CustomUnlockProbe) State {
	s.cancelSiteTests()
	s.customSites = append([]model.SiteTestConfig(nil), sites...)
	s.siteTests = mergeCustomSiteTests(sites, s.siteTests)
	s.selectedSiteTest = max(0, min(s.selectedSiteTest, max(0, len(s.siteTests)-1)))
	s.customUnlockProbes = append([]model.CustomUnlockProbe(nil), probes...)
	if !s.unlock.open && !s.unlock.batch.Active() {
		s.unlock.items = nil
	}
	return s
}

// ClosedConnections 返回历史连接（最新在前）
func (s State) ClosedConnections() []model.Connection {
	return s.cachedClosedConns
}

// Paused 返回是否处于暂停实时刷新状态
func (s State) Paused() bool { return s.paused }

func cloneConnectionsResponse(resp *model.ConnectionsResponse) *model.ConnectionsResponse {
	if resp == nil {
		return nil
	}
	cp := *resp
	cp.Connections = append([]model.Connection(nil), resp.Connections...)
	return &cp
}

func (s State) visibleConnections() *model.ConnectionsResponse {
	if s.paused {
		return s.frozenConnections
	}
	return s.Connections
}

func (s State) visibleClosedConnections() []model.Connection {
	if s.paused {
		return s.frozenClosedConns
	}
	return s.cachedClosedConns
}

// TogglePause 切换连接列表实时刷新暂停状态（冻结时复制快照，后台继续接收 WS）
func (s State) TogglePause() State {
	if !s.paused {
		s.queryCache.reset()
		s.paused = true
		s.pausedUpdates = 0
		s.frozenConnections = cloneConnectionsResponse(s.Connections)
		s.frozenClosedConns = append([]model.Connection(nil), s.cachedClosedConns...)
		return s
	}
	selected := s.activeSelectionID()
	s.queryCache.reset()
	s.paused = false
	s.frozenConnections = nil
	s.frozenClosedConns = nil
	s.pausedUpdates = 0
	s.retainActiveSelection(selected)
	return s
}

func (s *State) removeFrozenConnection(id string) {
	if !s.paused || s.frozenConnections == nil || id == "" {
		return
	}
	s.removeFrozenConnections([]string{id})
}

func (s *State) removeFrozenConnections(ids []string) {
	if !s.paused || s.frozenConnections == nil || len(ids) == 0 {
		return
	}
	drop := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		drop[id] = struct{}{}
	}
	kept := s.frozenConnections.Connections[:0]
	for _, c := range s.frozenConnections.Connections {
		if _, remove := drop[c.ID]; !remove {
			kept = append(kept, c)
		}
	}
	s.frozenConnections.Connections = kept
}

// rebuildCachedClosedConns 重建历史连接列表缓存
func (s *State) rebuildCachedClosedConns() {
	if s.closedCount == 0 {
		s.cachedClosedConns = nil
		return
	}
	if cap(s.cachedClosedConns) < s.closedCount {
		s.cachedClosedConns = make([]model.Connection, s.closedCount)
	} else {
		s.cachedClosedConns = s.cachedClosedConns[:s.closedCount]
	}
	for i := 0; i < s.closedCount; i++ {
		idx := (s.closedHead - 1 - i + common.ClosedConnCap) % common.ClosedConnCap
		s.cachedClosedConns[i] = s.closedConns[idx]
	}
}

// appendClosed 向 Ring Buffer 追加一条历史连接
func (s *State) appendClosed(conn model.Connection) {
	s.ensureClosedRing()
	now := time.Now()
	conn.ClosedAt = now
	s.connGen++
	s.closedConns[s.closedHead] = conn
	s.closedTimes[s.closedHead] = now
	s.closedHead = (s.closedHead + 1) % common.ClosedConnCap
	if s.closedCount < common.ClosedConnCap {
		s.closedCount++
	}
}

// CancelTest 取消当前正在进行的测试
func (s *State) CancelTest() {
	s.unlock.cancelChecks()
	s.unlock.quick.stop()
	s.currentIP.cancelFetch()
	s.cancelSiteTests()
}

func (s *State) cancelSiteTests() {
	if s.testCancel != nil {
		s.testCancel()
		s.testCancel = nil
	}
	s.siteBatch.Cancel()
	s.siteTestIndices = nil
	for i := range s.siteTests {
		s.siteTests[i].Testing = false
	}
}

// ToPageState 转换为渲染层所需的 PageState
func (s State) ToPageState(chartData *model.ChartData, width, height int) PageState {
	var topNItems []components.TopNItem
	if s.connViewMode == ConnViewTraffic {
		topNItems = s.CalculateTopN(connsTopNDefaultCount, 5*time.Minute)
	}

	var topNModalItems []components.TopNItem
	if s.topNModalMode {
		topNModalItems = s.CalculateTopN(0, 5*time.Minute)
	}

	siteTests := s.siteTests
	if s.readOnly {
		siteTests = nil
	}
	detailDuration := s.connDetailSelection.duration
	if detailDuration == "" && s.connDetailSnapshot != nil {
		detailDuration = utils.FormatDuration(s.connDetailSnapshot.Start)
	}
	selected := s.filterList.Cursor
	if s.selectionCleared {
		selected = -1
	}
	var filterInput string
	if s.filterList.FilterMode() {
		filterInput = s.filterList.FilterView()
	}
	return PageState{
		Connections:          s.visibleConnections(),
		Width:                width,
		Height:               height,
		SelectedIndex:        selected,
		ScrollTop:            s.filterList.ScrollTop,
		FilterText:           s.filterList.FilterValue(),
		FilterInput:          filterInput,
		FilterMode:           s.filterList.FilterMode(),
		DetailMode:           s.connDetailMode,
		SelectedConnection:   s.connDetailSnapshot,
		detailGeo:            s.connDetailGeo,
		DetailLeftScroll:     s.connDetailLeftPanel.ScrollTop,
		DetailRightScroll:    s.connDetailRightPanel.ScrollTop,
		DetailFocusPanel:     s.connDetailFocusPanel,
		detailJSON:           s.connDetailJSON,
		detailDuration:       detailDuration,
		detailSelection:      s.connDetailSelection.ConnectionDetailSelection,
		ChartData:            chartData,
		ChartStyle:           s.ChartStyle(),
		ChartTimeRange:       s.ChartTimeRange(),
		ChartHideUp:          s.chartHideUp,
		ChartHideDown:        s.chartHideDown,
		ViewMode:             s.connViewMode,
		ClosedConnections:    s.visibleClosedConnections(),
		SiteTests:            siteTests,
		SelectedSiteTest:     s.selectedSiteTest,
		TopNItems:            topNItems,
		TopNDim:              s.topNDim,
		TopNModalMode:        s.topNModalMode,
		TopNModalItems:       topNModalItems,
		TopNModalScroll:      s.topNModalPanel.ScrollTop,
		InlineMode:           s.inlineDetailMode,
		InlineFocused:        s.inlineDetailFocused,
		InlineScroll:         s.inlineDetailPanel.ScrollTop,
		Paused:               s.paused,
		PausedUpdates:        s.pausedUpdates,
		Query:                s.currentQuery(),
		queryCache:           s.queryCache,
		connGen:              s.connGen,
		Unlock:               s.unlock.view(),
		DNS:                  s.dns,
		CurrentIP:            s.currentIPBarState(),
		CurrentIPModalOpen:   s.currentIP.modalOpen,
		CurrentIPModalScroll: s.currentIP.modalScroll,
		ReadOnly:             s.readOnly,
		QuickRule:            s.quickRule,
		SiteEditor:           s.siteEditor,
	}
}

// Update 处理连接页面按键和鼠标事件
func (s State) Update(msg tea.Msg) (State, tea.Cmd) {
	switch msg := msg.(type) {
	case messages.CoreTargetChangedMsg:
		if msg.Reset {
			s.CancelTest()
			next := NewState(msg.ProxyURL, model.DefaultSiteTests(), s.client, s.timeout, s.chartData)
			next.targetCtx, next.cancelTarget = s.targetCtx, s.cancelTarget
			next.readOnly = msg.ReadOnly
			next.remote = msg.Remote
			next.coreSvc = s.coreSvc
			next.configSvc = s.configSvc
			next.policyGroups = s.policyGroups
			next.customSites = s.customSites
			next.customUnlockProbes = s.customUnlockProbes
			next.siteTests = model.ResolveSiteTests(s.customSites)
			next.pageHidden = s.pageHidden
			next.connIPRequestID = s.connIPRequestID
			next.unlock.width, next.unlock.height = s.unlock.width, s.unlock.height
			next.currentIPFetcher = s.currentIPFetcher
			next.currentIP.requestID = s.currentIP.requestID + 1
			next.currentIP.masked = s.currentIP.masked
			next.chartStyle = s.chartStyle
			next.chartTimeRange = s.chartTimeRange
			next.chartHideUp = s.chartHideUp
			next.chartHideDown = s.chartHideDown
			next.topNDim = s.topNDim
			next.deviceAliases = s.deviceAliases
			return next, nil
		}
		s.readOnly = msg.ReadOnly
		s.remote = msg.Remote
		if msg.ReadOnly || msg.Remote {
			s.quickRule.close()
		}
		if msg.ReadOnly {
			s.closeUnlock()
			s.closeDNSQuery()
			s.closeCurrentIPModal()
			s.siteEditor.close()
		}
		if msg.Invalidate || msg.ProxyURL != s.proxyAddr || msg.ReadOnly {
			s.routePending = false
			s.CancelTest()
			s.unlock.quick = unlockQuickState{}
			s.currentIP.invalidate()
			for i := range s.unlock.items {
				s.unlock.items[i].result = model.UnlockResult{}
			}
		}
		return s.UpdateProxyAddr(msg.ProxyURL), nil

	case messages.UnlockTestMsg:
		if s.unlock.quick.batch.Active() {
			return s.completeQuickCheck(msg)
		}
		return s.completeUnlock(msg)
	case messages.UnlockBatchNodesMsg:
		return s.applyQuickNodes(msg), nil
	case messages.UnlockBatchReadyMsg:
		return s.applyQuickProxies(msg)
	case messages.DNSQueryResultMsg:
		return s.applyDNSQueryResult(msg)
	case messages.CurrentIPInfoMsg:
		return s.ApplyCurrentIPInfo(msg), nil
	case messages.CurrentIPProbesMsg:
		return s.ApplyCurrentIPProbes(msg), nil
	case messages.ConnTickMsg:
		return s.tickCurrentIP()
	case messages.PageResizeMsg:
		s.unlock.width, s.unlock.height = msg.Width, msg.Height
		s.dns.width, s.dns.height = msg.Width, msg.Height
		s.currentIP.width = msg.Width
		s.currentIP.height = msg.Height
		s.connDetailWidth, s.connDetailHeight = msg.Width, msg.Height
		return s, nil
	case messages.PageMouseScrollMsg:
		return s.HandleMouseScroll(msg.Up, msg.X, msg.Y, msg.Width, msg.Height)
	case messages.PageMouseClickMsg:
		return s.HandleMouseLeft(msg.X, msg.Y, msg.Width, msg.Height)
	case messages.PageMouseDragMsg:
		return s.dragDetailText(msg)
	case quickRuleSubmittedMsg:
		s.quickRule.close()
		emitResult := func() tea.Msg { return msg.result }
		if msg.result.Err == nil && msg.result.Applied && msg.closeConnID != "" {
			s.removeFrozenConnection(msg.closeConnID)
			return s, tea.Batch(
				emitResult,
				tea.Sequence(CloseConnection(s.client, msg.closeConnID), FetchConnections(s.client)),
			)
		}
		return s, emitResult
	case siteTestsSavedMsg:
		s.siteEditor.saving = false
		if msg.err != nil {
			s.siteEditor.errText = msg.err.Error()
			return s, nil
		}
		s.siteEditor.close()
		s = s.SetCustomProbes(msg.sites, s.customUnlockProbes)
		return s, func() tea.Msg {
			return messages.NoticeMsg{Text: i18n.T("conns.site_editor.saved"), Level: messages.NoticeSuccess}
		}
	case tea.KeyMsg:
		if s.siteEditor.open {
			return s.handleSiteEditorKey(msg)
		}
		if s.quickRule.open {
			return s.handleQuickRuleKey(msg)
		}
		if s.dns.open {
			return s.handleDNSKey(msg)
		}
		if s.unlock.open {
			return s.handleUnlockKey(msg)
		}
		if s.currentIP.modalOpen {
			return s.handleCurrentIPModalKey(msg)
		}
		if s.connDetailMode {
			return s.handleDetailKey(msg)
		}

		if s.topNModalMode {
			switch {
			case key.Matches(msg, common.Keys.Escape), key.Matches(msg, common.Keys.Enter), msg.String() == "q":
				s.closeTopNModal()
				return s, nil
			case msg.Type == tea.KeyTab, key.Matches(msg, common.Keys.Right), msg.String() == "l":
				s = s.CycleTopNDim(1)
				return s, nil
			case msg.Type == tea.KeyShiftTab, key.Matches(msg, common.Keys.Left), msg.String() == "h":
				s = s.CycleTopNDim(-1)
				return s, nil
			}
			items := s.CalculateTopN(0, 5*time.Minute)
			s.topNModalPanel.SetMaxScroll(max(0, len(items)-5))
			s.topNModalPanel.Update(msg)
			return s, nil
		}

		// 过滤输入模式
		if s.filterList.FilterMode() {
			s.filterList.SetItemCount(s.filteredConnCount())
			before := s.filterList.FilterValue()
			_, cmd := s.filterList.Update(msg)
			if s.filterList.FilterValue() != before {
				s.selectionCleared = false
			}
			s.filterList.SetItemCount(s.filteredConnCount()) // Update again after filter string changes
			return s, cmd
		}

		if msg.String() == "U" {
			if s.readOnly {
				return s, nil
			}
			s.openUnlock()
			return s, nil
		}
		if msg.String() == "D" {
			if s.readOnly {
				return s, nil
			}
			return s, s.openDNSQuery()
		}

		// tab 切换键（所有 viewMode 通用）
		if msg.String() == "h" {
			s.CancelTest()
			s.setConnViewMode((s.connViewMode + 1) % 3)
			if s.connViewMode == ConnViewTraffic {
				return s.EnsureCurrentIP()
			}
			return s, nil
		}

		// 流量监控 tab：响应站点测速、图表切换、选择和 IP 隐显/弹窗切换
		if s.connViewMode == ConnViewTraffic {
			switch {
			case msg.String() == "v":
				s.chartStyle = (s.ChartStyle() + 1) % components.ChartStyleCount
			case msg.String() == "t":
				s.chartTimeRange = components.NextTrafficTimeRange(s.ChartTimeRange())
			case msg.String() == "u":
				s.chartHideUp = !s.chartHideUp
			case msg.String() == "d":
				s.chartHideDown = !s.chartHideDown
			case msg.String() == "g":
				s = s.CycleTopNDim(1)
			case msg.String() == "i":
				if !s.readOnly {
					s = s.ToggleCurrentIPMask()
				}
			case msg.String() == "I":
				if !s.readOnly {
					s.openCurrentIPModal()
				}
			case msg.String() == "s":
				if !s.readOnly {
					return s.triggerSiteTestByIndex(s.selectedSiteTest, s.timeout)
				}
			case msg.String() == "S":
				if !s.readOnly {
					indices := make([]int, len(s.siteTests))
					for i := range indices {
						indices[i] = i
					}
					return s.startSiteTests(indices, s.timeout)
				}
			case msg.String() == "e":
				if !s.readOnly {
					s.openSiteEditor()
				}
			case key.Matches(msg, common.Keys.Left):
				if !s.readOnly && s.selectedSiteTest > 0 {
					s.selectedSiteTest--
				}
			case key.Matches(msg, common.Keys.Right):
				if !s.readOnly && s.selectedSiteTest < len(s.siteTests)-1 {
					s.selectedSiteTest++
				}
			}
			return s, nil
		}

		// 活跃/历史连接 tab：连接列表操作
		switch {
		case msg.String() == "p", msg.String() == " ":
			s = s.TogglePause()

		case msg.String() == "s":
			s.sortField = (s.sortField + 1) % connSortFieldCount
			s.selectionCleared = false
			s.filterList.SetCursor(0)
			s.filterList.ScrollTop = 0
			s.inlineDetailPanel.Reset()

		case msg.String() == "S":
			if s.sortField == ConnSortDefault {
				s.sortField = ConnSortStart
				s.sortDesc = false
			} else {
				s.sortDesc = !s.sortDesc
			}
			s.selectionCleared = false
			s.filterList.SetCursor(0)
			s.filterList.ScrollTop = 0
			s.inlineDetailPanel.Reset()

		case msg.String() == "t":
			switch s.protoFilter {
			case "":
				s.protoFilter = "tcp"
			case "tcp":
				s.protoFilter = "udp"
			default:
				s.protoFilter = ""
			}
			s.selectionCleared = false
			s.filterList.SetCursor(0)
			s.filterList.ScrollTop = 0
			s.filterList.SetItemCount(s.filteredConnCount())
			s.inlineDetailPanel.Reset()

		case msg.String() == "f":
			s.filterField = (s.filterField + 1) % connFilterFieldCount
			s.selectionCleared = false
			s.filterList.SetCursor(0)
			s.filterList.ScrollTop = 0
			s.filterList.SetItemCount(s.filteredConnCount())
			s.inlineDetailPanel.Reset()

		case msg.String() == "i":
			if s.connViewMode == ConnViewActive || s.connViewMode == ConnViewHistory {
				s.inlineDetailMode = !s.inlineDetailMode
				if s.inlineDetailMode {
					s.inlineDetailPanel.SetMaxScroll(50)
				} else {
					s.inlineDetailFocused = false
					s.inlineDetailPanel.Reset()
				}
			}

		case key.Matches(msg, common.Keys.Up, common.Keys.Down):
			if s.inlineDetailFocused {
				s.inlineDetailPanel.SetMaxScroll(50)
				s.inlineDetailPanel.Update(msg)
			} else {
				s.filterList.SetItemCount(s.filteredConnCount())
				if s.selectionCleared {
					s.selectionCleared = false
				} else {
					s.filterList.Update(msg)
				}
				s.inlineDetailPanel.Reset()
			}

		case key.Matches(msg, common.Keys.Enter):
			return s.openSelectedConnectionDetail()

		case msg.String() == "a":
			return s.openQuickRule(s.selectedConnection(), s.connViewMode == ConnViewActive)

		case msg.String() == "T":
			target := ""
			if conn := s.selectedConnection(); conn != nil {
				if conn.Metadata.Host != "" {
					target = conn.Metadata.Host
				} else if conn.Metadata.SniffHost != "" {
					target = conn.Metadata.SniffHost
				} else {
					target = conn.Metadata.DestinationIP
				}
			}
			return s, func() tea.Msg { return messages.OpenTraceMsg{Target: target} }

		case msg.String() == "x":
			if !s.readOnly && s.connViewMode == ConnViewActive {
				conn := s.selectedConnection()
				if conn != nil && conn.ID != "" {
					id := conn.ID
					s.selectionCleared = true
					s.removeFrozenConnection(id)
					return s, tea.Sequence(
						CloseConnection(s.client, id),
						FetchConnections(s.client),
					)
				}
			}

		case msg.String() == "X":
			if !s.readOnly && s.connViewMode == ConnViewActive {
				if s.currentQuery().HasEffectiveFilter() {
					matched := s.filteredConnections()
					if matched.Len() == 0 {
						return s, func() tea.Msg {
							return messages.NoticeMsg{Text: i18n.T("conns.close_matched_empty"), Level: messages.NoticeInfo}
						}
					}
					ids := make([]string, 0, matched.Len())
					for i := range matched.Len() {
						conn := matched.at(i)
						if conn.ID != "" {
							ids = append(ids, conn.ID)
						}
					}
					s.removeFrozenConnections(ids)
					s.selectionCleared = true
					s.filterList.SetItemCount(s.filteredConnCount())
					return s, tea.Sequence(
						closeConnectionsContext(s.targetCtx, s.client, ids),
						fetchConnectionsContext(s.targetCtx, s.client),
					)
				}
				if s.paused && s.frozenConnections != nil {
					s.frozenConnections.Connections = nil
					s.filterList.SetItemCount(0)
				}
				s.selectionCleared = true
				return s, tea.Sequence(
					CloseAllConnections(s.client),
					FetchConnections(s.client),
				)
			}

		case msg.String() == "/":
			s.filterList.Update(msg)

		case key.Matches(msg, common.Keys.Escape):
			if s.inlineDetailFocused {
				s.inlineDetailFocused = false
			} else if s.filterList.FilterValue() != "" || s.protoFilter != "" || s.filterField != ConnFilterAll {
				s.filterList.ResetFilter()
				s.selectionCleared = false
				s.protoFilter = ""
				s.filterField = ConnFilterAll
				s.filterList.SetItemCount(s.filteredConnCount())
				s.filterList.SetCursor(0)
				s.filterList.ScrollTop = 0
			}
		}

	}

	return s, nil
}

// ViewMode 返回当前连接视图模式
func (s State) ViewMode() int { return s.connViewMode }

// FilterMode 返回是否处于过滤模式
func (s State) FilterMode() bool { return s.filterList.FilterMode() }

func (s State) triggerSiteTestByIndex(idx int, timeout int) (State, tea.Cmd) {
	if idx < 0 || idx >= len(s.siteTests) {
		return s, nil
	}
	return s.startSiteTests([]int{idx}, timeout)
}

func (s *State) setConnViewMode(mode int) {
	if mode < ConnViewTraffic || mode > ConnViewHistory {
		mode = ConnViewTraffic
	}
	s.connViewMode = mode
	s.selectionCleared = false
	s.lastConnectionClick = ""
	s.filterList.SetItemCount(s.filteredConnCount())
	s.filterList.SetCursor(0)
	s.filterList.ScrollTop = 0
}

// selectedConnection 获取当前选中的连接（与渲染、鼠标命中共享同一筛选排序结果）
func (s State) selectedConnection() *model.Connection {
	if s.selectionCleared {
		return nil
	}
	conns := s.filteredConnections()
	if s.filterList.Cursor < 0 || s.filterList.Cursor >= conns.Len() {
		return nil
	}
	selected := *conns.at(s.filterList.Cursor)
	return &selected
}

// findConnectionByName 根据名称（进程/域名/IP）查找第一个匹配的连接
func (s State) findConnectionByName(name string) *model.Connection {
	if name == "" {
		return nil
	}

	// 1. 查找活跃连接
	if s.Connections != nil {
		for i := range s.Connections.Connections {
			conn := &s.Connections.Connections[i]
			if s.topNKey(*conn) == name || conn.Metadata.Process == name || conn.Metadata.Host == name || conn.Metadata.DestinationIP == name {
				return conn
			}
		}
	}

	// 2. 查找历史连接
	closed := s.ClosedConnections()
	for i := range closed {
		conn := &closed[i]
		if s.topNKey(*conn) == name || conn.Metadata.Process == name || conn.Metadata.Host == name || conn.Metadata.DestinationIP == name {
			return conn
		}
	}

	return nil
}

// InputCapture declares which input belongs to the current page mode.
func (s State) InputCapture() common.InputCapture {
	return common.InputCapture{
		Active:    s.FilterMode() || s.connDetailMode || s.topNModalMode || s.unlock.open || s.dns.open || s.currentIP.modalOpen || s.quickRule.open || s.siteEditor.open,
		Modal:     s.unlock.open || s.dns.open || s.currentIP.modalOpen || s.quickRule.open || s.siteEditor.open,
		Help:      s.dns.open || s.FilterMode() || s.quickRule.open || s.siteEditor.open,
		Interrupt: s.FilterMode() || s.dns.open || s.quickRule.open || s.siteEditor.open,
	}
}
