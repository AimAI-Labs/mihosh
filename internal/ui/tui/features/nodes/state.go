package nodes

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/providers"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
)

const testResultCap = 100 // 最多保留最近 100 条测速结果记录

// TestResultEntry 单条测速结果（成功或失败）
type TestResultEntry struct {
	Name    string // 节点名
	Delay   int    // 延迟值（ms），失败时为 -1
	Error   string // 错误信息，成功时为空
	TestURL string // 测试的URL
}

type FilterEngine = common.SearchEngine

const (
	FilterEngineSubstring = common.SearchSubstring
	FilterEngineRegex     = common.SearchRegex
	FilterEngineFuzzy     = common.SearchFuzzy
)

// ProxySortOrder 节点列表排序方式
type ProxySortOrder int

const (
	SortOrderOriginal  ProxySortOrder = iota // 默认顺序
	SortOrderNameAsc                         // A-Z 升序
	SortOrderDelayAsc                        // 延迟升序
	SortOrderAvailable                       // 可用性过滤
	sortOrderCount
)

// NodesLayout is the node page's presentation mode.
type NodesLayout int

const (
	LayoutCards NodesLayout = iota
	LayoutColumns
)

type nodesMouseFocus int

const (
	nodesMouseFocusProxy nodesMouseFocus = iota
	nodesMouseFocusGroup
)

// NewState 初始化节点状态
func NewState(client *service.Client, testURL string, timeout int) State {
	return State{
		client:  client,
		testURL: testURL,
		timeout: timeout,
	}
}

// State 节点页面完整状态
type State struct {
	client           *service.Client
	configSvc        *service.ConfigService
	coreSvc          *service.CoreService
	providerPanel    providers.State
	readOnly         bool
	remote           bool
	testURL          string
	activeTestURL    string
	timeout          int
	autoDisconnect   string
	groupTestURLs    map[string]string
	groupURLModal    groupTestURLModal
	Mode             string // 运行模式 "Rule", "Global", "Direct", in mihomo API lowercase.
	Groups           map[string]model.Group
	Proxies          map[string]model.Proxy
	GroupNames       []string
	rawGroupNames    []string
	pinnedGroups     []string
	hiddenGroups     []string
	showHiddenGroups bool
	hiddenCount      int
	CurrentProxies   []string
	SelectedGroup    int
	SelectedProxy    int
	Layout           NodesLayout
	GroupScrollTop   int
	ProxyScrollTop   int
	Testing          bool
	TestingTarget    string
	testBatch        service.TestBatch
	testLifetime     context.Context
	testContext      context.Context
	testCancel       context.CancelFunc
	batchMode        bool
	// Ring Buffer for test results (success + failure)
	TestResultsArr   []TestResultEntry
	resultHead       int // 写入位置
	resultCount      int // 已写入总数（上限 testResultCap）
	resultFailed     int
	resultGeneration uint64
	resultCache      *testResultCache
	ShowTestDetail   bool
	DetailScrollTop  int
	ShowInspector    bool
	InspectorProxy   string
	// 排序
	ProxySortOrder  ProxySortOrder
	OriginalProxies []string // 记录原始顺序，便于恢复
	// 搜索
	NodeFilter           string
	NodeFilterMode       bool
	FilterEngine         FilterEngine
	FilteredProxyIndices []int // 过滤结果的索引缓存（对应 CurrentProxies 的下标）
	filteredNames        []string
	// 链式代理（页面局部状态）
	Chains     map[string]service.ProxyChain
	ChainModal ChainModalState
	// 鼠标
	MouseFocus          nodesMouseFocus
	doubleClickDetector common.DoubleClickDetector[MouseTarget]
}

type testResultCache struct {
	sortBy           ProxySortOrder
	sortedGeneration uint64
	sorted           []TestResultEntry
	noticeGeneration uint64
	noticeLanguage   uint64
	notice           messages.NoticeMsg
}

// appendTestResult 向 Ring Buffer 追加一条测速结果记录
func (s *State) appendTestResult(entry TestResultEntry) {
	if len(s.TestResultsArr) < testResultCap {
		buf := make([]TestResultEntry, testResultCap)
		copy(buf, s.TestResultsArr)
		s.TestResultsArr = buf
	}
	if s.resultCount == testResultCap && s.TestResultsArr[s.resultHead].Error != "" {
		s.resultFailed--
	}
	s.TestResultsArr[s.resultHead] = entry
	if entry.Error != "" {
		s.resultFailed++
	}
	s.resultGeneration++
	if s.resultCache == nil {
		s.resultCache = &testResultCache{}
	}
	s.resultHead = (s.resultHead + 1) % testResultCap
	if s.resultCount < testResultCap {
		s.resultCount++
	}
}

// TestResults 返回测速结果列表（最新在前）
func (s State) TestResults() []TestResultEntry {
	if s.resultCount == 0 || len(s.TestResultsArr) < testResultCap {
		return nil
	}
	result := make([]TestResultEntry, s.resultCount)
	for i := 0; i < s.resultCount; i++ {
		idx := (s.resultHead - 1 - i + testResultCap) % testResultCap
		result[i] = s.TestResultsArr[idx]
	}
	return result
}

// TestResultsNotice summarizes the retained test records for the global notice row.
func (s State) TestResultsNotice() messages.NoticeMsg {
	if s.resultCount == 0 {
		return messages.NoticeMsg{}
	}
	lang := i18n.Revision()
	if cache := s.resultCache; cache != nil && cache.noticeGeneration == s.resultGeneration && cache.noticeLanguage == lang {
		return cache.notice
	}
	text := i18n.Tf("nodes.result_badge", s.resultCount)
	level := messages.NoticeSuccess
	if s.resultFailed > 0 {
		text += " " + i18n.Tf("nodes.result_fail_count", s.resultFailed)
		level = messages.NoticeWarning
	}
	notice := messages.NoticeMsg{Text: text + " " + i18n.T("nodes.view_detail"), Level: level}
	if cache := s.resultCache; cache != nil {
		cache.noticeGeneration, cache.noticeLanguage, cache.notice = s.resultGeneration, lang, notice
	}
	return notice
}

// sortedTestResults 返回按当前排序模式排列的测速结果列表
func (s State) sortedTestResults() []TestResultEntry {
	if cache := s.resultCache; cache != nil && cache.sortedGeneration == s.resultGeneration && cache.sortBy == s.ProxySortOrder {
		return cache.sorted
	}
	result := s.TestResults()
	if len(result) == 0 {
		return result
	}
	switch s.ProxySortOrder {
	case SortOrderNameAsc, SortOrderAvailable:
		names := make(map[string]string, len(result))
		for _, entry := range result {
			names[entry.Name] = strings.ToLower(entry.Name)
		}
		sort.Slice(result, func(i, j int) bool {
			return names[result[i].Name] < names[result[j].Name]
		})
	case SortOrderDelayAsc:
		sort.Slice(result, func(i, j int) bool {
			rank := func(e TestResultEntry) int {
				if e.Error != "" || e.Delay <= 0 {
					return 9999999
				}
				return e.Delay
			}
			return rank(result[i]) < rank(result[j])
		})
		// SortOrderOriginal: 保持 TestResults() 返回的最新在前顺序
	}
	if cache := s.resultCache; cache != nil {
		cache.sortedGeneration, cache.sortBy, cache.sorted = s.resultGeneration, s.ProxySortOrder, result
	}
	return result
}

// clearTestResults 清空测速结果记录
func (s *State) clearTestResults() {
	s.resultHead = 0
	s.resultCount = 0
	s.resultFailed = 0
	s.resultGeneration++
	s.resultCache = nil
}

// displayProxies 返回当前应显示的节点列表（搜索时返回过滤结果，否则返回全部）
func (s State) displayProxies() []string {
	if s.NodeFilter == "" {
		return s.CurrentProxies
	}
	return s.filteredNames
}

// ToPageState 转换为渲染层所需的 PageState
func (s State) ToPageState(width, height int) PageState {
	activeChain, _ := s.ActiveGroupChain()
	var results []TestResultEntry
	if s.ShowTestDetail {
		results = s.sortedTestResults()
	}
	pinnedSet := make(map[string]bool, len(s.pinnedGroups))
	for _, name := range s.pinnedGroups {
		pinnedSet[name] = true
	}
	hiddenSet := make(map[string]bool, len(s.hiddenGroups))
	for _, name := range s.hiddenGroups {
		hiddenSet[name] = true
	}
	return PageState{
		Mode:             s.Mode,
		Layout:           s.Layout,
		GroupScrollTop:   s.GroupScrollTop,
		ProxyScrollTop:   s.ProxyScrollTop,
		Groups:           s.Groups,
		Proxies:          s.Proxies,
		GroupNames:       s.GroupNames,
		PinnedGroups:     pinnedSet,
		HiddenGroups:     hiddenSet,
		ShowHiddenGroups: s.showHiddenGroups,
		HiddenCount:      s.hiddenCount,
		SelectedGroup:    s.SelectedGroup,
		SelectedProxy:    s.SelectedProxy,
		CurrentProxies:   s.displayProxies(),
		TotalProxies:     len(s.CurrentProxies),
		Testing:          s.Testing,
		TestingTarget:    s.TestingTarget,
		TestResults:      results,
		ShowTestDetail:   s.ShowTestDetail,
		DetailScrollTop:  s.DetailScrollTop,
		ShowInspector:    s.ShowInspector,
		InspectorProxy:   s.InspectorProxy,
		GroupURLModal:    s.groupURLModal,
		CurrentSortOrder: s.ProxySortOrder,
		Width:            width,
		Height:           height,
		FilterText:       s.NodeFilter,
		FilterMode:       s.NodeFilterMode,
		FilterEngine:     s.FilterEngine,
		ActiveChain:      activeChain,
		ChainModal:       s.ChainModal,
		ProviderPanel:    s.providerPanel,
		ReadOnly:         s.readOnly,
	}
}

// Update 处理节点页面按键
func (s State) Update(msg tea.Msg) (State, tea.Cmd) {

	switch msg := msg.(type) {
	case messages.OpenProvidersMsg:
		next, cmd := s.providerPanel.Show(s.client, model.ProxyProvider, msg.Name)
		s.providerPanel = next
		return s, cmd
	case messages.ProviderResultMsg:
		s.providerPanel = s.providerPanel.Complete(msg)
		return s, nil
	case proxySwitchCompletedMsg:
		snap := msg.snapshot
		closed := msg.closed
		return s, tea.Batch(
			func() tea.Msg { return snap },
			nodesNoticeCmd(i18n.Tf("nodes.disconnect.closed", closed), messages.NoticeInfo),
		)
	case modeSwitchCompletedMsg:
		modeMsg := msg.modeMsg
		closed := msg.closed
		return s, tea.Batch(
			func() tea.Msg { return modeMsg },
			nodesNoticeCmd(i18n.Tf("nodes.disconnect.closed", closed), messages.NoticeInfo),
		)
	case groupUnfixCompletedMsg:
		if msg.err != nil {
			if errors.Is(msg.err, service.ErrUnfixUnsupported) {
				return s, nodesNoticeCmd(i18n.T("nodes.unfix.unsupported"), messages.NoticeWarning)
			}
			return s, func() tea.Msg { return messages.ErrMsg{Err: msg.err} }
		}
		noticeText := i18n.Tf("nodes.unfix.success", msg.group)
		if msg.closed > 0 {
			noticeText += " · " + i18n.Tf("nodes.disconnect.closed", msg.closed)
		}
		snap := msg.snapshot
		return s, tea.Batch(
			func() tea.Msg { return snap },
			nodesNoticeCmd(noticeText, messages.NoticeSuccess),
		)
	case groupTestURLSavedMsg:
		s.groupURLModal.saving = false
		if msg.err != nil {
			s.groupURLModal.errText = msg.err.Error()
			return s, nil
		}
		s = s.setGroupTestURLMemory(msg.group, msg.url)
		s.groupURLModal = groupTestURLModal{}
		return s, groupURLNoticeCmd(msg.group, msg.url)
	case messages.CoreTargetChangedMsg:
		if msg.Reset {
			s = s.ResetTesting()
			next := NewState(s.client, s.testURL, s.timeout).SetServices(s.configSvc, s.coreSvc).SetTestLifetime(s.testLifetime)
			next.Layout = s.Layout
			next.autoDisconnect = s.autoDisconnect
			next.groupTestURLs = s.groupTestURLs
			next.pinnedGroups = append([]string(nil), s.pinnedGroups...)
			next.hiddenGroups = append([]string(nil), s.hiddenGroups...)
			next.showHiddenGroups = s.showHiddenGroups
			next.readOnly = msg.ReadOnly
			next.remote = msg.Remote
			if msg.ReadOnly || msg.Remote {
				next.Chains = nil
				next.ChainModal = ChainModalState{}
			}
			return next, nil
		}
		s.readOnly = msg.ReadOnly
		s.remote = msg.Remote
		if msg.ReadOnly || msg.Remote {
			s.Chains = nil
			s.ChainModal = ChainModalState{}
		}
		if msg.Invalidate {
			s.providerPanel = s.providerPanel.Reset()
			return s.ResetTesting(), nil
		}
		return s, nil
	case messages.PageMouseScrollMsg:
		if s.providerPanel.Open {
			return s.providerInput(msg)
		}
		return s.HandleMouseScroll(msg.Up, msg.X, msg.Y, msg.Width, msg.Height), nil
	case messages.PageMouseClickMsg:
		if s.providerPanel.Open {
			return s.providerInput(msg)
		}
		return s.HandleMouseLeft(msg.X, msg.Y, msg.Width, msg.Height)
	case tea.KeyMsg:
		if s.providerPanel.Open {
			return s.providerInput(msg)
		}
		// 链式代理弹窗拦截所有按键
		if s.ChainModal.Open {
			return s.handleChainModalKey(msg)
		}

		// 搜索输入模式：拦截所有按键用于输入
		if s.NodeFilterMode {
			return s.handleNodeFilterMode(msg)
		}

		if s.groupURLModal.open {
			return s.handleGroupURLModalKey(msg)
		}

		if s.ShowInspector {
			switch {
			case key.Matches(msg, common.Keys.Escape), msg.String() == "q", msg.String() == "i":
				s.ShowInspector = false
				s.InspectorProxy = ""
			case msg.String() == "t":
				if !s.readOnly && s.InspectorProxy != "" {
					return s.StartSingleTest(s.InspectorProxy)
				}
			case msg.String() == "u":
				if !s.readOnly && s.InspectorProxy != "" {
					if g, ok := s.Groups[s.InspectorProxy]; ok && g.Fixed != "" {
						s.ShowInspector = false
						s.InspectorProxy = ""
						return s, UnfixProxyGroup(s.client, g.Name, s.autoDisconnect)
					}
				}
			case key.Matches(msg, common.Keys.Enter):
				if !s.readOnly && s.InspectorProxy != "" && len(s.GroupNames) > 0 && s.SelectedGroup >= 0 && s.SelectedGroup < len(s.GroupNames) {
					groupName := s.GroupNames[s.SelectedGroup]
					proxyName := s.InspectorProxy
					s.ShowInspector = false
					s.InspectorProxy = ""
					return s, SelectProxyWithDisconnect(s.client, groupName, proxyName, s.autoDisconnect)
				}
			}
			return s, nil
		}

		// 测速结果弹窗打开时，↑/↓ 控制弹窗滚动，f/Esc 关闭弹窗
		if s.ShowTestDetail {
			switch {
			case key.Matches(msg, common.Keys.Up):
				if s.DetailScrollTop > 0 {
					s.DetailScrollTop--
				}
			case key.Matches(msg, common.Keys.Down):
				s.DetailScrollTop++
			case key.Matches(msg, common.Keys.Home):
				s.DetailScrollTop = 0
			case key.Matches(msg, common.Keys.End):
				// 交由渲染层按可见行数钳制到末尾
				s.DetailScrollTop = 1 << 30
			case msg.String() == "f", msg.String() == "esc":
				s.ShowTestDetail = false
				s.DetailScrollTop = 0
			}
			return s, nil
		}

		display := s.displayProxies()

		switch {
		case msg.String() == "p":
			return s.Update(messages.OpenProvidersMsg{Kind: model.ProxyProvider})
		case key.Matches(msg, common.Keys.Up):
			s.MouseFocus = nodesMouseFocusProxy
			if s.SelectedProxy > 0 {
				s.SelectedProxy--
				s.ProxyScrollTop = min(s.ProxyScrollTop, s.SelectedProxy)
			}

		case key.Matches(msg, common.Keys.Down):
			s.MouseFocus = nodesMouseFocusProxy
			if s.SelectedProxy < len(display)-1 {
				s.SelectedProxy++
			}

		case key.Matches(msg, common.Keys.Left):
			s.MouseFocus = nodesMouseFocusGroup
			s.applyGroupSelection(s.SelectedGroup - 1)

		case key.Matches(msg, common.Keys.Right):
			s.MouseFocus = nodesMouseFocusGroup
			s.applyGroupSelection(s.SelectedGroup + 1)

		case key.Matches(msg, common.Keys.Enter):
			if !s.readOnly && len(s.GroupNames) > 0 && s.SelectedGroup < len(s.GroupNames) &&
				len(display) > 0 && s.SelectedProxy < len(display) {
				groupName := s.GroupNames[s.SelectedGroup]
				proxyName := display[s.SelectedProxy]
				return s, SelectProxyWithDisconnect(s.client, groupName, proxyName, s.autoDisconnect)
			}

		case key.Matches(msg, common.Keys.Test):
			if !s.readOnly && len(display) > 0 && s.SelectedProxy < len(display) {
				proxyName := display[s.SelectedProxy]
				return s.StartSingleTest(proxyName)
			}

		case key.Matches(msg, common.Keys.TestAll):
			if !s.readOnly && len(s.CurrentProxies) > 0 {
				return s.startBatchTest(s.CurrentProxies)
			}

		case msg.String() == "f":
			if !s.readOnly {
				s.ShowTestDetail = true
				s.DetailScrollTop = 0
			}

		case msg.String() == "i":
			if len(display) > 0 && s.SelectedProxy >= 0 && s.SelectedProxy < len(display) {
				s.ShowInspector = true
				s.InspectorProxy = display[s.SelectedProxy]
			}

		case msg.String() == "m":
			if s.readOnly {
				return s, nil
			}
			modes := []string{"rule", "global", "direct"}
			currentIdx := -1
			for i, v := range modes {
				if strings.ToLower(s.Mode) == v {
					currentIdx = i
					break
				}
			}
			if currentIdx == -1 {
				currentIdx = 0
			}
			nextMode := modes[(currentIdx+1)%len(modes)]
			return s, UpdateConfigModeWithDisconnect(s.client, nextMode, s.autoDisconnect)

		case msg.String() == "v":
			if s.Layout == LayoutColumns {
				s.selectLayout(LayoutCards)
			} else {
				s.selectLayout(LayoutColumns)
			}

		case msg.String() == "g":
			return s.LocateActiveProxy()

		case msg.String() == "u":
			if s.readOnly || len(s.GroupNames) == 0 || s.SelectedGroup < 0 || s.SelectedGroup >= len(s.GroupNames) {
				return s, nil
			}
			groupName := s.GroupNames[s.SelectedGroup]
			group, ok := s.Groups[groupName]
			if !ok {
				return s, nil
			}
			if group.Fixed == "" {
				return s, nodesNoticeCmd(i18n.Tf("nodes.unfix.not_fixed", groupName), messages.NoticeInfo)
			}
			return s, UnfixProxyGroup(s.client, groupName, s.autoDisconnect)

		case msg.String() == "c":
			if !s.readOnly && !s.remote {
				return s.OpenChainModal()
			}

		case msg.String() == "s":
			s.cycleSortOrder()

		case msg.String() == "b":
			return s.selectFastestProxy()

		case msg.String() == "P":
			return s.toggleSelectedGroupPin()

		case msg.String() == "H":
			return s.toggleSelectedGroupHide()

		case msg.String() == "U":
			return s.openSelectedGroupURLModal(), nil

		case msg.String() == "ctrl+h":
			s.showHiddenGroups = !s.showHiddenGroups
			if len(s.rawGroupNames) > 0 {
				s = s.ApplyGroups(s.Groups, s.rawGroupNames)
			}
			key := "nodes.group_prefs.hide_hidden"
			if s.showHiddenGroups {
				key = "nodes.group_prefs.show_hidden"
			}
			return s, nodesNoticeCmd(i18n.T(key), messages.NoticeInfo)

		case msg.String() == "/":
			s.NodeFilterMode = true

		case key.Matches(msg, common.Keys.Escape):
			if s.NodeFilter != "" {
				s.NodeFilter = ""
				s.SelectedProxy, s.ProxyScrollTop = 0, 0
				s.updateFilteredProxies()
			}
		}
	}

	return s, nil
}

// handleNodeFilterMode 搜索输入模式处理
func (s State) handleNodeFilterMode(msg tea.KeyMsg) (State, tea.Cmd) {
	query := common.SearchQuery{Text: s.NodeFilter, Engine: s.FilterEngine}
	switch query.HandleKey(msg) {
	case common.SearchActionCancel:
		s.NodeFilterMode = false
		s.NodeFilter = ""
		s.SelectedProxy, s.ProxyScrollTop = 0, 0
		s.updateFilteredProxies()
	case common.SearchActionConfirm:
		s.NodeFilterMode = false
		s.SelectedProxy, s.ProxyScrollTop = 0, 0
	case common.SearchActionChanged:
		s.NodeFilter, s.FilterEngine = query.Text, query.Engine
		s.updateFilteredProxies()
		s.SelectedProxy, s.ProxyScrollTop = 0, 0
	}
	return s, nil
}

// updateFilteredProxies 重建搜索过滤索引缓存
func (s *State) updateFilteredProxies() {
	s.FilteredProxyIndices = s.FilteredProxyIndices[:0]
	s.filteredNames = nil
	if cap(s.FilteredProxyIndices) > max(64, 4*len(s.CurrentProxies)) {
		s.FilteredProxyIndices = nil
	}
	if s.NodeFilter == "" {
		return
	}

	match := (common.SearchQuery{Text: s.NodeFilter, Engine: s.FilterEngine}).Matcher(common.MatchWholeSubstring)
	for i, name := range s.CurrentProxies {
		if match(name) {
			s.FilteredProxyIndices = append(s.FilteredProxyIndices, i)
		}
	}
	if len(s.FilteredProxyIndices) == len(s.CurrentProxies) {
		s.filteredNames = s.CurrentProxies
	} else {
		s.filteredNames = make([]string, len(s.FilteredProxyIndices))
		for i, idx := range s.FilteredProxyIndices {
			s.filteredNames[i] = s.CurrentProxies[idx]
		}
	}
}

// HandleMouseLeft 处理 nodes 页面左键单击/双击
func (s State) HandleMouseLeft(pageX, pageY, pageWidth, pageHeight int) (State, tea.Cmd) {
	if s.ChainModal.Open {
		return s.handleChainModalClick(pageX, pageY, pageWidth, pageHeight)
	}
	if s.ShowInspector {
		lay := layoutNodeInspectorDialog(s.ToPageState(pageWidth, pageHeight))
		if lay.ClickOutside(pageX, pageY) {
			s.ShowInspector = false
			s.InspectorProxy = ""
			return s, nil
		}
		if keyMsg, ok := lay.HitHint(pageX, pageY); ok {
			return s.Update(keyMsg)
		}
		return s, nil
	}
	if s.groupURLModal.open {
		return s.clickGroupURLModal(pageX, pageY, pageWidth, pageHeight)
	}
	if s.NodeFilterMode {
		if pageY >= cardsModeSwitchHeight {
			s.NodeFilterMode = false
		}
		return s, nil
	}
	if s.ShowTestDetail {
		pageState := s.ToPageState(pageWidth, pageHeight)
		modal := buildTestResultModal(pageState)
		overlayLines := strings.Split(modal, "\n")
		overlayH := len(overlayLines)
		overlayW := 0
		for _, l := range overlayLines {
			if w := common.DisplayWidth(l); w > overlayW {
				overlayW = w
			}
		}
		startRow := (pageHeight - overlayH) / 2
		if startRow < 0 {
			startRow = 0
		}
		startCol := (pageWidth - overlayW) / 2
		if startCol < 0 {
			startCol = 0
		}

		if pageY < startRow || pageY >= startRow+overlayH || pageX < startCol || pageX >= startCol+overlayW {
			s.ShowTestDetail = false
			s.DetailScrollTop = 0
		}
		return s, nil
	}

	hit := ResolveMouseHit(s.ToPageState(pageWidth, pageHeight), pageX, pageY)
	now := time.Now()

	switch hit.Target {
	case MouseTargetGroup:
		if hit.Index < 0 || hit.Index >= len(s.GroupNames) {
			return s, nil
		}
		s.MouseFocus = nodesMouseFocusGroup
		s.applyGroupSelection(hit.Index)
		s.doubleClickDetector.IsDoubleClick(MouseTargetGroup, hit.Index, now)
		return s, nil

	case MouseTargetGroupTest:
		if s.readOnly || hit.Index < 0 || hit.Index >= len(s.GroupNames) {
			return s, nil
		}
		s.MouseFocus = nodesMouseFocusGroup
		groupName := s.GroupNames[hit.Index]
		group := s.Groups[groupName]
		return s.startBatchTestForGroup(groupName, group.All)

	case MouseTargetProxy:
		display := s.displayProxies()
		if hit.Index < 0 || hit.Index >= len(display) {
			return s, nil
		}
		s.MouseFocus = nodesMouseFocusProxy
		s.SelectedProxy = hit.Index
		s.ProxyScrollTop = min(s.ProxyScrollTop, s.SelectedProxy)

		if s.readOnly || !s.doubleClickDetector.IsDoubleClick(MouseTargetProxy, hit.Index, now) {
			return s, nil
		}
		if len(s.GroupNames) == 0 || s.SelectedGroup < 0 || s.SelectedGroup >= len(s.GroupNames) {
			return s, nil
		}
		groupName := s.GroupNames[s.SelectedGroup]
		proxyName := display[s.SelectedProxy]
		return s, SelectProxyWithDisconnect(s.client, groupName, proxyName, s.autoDisconnect)

	case MouseTargetSort:
		s.cycleSortOrder()
		return s, nil

	case MouseTargetLayout:
		s.selectLayout(NodesLayout(hit.Index))
		return s, nil

	case MouseTargetMode:
		if s.readOnly {
			return s, nil
		}
		modes := []string{"rule", "global", "direct"}
		if hit.Index >= 0 && hit.Index < len(modes) {
			mode := modes[hit.Index]
			return s, UpdateConfigModeWithDisconnect(s.client, mode, s.autoDisconnect)
		}
		return s, nil

	case MouseTargetSearch:
		s.NodeFilterMode = true
		return s, nil
	}

	return s, nil
}

// ApplyConfigMode 应用模式数据
func (s State) ApplyConfigMode(mode string) State {
	s.Mode = mode
	return s
}

func (s *State) selectLayout(layout NodesLayout) {
	if layout != s.Layout && (layout == LayoutCards || layout == LayoutColumns) {
		s.Layout = layout
		s.doubleClickDetector = common.DoubleClickDetector[MouseTarget]{}
	}
}

func (s *State) applyGroupSelection(groupIdx int) {
	if groupIdx < 0 || groupIdx >= len(s.GroupNames) {
		return
	}
	if groupIdx == s.SelectedGroup {
		return
	}

	s.SelectedGroup = groupIdx
	s.GroupScrollTop = min(s.GroupScrollTop, groupIdx)
	s.doubleClickDetector = common.DoubleClickDetector[MouseTarget]{}
	s.updateCurrentProxies()
	s.SelectedProxy, s.ProxyScrollTop = 0, 0
}

func (s State) FocusConnectionGroup(name string) (State, bool) {
	index := slices.Index(s.GroupNames, name)
	if index < 0 {
		return s, false
	}
	s.MouseFocus = nodesMouseFocusGroup
	s.applyGroupSelection(index)
	return s, true
}

// HandleMouseScroll 处理鼠标滚轮（弹窗打开时控制弹窗滚动，否则切换选中的策略组或节点，
// 卡片流与节点网格会根据选中项自动滚动到可见位置）
func (s State) HandleMouseScroll(up bool, pageX, pageY, pageWidth, pageHeight int) State {
	if s.ChainModal.Open {
		return s.handleChainModalScroll(up)
	}
	if s.ShowInspector || s.groupURLModal.open {
		return s
	}
	if s.NodeFilterMode {
		return s
	}
	if s.ShowTestDetail {
		if up {
			if s.DetailScrollTop > 0 {
				s.DetailScrollTop--
			}
		} else {
			s.DetailScrollTop++
		}
		return s
	}

	state := s.ToPageState(pageWidth, pageHeight)
	hit := ResolveMouseHit(state, pageX, pageY)
	focus := s.MouseFocus
	switch hit.Target {
	case MouseTargetGroup:
		focus = nodesMouseFocusGroup
	case MouseTargetProxy:
		focus = nodesMouseFocusProxy
	}

	delta := 1
	if up {
		delta = -1
	}
	if s.Layout == LayoutColumns {
		return s.scrollColumns(state, focus, delta, pageX, pageY)
	}
	if focus == nodesMouseFocusGroup {
		s.applyGroupSelection(s.SelectedGroup + delta)
	} else if len(state.CurrentProxies) > 0 {
		s.SelectedProxy = clampInt(s.SelectedProxy+delta, 0, len(state.CurrentProxies)-1)
	}
	return s
}

// ApplyGroups 应用策略组刷新结果（保留选中项）
func (s State) ApplyGroups(Groups map[string]model.Group, orderedNames []string) State {
	var selectedGroupName, selectedProxyName string
	if s.SelectedGroup >= 0 && s.SelectedGroup < len(s.GroupNames) {
		selectedGroupName = s.GroupNames[s.SelectedGroup]
	}
	if display := s.displayProxies(); s.SelectedProxy >= 0 && s.SelectedProxy < len(display) {
		selectedProxyName = display[s.SelectedProxy]
	}

	s.Groups = Groups
	s.rawGroupNames = append([]string(nil), orderedNames...)
	visibleNames, hiddenCount := computeVisibleGroupNames(s.rawGroupNames, s.pinnedGroups, s.hiddenGroups, s.showHiddenGroups)
	s.GroupNames = visibleNames
	s.hiddenCount = hiddenCount
	s.SelectedGroup = clampInt(s.SelectedGroup, 0, max(0, len(visibleNames)-1))
	for i, name := range visibleNames {
		if name == selectedGroupName {
			s.SelectedGroup = i
			break
		}
	}
	s.GroupScrollTop = min(s.GroupScrollTop, s.SelectedGroup)
	s.updateCurrentProxies()
	display := s.displayProxies()
	s.SelectedProxy = clampInt(s.SelectedProxy, 0, max(0, len(display)-1))
	for i, name := range display {
		if name == selectedProxyName {
			s.SelectedProxy = i
			break
		}
	}
	s.ProxyScrollTop = min(s.ProxyScrollTop, s.SelectedProxy)
	return s
}

// ApplyGroupPrefs updates pinned/hidden group preferences and refreshes visible group ordering.
func (s State) ApplyGroupPrefs(pinned, hidden []string) State {
	s.pinnedGroups = normalizePrefList(pinned)
	s.hiddenGroups = normalizePrefList(hidden)
	if len(s.rawGroupNames) > 0 {
		return s.ApplyGroups(s.Groups, s.rawGroupNames)
	}
	return s
}

func normalizePrefList(names []string) []string {
	if len(names) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(names))
	out := make([]string, 0, len(names))
	for _, name := range names {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

func computeVisibleGroupNames(raw, pinned, hidden []string, showHidden bool) ([]string, int) {
	if len(raw) == 0 {
		return nil, 0
	}
	rawSet := make(map[string]struct{}, len(raw))
	for _, name := range raw {
		rawSet[name] = struct{}{}
	}
	hiddenSet := make(map[string]struct{}, len(hidden))
	hiddenCount := 0
	for _, name := range hidden {
		hiddenSet[name] = struct{}{}
		if _, exists := rawSet[name]; exists {
			hiddenCount++
		}
	}
	pinnedUsed := make(map[string]struct{}, len(pinned))
	visible := make([]string, 0, len(raw))
	for _, name := range pinned {
		if _, exists := rawSet[name]; !exists {
			continue
		}
		if _, dup := pinnedUsed[name]; dup {
			continue
		}
		if !showHidden {
			if _, isHidden := hiddenSet[name]; isHidden {
				continue
			}
		}
		pinnedUsed[name] = struct{}{}
		visible = append(visible, name)
	}
	for _, name := range raw {
		if _, alreadyPinned := pinnedUsed[name]; alreadyPinned {
			continue
		}
		if !showHidden {
			if _, isHidden := hiddenSet[name]; isHidden {
				continue
			}
		}
		visible = append(visible, name)
	}
	if len(visible) == 0 {
		return append([]string(nil), raw...), hiddenCount
	}
	return visible, hiddenCount
}

func (s State) toggleSelectedGroupPin() (State, tea.Cmd) {
	if s.SelectedGroup < 0 || s.SelectedGroup >= len(s.GroupNames) {
		return s, nil
	}
	groupName := s.GroupNames[s.SelectedGroup]
	idx := slices.Index(s.pinnedGroups, groupName)
	var notice string
	if idx >= 0 {
		s.pinnedGroups = append(slices.Clone(s.pinnedGroups[:idx]), s.pinnedGroups[idx+1:]...)
		notice = i18n.Tf("nodes.group_prefs.unpinned", groupName)
	} else {
		s.pinnedGroups = append(slices.Clone(s.pinnedGroups), groupName)
		if hIdx := slices.Index(s.hiddenGroups, groupName); hIdx >= 0 {
			s.hiddenGroups = append(slices.Clone(s.hiddenGroups[:hIdx]), s.hiddenGroups[hIdx+1:]...)
		}
		notice = i18n.Tf("nodes.group_prefs.pinned", groupName)
	}
	if len(s.rawGroupNames) > 0 {
		s = s.ApplyGroups(s.Groups, s.rawGroupNames)
	}
	return s, s.saveGroupPrefsCmd(notice)
}

func (s State) toggleSelectedGroupHide() (State, tea.Cmd) {
	if s.SelectedGroup < 0 || s.SelectedGroup >= len(s.GroupNames) {
		return s, nil
	}
	groupName := s.GroupNames[s.SelectedGroup]
	idx := slices.Index(s.hiddenGroups, groupName)
	var notice string
	if idx >= 0 {
		s.hiddenGroups = append(slices.Clone(s.hiddenGroups[:idx]), s.hiddenGroups[idx+1:]...)
		notice = i18n.Tf("nodes.group_prefs.unhidden", groupName)
	} else {
		s.hiddenGroups = append(slices.Clone(s.hiddenGroups), groupName)
		if pIdx := slices.Index(s.pinnedGroups, groupName); pIdx >= 0 {
			s.pinnedGroups = append(slices.Clone(s.pinnedGroups[:pIdx]), s.pinnedGroups[pIdx+1:]...)
		}
		notice = i18n.Tf("nodes.group_prefs.hidden", groupName)
	}
	if len(s.rawGroupNames) > 0 {
		s = s.ApplyGroups(s.Groups, s.rawGroupNames)
	}
	return s, s.saveGroupPrefsCmd(notice)
}

func (s State) saveGroupPrefsCmd(successNotice string) tea.Cmd {
	cfgSvc := s.configSvc
	if cfgSvc == nil {
		return nodesNoticeCmd(successNotice, messages.NoticeInfo)
	}
	pinned := slices.Clone(s.pinnedGroups)
	hidden := slices.Clone(s.hiddenGroups)
	return func() tea.Msg {
		if err := cfgSvc.UpdateGroupPrefs(pinned, hidden); err != nil {
			return messages.NoticeMsg{Text: i18n.Tf("nodes.group_prefs.save_failed", err), Level: messages.NoticeError}
		}
		return messages.NoticeMsg{Text: successNotice, Level: messages.NoticeInfo}
	}
}

func (s State) selectFastestProxy() (State, tea.Cmd) {
	if s.readOnly || len(s.GroupNames) == 0 || s.SelectedGroup < 0 || s.SelectedGroup >= len(s.GroupNames) {
		return s, nil
	}
	groupName := s.GroupNames[s.SelectedGroup]
	bestName := ""
	bestDelay := 0
	for _, name := range s.CurrentProxies {
		p, ok := s.Proxies[name]
		if !ok || len(p.History) == 0 {
			continue
		}
		last := p.History[len(p.History)-1]
		if last.Error != "" || last.Delay <= 0 {
			continue
		}
		if bestName == "" || last.Delay < bestDelay {
			bestName = name
			bestDelay = last.Delay
		}
	}
	if bestName == "" {
		return s, nodesNoticeCmd(i18n.T("nodes.fastest.none"), messages.NoticeWarning)
	}
	if idx := slices.Index(s.displayProxies(), bestName); idx >= 0 {
		s.SelectedProxy = idx
		s.ProxyScrollTop = min(s.ProxyScrollTop, s.SelectedProxy)
	}
	notice := i18n.Tf("nodes.fastest.selected", groupName, bestName, bestDelay)
	if s.client == nil {
		return s, nodesNoticeCmd(notice, messages.NoticeSuccess)
	}
	return s, tea.Batch(
		SelectProxyWithDisconnect(s.client, groupName, bestName, s.autoDisconnect),
		nodesNoticeCmd(notice, messages.NoticeSuccess),
	)
}

// ApplyProxies 应用节点数据
func (s State) ApplyProxies(Proxies map[string]model.Proxy) State {
	s.Proxies = Proxies
	if s.ProxySortOrder == SortOrderDelayAsc || s.ProxySortOrder == SortOrderAvailable {
		return s.ApplyGroups(s.Groups, s.rawGroupNames)
	}
	return s
}

func (s State) ApplySnapshot(snapshot messages.AutoRefreshResult) State {
	s.Proxies = snapshot.Proxies
	return s.ApplyGroups(snapshot.Groups, snapshot.OrderedNames)
}

func (s State) SetTestLifetime(ctx context.Context) State {
	s.testLifetime = ctx
	return s
}

// CompleteTest applies one owned result and fills only the newly available slots.
func (s State) CompleteTest(msg messages.TestDoneMsg) (State, tea.Cmd) {
	if !s.testBatch.Complete(msg.BatchID, msg.TaskID) {
		return s, nil
	}
	entry := TestResultEntry{Name: msg.Name, Delay: msg.Delay, TestURL: msg.TestURL}
	if msg.Err != nil {
		entry.Error = msg.Err.Error()
	}
	s.appendTestResult(entry)
	if s.testBatch.Active() {
		return s.LaunchBatchTests()
	}
	return s.ResetTesting(), FetchSnapshot(s.client, false)
}

// ResetTesting invalidates queued work and any completion already in flight.
func (s State) ResetTesting() State {
	if s.testCancel != nil {
		s.testCancel()
		s.testContext, s.testCancel = nil, nil
	}
	s.Testing = false
	s.TestingTarget = ""
	s.testBatch.Cancel()
	s.batchMode = false
	return s
}

func (s State) LaunchBatchTests() (State, tea.Cmd) {
	var cmds []tea.Cmd
	for _, task := range s.testBatch.Take() {
		if s.testContext == nil {
			parent := s.testLifetime
			if parent == nil {
				parent = context.Background()
			}
			s.testContext, s.testCancel = context.WithCancel(parent)
		}
		cmds = append(cmds, TestProxy(s.testContext, s.client, task, s.activeOrDefaultTestURL(), s.timeout))
	}
	s.Testing = s.testBatch.Active()
	s.TestingTarget = s.testBatch.Current()
	if s.Testing && s.batchMode {
		done, total := s.testBatch.Progress()
		s.TestingTarget = i18n.Tf("nodes.test_progress", s.TestingTarget, done, total)
	}
	return s, tea.Batch(cmds...)
}

// updateCurrentProxies 更新当前策略组的节点列表（指针接收者，修改自身）
func (s *State) updateCurrentProxies() {
	if s.SelectedGroup >= 0 && s.SelectedGroup < len(s.GroupNames) {
		group := s.Groups[s.GroupNames[s.SelectedGroup]]
		if !slices.Equal(s.OriginalProxies, group.All) {
			s.OriginalProxies = slices.Clone(group.All)
		}
		s.applySortOrder()
	} else {
		s.OriginalProxies, s.CurrentProxies = nil, nil
	}
	s.updateFilteredProxies()
}

func (s *State) cycleSortOrder() {
	display := s.displayProxies()
	var selected string
	if s.SelectedProxy >= 0 && s.SelectedProxy < len(display) {
		selected = display[s.SelectedProxy]
	}
	s.ProxySortOrder = (s.ProxySortOrder + 1) % sortOrderCount
	s.applySortOrder()
	s.updateFilteredProxies()
	s.SelectedProxy = max(0, slices.Index(s.displayProxies(), selected))
	s.ProxyScrollTop = min(s.ProxyScrollTop, s.SelectedProxy)
	s.doubleClickDetector = common.DoubleClickDetector[MouseTarget]{}
}

// 排序临时区只存下标和延迟，不持有节点数据。超大策略组的缓冲区不入池。
var proxySortScratch = sync.Pool{New: func() any { return new([]int) }}

// applySortOrder 根据当前排序模式重新排列 CurrentProxies
func (s *State) applySortOrder() {
	names := s.OriginalProxies
	if s.ProxySortOrder <= SortOrderOriginal || s.ProxySortOrder >= sortOrderCount || len(names) == 0 {
		s.CurrentProxies = names
		return
	}
	// 每个排序键只计算一次；相同键按原始下标保持稳定顺序。
	buf := proxySortScratch.Get().(*[]int)
	n := len(names)
	if cap(*buf) < 2*n {
		*buf = make([]int, 2*n)
	}
	if cap(*buf) <= 32<<10 {
		defer proxySortScratch.Put(buf)
	}
	order := (*buf)[:0:n]
	var result []string
	if s.ProxySortOrder == SortOrderNameAsc {
		result = make([]string, n)
		keys := result
		for i, name := range names {
			keys[i] = strings.ToLower(name)
			order = append(order, i)
		}
		slices.SortFunc(order, func(i, j int) int {
			if keys[i] == keys[j] {
				return i - j
			}
			return strings.Compare(keys[i], keys[j])
		})
	} else {
		delays := (*buf)[n : 2*n]
		for i, name := range names {
			d := s.getProxyDelayUnsafe(name)
			if s.ProxySortOrder == SortOrderAvailable && d <= 0 {
				continue
			}
			delays[i] = d
			order = append(order, i)
		}
		slices.SortFunc(order, func(i, j int) int {
			a, b := delays[i], delays[j]
			if a == b {
				return i - j
			}
			if a > 0 && b > 0 {
				return cmp.Compare(a, b)
			}
			return cmp.Compare(b, a)
		})
		// 延迟有变化但顺序不变时，继续使用上一帧的只读列表。
		if sameProxyOrder(s.CurrentProxies, names, order) {
			return
		}
		result = make([]string, len(order))
	}
	for i, idx := range order {
		result[i] = names[idx]
	}
	s.CurrentProxies = result
}

func sameProxyOrder(current, names []string, order []int) bool {
	if len(current) != len(order) {
		return false
	}
	for i, idx := range order {
		if current[i] != names[idx] {
			return false
		}
	}
	return true
}

// getProxyDelayUnsafe 获取节点的最新延迟值（未测速为0，超时/失败为-1或0）
func (s *State) getProxyDelayUnsafe(name string) int {
	if proxy, ok := s.Proxies[name]; ok && len(proxy.History) > 0 {
		return proxy.History[len(proxy.History)-1].Delay
	}
	return 0
}

// EffectiveTestURL returns the custom test URL configured for groupName, falling back to global TestURL.
func (s State) EffectiveTestURL(groupName string) string {
	if u := strings.TrimSpace(s.groupTestURLs[groupName]); u != "" {
		return u
	}
	return s.testURL
}

func (s State) activeOrDefaultTestURL() string {
	if s.activeTestURL != "" {
		return s.activeTestURL
	}
	return s.EffectiveTestURL(s.selectedGroupName())
}

func (s State) selectedGroupName() string {
	if len(s.GroupNames) > 0 && s.SelectedGroup >= 0 && s.SelectedGroup < len(s.GroupNames) {
		return s.GroupNames[s.SelectedGroup]
	}
	return ""
}

// StartSingleTest 封装单节点测速的状态重置逻辑
func (s State) StartSingleTest(proxyName string) (State, tea.Cmd) {
	s = s.ResetTesting()
	s.activeTestURL = s.EffectiveTestURL(s.selectedGroupName())
	s.testBatch = service.NewTestBatch([]string{proxyName})
	return s.LaunchBatchTests()
}

// startBatchTest 封装策略组/批量节点测速逻辑
func (s State) startBatchTest(targets []string) (State, tea.Cmd) {
	return s.startBatchTestForGroup(s.selectedGroupName(), targets)
}

func (s State) startBatchTestForGroup(groupName string, targets []string) (State, tea.Cmd) {
	if len(targets) == 0 {
		return s, nil
	}
	s = s.ResetTesting()
	s.clearTestResults()
	s.ShowTestDetail = false
	s.activeTestURL = s.EffectiveTestURL(groupName)
	s.testBatch = service.NewTestBatch(targets)
	s.batchMode = true
	return s.LaunchBatchTests()
}

// GetActiveProxyAndDelay 获取当前推断的活跃节点及其延时
func (s *State) GetActiveProxyAndDelay() (proxyName string, delay int, exists bool) {
	if strings.EqualFold(s.Mode, "direct") {
		return "", 0, false
	}

	if strings.EqualFold(s.Mode, "global") {
		if group, ok := s.Groups["GLOBAL"]; ok && group.Now != "" {
			return group.Now, s.getProxyDelayUnsafe(group.Now), true
		}
	} else if strings.EqualFold(s.Mode, "rule") {
		priorityGroups := []string{"PROXIES", "Proxies", "Proxy", "proxy", "🚀 节点选择", "节点选择"}
		for _, gName := range priorityGroups {
			if group, ok := s.Groups[gName]; ok && group.Now != "" {
				return group.Now, s.getProxyDelayUnsafe(group.Now), true
			}
		}
	}
	// Fallback to currently selected group in UI
	if len(s.GroupNames) > 0 && s.SelectedGroup >= 0 && s.SelectedGroup < len(s.GroupNames) {
		gName := s.GroupNames[s.SelectedGroup]
		if group, ok := s.Groups[gName]; ok && group.Now != "" {
			return group.Now, s.getProxyDelayUnsafe(group.Now), true
		}
	}
	return "", 0, false
}

// ResolveActiveGroupName 返回当前活跃代理所属的策略组名称，逻辑与 GetActiveProxyAndDelay 一致
func (s *State) ResolveActiveGroupName() string {
	if strings.EqualFold(s.Mode, "direct") {
		return ""
	}

	if strings.EqualFold(s.Mode, "global") {
		if group, ok := s.Groups["GLOBAL"]; ok && group.Now != "" {
			return "GLOBAL"
		}
	} else if strings.EqualFold(s.Mode, "rule") {
		priorityGroups := []string{"PROXIES", "Proxies", "Proxy", "proxy", "🚀 节点选择", "节点选择"}
		for _, gName := range priorityGroups {
			if group, ok := s.Groups[gName]; ok && group.Now != "" {
				return gName
			}
		}
	}
	// Fallback to currently selected group in UI
	if len(s.GroupNames) > 0 && s.SelectedGroup >= 0 && s.SelectedGroup < len(s.GroupNames) {
		gName := s.GroupNames[s.SelectedGroup]
		if group, ok := s.Groups[gName]; ok && group.Now != "" {
			return gName
		}
	}
	return ""
}

func nodesNoticeCmd(text string, level messages.NoticeLevel) tea.Cmd {
	return func() tea.Msg {
		return messages.NoticeMsg{Text: text, Level: level}
	}
}

// LocateActiveProxy jumps to the currently effective proxy group and node.
// Reuses ResolveActiveGroupName / GetActiveProxyAndDelay and drills down one hop
// when already focused on a nested proxy group.
func (s State) LocateActiveProxy() (State, tea.Cmd) {
	if strings.EqualFold(s.Mode, "direct") {
		return s, nodesNoticeCmd(i18n.T("nodes.locate_direct"), messages.NoticeInfo)
	}

	groupName := s.ResolveActiveGroupName()
	proxyName, _, ok := s.GetActiveProxyAndDelay()
	if !ok || groupName == "" || proxyName == "" {
		for _, gName := range s.GroupNames {
			if group, exists := s.Groups[gName]; exists && group.Now != "" {
				groupName = gName
				proxyName = group.Now
				ok = true
				break
			}
		}
	}
	if !ok || groupName == "" || proxyName == "" {
		return s, nodesNoticeCmd(i18n.T("nodes.locate_unavailable"), messages.NoticeWarning)
	}

	// If already positioned on (groupName, proxyName) and proxyName is itself a group, drill down to its active node.
	if s.SelectedGroup >= 0 && s.SelectedGroup < len(s.GroupNames) && s.GroupNames[s.SelectedGroup] == groupName {
		display := s.displayProxies()
		if s.SelectedProxy >= 0 && s.SelectedProxy < len(display) && display[s.SelectedProxy] == proxyName {
			if subGroup, exists := s.Groups[proxyName]; exists && subGroup.Now != "" && slices.Index(s.GroupNames, proxyName) >= 0 {
				groupName = proxyName
				proxyName = subGroup.Now
			}
		}
	}

	groupIdx := slices.Index(s.GroupNames, groupName)
	if groupIdx < 0 {
		return s, nodesNoticeCmd(i18n.T("nodes.locate_unavailable"), messages.NoticeWarning)
	}
	if groupIdx != s.SelectedGroup {
		s.applyGroupSelection(groupIdx)
	}
	s.GroupScrollTop = max(0, groupIdx-2)

	proxyIdx := slices.Index(s.displayProxies(), proxyName)
	if proxyIdx < 0 && s.NodeFilter != "" && slices.Index(s.CurrentProxies, proxyName) >= 0 {
		s.NodeFilter = ""
		s.NodeFilterMode = false
		s.updateFilteredProxies()
		proxyIdx = slices.Index(s.displayProxies(), proxyName)
	}
	if proxyIdx < 0 && s.ProxySortOrder != SortOrderOriginal {
		s.ProxySortOrder = SortOrderOriginal
		s.applySortOrder()
		s.updateFilteredProxies()
		proxyIdx = slices.Index(s.displayProxies(), proxyName)
		if proxyIdx < 0 && s.NodeFilter != "" {
			s.NodeFilter = ""
			s.NodeFilterMode = false
			s.updateFilteredProxies()
			proxyIdx = slices.Index(s.displayProxies(), proxyName)
		}
	}
	if proxyIdx < 0 {
		return s, nodesNoticeCmd(i18n.T("nodes.locate_unavailable"), messages.NoticeWarning)
	}

	s.SelectedProxy = proxyIdx
	s.ProxyScrollTop = max(0, proxyIdx-2)
	s.MouseFocus = nodesMouseFocusProxy
	return s, nodesNoticeCmd(i18n.Tf("nodes.locate_success", groupName, proxyName), messages.NoticeInfo)
}

// UpdateTestConfig updates test URL and timeout after Settings/Sync changes.
func (s State) UpdateTestConfig(testURL string, timeout int) State {
	if testURL != "" {
		s.testURL = testURL
	}
	if timeout > 0 {
		s.timeout = timeout
	}
	return s
}

// UpdateTestPreferences updates test URL, timeout, auto-disconnect policy, and per-group test URLs.
func (s State) UpdateTestPreferences(testURL string, timeout int, autoDisconnect string, groupURLs map[string]string) State {
	s = s.UpdateTestConfig(testURL, timeout)
	if normalized, err := service.NormalizeAutoDisconnect(autoDisconnect); err == nil {
		s.autoDisconnect = normalized
	}
	if len(groupURLs) == 0 {
		s.groupTestURLs = nil
	} else {
		copied := make(map[string]string, len(groupURLs))
		for k, v := range groupURLs {
			copied[k] = v
		}
		s.groupTestURLs = copied
	}
	return s
}

// InputCapture declares which input belongs to the current page mode.
func (s State) InputCapture() common.InputCapture {
	return common.InputCapture{
		Active:    s.providerPanel.Open || s.NodeFilterMode || s.ShowTestDetail || s.ChainModal.Open || s.ShowInspector || s.groupURLModal.open,
		Modal:     s.providerPanel.Open || s.ShowInspector || s.groupURLModal.open,
		Help:      s.providerPanel.Open || s.NodeFilterMode || s.groupURLModal.open,
		Interrupt: s.NodeFilterMode || s.groupURLModal.open,
	}
}

func (s State) providerInput(msg tea.Msg) (State, tea.Cmd) {
	next, cmd := s.providerPanel.Input(msg)
	s.providerPanel = next
	return s, cmd
}
